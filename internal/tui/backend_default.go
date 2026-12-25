package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"aisuan/internal/cli"
	"aisuan/internal/contract"
	"aisuan/internal/delivery"
	"aisuan/internal/flow"
	"aisuan/internal/stress"
	"aisuan/internal/task"
)

// defaultBackend 是六分区的真实后端：预检/采集/压测准备/二次采集/复核/报告全部
// 委托给 internal/cli 的 Backend* 接入层（与 CLI 命令共用同一套 run 目录、
// 交付状态 Z1–Z6 与报告产物）。压测启动走 Track A 计划管线：每个工具经
// systemd 任务托管，并带温度/功耗监控（超限自动取消）与 Xid 记录。
type defaultBackend struct {
	cfg Config

	mu       sync.Mutex
	progress PlanProgress

	// startPlanFn 执行压测计划管线（测试注入假实现，默认走 cli.BackendStartStressPlan）。
	startPlanFn func(ctx context.Context, runDir string, onStarted func(idx, total int, name, taskID string)) error

	// queryHardwareFn 执行只读硬件查询（测试注入假实现，默认走 cli.BackendQueryHardware）。
	queryHardwareFn func(ctx context.Context, cfg cli.SeamConfig, module, gpuSection string) (cli.HardwareQueryResult, error)
	// startTestToolFn 启动单个压测工具（测试注入假实现，默认走 cli.BackendStartStressTool）。
	startTestToolFn func(ctx context.Context, cfg cli.SeamConfig, req stress.StartRequest) (string, error)
}

func newDefaultBackend(cfg Config) Backend {
	b := &defaultBackend{cfg: cfg}
	b.startPlanFn = func(ctx context.Context, runDir string, onStarted func(idx, total int, name, taskID string)) error {
		return cli.BackendStartStressPlan(ctx, io.Discard, b.seamCfg(), delivery.StressPlanPath(runDir), onStarted)
	}
	b.queryHardwareFn = cli.BackendQueryHardware
	b.startTestToolFn = cli.BackendStartStressTool
	return b
}

// seamCfg 把 TUI 配置转换为 CLI 接入层配置。
func (b *defaultBackend) seamCfg() cli.SeamConfig {
	return cli.SeamConfig{Root: b.cfg.Root, MachineID: b.cfg.MachineID, Now: b.cfg.Now}
}

// errNoDeliveryRun 表示尚无交付运行目录（区别于其他读取错误）。
var errNoDeliveryRun = errors.New("尚无交付运行目录，请先到 Z2 硬件采集")

// runDirForRead 解析当前交付运行目录：显式指定 RunID 时按名取用，否则取最近一次 run。
func (b *defaultBackend) runDirForRead() (string, error) {
	if id := strings.TrimSpace(b.cfg.RunID); id != "" && id != "run-1" {
		dir := filepath.Join(delivery.DeliveryBase(b.cfg.Root, b.cfg.MachineID), id)
		if _, err := os.Stat(dir); err != nil {
			return "", fmt.Errorf("指定的运行目录不存在: %s", dir)
		}
		return dir, nil
	}
	run, err := cli.BackendLatestRun(b.seamCfg())
	if err != nil {
		if errors.Is(err, delivery.ErrNoRun) {
			return "", errNoDeliveryRun
		}
		return "", fmt.Errorf("定位最近运行目录失败: %w", err)
	}
	return run, nil
}

func (b *defaultBackend) Precheck(ctx context.Context) (string, string, error) {
	var buf strings.Builder
	missing, err := cli.BackendPrecheck(&buf, b.seamCfg())
	var sb strings.Builder
	runNote := "（未创建）"
	if run, rerr := b.runDirForRead(); rerr == nil {
		runNote = filepath.Base(run)
	}
	sb.WriteString("环境预检（工具链检查）\n")
	sb.WriteString("机器: " + b.cfg.MachineID + " · 运行: " + runNote + "\n\n")
	sb.WriteString(buf.String())
	switch {
	case err == nil:
		sb.WriteString("\n预检结果: 所有必需工具均已就绪\n")
		return sb.String(), "工具齐全", nil
	case len(missing) > 0:
		sb.WriteString("\n预检结果: 缺失必需工具 -> " + strings.Join(missing, ", ") + "\n")
		return sb.String(), "缺失工具: " + strings.Join(missing, ", "), nil
	default:
		sb.WriteString("\n预检结果: " + err.Error() + "\n")
		return sb.String(), "预检异常: " + err.Error(), err
	}
}

