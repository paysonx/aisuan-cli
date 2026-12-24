package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"aisuan/internal/contract"
	"aisuan/internal/delivery"
	"aisuan/internal/flow"
	"aisuan/internal/machineid"
	"aisuan/internal/stress"
)

// currentTime 返回运行时时钟（测试注入固定时间；nil 时取系统时间）。
func currentTime(rt *runtime) time.Time {
	if rt != nil && rt.Now != nil {
		return rt.Now()
	}
	return time.Now()
}

// ensureRun 返回最近的 run 目录；不存在时创建新的 run 目录。
// 供 stress-prep、stress、second-collect、review、report 复用同一 run，保证自洽。
func ensureRun(rt *runtime, opts *rootOpts) (string, error) {
	root := rt.Store.Root()
	run, err := delivery.LatestRun(root, machineID(opts))
	if err == nil {
		return run, nil
	}
	if !errors.Is(err, delivery.ErrNoRun) {
		return "", err
	}
	return delivery.NewRunDir(root, machineID(opts))
}

// gpuPrecheck 复用 gpuburn 适配器的 GPU 架构预检逻辑：
// 解析 nvidia-smi 路径 → 查询 compute capability → 校验支持架构表。
func gpuPrecheck(ctx context.Context, opts *rootOpts, rt *runtime) (string, error) {
	cfgPath := stress.DefaultConfigPath
	explicit := false
	if opts != nil && opts.config != "" {
		cfgPath = opts.config
		explicit = true
	}
	cfg, err := stress.LoadConfig(cfgPath, explicit)
	if err != nil {
		return "", err
	}
	tools, err := stress.NewToolResolver(cfg).Resolve([]string{"nvidia-smi"})
	if err != nil {
		return "", err
	}
	if rt == nil || rt.Exec == nil {
		return "", errors.New("GPU 预检失败：未提供命令执行器")
	}
	caps, err := stress.QueryComputeCaps(ctx, rt.Exec, tools["nvidia-smi"], nil)
	if err != nil {
		return "", err
	}
	if err := stress.CheckArchSupported(caps); err != nil {
		return "", err
	}
	return fmt.Sprintf("compute capability %s（%d 张 GPU）", strings.Join(caps, ", "), len(caps)), nil
}

// stressPrepJSON 是 stress-prep --json 的输出结构。
type stressPrepJSON struct {
	SchemaVersion   string                 `json:"schema_version"`
	MachineID       string                 `json:"machine_id"`
	MachineIDSource string                 `json:"machine_id_source"`
	RunDir          string                 `json:"run_dir"`
	PlanPath        string                 `json:"plan_path"`
	Profile         contract.StressProfile `json:"profile"`
	TempGuard       contract.TempGuard     `json:"temp_guard"`
	GPUPrecheck     string                 `json:"gpu_precheck"`
	Mock            bool                   `json:"mock"`
	Phase           contract.Phase         `json:"phase"`
	PhaseStatus     contract.PhaseStatus   `json:"phase_status"`
	NextCommand     string                 `json:"next_command"`
}

// parseToolsFlag 解析 --tools：逗号分隔的 name[:duration] 项，duration 省略表示工具默认时长。
// 示例：gpuburn:1800,nvbandwidth:60
func parseToolsFlag(raw string) ([]contract.StressTool, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("--tools 不能为空（格式 name[:duration]，如 gpuburn:1800,nvbandwidth:60）")
	}
	parts := strings.Split(raw, ",")
	out := make([]contract.StressTool, 0, len(parts))
	for _, part := range parts {
		item := strings.TrimSpace(part)
		if item == "" {
			return nil, fmt.Errorf("--tools 中存在空项: %q", raw)
		}
		name := item
		duration := 0
		if idx := strings.Index(item, ":"); idx >= 0 {
			name = strings.TrimSpace(item[:idx])
			durStr := strings.TrimSpace(item[idx+1:])
			if name == "" || durStr == "" {
				return nil, fmt.Errorf("无效的工具项 %q（格式 name[:duration]，如 gpuburn:1800）", item)
			}
			n, err := strconv.Atoi(durStr)
			if err != nil || n < 0 {
				return nil, fmt.Errorf("工具 %s 的时长 %q 无效（需为非负整数秒）", name, durStr)
			}
			duration = n
		}
		if _, ok := stress.ByName(name); !ok {
			return nil, fmt.Errorf("不支持的工具 %q（可用：%s）", name, supportedToolNames())
		}
		out = append(out, contract.StressTool{Name: name, Duration: duration})
	}
	return out, nil
}

// presetNameList 返回可选预设名（默认 + 用户，逗号分隔）。
func presetNameList(presets []contract.StressProfile) string {
	names := make([]string, 0, len(presets))
	for _, p := range presets {
		names = append(names, p.Name)
	}
	return strings.Join(names, ", ")
}

