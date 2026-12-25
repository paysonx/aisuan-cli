package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"aisuan/internal/checktools"
	"aisuan/internal/collector"
	"aisuan/internal/contract"
	"aisuan/internal/flow"
	"aisuan/internal/machineid"
	"aisuan/internal/stress"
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
	SchemaVersion   string                       `json:"schema_version"`
	Tools           map[string]contract.ToolInfo `json:"tools"`
	Required        []string                     `json:"required"`
	Optional        []string                     `json:"optional"`
	Missing         []string                     `json:"missing"`
	OptionalMissing []string                     `json:"optional_missing"`
	OK              bool                         `json:"ok"`
	ExitCode        int                          `json:"exit_code"`
}

// toolDetection 汇总一次全量工具探测结果。
type toolDetection struct {
	tools           map[string]contract.ToolInfo
	required        []string
	optional        []string
	missing         []string
	optionalMissing []string
	code            int
}

// stressAdapterTools 返回压测适配器声明需要的工具集合。
func stressAdapterTools(rt *runtime) map[string]bool {
	set := map[string]bool{}
	if rt == nil {
		return set
	}
	for _, adapter := range rt.adapters() {
		for _, name := range adapter.RequiredTools() {
			if name = strings.TrimSpace(name); name != "" {
				set[name] = true
			}
		}
	}
	return set
}

// deliveryRequiredTools 返回采集器与压测适配器共同要求的必需工具（排序去重）。
func deliveryRequiredTools(rt *runtime) []string {
	set := map[string]bool{}
	for _, name := range collector.RequiredTools() {
		set[name] = true
	}
	for name := range stressAdapterTools(rt) {
		set[name] = true
	}
	return sortedToolNames(set)
}

// deliveryOptionalTools 返回按需探测的可选工具（排除已列为必需的）。
func deliveryOptionalTools(required []string) []string {
	requiredSet := make(map[string]bool, len(required))
	for _, name := range required {
		requiredSet[name] = true
	}
	set := map[string]bool{}
	for _, name := range collector.OptionalTools() {
		if !requiredSet[name] {
			set[name] = true
		}
	}
	return sortedToolNames(set)
}