func (b *defaultBackend) Collect(ctx context.Context, names []string, progress func(done, total int, name string)) (string, error) {
	var buf strings.Builder
	runDir, err := cli.BackendCollect(ctx, &buf, b.seamCfg(), names, progress)
	if err != nil {
		if runDir != "" {
			return runDir, fmt.Errorf("%v\n%s", err, buf.String())
		}
		return "", fmt.Errorf("%v\n%s", err, buf.String())
	}
	return runDir, nil
}

func (b *defaultBackend) LoadCollectReport(ctx context.Context, name string) (*contract.Report, error) {
	runDir, err := b.runDirForRead()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(runDir, name, "report.json")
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
	var buf strings.Builder
	if err := cli.BackendSecondCollect(ctx, &buf, b.seamCfg()); err != nil {
		return "", fmt.Errorf("%v\n%s", err, buf.String())
	}
	runDir, err := b.runDirForRead()
	if err != nil {
		return "", err
	}
	return delivery.CollectDir(runDir, delivery.StageCollect2), nil
}

func (b *defaultBackend) LoadStressPlan(ctx context.Context) (StressPlan, bool, error) {
	runDir, err := b.runDirForRead()
	if err != nil {
		if errors.Is(err, errNoDeliveryRun) {
			return StressPlan{}, false, nil
		}
		return StressPlan{}, false, err
	}
	path := delivery.StressPlanPath(runDir)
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
	var buf strings.Builder
	dp := delivery.StressPlan{Profile: plan.Profile, TempGuard: plan.TempGuard}
	runDir, err := cli.BackendSaveStressPlan(&buf, b.seamCfg(), dp)
	if err != nil {
		return "", err
	}
	return delivery.StressPlanPath(runDir), nil
}

func (b *defaultBackend) taskManager() *task.Manager {
	return task.NewManager(task.NewStore(b.cfg.Root), task.NewSystemd())
}

// StartStress 把压测计划落盘（记录 Z3）后，在后台启动 Track A 计划管线顺序执行
// 全部工具，并返回首个工具的任务 ID。计划整体进度经 StressPlanProgress 查询。
func (b *defaultBackend) StartStress(ctx context.Context, plan StressPlan) (string, error) {
	if len(plan.Profile.Tools) == 0 {
		return "", fmt.Errorf("压测计划不含任何工具")
	}
	for _, tool := range plan.Profile.Tools {
		if _, ok := stress.ByName(tool.Name); !ok {
			return "", fmt.Errorf("未知压测工具: %s", tool.Name)
		}
	}
	if _, err := b.SaveStressPlan(ctx, plan); err != nil {
		return "", fmt.Errorf("落盘压测计划失败: %w", err)
	}
	runDir, err := b.runDirForRead()
	if err != nil {
		return "", err
	}

	b.mu.Lock()
	b.progress = PlanProgress{Total: len(plan.Profile.Tools), Running: true}
	b.mu.Unlock()

	firstCh := make(chan string, 1)
	errCh := make(chan error, 1)
	go func() {
		perr := b.startPlanFn(context.Background(), runDir, func(idx, total int, name, taskID string) {
			b.mu.Lock()
			b.progress.Current = idx + 1
			b.progress.Total = total
			b.progress.LastTaskID = taskID
			b.mu.Unlock()
			select {
			case firstCh <- taskID:
			default:
			}
		})
		b.mu.Lock()
		if perr != nil {
			b.progress.LastErr = perr.Error()
		}
		b.progress.Running = false
		b.mu.Unlock()
		select {
		case errCh <- perr:
		default:
		}
	}()

	timer := time.NewTimer(60 * time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case id := <-firstCh:
		return id, nil
	case perr := <-errCh:
		if perr != nil {
			return "", perr
		}
		return "", fmt.Errorf("压测计划结束但未产生任务")
	case <-timer.C:
		return "", fmt.Errorf("压测计划启动超时：首个工具任务 60s 内未启动")
	}
}

