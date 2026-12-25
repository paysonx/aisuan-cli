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
}

func newDefaultBackend(cfg Config) Backend {
	b := &defaultBackend{cfg: cfg}
	b.startPlanFn = func(ctx context.Context, runDir string, onStarted func(idx, total int, name, taskID string)) error {
		return cli.BackendStartStressPlan(ctx, io.Discard, b.seamCfg(), delivery.StressPlanPath(runDir), onStarted)
	}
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
