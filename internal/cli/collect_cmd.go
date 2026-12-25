package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"aisuan/internal/collector"
	"aisuan/internal/contract"
	"aisuan/internal/delivery"
	"aisuan/internal/flow"
)

// newCollectCmd 构建 `aisuan collect` 子命令：九模块全量采集写入新 run 的 collect-1/。
func newCollectCmd(out io.Writer, opts *rootOpts, rt *runtime) *cobra.Command {
	return &cobra.Command{
		Use:   "collect",
		Short: "九模块全量采集：写 collect-1 报告与原始输出并记录 Z2",
		Long: "对九个硬件模块执行全量采集，写入新运行目录的 collect-1/report.json 与 raw/ 原始输出，并记录 Z2 采集分区。\n\n" +
			"使用 --json 时向 stdout 输出完整 Report JSON（与 collect-1/report.json 一致），并同样落盘与更新分区状态；" +
			"存在采集异常模块时退出码为 2（partial）。",
		Example: "  aisuan collect\n" +
			"  aisuan collect --json\n" +
			"  aisuan collect --machine-id node-07 --output collect.json\n" +
			"  aisuan collect --mock",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			names, err := collectModuleNames(opts)
			if err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			mode := contract.ModeReal
			if opts.mock {
				mode = contract.ModeMock
			}

			ctx, recorder := collector.WithRawRecorder(context.Background())
			report, err := collector.CollectReport(ctx, mode, names)
			if err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}

			run, err := delivery.NewRunDir(rt.Store.Root(), machineID(opts))
			if err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			report.RunDir = filepath.Base(run)
			collect1 := delivery.CollectDir(run, delivery.StageCollect1)
			if err := delivery.WriteJSON(filepath.Join(collect1, "report.json"), report); err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			rawCmds := recorder.Commands()
			if err := writeRawOutputs(filepath.Join(collect1, delivery.RawDirName), report, rawCmds); err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			// 同时在 run 顶层 raw/ 留一份，供报告与证据包归档。
			if err := writeRawOutputs(filepath.Join(run, delivery.RawDirName), report, rawCmds); err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}

			state, err := loadDeliveryState(opts, rt)
			if err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			partial := collectPartialModules(report)
			detail := fmt.Sprintf("run=%s 模块=%d 模式=%s", filepath.Base(run), len(report.Modules), mode)
			if len(partial) > 0 {
				detail += " 异常模块=" + strings.Join(partial, ",")
			}
			flow.MarkPhase(state, contract.PhaseCollect, contract.PhaseDone, detail)
			if err := saveDeliveryState(rt, state); err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}

			if opts.json {
				if err := writeReportJSON(out, report); err != nil {
					return &exitError{code: contract.ExitError, msg: err.Error()}
				}
			} else {
				modeLabel := "实机"
				if mode == contract.ModeMock {
					modeLabel = "模拟数据（仅流程验证，不进入正式报告）"
				}
				fmt.Fprintf(out, "采集完成：%d 个模块，模式=%s\n", len(report.Modules), modeLabel)
				fmt.Fprintf(out, "运行目录: %s\n", run)
				fmt.Fprintf(out, "报告: %s\n", filepath.Join(collect1, "report.json"))
				fmt.Fprintf(out, "原始输出: %s（%d 条命令，%d 个模块数据）\n",
					filepath.Join(collect1, delivery.RawDirName), len(rawCmds), len(report.Modules))
				fmt.Fprintf(out, "分区状态: Z2 %s 已完成。下一步：`%s`\n",
					contract.PhaseCollect.Label(), phaseCommandHint(contract.PhaseStressPrep))
				if len(partial) > 0 {
					fmt.Fprintf(out, "注意：以下模块采集异常: %s\n", strings.Join(partial, ", "))
				}
			}
			if len(partial) > 0 {
				return &exitError{code: contract.ExitPartial}
			}
			return nil
		},
	}
}

// collectModuleNames 解析 collect 的模块范围：无 flag 或 --all 为全量九模块，
// 指定模块 flag 时仅采集这些模块（支持多模块，按固定顺序；--all 与单项互斥）。
func collectModuleNames(o *rootOpts) ([]string, error) {
	any := o.cpu || o.memory || o.disk || o.network || o.gpu || o.bmc || o.raid || o.oem || o.psu
	if !any && !o.all {
		return nil, nil
	}
	if o.all && !any {
		return nil, nil
	}
	return o.selectedModules()
}

// collectPartialModules 返回状态非 ok 的模块名（有序）。
func collectPartialModules(report *contract.Report) []string {
	if report == nil {
		return nil
	}
	var out []string
	for _, name := range sortedModuleNames(report) {
		if m := report.Modules[name]; m != nil && m.Status != contract.ModuleOK {
			out = append(out, name)
		}
	}
	return out
}

// sortedModuleNames 返回报告模块名的稳定顺序。
func sortedModuleNames(report *contract.Report) []string {
	names := make([]string, 0, len(report.Modules))
	for name := range report.Modules {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// sanitizeRawName 清洗用作文件名的模块/命令片段，杜绝路径分隔与上级目录。
func sanitizeRawName(s string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), ".")
	if out == "" {
		return "raw"
	}
	return out
}

// writeRawOutputs 把各模块解析结果写为 <module>.json，并把采集期间命令的原始输出
// 写入 <module>/<序号>-<命令>.txt。
func writeRawOutputs(dir string, report *contract.Report, cmds []collector.RawCommand) error {
	if report == nil {
		return fmt.Errorf("写入原始输出失败：报告为空")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建原始输出目录 %s 失败: %w", dir, err)
	}
	for _, name := range sortedModuleNames(report) {
		m := report.Modules[name]
		if m == nil {
			continue
		}
		if err := delivery.WriteJSON(filepath.Join(dir, sanitizeRawName(name)+".json"), m); err != nil {
			return err
		}
	}

	// 按记录顺序分组，保持命令执行先后。
	counters := map[string]int{}
	for _, cmd := range cmds {
		mod := sanitizeRawName(cmd.Module)
		if strings.TrimSpace(cmd.Module) == "" {
			mod = "unknown"
		}
		cmdDir := filepath.Join(dir, mod)
		if err := os.MkdirAll(cmdDir, 0o755); err != nil {
			return fmt.Errorf("创建命令原始输出目录 %s 失败: %w", cmdDir, err)
		}
		counters[mod]++
		fileName := fmt.Sprintf("%03d-%s.txt", counters[mod], sanitizeRawName(cmd.Name))
		var b strings.Builder
		fmt.Fprintf(&b, "# 模块: %s\n", cmd.Module)
		fmt.Fprintf(&b, "# 命令: %s\n", commandLine(cmd.Name, cmd.Args))
		fmt.Fprintf(&b, "# 退出码: %d\n", cmd.ExitCode)
		if cmd.Err != "" {
			fmt.Fprintf(&b, "# 错误: %s\n", cmd.Err)
		}
		b.WriteString("--- stdout ---\n")
		b.WriteString(cmd.Stdout)
		b.WriteString("\n--- stderr ---\n")
		b.WriteString(cmd.Stderr)
		b.WriteString("\n")
		if err := os.WriteFile(filepath.Join(cmdDir, fileName), []byte(b.String()), 0o644); err != nil {
			return fmt.Errorf("写入命令原始输出 %s 失败: %w", filepath.Join(cmdDir, fileName), err)
		}
	}
	return nil
}

// commandLine 拼接命令与参数（用于原始输出头）。
func commandLine(name string, args []string) string {
	if len(args) == 0 {
		return name
	}
	return name + " " + strings.Join(args, " ")
}
