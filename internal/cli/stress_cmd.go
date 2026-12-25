package cli

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"aisuan/internal/contract"
	"aisuan/internal/stress"
	"aisuan/internal/task"
)

const stressMockMessage = "gpu stress 命令不支持 --mock（压测任务只能在真实环境运行）"

// stressOpts 汇总 gpu stress 父命令的公共 flag。
type stressOpts struct {
	gpuIDs  string
	timeout int
	detach  bool
	// plan 非空表示按交付运行目录的 stress-plan.json 顺序执行压测计划；
	// 空字符串表示普通单工具模式，"latest" 表示最近一次 run。
	plan string
}

// newGPUStressCmd 构建 `aisuan gpu stress` 命令树：gpuburn/nvbandwidth/dcgm/nccl-test/fieldiag。
func newGPUStressCmd(out io.Writer, in io.Reader, opts *rootOpts, rt *runtime) *cobra.Command {
	so := &stressOpts{}
	cmd := &cobra.Command{
		Use:   "stress",
		Short: "运行 GPU 压测与诊断任务",
		Long: "运行 GPU 压测与诊断任务（通过 systemd 后台执行，默认实时跟随任务日志）。\n\n" +
			"可用工具:\n" +
			"  gpuburn      GPU 浮点/显存压力测试（gpu_burn）\n" +
			"  nvbandwidth  GPU 带宽测试（H2D/D2H/D2D）\n" +
			"  dcgm         GPU 诊断（dcgmi diag）\n" +
			"  nccl-test    NCCL all_reduce 性能测试（all_reduce_perf）\n" +
			"  fieldiag     Hopper HGX 8-GPU 现场诊断（fieldiag）\n\n" +
			"计划模式:\n" +
			"  --plan [计划文件]  按 stress-plan.json 顺序执行全部工具（省略路径时取最近一次 run 目录）\n\n" +
			"输出约定: --json 时启动单工具返回 Task JSON（--detach 亦同）；--plan 模式在结束时输出一次汇总 JSON（tasks 数组、all_completed、phase 等）。",
		Example: "  aisuan gpu stress gpuburn 60\n" +
			"  aisuan gpu stress nvbandwidth --gpu-ids 0,1\n" +
			"  aisuan gpu stress gpuburn 60 --json\n" +
			"  aisuan gpu stress --plan\n" +
			"  aisuan gpu stress --plan state/delivery-xxx/runs/run-001/stress-plan.json --json",
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			if opts != nil && opts.mock {
				return &exitError{code: contract.ExitError, msg: stressMockMessage}
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return &exitError{code: contract.ExitError, msg: fmt.Sprintf("未知 stress 子命令 %q", args[0])}
			}
			if strings.TrimSpace(so.plan) != "" {
				return runGPUStressPlan(cmd, out, opts, rt, so)
			}
			return cmd.Help()
		},
	}
	cmd.PersistentFlags().StringVar(&so.gpuIDs, "gpu-ids", "", "GPU 编号列表（逗号分隔，例如 0,1）")
	cmd.PersistentFlags().IntVar(&so.timeout, "timeout", 0, "任务超时时间（分钟，0 表示不限制）")
	cmd.PersistentFlags().BoolVar(&so.detach, "detach", false, "仅启动任务并返回，不跟随日志")
	cmd.PersistentFlags().StringVar(&so.plan, "plan", "", "按 stress-plan.json 顺序执行压测计划（省略路径取最近一次 run 目录）")
	cmd.AddCommand(
		newStressGPUBurnCmd(out, opts, rt, so),
		newStressNVBandwidthCmd(out, opts, rt, so),
		newStressDCGMCmd(out, opts, rt, so),
		newStressNCCLCmd(out, opts, rt, so),
		newStressFieldDiagCmd(out, opts, rt, so),
	)
	return cmd
}