func (b *defaultBackend) StressPlanProgress(ctx context.Context) (PlanProgress, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.progress, nil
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

// GenerateReport 委托 CLI 报告管线生成正式报告（配置单 + 五章 PDF + 证据包）。
func (b *defaultBackend) GenerateReport(ctx context.Context) (ReportArtifacts, error) {
	var buf strings.Builder
	if err := cli.BackendReport(&buf, b.seamCfg()); err != nil {
		return ReportArtifacts{}, fmt.Errorf("%v\n%s", err, buf.String())
	}
	runDir, err := b.runDirForRead()
	if err != nil {
		return ReportArtifacts{}, err
	}
	return ReportArtifacts{
		Dir:             runDir,
		ConfigSheet:     filepath.Join(runDir, "config-sheet.json"),
		PDF:             filepath.Join(runDir, "report.pdf"),
		EvidencePackage: filepath.Join(runDir, delivery.EvidenceArchiveName),
	}, nil
}

// LoadReportResult 读取当前 run 目录根下的报告产物（与 CLI 约定一致）。
func (b *defaultBackend) LoadReportResult(ctx context.Context) (ReportArtifacts, bool, error) {
	runDir, err := b.runDirForRead()
	if err != nil {
		return ReportArtifacts{}, false, err
	}
	sheet := filepath.Join(runDir, "config-sheet.json")
	if _, err := os.Stat(sheet); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ReportArtifacts{}, false, nil
		}
		return ReportArtifacts{}, false, fmt.Errorf("读取报告产物失败: %w", err)
	}
	return ReportArtifacts{
		Dir:             runDir,
		ConfigSheet:     sheet,
		PDF:             filepath.Join(runDir, "report.pdf"),
		EvidencePackage: filepath.Join(runDir, delivery.EvidenceArchiveName),
	}, true, nil
}

// writeJSONFile 以原子方式写入 JSON（先写临时文件再改名），供测试与工具函数复用。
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

// QueryHardware 委托 CLI 只读硬件查询 seam，返回模块级状态与纯文本渲染。
func (b *defaultBackend) QueryHardware(ctx context.Context, q HardwareQuery) (HardwareResult, error) {
	r, err := b.queryHardwareFn(ctx, b.seamCfg(), q.Module, q.GPUSection)
	if err != nil {
		return HardwareResult{}, err
	}
	return HardwareResult{Status: r.Status, Text: r.Text}, nil
}

// StartTestTool 把 TUI 请求转换为 stress.StartRequest 后委托 CLI 压测启动 seam，
// 仅启动并返回任务 ID，不写交付状态（defaultBackend 不补默认 DCGM 级别）。
func (b *defaultBackend) StartTestTool(ctx context.Context, req TestToolRequest) (string, error) {
	sr := stress.StartRequest{
		Tool:        req.Tool,
		GPUIds:      req.GPUIds,
		TimeoutMin:  req.TimeoutMin,
		DurationSec: req.DurationSec,
		Doubles:     req.Doubles,
		TensorCores: req.TensorCores,
		DCGMLevel:   req.DCGMLevel,
	}
	return b.startTestToolFn(ctx, b.seamCfg(), sr)
}

// taskSummaryFrom 把 task.Task 映射为只读摘要 TaskSummary。
func taskSummaryFrom(t task.Task) TaskSummary {
	return TaskSummary{
		ID:           t.ID,
		Type:         t.Type,
		Tool:         t.Tool,
		ToolVersion:  t.ToolVersion,
		Status:       t.Status,
		StartedAt:    t.StartedAt,
		FinishedAt:   t.FinishedAt,
		ExitCode:     t.ExitCode,
		Params:       map[string]any(t.Params),
		LogPath:      t.LogPath,
		EvidencePath: t.EvidencePath,
		Error:        t.Error,
	}
}

// ListTasks 只读列出全部任务（不刷新 running、不建目录/锁）。
func (b *defaultBackend) ListTasks(ctx context.Context) ([]TaskSummary, error) {
	tasks, err := task.NewStore(b.cfg.Root).ListReadOnly()
	if err != nil {
		return nil, err
	}
	if len(tasks) == 0 {
		return nil, nil
	}
	out := make([]TaskSummary, 0, len(tasks))
	for _, t := range tasks {
		out = append(out, taskSummaryFrom(t))
	}
	return out, nil
}

