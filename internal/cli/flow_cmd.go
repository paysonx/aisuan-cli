package cli

import (
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"aisuan/internal/contract"
	"aisuan/internal/flow"
)

// defaultMachineID 返回默认机器标识（主机名）；读不到时使用 unknown。
func defaultMachineID() string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		return "unknown"
	}
	return host
}

// machineID 返回本次 CLI 调用使用的机器标识：--machine-id 优先。
func machineID(opts *rootOpts) string {
	if opts != nil && opts.machineID != "" {
		return opts.machineID
	}
	return defaultMachineID()
}

// loadDeliveryState 读取当前机器的交付状态（不存在时返回空状态）。
func loadDeliveryState(opts *rootOpts, rt *runtime) (*contract.DeliveryState, error) {
	return flow.LoadState(rt.Store.Root(), machineID(opts))
}

// saveDeliveryState 原子保存交付状态。
func saveDeliveryState(rt *runtime, s *contract.DeliveryState) error {
	return flow.SaveState(rt.Store.Root(), s)
}

// newFlowCmd 构建 `aisuan flow` 命令树。
func newFlowCmd(out io.Writer, opts *rootOpts, rt *runtime) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "flow",
		Short: "查看交付六分区流程状态",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "status",
		Short: "显示六分区状态与下一步提示",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := loadDeliveryState(opts, rt)
			if err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			renderFlowStatus(out, s, rt.Store.Root(), machineID(opts))
			return nil
		},
	})
	return cmd
}

// phaseCommandHint 返回推进指定分区应执行的命令提示。
func phaseCommandHint(p contract.Phase) string {
	switch p {
	case contract.PhasePrecheck:
		return "aisuan precheck"
	case contract.PhaseCollect:
		return "aisuan collect"
	case contract.PhaseStressPrep:
		return "aisuan stress-prep"
	case contract.PhaseStress:
		return "aisuan gpu stress --plan <run>/stress-plan.json"
	case contract.PhaseReview:
		return "aisuan second-collect 后再运行 aisuan review"
	case contract.PhaseReport:
		return "aisuan report"
	default:
		return "aisuan flow status"
	}
}

// phaseStatusLabel 返回分区状态中文名。
func phaseStatusLabel(st contract.PhaseStatus) string {
	switch st {
	case contract.PhasePending:
		return "未开始"
	case contract.PhaseInProgress:
		return "进行中"
	case contract.PhaseDone:
		return "已完成"
	case contract.PhaseSkipped:
		return "已跳过"
	default:
		return string(st)
	}
}

// renderFlowStatus 输出六分区表格与下一步提示（纯渲染，便于测试）。
func renderFlowStatus(out io.Writer, s *contract.DeliveryState, root, machine string) {
	fmt.Fprintln(out, "交付流程状态")
	fmt.Fprintf(out, "机器标识: %s\n", machine)
	fmt.Fprintf(out, "状态文件: %s\n\n", flow.StatePath(root, machine))

	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "序号\t分区\t中文名\t状态\t开始时间\t结束时间\t说明")
	for i, p := range contract.Phases() {
		rec := s.Phases[p]
		fmt.Fprintf(tw, "Z%d\t%s\t%s\t%s\t%s\t%s\t%s\n",
			i+1, p, p.Label(), phaseStatusLabel(rec.Status), dash(rec.StartedAt), dash(rec.EndedAt), dash(rec.Detail))
	}
	_ = tw.Flush()

	fmt.Fprintln(out)
	if next, ok := flow.NextPhase(s); ok {
		fmt.Fprintf(out, "下一步: Z%d %s —— 运行 `%s`\n", phaseIndex(next)+1, next.Label(), phaseCommandHint(next))
	} else {
		fmt.Fprintln(out, "六分区已全部完成。可运行 `aisuan report` 重新生成报告。")
	}
	if s.Review != nil {
		fmt.Fprintf(out, "复核结论: %s（经办人: %s，时间: %s）\n",
			s.Review.Verdict.Label(), s.Review.Reviewer, dash(s.Review.ReviewedAt))
		if s.Review.Reason != "" {
			fmt.Fprintf(out, "复核说明: %s\n", s.Review.Reason)
		}
	}
}

func phaseIndex(p contract.Phase) int {
	for i, x := range contract.Phases() {
		if x == p {
			return i
		}
	}
	return -1
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
