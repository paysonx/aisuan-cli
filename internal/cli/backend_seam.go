package cli

// backend_seam.go 是 CLI 六分区命令对外部界面（TUI/Web）暴露的接入层：
// TUI 的 defaultBackend 通过本文件的导出函数调用与 CLI 完全相同的底层实现，
// 保证 run 目录、交付状态（Z1–Z6）、证据与报告产物在两条入口下自洽共享。
// 所有函数都不依赖 cobra 交互，仅以 SeamConfig + 输出流作为输入。

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"aisuan/internal/collector"
	"aisuan/internal/contract"
	"aisuan/internal/delivery"
	"aisuan/internal/flow"
	"aisuan/internal/stress"
	"aisuan/internal/task"
)

// SeamConfig 描述外部界面调用六分区命令所需的运行时配置。
type SeamConfig struct {
	Root      string           // 任务状态与交付产物根目录（空则默认 /var/lib/aisuan）
	MachineID string           // 机器标识（空则默认主机名）
	Mock      bool             // 模拟数据模式（mock 数据不得进入正式报告，report 会拒绝）
	JSON      bool             // 是否要求 JSON 输出
	Config    string           // 压测工具配置文件路径（空则默认）
	Now       func() time.Time // 时钟注入（测试用）
}

// seamRuntime 按 SeamConfig 构建 CLI 运行时；未指定项使用真实实现。
func seamRuntime(cfg SeamConfig) *runtime {
	rt := defaultRuntime()
	if cfg.Root != "" {
		rt.Store = task.NewStore(cfg.Root)
	}
	if cfg.Now != nil {
		rt.Now = cfg.Now
	}
	return rt
}

// seamStressRuntime 是 BackendStartStressTool 构造运行时的注入点（生产恒为 seamRuntime，测试替换注入假依赖）。
var seamStressRuntime = seamRuntime

// seamOpts 按 SeamConfig 构建根命令选项。
func seamOpts(cfg SeamConfig) *rootOpts {
	return &rootOpts{
		machineID: cfg.MachineID,
		mock:      cfg.Mock,
		json:      cfg.JSON,
		config:    cfg.Config,
	}
}

// seamCmd 构建仅携带上下文的 cobra.Command，供复用 runSecondCollect/runGPUStressPlan 等实现。
func seamCmd(ctx context.Context) *cobra.Command {
	cmd := &cobra.Command{}
	if ctx == nil {
		ctx = context.Background()
	}
	cmd.SetContext(ctx)
	return cmd
}

// BackendPrecheck 执行环境预检并记录 Z1 分区（与 `aisuan precheck` 同逻辑）。
// 返回缺失工具列表；预检未通过时 err 为 ExitError(ExitError)。
func BackendPrecheck(out io.Writer, cfg SeamConfig) (missing []string, err error) {
	rt := seamRuntime(cfg)
	opts := seamOpts(cfg)
	missing, requiredCount, code, derr := runToolDetection(opts, rt, out)
	if derr != nil {
		return nil, &exitError{code: contract.ExitError, msg: derr.Error()}
	}

	state, lerr := loadDeliveryState(opts, rt)
	if lerr != nil {
		return missing, &exitError{code: contract.ExitError, msg: lerr.Error()}
	}
	if code == contract.ExitOK {
		detail := fmt.Sprintf("必需工具齐全（%d 项）", requiredCount)
		flow.MarkPhase(state, contract.PhasePrecheck, contract.PhaseDone, detail)
		if serr := saveDeliveryState(rt, state); serr != nil {
			return missing, &exitError{code: contract.ExitError, msg: serr.Error()}
		}
		return missing, nil
	}
	detail := "缺少工具: " + strings.Join(missing, ", ")
	flow.MarkPhase(state, contract.PhasePrecheck, contract.PhaseInProgress, detail)
	if serr := saveDeliveryState(rt, state); serr != nil {
		return missing, &exitError{code: contract.ExitError, msg: serr.Error()}
	}
	return missing, &exitError{code: code, msg: "环境预检未通过：" + detail}
}

