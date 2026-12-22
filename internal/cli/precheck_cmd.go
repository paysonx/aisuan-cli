package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"aisuan/internal/checktools"
	"aisuan/internal/collector"
	"aisuan/internal/contract"
	"aisuan/internal/flow"
)

// runToolDetection 探测交付所需工具并渲染工具表，返回缺失工具与退出码。
// check-tools 与 precheck 共用此函数，避免逻辑重复。
func runToolDetection(rt *runtime, out io.Writer) ([]string, int) {
	tools := checktools.Detect(collector.RequiredTools(), rt.lookPath())
	renderToolchain(out, tools)
	var missing []string
	for _, name := range collector.RequiredTools() {
		if info, ok := tools[name]; ok && !info.Present {
			missing = append(missing, name)
		}
	}
	return missing, checktools.Status(tools)
}

// newPrecheckCmd 构建 `aisuan precheck` 子命令：薄封装 check-tools 并记录 Z1 分区。
func newPrecheckCmd(out io.Writer, opts *rootOpts, rt *runtime) *cobra.Command {
	return &cobra.Command{
		Use:   "precheck",
		Short: "环境预检：探测必需工具并记录 Z1 分区状态",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			missing, code := runToolDetection(rt, out)

			state, err := loadDeliveryState(opts, rt)
			if err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			if code == contract.ExitOK {
				detail := fmt.Sprintf("必需工具齐全（%d 项）", len(collector.RequiredTools()))
				flow.MarkPhase(state, contract.PhasePrecheck, contract.PhaseDone, detail)
				if err := saveDeliveryState(rt, state); err != nil {
					return &exitError{code: contract.ExitError, msg: err.Error()}
				}
				fmt.Fprintf(out, "环境预检通过：Z1 %s 已完成。下一步：`%s`\n",
					contract.PhasePrecheck.Label(), phaseCommandHint(contract.PhaseCollect))
				return nil
			}

			detail := "缺少工具: " + strings.Join(missing, ", ")
			flow.MarkPhase(state, contract.PhasePrecheck, contract.PhaseInProgress, detail)
			if err := saveDeliveryState(rt, state); err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			fmt.Fprintf(out, "环境预检未通过：缺少工具 %s。Z1 %s 保持为进行中，补齐后请重新运行 `aisuan precheck`。\n",
				strings.Join(missing, ", "), contract.PhasePrecheck.Label())
			return &exitError{code: code}
		},
	}
}
