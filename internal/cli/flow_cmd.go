package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"aisuan/internal/contract"
	"aisuan/internal/flow"
	"aisuan/internal/machineid"
)

// defaultMachineIDResult 返回默认机器标识解析结果：
// 优先 sysfs/dmidecode 的硬件唯一标识（过滤占位符），最后回退主机名与 unknown。
func defaultMachineIDResult() machineid.Result {
	return machineid.Resolve()
}

// defaultMachineID 返回默认机器标识；读不到时使用 unknown。
func defaultMachineID() string {
	return defaultMachineIDResult().ID
}

// machineIDResult 返回本次 CLI 调用使用的机器标识及其来源：--machine-id 优先。
func machineIDResult(opts *rootOpts) machineid.Result {
	if opts != nil {
		if id := strings.TrimSpace(opts.machineID); id != "" {
			return machineid.Result{ID: id, Source: machineid.SourceFlag}
		}
	}
	return machineid.Resolve()
}

// machineID 返回本次 CLI 调用使用的机器标识：--machine-id 优先。
func machineID(opts *rootOpts) string {
	return machineIDResult(opts).ID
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
		Use:    "flow",
		Hidden: true,
		Short:  "查看交付六分区流程状态",
		Long: "查看交付六分区流程状态。\n\n" +
			"当前机器标识默认按 DMI 序列号自动解析（--machine-id 可显式指定），状态文件为 state/delivery-<机器标识>.json。",
		Example: "  aisuan flow status\n" +
			"  aisuan flow status --json\n" +
			"  aisuan flow status --machine-id node-07",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "status",
		Short: "显示六分区状态与下一步提示",
		Long: "显示当前机器的交付六分区状态、下一步命令与复核结论。\n\n" +
			"默认输出供人阅读的表格；使用 --json 输出机器可读结构（machine_id/machine_id_source/phases/next）。",
		Example: "  aisuan flow status\n" +
			"  aisuan flow status --json\n" +
			"  aisuan flow status --machine-id node-07",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := loadDeliveryState(opts, rt)
			if err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			id := machineIDResult(opts)
			if opts.json {
				return writeFlowStatusJSON(out, s, rt.Store.Root(), id)
			}
			renderFlowStatus(out, s, rt.Store.Root(), id.ID)
			return nil
		},
	})
	return cmd
}

// flowStatusJSON 是 `aisuan flow status --json` 的稳定输出结构。
type flowStatusJSON struct {
	SchemaVersion   string                 `json:"schema_version"`
	MachineID       string                 `json:"machine_id"`
	MachineIDSource string                 `json:"machine_id_source"`
	StatePath       string                 `json:"state_path"`
	Phases          []flowPhaseJSON        `json:"phases"`
	Review          *contract.ReviewRecord `json:"review,omitempty"`
	Next            *flowNextJSON          `json:"next,omitempty"`
	AllDone         bool                   `json:"all_done"`
}

// flowPhaseJSON 描述单个分区在 JSON 中的状态。
type flowPhaseJSON struct {
	Index       int                  `json:"index"`
	Phase       contract.Phase       `json:"phase"`
	Name        string               `json:"name"`
	Status      contract.PhaseStatus `json:"status"`
	StatusLabel string               `json:"status_label"`
	StartedAt   string               `json:"started_at,omitempty"`
	EndedAt     string               `json:"ended_at,omitempty"`
	TaskID      string               `json:"task_id,omitempty"`
	Detail      string               `json:"detail,omitempty"`
}

// flowNextJSON 描述下一步分区与可执行命令提示。
type flowNextJSON struct {
	Index       int            `json:"index"`
	Phase       contract.Phase `json:"phase"`
	Name        string         `json:"name"`
	Status      string         `json:"status"`
	CommandHint string         `json:"command_hint"`
}

// buildFlowStatusJSON 组装 flow status 的机器可读结构。
func buildFlowStatusJSON(s *contract.DeliveryState, root string, id machineid.Result) flowStatusJSON {
	out := flowStatusJSON{
		SchemaVersion:   flow.SchemaVersion,
		MachineID:       id.ID,
		MachineIDSource: id.Source,
		StatePath:       flow.StatePath(root, id.ID),
		Phases:          make([]flowPhaseJSON, 0, len(contract.Phases())),
		Review:          s.Review,
	}
	for i, p := range contract.Phases() {
		rec := s.Phases[p]
		out.Phases = append(out.Phases, flowPhaseJSON{
			Index:       i + 1,
			Phase:       p,
			Name:        p.Label(),
			Status:      rec.Status,
			StatusLabel: phaseStatusLabel(rec.Status),
			StartedAt:   rec.StartedAt,
			EndedAt:     rec.EndedAt,
			TaskID:      rec.TaskID,
			Detail:      rec.Detail,
		})
	}
	if next, ok := flow.NextPhase(s); ok {
		out.Next = &flowNextJSON{
			Index:       phaseIndex(next) + 1,
			Phase:       next,
			Name:        next.Label(),
			Status:      "pending",
			CommandHint: phaseCommandHint(next),
		}
	}
	out.AllDone = out.Next == nil
	return out
}

// writeFlowStatusJSON 输出 flow status JSON。
func writeFlowStatusJSON(out io.Writer, s *contract.DeliveryState, root string, id machineid.Result) error {
	b, err := json.MarshalIndent(buildFlowStatusJSON(s, root, id), "", "  ")
	if err != nil {
		return &exitError{code: contract.ExitError, msg: err.Error()}
	}
	fmt.Fprintln(out, string(b))
	return nil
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