// BackendCollect 执行硬件采集并记录 Z2 分区（与 `aisuan collect` 同逻辑）：
// 采集报告、原始命令输出、新 run 目录与分区状态全部由本函数落盘。
// names 为空表示九模块全量采集。progress 每完成一个模块回调一次（仅用于界面提示）。
// 存在异常模块时返回 ExitError(ExitPartial)。
func BackendCollect(ctx context.Context, out io.Writer, cfg SeamConfig, names []string, progress func(done, total int, name string)) (runDir string, err error) {
	rt := seamRuntime(cfg)
	opts := seamOpts(cfg)
	if len(names) == 0 {
		all, cerr := collectModuleNames(opts)
		if cerr != nil {
			return "", &exitError{code: contract.ExitError, msg: cerr.Error()}
		}
		names = all
	}
	mode := contract.ModeReal
	if opts.mock {
		mode = contract.ModeMock
	}
	if ctx == nil {
		ctx = context.Background()
	}

	collectCtx, recorder := collector.WithRawRecorder(ctx)
	report, cerr := collector.CollectReport(collectCtx, mode, names)
	if cerr != nil {
		return "", &exitError{code: contract.ExitError, msg: cerr.Error()}
	}

	run, nerr := delivery.NewRunDir(rt.Store.Root(), machineID(opts))
	if nerr != nil {
		return "", &exitError{code: contract.ExitError, msg: nerr.Error()}
	}
	report.RunDir = filepath.Base(run)
	collect1 := delivery.CollectDir(run, delivery.StageCollect1)
	if werr := delivery.WriteJSON(filepath.Join(collect1, "report.json"), report); werr != nil {
		return "", &exitError{code: contract.ExitError, msg: werr.Error()}
	}
	rawCmds := recorder.Commands()
	if werr := writeRawOutputs(filepath.Join(collect1, delivery.RawDirName), report, rawCmds); werr != nil {
		return "", &exitError{code: contract.ExitError, msg: werr.Error()}
	}
	if werr := writeRawOutputs(filepath.Join(run, delivery.RawDirName), report, rawCmds); werr != nil {
		return "", &exitError{code: contract.ExitError, msg: werr.Error()}
	}
	for i, name := range names {
		if progress != nil {
			progress(i+1, len(names), name)
		}
	}

	state, lerr := loadDeliveryState(opts, rt)
	if lerr != nil {
		return "", &exitError{code: contract.ExitError, msg: lerr.Error()}
	}
	partial := collectPartialModules(report)
	detail := fmt.Sprintf("run=%s 模块=%d 模式=%s", filepath.Base(run), len(report.Modules), mode)
	if len(partial) > 0 {
		detail += " 异常模块=" + strings.Join(partial, ",")
	}
	flow.MarkPhase(state, contract.PhaseCollect, contract.PhaseDone, detail)
	if serr := saveDeliveryState(rt, state); serr != nil {
		return "", &exitError{code: contract.ExitError, msg: serr.Error()}
	}

	fmt.Fprintf(out, "采集完成：%d 个模块，运行目录: %s\n", len(report.Modules), run)
	if len(partial) > 0 {
		fmt.Fprintf(out, "注意：以下模块采集异常: %s\n", strings.Join(partial, ","))
		return run, &exitError{code: contract.ExitPartial}
	}
	return run, nil
}

// BackendEnsureRun 返回当前机器最近一次 run 目录；不存在时创建新 run。
func BackendEnsureRun(cfg SeamConfig) (string, error) {
	rt := seamRuntime(cfg)
	opts := seamOpts(cfg)
	return ensureRun(rt, opts)
}

// BackendLatestRun 返回当前机器最近一次 run 目录；不存在时返回 delivery.ErrNoRun。
func BackendLatestRun(cfg SeamConfig) (string, error) {
	root := cfg.Root
	if root == "" {
		root = task.DefaultStore().Root()
	}
	id := cfg.MachineID
	if id == "" {
		id = defaultMachineID()
	}
	return delivery.LatestRun(root, id)
}