func newStressGPUBurnCmd(out io.Writer, opts *rootOpts, rt *runtime, so *stressOpts) *cobra.Command {
	var doubles, tensorCores bool
	cmd := &cobra.Command{
		Use:   "gpuburn [时长秒]",
		Short: "GPU 浮点/显存压力测试（gpu_burn）",
		Long: "运行 gpu_burn 进行 GPU 浮点/显存压力测试。\n\n" +
			"时长参数为正整数秒，省略时使用 gpu_burn 默认时长。\n" +
			"支持 -d/--d（双精度 FP64）与 -tc/--tc（Tensor Core）开关。\n\n" +
			"支持的 GPU 架构及代表型号（预检不通过将拒绝启动）:\n  " + stress.SupportedModelsText(),
		Example: "  aisuan gpu stress gpuburn 60\n" +
			"  aisuan gpu stress gpuburn 300 -d -tc --gpu-ids 0,1\n" +
			"  aisuan gpu stress gpuburn 60 --detach\n" +
			"  aisuan gpu stress gpuburn 60 --json",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 1 {
				return fmt.Errorf("gpuburn 最多接受 1 个时长参数（秒）")
			}
			if len(args) == 1 {
				if _, err := parsePositiveSeconds(args[0]); err != nil {
					return err
				}
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			req := stress.StartRequest{Tool: "gpuburn", Doubles: doubles, TensorCores: tensorCores}
			if len(args) == 1 {
				seconds, err := parsePositiveSeconds(args[0])
				if err != nil {
					return taskCommandError(err)
				}
				req.DurationSec = &seconds
			}
			return runGPUStress(cmd, out, opts, rt, so, req)
		},
	}
	cmd.Flags().BoolVar(&doubles, "d", false, "启用双精度浮点测试（gpu_burn -d）")
	cmd.Flags().BoolVar(&tensorCores, "tc", false, "启用 Tensor Core 测试（gpu_burn -tc）")
	return cmd
}

func newStressNVBandwidthCmd(out io.Writer, opts *rootOpts, rt *runtime, so *stressOpts) *cobra.Command {
	return &cobra.Command{
		Use:   "nvbandwidth",
		Short: "GPU 带宽测试（nvbandwidth，H2D/D2H/D2D）",
		Long:  "运行 nvbandwidth 测试 GPU 带宽：H2D/D2H/D2D 三个方向的 memcpy 与 bidirectional_memcpy 用例。",
		Example: "  aisuan gpu stress nvbandwidth\n" +
			"  aisuan gpu stress nvbandwidth --gpu-ids 0,1 --json",
		Args: stressNoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runGPUStress(cmd, out, opts, rt, so, stress.NewStartRequest("nvbandwidth"))
		},
	}
}

func newStressDCGMCmd(out io.Writer, opts *rootOpts, rt *runtime, so *stressOpts) *cobra.Command {
	return &cobra.Command{
		Use:   "dcgm [级别]",
		Short: "GPU 诊断（dcgmi diag）",
		Long:  "运行 dcgmi diag 进行 GPU 诊断。级别为 1-4，默认 4；指定 --gpu-ids 时追加 -i。",
		Example: "  aisuan gpu stress dcgm\n" +
			"  aisuan gpu stress dcgm 2 --gpu-ids 0,1",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 1 {
				return fmt.Errorf("dcgm 最多接受 1 个诊断级别参数（1-4）")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			req := stress.NewStartRequest("dcgm")
			if len(args) == 1 {
				parsed, err := parseDCGMLevel(args[0])
				if err != nil {
					return taskCommandError(err)
				}
				req.DCGMLevel = parsed
			}
			return runGPUStress(cmd, out, opts, rt, so, req)
		},
	}
}

func newStressNCCLCmd(out io.Writer, opts *rootOpts, rt *runtime, so *stressOpts) *cobra.Command {
	return &cobra.Command{
		Use:   "nccl-test",
		Short: "NCCL all_reduce 性能测试（all_reduce_perf）",
		Long: "运行 all_reduce_perf 进行 NCCL 性能测试。\n\n" +
			"固定参数 -b 256 -e 20G -f 2；GPU 数优先取 --gpu-ids 个数，否则通过 nvidia-smi 探测。",
		Example: "  aisuan gpu stress nccl-test\n" +
			"  aisuan gpu stress nccl-test --gpu-ids 0,1,2,3 --detach",
		Args: stressNoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runGPUStress(cmd, out, opts, rt, so, stress.NewStartRequest("nccl-test"))
		},
	}
}

