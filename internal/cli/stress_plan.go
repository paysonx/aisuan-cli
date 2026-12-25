package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"aisuan/internal/contract"
	"aisuan/internal/delivery"
	"aisuan/internal/flow"
	"aisuan/internal/stress"
	"aisuan/internal/task"
)

// planToolParams 把压测计划中的单个工具配置转换为适配器参数（公共参数含 gpu_ids/timeout_min）。
func planToolParams(tool contract.StressTool, so *stressOpts, ids []int) (task.Params, error) {
	if ids == nil {
		ids = []int{}
	}
	timeout := 0
	if so != nil {
		timeout = so.timeout
	}
	name := strings.TrimSpace(tool.Name)
	params := task.Params{
		"gpu_ids":     ids,
		"timeout_min": timeout,
	}
	switch name {
	case "gpuburn":
		doubles, tensor := false, false
		for _, raw := range tool.Args {
			switch strings.TrimSpace(raw) {
			case "-d", "--d", "doubles":
				doubles = true
			case "-tc", "--tc", "tensor_cores":
				tensor = true
			default:
				return nil, fmt.Errorf("gpuburn 不支持的计划附加参数: %q", raw)
			}
		}
		if tool.Duration > 0 {
			params["duration_sec"] = tool.Duration
		}
		params["doubles"] = doubles
		params["tensor_cores"] = tensor
	case "dcgm":
		level := 4
		switch len(tool.Args) {
		case 0:
		case 1:
			parsed, err := parseDCGMLevel(strings.TrimSpace(tool.Args[0]))
			if err != nil {
				return nil, fmt.Errorf("dcgm 计划附加参数无效: %w", err)
			}
			level = parsed
		default:
			return nil, fmt.Errorf("dcgm 计划最多接受 1 个诊断级别参数，实际 %d 个", len(tool.Args))
		}
		params["level"] = level
	default:
		if len(tool.Args) > 0 {
			return nil, fmt.Errorf("工具 %s 不支持计划附加参数: %v", name, tool.Args)
		}
	}
	return params, nil
}

// resolveStressPlanPath 解析 --plan 参数：空或 "latest" 取当前机器最近一次 run 的 stress-plan.json；
// 显式传入目录时取目录下的 stress-plan.json，传入文件时直接校验其存在。
func resolveStressPlanPath(rt *runtime, opts *rootOpts, so *stressOpts) (string, error) {
	raw := ""
	if so != nil {
		raw = strings.TrimSpace(so.plan)
	}
	if raw == "" || raw == "latest" {
		run, err := delivery.LatestRun(rt.Store.Root(), machineID(opts))
		if err != nil {
			if errors.Is(err, delivery.ErrNoRun) {
				return "", fmt.Errorf("未找到可用的交付运行目录，请先运行 `aisuan stress-prep`")
			}
			return "", fmt.Errorf("查找交付运行目录失败: %w", err)
		}
		return delivery.StressPlanPath(run), nil
	}
	cleaned := filepath.Clean(raw)
	info, err := os.Stat(cleaned)
	if err != nil {
		return "", fmt.Errorf("读取压测计划失败: %w", err)
	}
	if info.IsDir() {
		return delivery.StressPlanPath(cleaned), nil
	}
	return cleaned, nil
}

// finishStressTask 在任务启动后启动温度/功耗监控并跟随日志直到任务终态；
// 任务结束（非中断）后提取 dmesg NVRM Xid 写入 run 目录。
// 返回 interrupted=true 表示跟随因 ctx 取消而中断，此时不读取终态也不写 Xid。
func finishStressTask(ctx context.Context, out io.Writer, rt *runtime, m *task.Manager, t *task.Task, runDir string, guard contract.TempGuard, nvidiaSmi string) (final *task.Task, interrupted bool, err error) {
	mon, err := startStressMonitor(ctx, runDir, t.ID, guard, monitorDeps{
		Executor:  rt.Exec,
		NvidiaSmi: nvidiaSmi,
		Canceler:  m,
	})
	if err != nil {
		if _, cerr := m.Cancel(context.Background(), t.ID); cerr != nil {
			return nil, false, fmt.Errorf("启动温度/功耗监控失败: %v；取消任务失败: %v", err, cerr)
		}
		return nil, false, fmt.Errorf("启动温度/功耗监控失败: %w", err)
	}
	followErr := followTaskLogs(ctx, out, false, rt, m, t.ID)
	mon.Stop()
	if followErr != nil {
		return nil, false, followErr
	}
	if ctx.Err() != nil {
		return nil, true, nil
	}
	final, err = m.Show(context.Background(), t.ID)
	if err != nil {
		return nil, false, taskCommandError(err)
	}
	if err := writeTaskXid(context.Background(), rt, runDir, final); err != nil {
		return final, false, err
	}
	return final, false, nil
}