// BackendSaveStressPlan 写 stress-plan.json 并记录 Z3 分区（与 `aisuan stress-prep` 的落盘部分同逻辑）。
// 返回实际写入的 run 目录。RunDir/CreatedAt/SchemaVersion 由本函数补全。
func BackendSaveStressPlan(out io.Writer, cfg SeamConfig, plan delivery.StressPlan) (runDir string, err error) {
	rt := seamRuntime(cfg)
	opts := seamOpts(cfg)
	run, eerr := ensureRun(rt, opts)
	if eerr != nil {
		return "", eerr
	}
	if plan.SchemaVersion == "" {
		plan.SchemaVersion = "1.0"
	}
	plan.RunDir = run
	if plan.CreatedAt == "" {
		plan.CreatedAt = currentTime(rt).Format(time.RFC3339)
	}
	if werr := delivery.WriteStressPlan(run, plan); werr != nil {
		return "", werr
	}
	state, lerr := loadDeliveryState(opts, rt)
	if lerr != nil {
		return "", lerr
	}
	detail := fmt.Sprintf("run=%s 预设=%s 工具=[%s] 温度保护=%d°C/%ds",
		filepath.Base(run), plan.Profile.Name, profileToolsSummary(plan.Profile),
		plan.TempGuard.MaxCelsius, plan.TempGuard.SampleSec)
	flow.MarkPhase(state, contract.PhaseStressPrep, contract.PhaseDone, detail)
	if serr := saveDeliveryState(rt, state); serr != nil {
		return "", serr
	}
	fmt.Fprintf(out, "压测计划已保存：%s\n", delivery.StressPlanPath(run))
	return run, nil
}

// BackendStartStressPlan 按 stress-plan.json 顺序执行全部压测工具（与 `gpu stress --plan` 同管线）：
// 每个工具经 systemd 任务启动、温度/功耗监控（超限自动取消）、日志跟随与 Xid 记录，
// 每完成一个工具即更新 Z4 分区。planPath 为空时取最近一次 run 的计划。
// onTaskStarted 在每个工具任务成功启动后回调（索引从 0 起）。
func BackendStartStressPlan(ctx context.Context, out io.Writer, cfg SeamConfig, planPath string, onTaskStarted func(idx, total int, name, taskID string)) error {
	rt := seamRuntime(cfg)
	if onTaskStarted != nil {
		rt.OnStressTask = func(idx, total int, name, taskID string) {
			onTaskStarted(idx, total, name, taskID)
		}
	}
	opts := seamOpts(cfg)
	so := &stressOpts{plan: planPath}
	return runGPUStressPlan(seamCmd(ctx), out, opts, rt, so)
}