func sortedToolNames(set map[string]bool) []string {
	names := make([]string, 0, len(set))
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// detectTools 探测交付全链路工具：采集必需工具、压测必需工具与网络可选工具。
// 压测工具使用与 gpu stress 相同的解析规则（配置 tools[name] → 默认路径 → PATH）。
func detectTools(opts *rootOpts, rt *runtime) (*toolDetection, error) {
	required := deliveryRequiredTools(rt)
	optional := deliveryOptionalTools(required)
	stressTools := stressAdapterTools(rt)

	cfgPath := ""
	if opts != nil {
		cfgPath = opts.config
	}
	cfg, err := rt.loadStressConfig(cfgPath, strings.TrimSpace(cfgPath) != "")
	if err != nil {
		return nil, err
	}
	resolver := stress.ToolResolver{Config: cfg, Stat: rt.stat(), LookPath: rt.lookPath()}

	allNames := make([]string, 0, len(required)+len(optional))
	allNames = append(allNames, required...)
	allNames = append(allNames, optional...)
	sort.Strings(allNames)

	tools := make(map[string]contract.ToolInfo, len(allNames))
	for _, name := range allNames {
		present := false
		if stressTools[name] {
			if _, rerr := resolver.Resolve([]string{name}); rerr == nil {
				present = true
			}
		} else if checktools.Detect([]string{name}, rt.lookPath())[name].Present {
			present = true
		}
		tools[name] = contract.ToolInfo{Present: present}
	}

	missing := make([]string, 0)
	for _, name := range required {
		if !tools[name].Present {
			missing = append(missing, name)
		}
	}
	optionalMissing := make([]string, 0)
	for _, name := range optional {
		if !tools[name].Present {
			optionalMissing = append(optionalMissing, name)
		}
	}
	code := contract.ExitOK
	if len(missing) > 0 {
		code = contract.ExitPartial
	}
	return &toolDetection{
		tools:           tools,
		required:        required,
		optional:        optional,
		missing:         missing,
		optionalMissing: optionalMissing,
		code:            code,
	}, nil
}

// newToolDetectionJSON 组装工具探测的 JSON 结构。
func newToolDetectionJSON(d *toolDetection) toolDetectionJSON {
	required := d.required
	if required == nil {
		required = make([]string, 0)
	}
	optional := d.optional
	if optional == nil {
		optional = make([]string, 0)
	}
	missing := d.missing
	if missing == nil {
		missing = make([]string, 0)
	}
	optionalMissing := d.optionalMissing
	if optionalMissing == nil {
		optionalMissing = make([]string, 0)
	}
	return toolDetectionJSON{
		SchemaVersion:   jsonSchemaVersion,
		Tools:           d.tools,
		Required:        required,
		Optional:        optional,
		Missing:         missing,
		OptionalMissing: optionalMissing,
		OK:              d.code == contract.ExitOK,
		ExitCode:        d.code,
	}
}

// runToolDetection 探测交付所需工具并渲染工具表，返回缺失工具、必需工具数与退出码。
// check-tools 与 precheck 共用此函数，避免逻辑重复。
func runToolDetection(opts *rootOpts, rt *runtime, out io.Writer) ([]string, int, int, error) {
	d, err := detectTools(opts, rt)
	if err != nil {
		return nil, 0, contract.ExitError, err
	}
	renderToolchain(out, d.tools)
	return d.missing, len(d.required), d.code, nil
}

// newPrecheckCmd 构建 `aisuan precheck` 子命令：薄封装 check-tools 并记录 Z1 分区。
func newPrecheckCmd(out io.Writer, opts *rootOpts, rt *runtime) *cobra.Command {
	return &cobra.Command{
		Use:   "precheck",
		Short: "环境预检：探测必需工具并记录 Z1 分区状态",
		Long: "探测交付所需工具（采集必需工具 + 压测必需工具 + 网络可选工具；--json 时输出 JSON 工具表与 Z1 状态）。\n\n" +
			"必需工具齐备时把 Z1 环境预检标记为已完成，否则保持进行中并返回退出码 2（部分成功）；可选工具缺失不影响预检通过。",
		Example: "  aisuan precheck\n" +
			"  aisuan precheck --json\n" +
			"  aisuan precheck --json --machine-id node-07",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			d, derr := detectTools(opts, rt)
			if derr != nil {
				return &exitError{code: contract.ExitError, msg: derr.Error()}
			}
			if opts == nil || !opts.json {
				renderToolchain(out, d.tools)
			}

			state, err := loadDeliveryState(opts, rt)
			if err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			id := machineIDResult(opts)
			root := rt.Store.Root()

			if d.code == contract.ExitOK {
				detail := fmt.Sprintf("必需工具齐全（%d 项）", len(d.required))
				flow.MarkPhase(state, contract.PhasePrecheck, contract.PhaseDone, detail)
				if err := saveDeliveryState(rt, state); err != nil {
					return &exitError{code: contract.ExitError, msg: err.Error()}
				}
				if opts != nil && opts.json {
					return writePrefetchJSON(out, root, id, d)
				}
				fmt.Fprintf(out, "环境预检通过：Z1 %s 已完成。下一步：`%s`\n",
					contract.PhasePrecheck.Label(), phaseCommandHint(contract.PhaseCollect))
				return nil
			}

			detail := "缺少工具: " + strings.Join(d.missing, ", ")
			flow.MarkPhase(state, contract.PhasePrecheck, contract.PhaseInProgress, detail)
			if err := saveDeliveryState(rt, state); err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			if opts != nil && opts.json {
				return writePrefetchJSON(out, root, id, d)
			}
			fmt.Fprintf(out, "环境预检未通过：缺少工具 %s。Z1 %s 保持为进行中，补齐后请重新运行 `aisuan precheck`。\n",
				strings.Join(d.missing, ", "), contract.PhasePrecheck.Label())
			return &exitError{code: d.code}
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
func writePrefetchJSON(out io.Writer, root string, id machineid.Result, d *toolDetection) error {
	result := precheckJSON{
		toolDetectionJSON: newToolDetectionJSON(d),
		MachineID:         id.ID,
		MachineIDSource:   id.Source,
		StatePath:         flow.StatePath(root, id.ID),
		Phase:             contract.PhasePrecheck,
		PhaseStatus:       contract.PhaseInProgress,
	}
	if d.code == contract.ExitOK {
		result.PhaseStatus = contract.PhaseDone
		result.NextCommand = phaseCommandHint(contract.PhaseCollect)
		result.Message = fmt.Sprintf("环境预检通过：Z1 %s 已完成。下一步：`%s`",
			contract.PhasePrecheck.Label(), result.NextCommand)
	} else {
		result.Message = fmt.Sprintf("环境预检未通过：缺少工具 %s。Z1 %s 保持为进行中，补齐后请重新运行 `aisuan precheck`。",
			strings.Join(d.missing, ", "), contract.PhasePrecheck.Label())
	}
	if err := writeJSONResult(out, result); err != nil {
		return err
	}
	if d.code != contract.ExitOK {
		return &exitError{code: d.code}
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
		Long:  "探测交付流程所需工具（必需工具与网络可选工具），输出工具表；使用 --json 输出机器可读 JSON（tools/required/optional/missing/optional_missing）。",
		Example: "  aisuan check-tools\n" +
			"  aisuan check-tools --json",
		RunE: func(cmd *cobra.Command, args []string) error {
			d, derr := detectTools(o, rt)
			if derr != nil {
				return &exitError{code: contract.ExitError, msg: derr.Error()}
			}
			if o != nil && o.json {
				if err := writeJSONResult(out, newToolDetectionJSON(d)); err != nil {
					return err
				}
				if d.code != contract.ExitOK {
					return &exitError{code: d.code}
				}
				return nil
			}
			renderToolchain(out, d.tools)
			return &exitError{code: d.code}
		},
	}
}