func newStressFieldDiagCmd(out io.Writer, opts *rootOpts, rt *runtime, so *stressOpts) *cobra.Command {
	return &cobra.Command{
		Use:   "fieldiag",
		Short: "Hopper HGX 8-GPU 现场诊断（fieldiag）",
		Long: "运行 NVIDIA Hopper HGX 8-GPU Field Diagnostics 现场诊断（固定 ./fieldiag.sh --level2 --no_bmc）。\n\n" +
			"仅支持 sm_90×8 平台，作用于整机全部 GPU，不接受 --gpu-ids。",
		Example: "  aisuan gpu stress fieldiag\n" +
			"  aisuan gpu stress fieldiag --json",
		Args: stressNoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runGPUStress(cmd, out, opts, rt, so, stress.NewStartRequest("fieldiag"))
		},
	}
}

func stressNoArgs(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("该命令不接受位置参数")
	}
	return nil
}

func parsePositiveSeconds(s string) (int, error) {
	if s == "" {
		return 0, fmt.Errorf("时长必须为正整数（秒）: %q", s)
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("时长必须为正整数（秒）: %q", s)
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("时长必须为正整数（秒）: %q", s)
	}
	return n, nil
}

func parseDCGMLevel(s string) (int, error) {
	n, err := parsePositiveSeconds(s)
	if err != nil || n > 4 {
		return 0, fmt.Errorf("诊断级别必须为 1-4 的整数: %q", s)
	}
	return n, nil
}

// startStressTask 是 CLI 与后端/TUI 共用的压测启动路径：查找适配器、校验参数、加载配置、
// 解析工具、执行预检并启动任务。仅启动并返回任务与工具映射，不等待、不监控、不写交付状态。
func startStressTask(ctx context.Context, rt *runtime, typ string, params task.Params, ids []int, timeoutMin int, configPath string, explicitConfig bool, beforeStart func()) (task.Task, map[string]string, error) {
	adapter, ok := rt.adapters()[typ]
	if !ok || adapter == nil {
		adapter, ok = stress.ByName(typ)
	}
	if !ok || adapter == nil {
		return task.Task{}, nil, fmt.Errorf("没有类型为 %q 的压测适配器", typ)
	}
	if ids == nil {
		ids = []int{}
	}
	if params == nil {
		params = task.Params{}
	}
	params["gpu_ids"] = ids
	params["timeout_min"] = timeoutMin
	if err := adapter.Validate(params); err != nil {
		return task.Task{}, nil, err
	}

	cfg, err := stress.LoadConfig(configPath, explicitConfig)
	if err != nil {
		return task.Task{}, nil, err
	}
	tools, err := stress.NewToolResolver(cfg).Resolve(adapter.RequiredTools())
	if err != nil {
		return task.Task{}, nil, err
	}
	build, err := adapter.Build(ctx, task.BuildInput{
		Tools:    tools,
		Params:   params,
		GPUIds:   ids,
		Executor: rt.Exec,
	})
	if err != nil {
		return task.Task{}, nil, err
	}

	if beforeStart != nil {
		beforeStart()
	}
	t, err := rt.manager().Start(ctx, task.StartSpec{
		Type:        typ,
		Params:      params,
		Command:     build.Command,
		Tool:        build.Tool,
		ToolVersion: build.ToolVersion,
	})
	if err != nil {
		return task.Task{}, nil, err
	}
	return *t, tools, nil
}

// runGPUStress 校验参数、解析工具、执行预检并启动任务，随后按 --json/--detach 处理输出与跟随。
func runGPUStress(cmd *cobra.Command, out io.Writer, opts *rootOpts, rt *runtime, so *stressOpts, req stress.StartRequest) error {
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
	if strings.TrimSpace(so.plan) != "" {
		return &exitError{code: contract.ExitError, msg: "--plan 计划模式请直接运行 `aisuan gpu stress --plan [计划文件]`，不要同时指定工具子命令"}
	}
	ids, err := stress.ParseGPUIDs(so.gpuIDs)
	if err != nil {
		return taskCommandError(err)
	}
	if ids == nil {
		ids = []int{}
	}
	req.GPUIds = ids
	req.TimeoutMin = so.timeout
	params, err := req.Params()
	if err != nil {
		return taskCommandError(err)
	}

	typ := req.Tool
	configPath := stress.DefaultConfigPath
	explicit := false
	asJSON := false
	if opts != nil {
		if opts.config != "" {
			configPath = opts.config
			explicit = true
		}
		asJSON = opts.json
	}
	beforeStart := func() {
		// 前台单工具压测同样记录压测前 Xid 基线；--json/--detach 不创建 run 目录，保持原行为。
		if asJSON || so.detach {
			return
		}
		if baselineRun, berr := ensureRun(rt, opts); berr == nil {
			_ = captureXidBaseline(ctx, rt, baselineRun, XidSourceAuto)
		}
	}
	t, tools, err := startStressTask(ctx, rt, typ, params, ids, so.timeout, configPath, explicit, beforeStart)
	if err != nil {
		return taskCommandError(err)
	}
	m := rt.manager()

	if asJSON {
		return writeTaskJSON(out, &t)
	}
	writeStressTaskStarted(out, &t)
	if so.detach {
		return nil
	}

	runDir, err := ensureRun(rt, opts)
	if err != nil {
		return taskCommandError(err)
	}
	final, interrupted, err := finishStressTask(ctx, out, rt, m, &t, runDir, contract.DefaultTempGuard(), tools["nvidia-smi"])
	if err != nil {
		return taskCommandError(err)
	}
	if interrupted {
		return nil
	}
	if err := markStressPhaseDone(rt, opts, final.ID, fmt.Sprintf("任务 %s（%s）", final.ID, final.Status.Label())); err != nil {
		return taskCommandError(err)
	}
	if final.Status == contract.TaskCompleted {
		return nil
	}
	return &exitError{
		code: contract.ExitError,
		msg:  fmt.Sprintf("任务 %s 未成功完成（状态：%s）", final.ID, final.Status.Label()),
	}
}