// LoadTask 只读加载单个任务。
func (b *defaultBackend) LoadTask(ctx context.Context, id string) (TaskSummary, error) {
	t, err := task.NewStore(b.cfg.Root).Load(id)
	if err != nil {
		return TaskSummary{}, err
	}
	return taskSummaryFrom(*t), nil
}

// ReadTaskLog 只读读取任务日志全文。
func (b *defaultBackend) ReadTaskLog(ctx context.Context, id string) (string, error) {
	return task.NewStore(b.cfg.Root).ReadLog(id)
}

// CancelTask 取消一个运行中的任务（唯一允许加锁/刷新状态的路径）。
func (b *defaultBackend) CancelTask(ctx context.Context, id string) error {
	_, err := b.taskManager().Cancel(ctx, id)
	return err
}

// runArtifacts 是 run 详情页固定展示的产物相对路径清单（文件或目录）。
var runArtifacts = []struct {
	rel   string
	isDir bool
}{
	{"collect-1/report.json", false},
	{"stress-plan.json", false},
	{"stress", true},
	{"collect-2/report.json", false},
	{"report.pdf", false},
	{"config-sheet.json", false},
	{"evidence-package.json", false},
	{"evidence-package.tar.gz", false},
	{"raw", true},
}

// describeArtifact 只读描述 run 目录下单个产物：os.Stat 判存在，目录用 os.ReadDir 计数。
func describeArtifact(runDir, rel string, isDir bool) ArtifactInfo {
	abs := filepath.Join(runDir, rel)
	a := ArtifactInfo{Name: rel, Path: abs, IsDir: isDir}
	if _, err := os.Stat(abs); err != nil {
		return a
	}
	a.Exists = true
	if isDir {
		if entries, err := os.ReadDir(abs); err == nil {
			a.Files = len(entries)
		}
	}
	return a
}

// runSummary 构造一次 run 的只读摘要（产物存在性 + 目录计数 + 目录 ModTime）。
func (b *defaultBackend) runSummary(runDir string) RunSummary {
	s := RunSummary{Name: filepath.Base(runDir), Path: runDir}
	if st, err := os.Stat(runDir); err == nil {
		mt := st.ModTime()
		s.ModTime = &mt
	}
	s.Artifacts = make([]ArtifactInfo, 0, len(runArtifacts))
	for _, a := range runArtifacts {
		s.Artifacts = append(s.Artifacts, describeArtifact(runDir, a.rel, a.isDir))
	}
	return s
}

// ListRuns 只读列出全部交付运行目录及其固定产物摘要（排序沿用 ListRunDirs）。
func (b *defaultBackend) ListRuns(ctx context.Context) ([]RunSummary, error) {
	dirs, err := delivery.ListRunDirs(b.cfg.Root, b.cfg.MachineID)
	if err != nil {
		return nil, err
	}
	if len(dirs) == 0 {
		return nil, nil
	}
	out := make([]RunSummary, 0, len(dirs))
	for _, dir := range dirs {
		out = append(out, b.runSummary(dir))
	}
	return out, nil
}

// LoadRun 只读加载一次交付运行的详情与当前机器级交付状态。
// 状态文件不存在时 DeliveryState 与 StateErr 均为 nil；损坏/权限错误时
// DeliveryState 为 nil 且 StateErr 非 nil；产物信息始终保留。
func (b *defaultBackend) LoadRun(ctx context.Context, name string) (RunDetail, error) {
	runDir, err := delivery.ResolveRun(b.cfg.Root, b.cfg.MachineID, name)
	if err != nil {
		return RunDetail{}, err
	}
	detail := RunDetail{RunSummary: b.runSummary(runDir)}

	statePath := flow.StatePath(b.cfg.Root, b.cfg.MachineID)
	if _, err := os.Stat(statePath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return detail, nil
		}
		detail.StateErr = fmt.Errorf("读取交付状态 %s 失败: %w", statePath, err)
		return detail, nil
	}
	state, err := flow.LoadState(b.cfg.Root, b.cfg.MachineID)
	if err != nil {
		detail.StateErr = err
		return detail, nil
	}
	detail.DeliveryState = state
	return detail, nil
}