// validatePlanProfile 校验用于压测计划的组合（工具受支持且时长非负）。
func validatePlanProfile(p contract.StressProfile) error {
	if strings.TrimSpace(p.Name) == "" {
		return errors.New("预设计名称不能为空")
	}
	if len(p.Tools) == 0 {
		return errors.New("压测组合至少包含一个工具")
	}
	for i, tool := range p.Tools {
		if _, ok := stress.ByName(tool.Name); !ok {
			return fmt.Errorf("第 %d 个工具 %q 不受支持（可用：%s）", i+1, tool.Name, supportedToolNames())
		}
		if tool.Duration < 0 {
			return fmt.Errorf("工具 %s 的时长不能为负数: %d", tool.Name, tool.Duration)
		}
	}
	return nil
}

// buildNonInteractiveStress 根据 --preset/--tools/--temp-max/--temp-interval 构造非交互压测组合。
// 未给 --preset/--tools 时使用内置默认预设；温度保护默认 85°C / 2s。
func buildNonInteractiveStress(cmd *cobra.Command, presets []contract.StressProfile) (contract.StressProfile, contract.TempGuard, error) {
	guard := contract.DefaultTempGuard()
	if cmd.Flags().Changed("temp-max") {
		v, err := cmd.Flags().GetInt("temp-max")
		if err != nil || v <= 0 || v > 150 {
			return contract.StressProfile{}, guard, fmt.Errorf("--temp-max %d 无效：需为 1-150 的整数（摄氏度）", v)
		}
		guard.MaxCelsius = v
	}
	if cmd.Flags().Changed("temp-interval") {
		v, err := cmd.Flags().GetInt("temp-interval")
		if err != nil || v <= 0 || v > 300 {
			return contract.StressProfile{}, guard, fmt.Errorf("--temp-interval %d 无效：需为 1-300 的整数（秒）", v)
		}
		guard.SampleSec = v
	}

	presetName := ""
	if cmd.Flags().Changed("preset") {
		presetName, _ = cmd.Flags().GetString("preset")
		presetName = strings.TrimSpace(presetName)
		if presetName == "" {
			return contract.StressProfile{}, guard, errors.New("--preset 不能为空")
		}
	}
	toolsRaw := ""
	if cmd.Flags().Changed("tools") {
		toolsRaw, _ = cmd.Flags().GetString("tools")
		toolsRaw = strings.TrimSpace(toolsRaw)
	}
	if presetName == "" && toolsRaw == "" {
		presetName = contract.DefaultStressProfile().Name
	}

	var profile contract.StressProfile
	if presetName != "" {
		found := false
		for _, p := range presets {
			if p.Name == presetName {
				profile = cloneStressProfile(p)
				found = true
				break
			}
		}
		if !found {
			return contract.StressProfile{}, guard, fmt.Errorf("未找到预设 %q（可用：%s）", presetName, presetNameList(presets))
		}
	} else {
		profile = contract.StressProfile{Name: "custom"}
	}
	if toolsRaw != "" {
		tools, err := parseToolsFlag(toolsRaw)
		if err != nil {
			return contract.StressProfile{}, guard, err
		}
		profile.Tools = tools
		if presetName == "" {
			profile.Name = "custom"
		}
	}
	if err := validatePlanProfile(profile); err != nil {
		return contract.StressProfile{}, guard, err
	}
	return profile, guard, nil
}

