package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"aisuan/internal/checktools"
	"aisuan/internal/cli"
	"aisuan/internal/collector"
	"aisuan/internal/contract"
	"aisuan/internal/stress"
	"aisuan/internal/task"
)

// defaultBackend 是基于现有 CLI 底层能力的薄封装：
// 预检复用 checktools + collector.RequiredTools + cli.RenderToolchainText；
// 采集复用 collector.CollectReport 并落盘 report.json；
// 压测启动复用 task.Manager + stress 适配器（systemd 托管）；
// 二次采集复用 collector 的 gpu 模块；报告生成在 Track A 交付 report/PDF 前
// 返回明确错误（由 Backend 注入点替换），不伪造报告产物。
type defaultBackend struct {
	cfg Config
}

func newDefaultBackend(cfg Config) Backend {
	return &defaultBackend{cfg: cfg}
}

func (b *defaultBackend) Precheck(ctx context.Context) (string, string, error) {
	tools := checktools.Detect(collector.RequiredTools(), nil)
	var missing []string
	for name, info := range tools {
		if !info.Present {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	var sb strings.Builder
	sb.WriteString("环境预检（工具链检查）\n")
	sb.WriteString("机器: " + b.cfg.MachineID + " · 运行: " + b.cfg.RunID + "\n\n")
	sb.WriteString(cli.RenderToolchainText(tools))
	if len(missing) == 0 {
		sb.WriteString("\n预检结果: 所有必需工具均已就绪\n")
		return sb.String(), "工具齐全", nil
	}
	sb.WriteString("\n预检结果: 缺失必需工具 -> " + strings.Join(missing, ", ") + "\n")
	return sb.String(), "缺失工具: " + strings.Join(missing, ", "), nil
}

func (b *defaultBackend) Collect(ctx context.Context, names []string, progress func(done, total int, name string)) (string, error) {
	return b.collectTo(ctx, names, "collect-1", progress)
}

func (b *defaultBackend) collectTo(ctx context.Context, names []string, dirName string, progress func(done, total int, name string)) (string, error) {
	if len(names) == 0 {
		names = make([]string, 0, len(collector.All()))
		for _, c := range collector.All() {
			names = append(names, c.Name())
		}
	}
	report, err := collector.CollectReport(ctx, contract.ModeReal, names)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(b.cfg.runDir(), dirName)
	if err := os.MkdirAll(filepath.Join(dir, "raw"), 0o755); err != nil {
		return "", fmt.Errorf("创建采集目录失败: %w", err)
	}
	if err := writeJSONFile(filepath.Join(dir, "report.json"), report); err != nil {
		return "", fmt.Errorf("写入采集报告失败: %w", err)
	}
	for _, name := range names {
		if mod, ok := report.Modules[name]; ok {
			if err := writeJSONFile(filepath.Join(dir, "raw", name+".json"), mod); err != nil {
				return "", fmt.Errorf("写入模块原始数据失败: %w", err)
			}
		}
		if progress != nil {
			// 采集已完成，逐模块回放进度（伪进度仅用于界面提示，不影响报告内容）。
			progressProgress(progress, names, name)
		}
	}
	return dir, nil
}

// progressProgress 找到 name 在 names 中的序号并回报进度。
func progressProgress(progress func(done, total int, name string), names []string, name string) {
	for i, n := range names {
		if n == name {
			progress(i+1, len(names), name)
			return
		}
	}
}

func (b *defaultBackend) LoadCollectReport(ctx context.Context, name string) (*contract.Report, error) {
	path := filepath.Join(b.cfg.runDir(), name, "report.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%s 尚未生成（%s 不存在）", name, path)
		}
		return nil, fmt.Errorf("读取 %s 报告失败: %w", name, err)
	}
	var rep contract.Report
	if err := json.Unmarshal(data, &rep); err != nil {
		return nil, fmt.Errorf("解析 %s 报告失败: %w", name, err)
	}
	return &rep, nil
}

func (b *defaultBackend) SecondCollect(ctx context.Context) (string, error) {
	return b.collectTo(ctx, []string{"gpu"}, "collect-2", nil)
}

func (b *defaultBackend) LoadStressPlan(ctx context.Context) (StressPlan, bool, error) {
	path := filepath.Join(b.cfg.runDir(), "stress-plan.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return StressPlan{}, false, nil
		}
		return StressPlan{}, false, fmt.Errorf("读取压测计划失败: %w", err)
	}
	var plan StressPlan
	if err := json.Unmarshal(data, &plan); err != nil {
		return StressPlan{}, false, fmt.Errorf("解析压测计划失败: %w", err)
	}
	return plan, true, nil
}

func (b *defaultBackend) SaveStressPlan(ctx context.Context, plan StressPlan) (string, error) {
	if err := os.MkdirAll(b.cfg.runDir(), 0o755); err != nil {
		return "", fmt.Errorf("创建运行目录失败: %w", err)
	}
	path := filepath.Join(b.cfg.runDir(), "stress-plan.json")
	if err := writeJSONFile(path, plan); err != nil {
		return "", fmt.Errorf("写入 stress-plan.json 失败: %w", err)
	}
	return path, nil
}

func (b *defaultBackend) taskManager() *task.Manager {
	return task.NewManager(task.NewStore(b.cfg.Root), task.NewSystemd())
}

