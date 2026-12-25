package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"aisuan/internal/checktools"
	"aisuan/internal/collector"
	"aisuan/internal/contract"
	"aisuan/internal/flow"
	"aisuan/internal/machineid"
)

// jsonSchemaVersion 是各命令 --json 输出结构的版本号。
const jsonSchemaVersion = "1.0"

// writeJSONResult 把 v 编码为缩进 JSON 并写入 out（供各命令 --json 复用）。
func writeJSONResult(out io.Writer, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return &exitError{code: contract.ExitError, msg: fmt.Sprintf("生成 JSON 输出失败: %v", err)}
	}
	fmt.Fprintln(out, string(b))
	return nil
}

// toolDetectionJSON 是 check-tools / precheck 共用的工具探测结果。
type toolDetectionJSON struct {
	SchemaVersion string                       `json:"schema_version"`
	Tools         map[string]contract.ToolInfo `json:"tools"`
	Required      []string                     `json:"required"`
	Missing       []string                     `json:"missing"`
	OK            bool                         `json:"ok"`
	ExitCode      int                          `json:"exit_code"`
}

// detectTools 探测交付必需工具，返回工具表、缺失工具列表与退出码。
func detectTools(rt *runtime) (map[string]contract.ToolInfo, []string, int) {
	tools := checktools.Detect(collector.RequiredTools(), rt.lookPath())
	missing := make([]string, 0)
	for _, name := range collector.RequiredTools() {
		if info, ok := tools[name]; ok && !info.Present {
			missing = append(missing, name)
		}
	}
	return tools, missing, checktools.Status(tools)
}

// newToolDetectionJSON 组装工具探测的 JSON 结构。
func newToolDetectionJSON(tools map[string]contract.ToolInfo, missing []string, code int) toolDetectionJSON {
	if missing == nil {
		missing = make([]string, 0)
	}
	return toolDetectionJSON{
		SchemaVersion: jsonSchemaVersion,
		Tools:         tools,
		Required:      collector.RequiredTools(),
		Missing:       missing,
		OK:            code == contract.ExitOK,
		ExitCode:      code,
	}
}

// runToolDetection 探测交付所需工具并渲染工具表，返回缺失工具与退出码。
// check-tools 与 precheck 共用此函数，避免逻辑重复。
func runToolDetection(rt *runtime, out io.Writer) ([]string, int) {
	tools, missing, code := detectTools(rt)
	renderToolchain(out, tools)
	return missing, code
}

// newPrecheckCmd 构建 `aisuan precheck` 子命令：薄封装 check-tools 并记录 Z1 分区。
func newPrecheckCmd(out io.Writer, opts *rootOpts, rt *runtime) *cobra.Command {
	return &cobra.Command{
		Use:   "precheck",
		Short: "环境预检：探测必需工具并记录 Z1 分区状态",
		Long: "探测交付必需工具（--json 时仅输出 JSON 工具表与 Z1 状态）。\n\n" +
			"全部工具齐备时把 Z1 环境预检标记为已完成，否则保持进行中并返回退出码 2（部分成功）。",
		Example: "  aisuan precheck\n" +
			"  aisuan precheck --json\n" +
			"  aisuan precheck --json --machine-id node-07",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			tools, missing, code := detectTools(rt)
			if opts == nil || !opts.json {
				renderToolchain(out, tools)
			}

			state, err := loadDeliveryState(opts, rt)
			if err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			id := machineIDResult(opts)
			root := rt.Store.Root()

			if code == contract.ExitOK {
				detail := fmt.Sprintf("必需工具齐全（%d 项）", len(collector.RequiredTools()))
				flow.MarkPhase(state, contract.PhasePrecheck, contract.PhaseDone, detail)
				if err := saveDeliveryState(rt, state); err != nil {
					return &exitError{code: contract.ExitError, msg: err.Error()}
				}
				if opts != nil && opts.json {
					return writePrefetchJSON(out, root, id, tools, missing, code)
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
			if opts != nil && opts.json {
				return writePrefetchJSON(out, root, id, tools, missing, code)
			}
			fmt.Fprintf(out, "环境预检未通过：缺少工具 %s。Z1 %s 保持为进行中，补齐后请重新运行 `aisuan precheck`。\n",
				strings.Join(missing, ", "), contract.PhasePrecheck.Label())
			return &exitError{code: code}
		},
	}
}

// precheckJSON 是 precheck --json 的输出结构。
type precheckJSON struct {
	toolDetectionJSON
	MachineID       string               `json:"machine_id"`
	MachineIDSource string               `json:"machine_id_source"`
	StatePath       string               `json:"state_path"`
	Phase           contract.Phase       `json:"phase"`
	PhaseStatus     contract.PhaseStatus `json:"phase_status"`
	NextCommand     string               `json:"next_command,omitempty"`
	Message         string               `json:"message"`
}

// writePrefetchJSON 输出 precheck 的 JSON 结果；失败时以退出码表达（退出码 2）。
func writePrefetchJSON(out io.Writer, root string, id machineid.Result,
	tools map[string]contract.ToolInfo, missing []string, code int) error {
	result := precheckJSON{
		toolDetectionJSON: newToolDetectionJSON(tools, missing, code),
		MachineID:         id.ID,
		MachineIDSource:   id.Source,
		StatePath:         flow.StatePath(root, id.ID),
		Phase:             contract.PhasePrecheck,
		PhaseStatus:       contract.PhaseInProgress,
	}
	if code == contract.ExitOK {
		result.PhaseStatus = contract.PhaseDone
		result.NextCommand = phaseCommandHint(contract.PhaseCollect)
		result.Message = fmt.Sprintf("环境预检通过：Z1 %s 已完成。下一步：`%s`",
			contract.PhasePrecheck.Label(), result.NextCommand)
	} else {
		result.Message = fmt.Sprintf("环境预检未通过：缺少工具 %s。Z1 %s 保持为进行中，补齐后请重新运行 `aisuan precheck`。",
			strings.Join(missing, ", "), contract.PhasePrecheck.Label())
	}
	if err := writeJSONResult(out, result); err != nil {
		return err
	}
	if code != contract.ExitOK {
		return &exitError{code: code}
	}
	return nil
}

// newCheckToolsCmd 构建 check-tools 子命令。
func newCheckToolsCmd(out io.Writer, rt *runtime, opts ...*rootOpts) *cobra.Command {
	var o *rootOpts
	if len(opts) > 0 {
		o = opts[0]
	}
	return &cobra.Command{
		Use:   "check-tools",
		Short: "检测依赖工具是否存在",
		Long:  "探测交付流程必需的依赖工具，输出工具表；使用 --json 输出机器可读 JSON（tools/required/missing）。",
		Example: "  aisuan check-tools\n" +
			"  aisuan check-tools --json",
		RunE: func(cmd *cobra.Command, args []string) error {
			tools, missing, code := detectTools(rt)
			if o != nil && o.json {
				if err := writeJSONResult(out, newToolDetectionJSON(tools, missing, code)); err != nil {
					return err
				}
				if code != contract.ExitOK {
					return &exitError{code: code}
				}
				return nil
			}
			renderToolchain(out, tools)
			return &exitError{code: code}
		},
	}
}
