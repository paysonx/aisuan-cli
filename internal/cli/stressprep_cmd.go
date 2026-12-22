package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"aisuan/internal/contract"
	"aisuan/internal/delivery"
	"aisuan/internal/flow"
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

// newStressPrepCmd 构建 `aisuan stress-prep`：列出预设、GPU 预检、交互选择/编辑，
// 写 <run>/stress-plan.json 并记录 Z3（压测准备）状态。
func newStressPrepCmd(out io.Writer, in io.Reader, opts *rootOpts, rt *runtime) *cobra.Command {
	return &cobra.Command{
		Use:   "stress-prep",
		Short: "压测准备：选择预设/增删工具/改时长/配置温度保护并写 stress-plan.json",
		Long: "压测准备（Z3）：\n" +
			"  1. 列出内置默认预设与用户预设；\n" +
			"  2. 执行 GPU 架构预检（复用 nvidia-smi compute capability 校验）；\n" +
			"  3. 交互式选择预设并增删工具、修改时长、配置温度保护（默认 85°C / 2s）；\n" +
			"  4. 将选定组合与温度保护写入当前 run 目录的 stress-plan.json，并记录 Z3 已完成。",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			root := rt.Store.Root()
			user, err := loadUserPresets(root)
			if err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			presets := append([]contract.StressProfile{contract.DefaultStressProfile()}, user...)
			renderPresetList(out, user)

			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			precheck := ""
			if opts.mock {
				precheck = "模拟模式：跳过真实 GPU 架构查询"
				fmt.Fprintf(out, "GPU 预检通过（%s）\n", precheck)
			} else {
				detail, err := gpuPrecheck(ctx, opts, rt)
				if err != nil {
					fmt.Fprintf(out, "GPU 预检未通过：%v\n", err)
					return &exitError{code: contract.ExitError, msg: "GPU 预检未通过：" + err.Error()}
				}
				precheck = detail
				fmt.Fprintf(out, "GPU 预检通过：%s\n", detail)
			}

			profile, guard, err := interactStressPrep(in, out, presets, contract.DefaultTempGuard())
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
}