// markStressPhaseStatus 写入 Z4 压测分区的任务 ID 与状态/详情。
// taskID 为空时不覆盖既有 TaskID，但状态与详情必须落盘。
func markStressPhaseStatus(rt *runtime, opts *rootOpts, status contract.PhaseStatus, taskID string, detail string) error {
	if rt == nil || rt.Store == nil {
		return nil
	}
	state, err := loadDeliveryState(opts, rt)
	if err != nil {
		return err
	}
	if rec, ok := state.Phases[contract.PhaseStress]; ok {
		if taskID != "" {
			rec.TaskID = taskID
		}
		state.Phases[contract.PhaseStress] = rec
	}
	flow.MarkPhase(state, contract.PhaseStress, status, detail)
	return saveDeliveryState(rt, state)
}

// markStressPhaseDone 把任务 ID 写入 Z4 压测分区的 TaskID 并标记为已完成。
// taskID 为空时（例如任务被中断、final 为 nil）不写 ID，但详情必须落盘。
func markStressPhaseDone(rt *runtime, opts *rootOpts, taskID string, detail string) error {
	return markStressPhaseStatus(rt, opts, contract.PhaseDone, taskID, detail)
}

// stressProgressDetail 生成压测分区 detail：只含计划名与各工具状态，不含任务 ID。
func stressProgressDetail(planName string, done []string) string {
	if len(done) == 0 {
		return fmt.Sprintf("计划 %s", planName)
	}
	return fmt.Sprintf("计划 %s；%s", planName, strings.Join(done, "、"))
}

// gpuStressPlanTaskJSON 描述计划模式下单个工具的执行结果。
type gpuStressPlanTaskJSON struct {
	Index       int    `json:"index"`
	Tool        string `json:"tool"`
	TaskID      string `json:"task_id,omitempty"`
	Status      string `json:"status,omitempty"`
	StatusLabel string `json:"status_label,omitempty"`
	Error       string `json:"error,omitempty"`
}

// gpuStressPlanJSON 是 `gpu stress --plan ... --json` 的稳定输出结构（全部工具执行完后输出一次）。
type gpuStressPlanJSON struct {
	SchemaVersion   string                  `json:"schema_version"`
	MachineID       string                  `json:"machine_id"`
	MachineIDSource string                  `json:"machine_id_source"`
	RunDir          string                  `json:"run_dir"`
	PlanPath        string                  `json:"plan_path"`
	Profile         contract.StressProfile  `json:"profile"`
	TempGuard       contract.TempGuard      `json:"temp_guard"`
	Mock            bool                    `json:"mock"`
	Total           int                     `json:"total"`
	Completed       int                     `json:"completed"`
	Failed          int                     `json:"failed"`
	AllCompleted    bool                    `json:"all_completed"`
	Interrupted     bool                    `json:"interrupted"`
	Tasks           []gpuStressPlanTaskJSON `json:"tasks"`
	Phase           contract.Phase          `json:"phase"`
	PhaseStatus     contract.PhaseStatus    `json:"phase_status,omitempty"`
	NextCommand     string                  `json:"next_command"`
}

