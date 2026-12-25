package cli

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"aisuan/internal/collector"
	"aisuan/internal/contract"
	"aisuan/internal/delivery"
)

// GPUCompareRow 是两次 GPU 采集结果对比表中的一行。
type GPUCompareRow struct {
	Field  string `json:"field"`
	First  string `json:"first"`
	Second string `json:"second"`
	Diff   bool   `json:"diff"`
}

// secondCollectJSON 是 second-collect --json 的输出结构。
type secondCollectJSON struct {
	SchemaVersion   string                `json:"schema_version"`
	MachineID       string                `json:"machine_id"`
	MachineIDSource string                `json:"machine_id_source"`
	RunDir          string                `json:"run_dir"`
	Collect1Report  string                `json:"collect1_report"`
	Collect2Report  string                `json:"collect2_report"`
	Mode            contract.Mode         `json:"mode"`
	Mock            bool                  `json:"mock"`
	Rows            []GPUCompareRow       `json:"rows"`
	GPUStatus       contract.ModuleStatus `json:"gpu_status,omitempty"`
	Phase           contract.Phase        `json:"phase"`
	PhaseStatus     contract.PhaseStatus  `json:"phase_status"`
	NextCommand     string                `json:"next_command"`
}

// newSecondCollectCmd 构建 second-collect 子命令：对 GPU 模块做二次采集并与首次结果并列对比。
func newSecondCollectCmd(out io.Writer, opts *rootOpts, rt *runtime) *cobra.Command {
	return &cobra.Command{
		Use:   "second-collect",
		Short: "GPU 模块二次采集并与首次结果并列对比",
		Long: "对 GPU 模块执行第二次采集并写入最近一次运行目录的 collect-2/report.json，\n" +
			"随后把首次（collect-1）与二次（collect-2）的 GPU 数据按字段并列输出，值不同的行标注“差异”。\n" +
			"使用 --json 时输出结构化 JSON（含 rows 对比数组）。",
		Example: "  aisuan second-collect\n" +
			"  aisuan second-collect --json\n" +
			"  aisuan second-collect --machine-id node-07 --json",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSecondCollect(cmd, out, opts, rt)
		},
	}
}

// runSecondCollect 执行二次采集：先确认首次报告存在，再采集 GPU 写入 collect-2 并渲染对比表。
func runSecondCollect(cmd *cobra.Command, out io.Writer, opts *rootOpts, rt *runtime) error {
	if cmd == nil {
		return &exitError{code: contract.ExitError, msg: "内部错误：缺少命令上下文"}
	}
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	if opts == nil {
		opts = &rootOpts{}
	}
	runDir, err := ensureRun(rt, opts)
	if err != nil {
		return taskCommandError(err)
	}
	firstPath := filepath.Join(delivery.CollectDir(runDir, delivery.StageCollect1), "report.json")
	first := &contract.Report{}
	if err := delivery.ReadJSON(firstPath, first); err != nil {
		return &exitError{
			code: contract.ExitError,
			msg:  fmt.Sprintf("未找到首次采集报告 %s，请先运行 `aisuan collect`：%v", firstPath, err),
		}
	}

	mode := contract.ModeReal
	if opts.mock {
		mode = contract.ModeMock
	}
	rawCtx, recorder := collector.WithRawRecorder(ctx)
	report, err := collector.CollectReport(rawCtx, mode, []string{"gpu"})
	if err != nil {
		return taskCommandError(err)
	}
	collect2 := delivery.CollectDir(runDir, delivery.StageCollect2)
	secondPath := filepath.Join(collect2, "report.json")
	if err := delivery.WriteJSON(secondPath, report); err != nil {
		return taskCommandError(err)
	}
	if err := writeRawOutputs(filepath.Join(collect2, delivery.RawDirName), report, recorder.Commands()); err != nil {
		return taskCommandError(err)
	}

	rows := CompareGPUReports(first, report)
	asJSON := opts.json
	gpuStatus := contract.ModuleStatus("")
	var modErr error
	if mod := report.Modules["gpu"]; mod == nil || mod.Status != contract.ModuleOK {
		gpuStatus = contract.ModuleStatus("缺失")
		if mod != nil {
			gpuStatus = mod.Status
		}
		modErr = &exitError{code: contract.ExitPartial, msg: fmt.Sprintf("gpu 模块二次采集状态为 %s，请检查原始输出", gpuStatus)}
	}
	if asJSON {
		id := machineIDResult(opts)
		if err := writeJSONResult(out, secondCollectJSON{
			SchemaVersion:   jsonSchemaVersion,
			MachineID:       id.ID,
			MachineIDSource: id.Source,
			RunDir:          runDir,
			Collect1Report:  firstPath,
			Collect2Report:  secondPath,
			Mode:            mode,
			Mock:            opts.mock,
			Rows:            rows,
			GPUStatus:       gpuStatus,
			Phase:           contract.PhaseCollect,
			PhaseStatus:     contract.PhaseDone,
			NextCommand:     phaseCommandHint(contract.PhaseReview),
		}); err != nil {
			return err
		}
		return modErr
	}
	fmt.Fprintf(out, "二次采集完成：模块=gpu，模式=%s\n", mode)
	if opts.mock {
		fmt.Fprintln(out, "提示：当前为模拟数据（仅流程验证，不进入正式报告）。")
	}
	fmt.Fprintf(out, "运行目录: %s\n", runDir)
	fmt.Fprintf(out, "二次报告: %s\n", secondPath)
	RenderGPUCompareTable(out, rows)
	return modErr
}

