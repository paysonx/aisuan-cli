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

// markStressPhaseDone 把任务 ID 写入 Z4 压测分区的 TaskID 并标记为已完成。
// taskID 为空时（例如任务被中断、final 为 nil）不写 ID，但详情必须落盘。
func markStressPhaseDone(rt *runtime, opts *rootOpts, taskID string, detail string) error {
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
	flow.MarkPhase(state, contract.PhaseStress, contract.PhaseDone, detail)
	return saveDeliveryState(rt, state)
}

// stressProgressDetail 生成压测分区 detail：只含计划名与各工具状态，不含任务 ID。
func stressProgressDetail(planName string, done []string) string {
	if len(done) == 0 {
		return fmt.Sprintf("计划 %s", planName)
	}
	return fmt.Sprintf("计划 %s；%s", planName, strings.Join(done, "、"))
}

// runGPUStressPlan 按 stress-plan.json 顺序执行全部工具：逐个启动任务、监控温度/功耗、跟随日志并记录证据。
func runGPUStressPlan(cmd *cobra.Command, out io.Writer, opts *rootOpts, rt *runtime, so *stressOpts) error {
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
	if opts.json {
		return &exitError{code: contract.ExitError, msg: "--plan 计划模式不支持 --json（会逐工具跟随日志输出）"}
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
	total := len(plan.Profile.Tools)
	done := make([]string, 0, total)
	taskMap := delivery.StressTaskMap{SchemaVersion: "1.0", Tasks: []delivery.StressTaskRef{}}
	if err := delivery.WriteStressTaskMap(runDir, taskMap); err != nil {
		return taskCommandError(fmt.Errorf("初始化压测任务映射失败: %w", err))
	}

	for i := range plan.Profile.Tools {
		tool := plan.Profile.Tools[i]
		name := strings.TrimSpace(tool.Name)
		if name == "" {
			return &exitError{code: contract.ExitError, msg: fmt.Sprintf("压测计划第 %d 个工具缺少名称", i+1)}
		}
		adapter, ok := rt.adapters()[name]
		if !ok || adapter == nil {
			adapter, ok = stress.ByName(name)
		}
		if !ok || adapter == nil {
			return &exitError{code: contract.ExitError, msg: fmt.Sprintf("压测计划中的工具 %q 没有对应适配器", name)}
		}
		params, err := planToolParams(tool, so, ids)
		if err != nil {
			return taskCommandError(err)
		}
		if err := adapter.Validate(params); err != nil {
			return taskCommandError(fmt.Errorf("工具 %s 参数无效: %w", name, err))
		}
		tools, err := resolver.Resolve(adapter.RequiredTools())
		if err != nil {
			return taskCommandError(err)
		}
		build, err := adapter.Build(ctx, task.BuildInput{
			Tools:    tools,
			Params:   params,
			GPUIds:   ids,
			Executor: rt.Exec,
		})
		if err != nil {
			return taskCommandError(err)
		}
		t, err := m.Start(ctx, task.StartSpec{
			Type:        name,
			Params:      params,
			Command:     build.Command,
			Tool:        build.Tool,
			ToolVersion: build.ToolVersion,
		})
		if err != nil {
			return taskCommandError(err)
		}
		if rt != nil && rt.OnStressTask != nil {
			rt.OnStressTask(i, total, name, t.ID)
		}
		taskMap.Tasks = append(taskMap.Tasks, delivery.StressTaskRef{Index: i + 1, Tool: name, TaskID: t.ID})
		if err := delivery.WriteStressTaskMap(runDir, taskMap); err != nil {
			return taskCommandError(fmt.Errorf("记录压测任务映射失败: %w", err))
		}
		fmt.Fprintf(out, "计划工具 %d/%d: %s\n", i+1, total, name)
		writeStressTaskStarted(out, t)
		final, interrupted, ferr := finishStressTask(ctx, out, rt, m, t, runDir, guard, tools["nvidia-smi"])
		if ferr != nil {
			_ = markStressPhaseDone(rt, opts, t.ID, stressProgressDetail(plan.Profile.Name, done))
			return taskCommandError(ferr)
		}
		if interrupted {
			_ = markStressPhaseDone(rt, opts, t.ID, stressProgressDetail(plan.Profile.Name, done))
			return nil
		}
		if final != nil {
			done = append(done, fmt.Sprintf("%s（%s）", name, final.Status.Label()))
		}
		if err := markStressPhaseDone(rt, opts, final.ID, stressProgressDetail(plan.Profile.Name, done)); err != nil {
			return taskCommandError(err)
		}
		if final.Status != contract.TaskCompleted {
			return &exitError{
				code: contract.ExitError,
				msg:  fmt.Sprintf("计划工具 %s 的任务 %s 未成功完成（状态：%s）", name, final.ID, final.Status.Label()),
			}
		}
	}
	return nil
}