// BackendStartStressTool 启动单个压测工具任务（与 `gpu stress <tool>` 的启动阶段共用同一路径）。
// 仅启动并返回任务 ID，不等待、不监控、不写交付状态（Z4 仍由压测计划管线更新）。
// cfg.Mock 时直接拒绝；参数非法、未知工具、fieldiag 非空 GPU 等错误原样返回。
func BackendStartStressTool(ctx context.Context, cfg SeamConfig, req stress.StartRequest) (taskID string, err error) {
	if cfg.Mock {
		return "", errors.New(stressMockMessage)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	params, err := req.Params()
	if err != nil {
		return "", err
	}
	rt := seamStressRuntime(cfg)
	configPath := stress.DefaultConfigPath
	explicit := false
	if cfg.Config != "" {
		configPath = cfg.Config
		explicit = true
	}
	t, _, err := startStressTask(ctx, rt, req.Tool, params, req.GPUIds, req.TimeoutMin, configPath, explicit, nil)
	if err != nil {
		return "", err
	}
	return t.ID, nil
}

// BackendSecondCollect 执行 GPU 二次采集与对比（与 `aisuan second-collect` 同管线）。
func BackendSecondCollect(ctx context.Context, out io.Writer, cfg SeamConfig) error {
	rt := seamRuntime(cfg)
	opts := seamOpts(cfg)
	return runSecondCollect(seamCmd(ctx), out, opts, rt)
}

// BackendReview 记录人工复核结论并标记 Z5 完成（与 `aisuan review` 的落盘部分同逻辑）。
// 经办人固定为部门（reviewerDept），外部界面不再收集个人姓名。
func BackendReview(out io.Writer, cfg SeamConfig, verdict contract.Verdict, reason string) error {
	if !verdict.Valid() {
		return fmt.Errorf("复核结论无效: %q", verdict)
	}
	rt := seamRuntime(cfg)
	opts := seamOpts(cfg)
	rec := contract.ReviewRecord{
		Verdict:    verdict,
		Reviewer:   reviewerDept,
		Reason:     strings.TrimSpace(reason),
		ReviewedAt: currentTime(rt).Format(time.RFC3339),
	}
	state, lerr := loadDeliveryState(opts, rt)
	if lerr != nil {
		return fmt.Errorf("加载交付状态失败: %w", lerr)
	}
	flow.SetReview(state, rec)
	detail := fmt.Sprintf("结论: %s；经办人: %s", rec.Verdict.Label(), rec.Reviewer)
	if rec.Reason != "" {
		detail += "；理由: " + rec.Reason
	}
	flow.MarkPhase(state, contract.PhaseReview, contract.PhaseDone, detail)
	if serr := saveDeliveryState(rt, state); serr != nil {
		return fmt.Errorf("保存交付状态失败: %w", serr)
	}
	fmt.Fprintf(out, "复核已记录：结论=%s，经办人=%s，时间=%s\n", rec.Verdict.Label(), rec.Reviewer, rec.ReviewedAt)
	return nil
}

// BackendReport 生成正式报告（配置单 + 五章 PDF + 证据包）并标记 Z6 完成
// （与 `aisuan report` 同管线；拒绝 mock 数据）。
func BackendReport(out io.Writer, cfg SeamConfig) error {
	rt := seamRuntime(cfg)
	opts := seamOpts(cfg)
	return runReport(out, opts, rt)
}

// BackendFlowStatus 输出当前交付状态的文本视图（与 `aisuan flow` 同渲染）。
func BackendFlowStatus(out io.Writer, cfg SeamConfig) error {
	rt := seamRuntime(cfg)
	opts := seamOpts(cfg)
	state, lerr := loadDeliveryState(opts, rt)
	if lerr != nil {
		return lerr
	}
	renderFlowStatus(out, state, rt.Store.Root(), machineID(opts))
	return nil
}

// hardwareCollectFn 是硬件采集函数的包内注入点（生产路径恒为 collector.CollectReport，
// 仅测试替换以覆盖错误/缺模块分支）。
var hardwareCollectFn = collector.CollectReport

// hardwareModules 是 BackendQueryHardware 允许查询的模块白名单（九模块）。
var hardwareModules = map[string]bool{
	"cpu": true, "memory": true, "disk": true, "network": true, "gpu": true,
	"bmc": true, "raid": true, "oem": true, "psu": true,
}

// HardwareQueryResult 是只读硬件查询的结果。
type HardwareQueryResult struct {
	Status contract.ModuleStatus // 模块级状态（四种状态均作为 err==nil 的结果返回）
	Text   string                // 模块/分区的纯文本渲染结果
}

// BackendQueryHardware 执行一次只读硬件查询（与 CLI 共用同一 collector 与渲染实现），
// 不创建 state/delivery/run 目录、不写任何交付状态。
// module 为九模块之一；gpuSection 仅在 module=="gpu" 时有效（info|nvlink|topo|p2p|ecc）。
// 四种模块级状态（ok/partial/missing/error）均作为 err==nil 的结果返回；
// 仅参数非法、采集全局错误或缺失模块记录时返回 error。
func BackendQueryHardware(ctx context.Context, cfg SeamConfig, module, gpuSection string) (HardwareQueryResult, error) {
	if !hardwareModules[module] {
		return HardwareQueryResult{}, fmt.Errorf("未知模块: %q", module)
	}
	if gpuSection != "" {
		if module != "gpu" {
			return HardwareQueryResult{}, fmt.Errorf("gpuSection 仅在 module=gpu 时有效")
		}
		if !validGPUSection(gpuSection) {
			return HardwareQueryResult{}, fmt.Errorf("未知 GPU 分区 %q（可选: %s）", gpuSection, gpuSectionsHelp)
		}
	}
	mode := contract.ModeReal
	if cfg.Mock {
		mode = contract.ModeMock
	}
	if ctx == nil {
		ctx = context.Background()
	}
	report, err := hardwareCollectFn(ctx, mode, []string{module})
	if err != nil {
		return HardwareQueryResult{}, err
	}
	if report == nil || report.Modules == nil || report.Modules[module] == nil {
		return HardwareQueryResult{}, fmt.Errorf("模块 %q 无采集结果", module)
	}
	m := report.Modules[module]
	text := RenderModuleText(module, m)
	if module == "gpu" && gpuSection != "" {
		text = RenderGPUSectionText(m, gpuSection)
	}
	return HardwareQueryResult{Status: m.Status, Text: text}, nil
}