// writeStressTaskStarted 输出任务启动信息与后续查看/取消命令。
func writeStressTaskStarted(out io.Writer, t *task.Task) {
	fmt.Fprintf(out, "任务 ID: %s\n", t.ID)
	fmt.Fprintf(out, "日志路径: %s\n", t.LogPath)
	fmt.Fprintf(out, "查看日志: aisuan task logs %s -f\n", t.ID)
	fmt.Fprintf(out, "取消任务: aisuan task cancel %s\n", t.ID)
}

// isStressToolSubcommand 判断参数是否为 gpu stress 的工具子命令。
func isStressToolSubcommand(s string) bool {
	switch s {
	case "gpuburn", "nvbandwidth", "dcgm", "nccl-test", "fieldiag":
		return true
	}
	return false
}

// normalizeStressPlanArgs 让 `gpu stress --plan` 既能无参数使用（取最近 run），
// 也能接显式计划文件路径（`--plan <文件>` / `--plan=<文件>`）：
// 仅当 --plan 后无参数、后接 flag 或工具子命令时改写为 --plan=latest。
func normalizeStressPlanArgs(args []string) []string {
	out := append([]string(nil), args...)
	stressIdx := -1
	for i := 0; i+1 < len(out); i++ {
		if out[i] == "--" {
			break
		}
		if out[i] == "gpu" && out[i+1] == "stress" {
			stressIdx = i + 1
			break
		}
	}
	if stressIdx < 0 {
		return out
	}
	for i := stressIdx + 1; i < len(out); i++ {
		if out[i] == "--" {
			break
		}
		if out[i] != "--plan" {
			continue
		}
		next := ""
		if i+1 < len(out) {
			next = out[i+1]
		}
		if i+1 >= len(out) || strings.HasPrefix(next, "-") || isStressToolSubcommand(next) {
			out[i] = "--plan=latest"
		}
	}
	return out
}

// normalizeStressArgs 预处理 `gpu stress --plan` 的可选参数，并把 `gpu stress gpuburn`
// 之后的 `-d`/`-tc` 归一化为 pflag 可识别的长 flag，以兼容 gpu_burn 习惯用法，
// 同时不影响其它命令与参数（遇到 `--` 即停止）。
func normalizeStressArgs(args []string) []string {
	const (
		stateSearchGPU = iota
		stateSearchStress
		stateSearchGPUBurn
		stateInGPUBurn
	)
	out := normalizeStressPlanArgs(args)
	state := stateSearchGPU
	for i, arg := range out {
		if arg == "--" {
			break
		}
		switch state {
		case stateSearchGPU:
			if arg == "gpu" {
				state = stateSearchStress
			}
		case stateSearchStress:
			if arg == "stress" {
				state = stateSearchGPUBurn
			}
		case stateSearchGPUBurn:
			if arg == "gpuburn" {
				state = stateInGPUBurn
			}
		case stateInGPUBurn:
			switch arg {
			case "-d":
				out[i] = "--d"
			case "-tc":
				out[i] = "--tc"
			}
		}
	}
	return out
}