// runGPUStressPlan 按 stress-plan.json 顺序执行全部工具：逐个启动任务、监控温度/功耗、跟随日志并记录证据。
func runGPUStressPlan(cmd *cobra.Command, out io.Writer, opts *rootOpts, rt *runtime, so *stressOpts) (retErr error) {
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	if opts == nil {
		opts = &rootOpts{}
	}
	if opts.mock {
		return &exitError{code: contract.ExitError, msg: stressMockMessage}
	}
	if so.detach {
		return &exitError{code: contract.ExitError, msg: "--plan 计划模式按顺序执行全部工具，不支持 --detach"}
	}
	if so.timeout < 0 {
		return &exitError{code: contract.ExitError, msg: "超时时间不能为负数"}
	}
	ids, err := stress.ParseGPUIDs(so.gpuIDs)
	if err != nil {
		return taskCommandError(err)
	}
	if ids == nil {
		ids = []int{}
	}

	planPath, err := resolveStressPlanPath(rt, opts, so)
	if err != nil {
		return &exitError{code: contract.ExitError, msg: err.Error()}
	}
	plan, err := delivery.ReadStressPlan(planPath)
	if err != nil {
		return &exitError{code: contract.ExitError, msg: fmt.Sprintf("读取压测计划 %s 失败: %v", planPath, err)}
	}
	guard := plan.TempGuard
	if guard.MaxCelsius <= 0 {
		guard.MaxCelsius = 85
	}
	if guard.SampleSec <= 0 {
		guard.SampleSec = 2
	}
	if len(plan.Profile.Tools) == 0 {
		return &exitError{code: contract.ExitError, msg: fmt.Sprintf("压测计划 %s 不包含任何工具，请重新运行 `aisuan stress-prep`", planPath)}
	}
	runDir := filepath.Dir(planPath)
	if strings.TrimSpace(plan.RunDir) != "" {
		runDir = plan.RunDir
	}

	asJSON := opts.json
	total := len(plan.Profile.Tools)
	tasksJSON := make([]gpuStressPlanTaskJSON, 0, total)
	done := make([]string, 0, total)
	failed := 0
	allCompleted := false
	interrupted := false
	phaseStatus := contract.PhaseInProgress
	nextCommand := phaseCommandHint(contract.PhaseStress)
	if asJSON {
		defer func() {
			id := machineIDResult(opts)
			err := writeJSONResult(out, gpuStressPlanJSON{
				SchemaVersion:   jsonSchemaVersion,
				MachineID:       id.ID,
				MachineIDSource: id.Source,
				RunDir:          runDir,
				PlanPath:        planPath,
				Profile:         plan.Profile,
				TempGuard:       guard,
				Mock:            opts.mock,
				Total:           total,
				Completed:       len(done),
				Failed:          failed,
				AllCompleted:    allCompleted,
				Interrupted:     interrupted,
				Tasks:           tasksJSON,
				Phase:           contract.PhaseStress,
				PhaseStatus:     phaseStatus,
				NextCommand:     nextCommand,
			})
			if err != nil && retErr == nil {
				retErr = err
			}
		}()
	}

	configPath := stress.DefaultConfigPath
	explicit := false
	if opts.config != "" {
		configPath = opts.config
		explicit = true
	}
	cfg, err := stress.LoadConfig(configPath, explicit)
	if err != nil {
		return taskCommandError(err)
	}
	resolver := stress.NewToolResolver(cfg)
	m := rt.manager()
	taskMap := delivery.StressTaskMap{SchemaVersion: "1.0", Tasks: []delivery.StressTaskRef{}}
	if err := delivery.WriteStressTaskMap(runDir, taskMap); err != nil {
		return taskCommandError(fmt.Errorf("初始化压测任务映射失败: %w", err))
	}
	// 压测开始前记录全系统 NVRM Xid 基线，供 second-collect 过滤压测前的历史 Xid。
	_ = captureXidBaseline(ctx, rt, runDir, XidSourceAuto)
	logOut := out
	if asJSON {
		logOut = io.Discard
	}
	errOut := cmd.ErrOrStderr()
	if errOut == nil {
		errOut = out
	}

	// entries 按计划下标记录每个工具的状态说明；失败的工具不阻塞后续工具，
	// 最终汇总到 Z4 详情与退出错误中（单个工具失败是允许的，仍继续执行计划）。
	entries := make([]string, total)
	failures := make([]string, 0)
	lastTaskID := ""
	markProgress := func() {
		_ = markStressPhaseStatus(rt, opts, contract.PhaseInProgress, lastTaskID, stressProgressDetail(plan.Profile.Name, nonEmptyEntries(entries)))
	}
	for i := range plan.Profile.Tools {
		tool := plan.Profile.Tools[i]
		name := strings.TrimSpace(tool.Name)
		if name == "" {
			return &exitError{code: contract.ExitError, msg: fmt.Sprintf("压测计划第 %d 个工具缺少名称", i+1)}
		}
		refIdx := len(taskMap.Tasks)
		taskMap.Tasks = append(taskMap.Tasks, delivery.StressTaskRef{Index: i + 1, Tool: name})

		// recordPreflightFailure 记录工具未创建任务就失败的条目，并继续下一个工具。
		recordPreflightFailure := func(stage string, cause error) {
			failed++
			msg := strings.TrimSpace(cause.Error())
			tasksJSON = append(tasksJSON, gpuStressPlanTaskJSON{
				Index: i + 1, Tool: name, TaskID: taskMap.Tasks[refIdx].TaskID,
				Status: string(contract.TaskFailed), StatusLabel: contract.TaskFailed.Label(),
				Error: msg,
			})
			entries[i] = fmt.Sprintf("%s（失败：%s）", name, compactPlanError(msg))
			taskMap.Tasks[refIdx].Status = string(contract.TaskFailed)
			taskMap.Tasks[refIdx].Error = msg
			_ = delivery.WriteStressTaskMap(runDir, taskMap)
			fmt.Fprintf(errOut, "计划工具 %d/%d 失败（%s）：%s\n", i+1, total, name, compactPlanError(msg))
			failures = append(failures, fmt.Sprintf("%s（%s）", name, compactPlanError(msg)))
		}

		if ctx.Err() != nil {
			interrupted = true
			entries[i] = fmt.Sprintf("%s（未执行）", name)
			tasksJSON = append(tasksJSON, gpuStressPlanTaskJSON{Index: i + 1, Tool: name, Status: "skipped", StatusLabel: "未执行"})
			_ = delivery.WriteStressTaskMap(runDir, taskMap)
			for j := i + 1; j < total; j++ {
				rest := strings.TrimSpace(plan.Profile.Tools[j].Name)
				entries[j] = fmt.Sprintf("%s（未执行）", rest)
				tasksJSON = append(tasksJSON, gpuStressPlanTaskJSON{Index: j + 1, Tool: rest, Status: "skipped", StatusLabel: "未执行"})
			}
			break
		}

		adapter, ok := rt.adapters()[name]
		if !ok || adapter == nil {
			adapter, ok = stress.ByName(name)
		}
		if !ok || adapter == nil {
			recordPreflightFailure("缺少适配器", fmt.Errorf("压测计划中的工具 %q 没有对应适配器", name))
			markProgress()
			continue
		}
		params, err := planToolParams(tool, so, ids)
		if err != nil {
			recordPreflightFailure("参数无效", err)
			markProgress()
			continue
		}
		if err := adapter.Validate(params); err != nil {
			recordPreflightFailure("参数无效", fmt.Errorf("工具 %s 参数无效: %w", name, err))
			markProgress()
			continue
		}
		tools, err := resolver.Resolve(adapter.RequiredTools())
		if err != nil {
			recordPreflightFailure("工具不可用", err)
			markProgress()
			continue
		}
		build, err := adapter.Build(ctx, task.BuildInput{
			Tools:    tools,
			Params:   params,
			GPUIds:   ids,
			Executor: rt.Exec,
		})
		if err != nil {
			recordPreflightFailure("预检失败", err)
			markProgress()
			continue
		}
		t, err := m.Start(ctx, task.StartSpec{
			Type:        name,
			Params:      params,
			Command:     build.Command,
			Tool:        build.Tool,
			ToolVersion: build.ToolVersion,
		})
		if err != nil {
			recordPreflightFailure("启动失败", err)
			markProgress()
			continue
		}
		taskMap.Tasks[refIdx].TaskID = t.ID
		taskMap.Tasks[refIdx].Status = string(contract.TaskRunning)
		lastTaskID = t.ID
		if err := delivery.WriteStressTaskMap(runDir, taskMap); err != nil {
			return taskCommandError(fmt.Errorf("记录压测任务映射失败: %w", err))
		}
		if rt != nil && rt.OnStressTask != nil {
			rt.OnStressTask(i, total, name, t.ID)
		}
		if !asJSON {
			fmt.Fprintf(out, "计划工具 %d/%d: %s\n", i+1, total, name)
			writeStressTaskStarted(out, t)
		}
		final, interruptedRun, ferr := finishStressTask(ctx, logOut, rt, m, t, runDir, guard, tools["nvidia-smi"])
		if interruptedRun {
			interrupted = true
			tasksJSON = append(tasksJSON, gpuStressPlanTaskJSON{Index: i + 1, Tool: name, TaskID: t.ID, Status: "interrupted", StatusLabel: "已中断"})
			taskMap.Tasks[refIdx].Status = "interrupted"
			_ = delivery.WriteStressTaskMap(runDir, taskMap)
			entries[i] = fmt.Sprintf("%s（已中断）", name)
			for j := i + 1; j < total; j++ {
				rest := strings.TrimSpace(plan.Profile.Tools[j].Name)
				entries[j] = fmt.Sprintf("%s（未执行）", rest)
				tasksJSON = append(tasksJSON, gpuStressPlanTaskJSON{Index: j + 1, Tool: rest, Status: "skipped", StatusLabel: "未执行"})
			}
			markProgress()
			break
		}
		if ferr != nil {
			// 跟随/监控中途出错时任务可能仍在运行，尽力取消后记录失败并继续下一个工具。
			_, _ = m.Cancel(context.Background(), t.ID)
			recordPreflightFailure("执行监控失败", ferr)
			markProgress()
			continue
		}
		if final != nil {
			lastTaskID = final.ID
			taskMap.Tasks[refIdx].TaskID = final.ID
			taskMap.Tasks[refIdx].Status = string(final.Status)
			entry := fmt.Sprintf("%s（%s）", name, final.Status.Label())
			taskJSON := gpuStressPlanTaskJSON{
				Index: i + 1, Tool: name, TaskID: final.ID,
				Status: string(final.Status), StatusLabel: final.Status.Label(),
			}
			if final.Status == contract.TaskCompleted {
				done = append(done, entry)
			} else {
				failed++
				errText := strings.TrimSpace(final.Error)
				if errText == "" {
					errText = fmt.Sprintf("任务 %s 未成功完成（状态：%s）", final.ID, final.Status.Label())
				}
				taskJSON.Error = errText
				taskMap.Tasks[refIdx].Error = errText
				failures = append(failures, fmt.Sprintf("%s（%s：%s）", name, final.Status.Label(), compactPlanError(errText)))
				entry = fmt.Sprintf("%s（%s：%s）", name, final.Status.Label(), compactPlanError(errText))
				fmt.Fprintf(errOut, "计划工具 %d/%d 失败（%s）：%s\n", i+1, total, name, compactPlanError(errText))
			}
			entries[i] = entry
			tasksJSON = append(tasksJSON, taskJSON)
			if err := delivery.WriteStressTaskMap(runDir, taskMap); err != nil {
				return taskCommandError(fmt.Errorf("记录压测任务映射失败: %w", err))
			}
			markProgress()
		}
	}

	allCompleted = failed == 0 && !interrupted && len(done) == total
	detail := stressProgressDetail(plan.Profile.Name, nonEmptyEntries(entries))
	if !interrupted {
		if err := markStressPhaseDone(rt, opts, lastTaskID, detail); err != nil {
			return taskCommandError(err)
		}
		phaseStatus = contract.PhaseDone
		nextCommand = phaseCommandHint(contract.PhaseReview)
	} else {
		_ = markStressPhaseStatus(rt, opts, contract.PhaseInProgress, lastTaskID, detail)
	}
	if !asJSON {
		if interrupted {
			fmt.Fprintf(out, "压测计划 %s 已中断：成功 %d，失败 %d，共 %d 个工具；未执行工具已跳过。\n", plan.Profile.Name, len(done), failed, total)
		} else {
			fmt.Fprintf(out, "压测计划 %s 执行结束：成功 %d，失败 %d，共 %d 个工具。\n", plan.Profile.Name, len(done), failed, total)
		}
	}
	if interrupted {
		return nil
	}
	if failed > 0 {
		return &exitError{
			code: contract.ExitError,
			msg:  fmt.Sprintf("压测计划 %s 已执行完毕（成功 %d/%d，失败 %d）：%s", plan.Profile.Name, len(done), total, failed, strings.Join(failures, "；")),
		}
	}
	return nil
}

// nonEmptyEntries 过滤按计划下标记录的空项，保持顺序。
func nonEmptyEntries(entries []string) []string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		if e != "" {
			out = append(out, e)
		}
	}
	return out
}

// compactPlanError 把错误信息压成单行并限制长度，供状态详情与日志摘要使用。
func compactPlanError(msg string) string {
	s := strings.Join(strings.Fields(msg), " ")
	const maxRunes = 120
	r := []rune(s)
	if len(r) > maxRunes {
		return string(r[:maxRunes]) + "…"
	}
	return s
}