// newStressPrepCmd 构建 `aisuan stress-prep`：列出预设、GPU 预检、交互选择/编辑，
// 写 <run>/stress-plan.json 并记录 Z3（压测准备）状态。
func newStressPrepCmd(out io.Writer, in io.Reader, opts *rootOpts, rt *runtime) *cobra.Command {
	var preset, tools string
	var tempMax, tempInterval int
	cmd := &cobra.Command{
		Use:   "stress-prep",
		Short: "压测准备：选择预设/增删工具/改时长/配置温度保护并写 stress-plan.json",
		Long: "压测准备（Z3）：\n" +
			"  1. 列出内置默认预设与用户预设；\n" +
			"  2. 执行 GPU 架构预检（复用 nvidia-smi compute capability 校验）；\n" +
			"  3. 交互式选择预设并增删工具、修改时长、配置温度保护（默认 85°C / 2s）；\n" +
			"  4. 将选定组合与温度保护写入当前 run 目录的 stress-plan.json，并记录 Z3 已完成。\n\n" +
			"非交互模式：指定 --preset 或 --tools（或使用 --json）时跳过交互式问询。\n" +
			"  --preset <名称>       使用内置默认或用户预设\n" +
			"  --tools <组合>        覆盖工具组合，格式 name[:duration]，逗号分隔，如 gpuburn:1800,nvbandwidth:60\n" +
			"  --temp-max <°C>       温度上限（默认 85）\n" +
			"  --temp-interval <秒>  温度采样间隔（默认 2）",
		Example: "  aisuan stress-prep\n" +
			"  aisuan stress-prep --preset quick --json\n" +
			"  aisuan stress-prep --tools gpuburn:600,nvbandwidth:60 --temp-max 80 --temp-interval 5 --json\n" +
			"  aisuan stress-prep --preset gpu-burn-30m --mock --json",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			root := rt.Store.Root()
			user, err := loadUserPresets(root)
			if err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			presets := append([]contract.StressProfile{contract.DefaultStressProfile()}, user...)
			asJSON := opts != nil && opts.json
			nonInteractive := asJSON ||
				cmd.Flags().Changed("preset") || cmd.Flags().Changed("tools") ||
				cmd.Flags().Changed("temp-max") || cmd.Flags().Changed("temp-interval")
			if !asJSON {
				renderPresetList(out, user)
			}

			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			precheck := ""
			if opts.mock {
				precheck = "模拟模式：跳过真实 GPU 架构查询"
				if !asJSON {
					fmt.Fprintf(out, "GPU 预检通过（%s）\n", precheck)
				}
			} else {
				detail, err := gpuPrecheck(ctx, opts, rt)
				if err != nil {
					if !asJSON {
						fmt.Fprintf(out, "GPU 预检未通过：%v\n", err)
					}
					return &exitError{code: contract.ExitError, msg: "GPU 预检未通过：" + err.Error()}
				}
				precheck = detail
				if !asJSON {
					fmt.Fprintf(out, "GPU 预检通过：%s\n", detail)
				}
			}

			var profile contract.StressProfile
			var guard contract.TempGuard
			if nonInteractive {
				profile, guard, err = buildNonInteractiveStress(cmd, presets)
			} else {
				profile, guard, err = interactStressPrep(in, out, presets, contract.DefaultTempGuard())
			}
			if err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}

			run, err := ensureRun(rt, opts)
			if err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			plan := delivery.StressPlan{
				SchemaVersion: "1.0",
				Profile:       profile,
				TempGuard:     guard,
				RunDir:        run,
				CreatedAt:     currentTime(rt).Format(time.RFC3339),
			}
			if err := delivery.WriteStressPlan(run, plan); err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}

			state, err := loadDeliveryState(opts, rt)
			if err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			detail := fmt.Sprintf("run=%s 预设=%s 工具=[%s] 温度保护=%d°C/%ds GPU预检=%s",
				filepath.Base(run), profile.Name, profileToolsSummary(profile), guard.MaxCelsius, guard.SampleSec, precheck)
			flow.MarkPhase(state, contract.PhaseStressPrep, contract.PhaseDone, detail)
			if err := saveDeliveryState(rt, state); err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}

			planPath := delivery.StressPlanPath(run)
			if asJSON {
				id := machineIDResult(opts)
				return writeJSONResult(out, stressPrepJSON{
					SchemaVersion:   jsonSchemaVersion,
					MachineID:       id.ID,
					MachineIDSource: id.Source,
					RunDir:          run,
					PlanPath:        planPath,
					Profile:         profile,
					TempGuard:       guard,
					GPUPrecheck:     precheck,
					Mock:            opts.mock,
					Phase:           contract.PhaseStressPrep,
					PhaseStatus:     contract.PhaseDone,
					NextCommand:     fmt.Sprintf("aisuan gpu stress --plan %s", planPath),
				})
			}
			fmt.Fprintf(out, "Z3 %s 已完成：已生成压测计划 %s\n", contract.PhaseStressPrep.Label(), planPath)
			fmt.Fprintf(out, "运行目录: %s\n", run)
			fmt.Fprintf(out, "压测组合: %s（%s）\n", profile.Name, profileToolsSummary(profile))
			fmt.Fprintf(out, "温度保护: 上限 %d°C，采样间隔 %ds（超限仅停止压测进程，不改变硬件状态）\n",
				guard.MaxCelsius, guard.SampleSec)
			fmt.Fprintf(out, "分区状态: Z3 %s 已完成。下一步：`aisuan gpu stress --plan %s`\n",
				contract.PhaseStressPrep.Label(), planPath)
			return nil
		},
	}
	cmd.Flags().StringVar(&preset, "preset", "", "非交互模式使用的预设名（内置默认或用户预设）")
	cmd.Flags().StringVar(&tools, "tools", "", "非交互模式覆盖工具组合，格式 name[:duration]，如 gpuburn:1800,nvbandwidth:60")
	cmd.Flags().IntVar(&tempMax, "temp-max", contract.DefaultTempGuard().MaxCelsius, "非交互模式温度上限（摄氏度，1-150，默认 85）")
	cmd.Flags().IntVar(&tempInterval, "temp-interval", contract.DefaultTempGuard().SampleSec, "非交互模式温度采样间隔（秒，1-300，默认 2）")
	_ = preset
	_ = tools
	_ = tempMax
	_ = tempInterval
	return cmd
}

// ensure identityMachine unused import guard (machineid used via machineIDResult's return).
var _ = machineid.Result{}