// RenderGPUCompareTable 把对比行渲染成对齐表格（字段/首次采集/二次采集/差异）。
func RenderGPUCompareTable(out io.Writer, rows []GPUCompareRow) {
	fmt.Fprintln(out, "GPU 两次采集对比：")
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "字段\t首次采集\t二次采集\t差异")
	fmt.Fprintln(tw, "----\t--------\t--------\t----")
	for _, row := range rows {
		first, second := row.First, row.Second
		if first == "" {
			first = "-"
		}
		if second == "" {
			second = "-"
		}
		diff := ""
		if row.Diff {
			diff = "差异"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", row.Field, first, second, diff)
	}
	_ = tw.Flush()
}

// CompareGPUReports 从两份报告中取出 gpu 模块进行字段级比较。
func CompareGPUReports(first, second *contract.Report) []GPUCompareRow {
	var fm, sm *contract.Module
	if first != nil {
		fm = first.Modules["gpu"]
	}
	if second != nil {
		sm = second.Modules["gpu"]
	}
	return CompareGPUModules(fm, sm)
}

// CompareGPUModules 比较两个 GPU 模块的扁平字段值；任一字段仅一侧存在或值不同即标记 Diff。
func CompareGPUModules(first, second *contract.Module) []GPUCompareRow {
	ff := collectGPUFields(first)
	sf := collectGPUFields(second)
	keys := make([]string, 0, len(ff)+len(sf))
	seen := make(map[string]bool, len(ff)+len(sf))
	for k := range ff {
		seen[k] = true
		keys = append(keys, k)
	}
	for k := range sf {
		if !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	rows := make([]GPUCompareRow, 0, len(keys))
	for _, k := range keys {
		fv, fok := ff[k]
		sv, sok := sf[k]
		row := GPUCompareRow{Field: k}
		if fok {
			row.First = fv
		}
		if sok {
			row.Second = sv
		}
		row.Diff = !fok || !sok || fv != sv
		rows = append(rows, row)
	}
	return rows
}

// collectGPUFields 把 GPU 模块 Data 树扁平化为 字段路径 -> 展示值。
func collectGPUFields(mod *contract.Module) map[string]string {
	out := make(map[string]string)
	if mod == nil {
		return out
	}
	for k, v := range mod.Data {
		flattenGPUValue(k, v, func(path, value string) {
			out[path] = value
		})
	}
	return out
}

func flattenGPUValue(prefix string, value any, add func(path, value string)) {
	if value == nil {
		add(prefix, "")
		return
	}
	switch v := value.(type) {
	case contract.Measurement:
		add(prefix, measurementText(v))
	case contract.Record:
		for _, k := range sortedRecordKeys(v) {
			flattenGPUValue(joinFieldPath(prefix, k), v[k], add)
		}
	case map[string]contract.Measurement:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			flattenGPUValue(joinFieldPath(prefix, k), v[k], add)
		}
	case map[string]any:
		if m, ok := decodeMeasurementMap(v); ok {
			add(prefix, measurementText(m))
			return
		}
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			flattenGPUValue(joinFieldPath(prefix, k), v[k], add)
		}
	case []contract.Measurement:
		for i := range v {
			flattenGPUValue(fmt.Sprintf("%s[%d]", prefix, i), v[i], add)
		}
	case []contract.Record:
		for i := range v {
			flattenGPUValue(fmt.Sprintf("%s[%d]", prefix, i), v[i], add)
		}
	case []any:
		for i := range v {
			flattenGPUValue(fmt.Sprintf("%s[%d]", prefix, i), v[i], add)
		}
	default:
		add(prefix, fmt.Sprintf("%v", v))
	}
}

func sortedRecordKeys(rec contract.Record) []string {
	keys := make([]string, 0, len(rec))
	for k := range rec {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func joinFieldPath(prefix, key string) string {
	if prefix == "" {
		return key
	}
	return prefix + "." + key
}

// measurementText 把 Measurement 渲染为展示文本（值 + 可选单位；非 ok 且无值时标注状态）。
func measurementText(m contract.Measurement) string {
	if m.Value == nil {
		if m.Status != "" && m.Status != contract.StatusOK {
			return fmt.Sprintf("(%s)", m.Status)
		}
		return ""
	}
	text := fmt.Sprintf("%v", m.Value)
	if m.Unit != "" && !strings.Contains(text, m.Unit) {
		text += " " + m.Unit
	}
	return text
}

// decodeMeasurementMap 识别 JSON 反序列化后形态的 Measurement（map[string]any）。
func decodeMeasurementMap(m map[string]any) (contract.Measurement, bool) {
	if len(m) == 0 {
		return contract.Measurement{}, false
	}
	var meas contract.Measurement
	hasValue := false
	for k, v := range m {
		switch k {
		case "value":
			meas.Value = v
			hasValue = true
		case "unit":
			s, ok := v.(string)
			if !ok {
				return contract.Measurement{}, false
			}
			meas.Unit = s
		case "source":
			s, ok := v.(string)
			if !ok {
				return contract.Measurement{}, false
			}
			meas.Source = s
		case "status":
			s, ok := v.(string)
			if !ok {
				return contract.Measurement{}, false
			}
			meas.Status = contract.Status(s)
		case "detail":
			s, ok := v.(string)
			if !ok {
				return contract.Measurement{}, false
			}
			meas.Detail = s
		default:
			return contract.Measurement{}, false
		}
	}
	if !hasValue {
		return contract.Measurement{}, false
	}
	return meas, true
}