// StartStress 校验单工具压测计划、构造命令并通过 task.Manager 启动 systemd 托管任务。
// 与 `aisuan gpu stress <tool>` 共用 same 适配器与任务管理逻辑；多工具组合的编排由
// Track A 压测实现接管（此处明确报错，不静默丢弃工具）。
func (b *defaultBackend) StartStress(ctx context.Context, plan StressPlan) (string, error) {
	if len(plan.Profile.Tools) != 1 {
		return "", fmt.Errorf("当前仅支持单工具压测计划（预设含 %d 个工具），多工具编排待 Track A 集成", len(plan.Profile.Tools))
	}
	tool := plan.Profile.Tools[0]
	adapter, ok := stress.ByName(tool.Name)
	if !ok {
		return "", fmt.Errorf("未知压测工具: %s", tool.Name)
	}
	params := task.Params{"gpu_ids": []int{}, "timeout_min": 0}
	switch tool.Name {
	case "gpuburn":
		if tool.Duration <= 0 {
			return "", fmt.Errorf("gpuburn 时长必须为正整数秒，got %d", tool.Duration)
		}
		params["duration_sec"] = tool.Duration
	case "dcgm":
		params["level"] = 4
	}
	if err := adapter.Validate(params); err != nil {
		return "", err
	}
	cfg, err := stress.LoadConfig(stress.DefaultConfigPath, false)
	if err != nil {
		return "", err
	}
	tools, err := stress.NewToolResolver(cfg).Resolve(adapter.RequiredTools())
	if err != nil {
		return "", err
	}
	built, err := adapter.Build(ctx, task.BuildInput{
		Tools:    tools,
		Params:   params,
		GPUIds:   []int{},
		Executor: task.NewExecutor(),
	})
	if err != nil {
		return "", err
	}
	t, err := b.taskManager().Start(ctx, task.StartSpec{
		Type:        adapter.Type(),
		Params:      params,
		Command:     built.Command,
		Tool:        built.Tool,
		ToolVersion: built.ToolVersion,
	})
	if err != nil {
		return "", err
	}
	return t.ID, nil
}

func (b *defaultBackend) StressStatus(ctx context.Context, taskID string) (contract.TaskStatus, error) {
	t, err := b.taskManager().Show(ctx, taskID)
	if err != nil {
		return "", err
	}
	return t.Status, nil
}

func (b *defaultBackend) CancelStress(ctx context.Context, taskID string) error {
	_, err := b.taskManager().Cancel(ctx, taskID)
	return err
}

// SampleStress 读取一次 GPU 温度与功耗（nvidia-smi CSV）。采样失败不返回 error，
// 而是返回 Valid=false 与说明，便于页面显示无效状态并继续跟踪任务状态。
func (b *defaultBackend) SampleStress(ctx context.Context, taskID string) (Telemetry, error) {
	now := b.cfg.Now().Format(time.RFC3339)
	cmd := exec.CommandContext(ctx, "nvidia-smi", "--query-gpu=temperature.gpu,power.draw", "--format=csv,noheader,nounits")
	out, err := cmd.Output()
	if err != nil {
		return Telemetry{Valid: false, Detail: "nvidia-smi 采样失败: " + err.Error(), At: now}, nil
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) == "" {
		return Telemetry{Valid: false, Detail: "nvidia-smi 无输出", At: now}, nil
	}
	fields := strings.Split(lines[0], ",")
	if len(fields) < 2 {
		return Telemetry{Valid: false, Detail: "无法解析 nvidia-smi 温度/功耗输出", At: now}, nil
	}
	temp, err1 := strconv.ParseFloat(strings.TrimSpace(fields[0]), 64)
	power, err2 := strconv.ParseFloat(strings.TrimSpace(fields[1]), 64)
	if err1 != nil || err2 != nil {
		return Telemetry{Valid: false, Detail: "无法解析 nvidia-smi 温度/功耗数值", At: now}, nil
	}
	return Telemetry{TempC: temp, PowerW: power, Valid: true, At: now}, nil
}

// GenerateReport 在 Track A 交付 internal/report 与 internal/pdf 前明确失败，
// 不写入任何占位报告，避免 mock/占位内容进入正式报告。
func (b *defaultBackend) GenerateReport(ctx context.Context) (ReportArtifacts, error) {
	return ReportArtifacts{}, errors.New("报告生成需 Track A internal/report 与 internal/pdf 交付后接入（Backend.GenerateReport 注入点）")
}

func (b *defaultBackend) LoadReportResult(ctx context.Context) (ReportArtifacts, bool, error) {
	dir := filepath.Join(b.cfg.runDir(), "report")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ReportArtifacts{}, false, nil
		}
		return ReportArtifacts{}, false, fmt.Errorf("读取报告目录失败: %w", err)
	}
	if len(entries) == 0 {
		return ReportArtifacts{}, false, nil
	}
	return ReportArtifacts{
		Dir:             dir,
		ConfigSheet:     filepath.Join(dir, "config-sheet.json"),
		PDF:             filepath.Join(dir, "report.pdf"),
		EvidencePackage: filepath.Join(dir, "evidence-package.tar.gz"),
	}, true, nil
}

func writeJSONFile(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
