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
	"aisuan/internal/flow"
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
	SchemaVersion     string                `json:"schema_version"`
	MachineID         string                `json:"machine_id"`
	MachineIDSource   string                `json:"machine_id_source"`
	RunDir            string                `json:"run_dir"`
	Collect1Report    string                `json:"collect1_report"`
	Collect2Report    string                `json:"collect2_report"`
	SecondCollectMeta string                `json:"second_collect_meta"`
	XidCheckPath      string                `json:"xid_check_path"`
	Mode              contract.Mode         `json:"mode"`
	Mock              bool                  `json:"mock"`
	CollectedAt       string                `json:"collected_at"`
	Rows              []GPUCompareRow       `json:"rows"`
	GPUStatus         contract.ModuleStatus `json:"gpu_status,omitempty"`
	ECC               secondCollectECC      `json:"ecc"`
	Xid               xidCheckSnapshot      `json:"xid"`
	Phase             contract.Phase        `json:"phase"`
	PhaseStatus       contract.PhaseStatus  `json:"phase_status"`
	NextCommand       string                `json:"next_command"`
}

// newSecondCollectCmd 构建 second-collect 子命令：对 GPU 模块做二次采集并与首次结果并列对比。
func newSecondCollectCmd(out io.Writer, opts *rootOpts, rt *runtime) *cobra.Command {
	var noXid bool
	var xidSource string
	cmd := &cobra.Command{
		Use:   "second-collect",
		Short: "GPU 模块二次采集并与首次结果并列对比",
		Long: "对 GPU 模块执行第二次采集并写入最近一次运行目录的 collect-2/report.json，\n" +
			"同时显式记录压测后 ECC 采集快照与全系统 NVRM Xid 检查结果（collect-2/second-collect.json、xid-check.json）；\n" +
			"随后把首次（collect-1）与二次（collect-2）的 GPU 数据按字段并列输出，值不同的行标注“差异”。\n" +
			"Xid 检查默认先执行 dmesg，失败时回退 journalctl -k；可用 --xid-source 指定数据源，或用 --no-xid 跳过（报告会标注未执行）。\n" +
			"若仍有进行中的压测任务（pending/running），命令会拒绝执行，避免采到压测中途的数值。\n" +
			"使用 --json 时输出结构化 JSON（含 rows 对比数组、ecc、xid 字段）。",
		Example: "  aisuan second-collect\n" +
			"  aisuan second-collect --json\n" +
			"  aisuan second-collect --no-xid --xid-source dmesg\n" +
			"  aisuan second-collect --machine-id node-07 --json",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSecondCollectWithOptions(cmd, out, opts, rt, secondCollectOptions{
				NoXid:  noXid,
				Source: xidSource,
			})
		},
	}
	cmd.Flags().BoolVar(&noXid, "no-xid", false, "跳过压测后全系统 NVRM Xid 检查（报告会明确标注未检查）")
	cmd.Flags().StringVar(&xidSource, "xid-source", XidSourceAuto, "压测后 Xid 检查数据源：auto|dmesg|journalctl")
	return cmd
}

// runSecondCollect 执行二次采集（默认选项，供 TUI/服务端复用）。
func runSecondCollect(cmd *cobra.Command, out io.Writer, opts *rootOpts, rt *runtime) error {
	return runSecondCollectWithOptions(cmd, out, opts, rt, secondCollectOptions{Source: XidSourceAuto})
}

// runSecondCollectWithOptions 执行二次采集：先确认首次报告存在、确认无进行中的压测任务，
// 再采集 GPU 写入 collect-2，并归档 ECC/Xid 业务快照，渲染对比表。
func runSecondCollectWithOptions(cmd *cobra.Command, out io.Writer, opts *rootOpts, rt *runtime, xc secondCollectOptions) error {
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
	xc.Mock = opts.mock
	xc.Source = normalizeXidSource(xc.Source)
	if !validXidSource(xc.Source) {
		return &exitError{code: contract.ExitError, msg: fmt.Sprintf("无效的 --xid-source %q：可选 auto、dmesg、journalctl", xc.Source)}
	}
	if xc.NoXid && xc.Source != XidSourceAuto {
		return &exitError{code: contract.ExitError, msg: "--no-xid 与 --xid-source 不能同时使用"}
	}
	active, err := activeStressTasks(rt.Store)
	if err != nil {
		return taskCommandError(fmt.Errorf("检查未结束压测任务失败: %w", err))
	}
	if len(active) > 0 {
		return &exitError{
			code: contract.ExitError,
			msg: fmt.Sprintf("拒绝二次采集：仍有未结束的压测任务（%s）。请等待任务完成（aisuan task show <任务ID>），或先运行 `aisuan task cancel <任务ID>` 终止后再重试，避免采集到压测中途的 ECC/Xid 数据",
				formatActiveTasks(active)),
		}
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
	report, err := collector.CollectPostStressReport(rawCtx, mode)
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
	if mod := report.Modules["gpu"]; mod == nil || mod.Status != contract.ModuleOK {
		gpuStatus = contract.ModuleStatus("缺失")
		if mod != nil {
			gpuStatus = mod.Status
		}
	}

	now := currentTime(rt)
	collectedAt := now.Format("2006-01-02T15:04:05Z07:00")
	eccMeta := evaluateSecondCollectECC(report, mode, now)
	meta := secondCollectMeta{
		SchemaVersion:   secondMetaVersion,
		MachineID:       machineID(opts),
		MachineIDSource: machineIDResult(opts).Source,
		RunDir:          runDir,
		Mode:            mode,
		Mock:            opts.mock,
		GPUStatus:       gpuStatus,
		CollectedAt:     collectedAt,
		ECC:             eccMeta,
	}
	xidSnap, xerr := performSecondCollectXid(ctx, rt, runDir, xc.Source, xc)
	if xerr != nil {
		return taskCommandError(xerr)
	}
	meta.Xid = xidSnap
	metaPath := delivery.SecondCollectMetaPath(runDir)
	if err := delivery.WriteJSON(metaPath, meta); err != nil {
		return taskCommandError(fmt.Errorf("写入二次采集业务快照失败: %w", err))
	}

	// 二次采集完成表示 Z5（二次采集 + 人工复核）已开始但尚未完成：必须经 review 才能结束。
	state, lerr := loadDeliveryState(opts, rt)
	if lerr != nil {
		return taskCommandError(lerr)
	}
	detail := fmt.Sprintf("run=%s 二次采集完成：模式=%s，ECC=%s，Xid=%s", filepath.Base(runDir), mode, eccStatusLabel(eccMeta), xidSnapshotLabel(xidSnap))
	flow.MarkPhase(state, contract.PhaseReview, contract.PhaseInProgress, detail)
	if serr := saveDeliveryState(rt, state); serr != nil {
		return taskCommandError(serr)
	}

	var partialMsgs []string
	if gpuStatus != "" {
		partialMsgs = append(partialMsgs, fmt.Sprintf("gpu 模块二次采集状态为 %s，请检查原始输出", gpuStatus))
	}
	if eccMeta.Status == "failed" {
		partialMsgs = append(partialMsgs, "压测后 ECC 查询失败："+eccMeta.Error)
	}
	if xidSnap.Status == XidStatusFailed {
		partialMsgs = append(partialMsgs, "压测后 Xid 检查失败："+xidSnap.Error)
	}
	var partialErr error
	if len(partialMsgs) > 0 {
		partialErr = &exitError{code: contract.ExitPartial, msg: strings.Join(partialMsgs, "；")}
	}

	if asJSON {
		id := machineIDResult(opts)
		if err := writeJSONResult(out, secondCollectJSON{
			SchemaVersion:     jsonSchemaVersion,
			MachineID:         id.ID,
			MachineIDSource:   id.Source,
			RunDir:            runDir,
			Collect1Report:    firstPath,
			Collect2Report:    secondPath,
			SecondCollectMeta: metaPath,
			XidCheckPath:      delivery.XidCheckPath(runDir),
			Mode:              mode,
			Mock:              opts.mock,
			CollectedAt:       collectedAt,
			Rows:              rows,
			GPUStatus:         gpuStatus,
			ECC:               eccMeta,
			Xid:               xidSnap,
			Phase:             contract.PhaseReview,
			PhaseStatus:       contract.PhaseInProgress,
			NextCommand:       "aisuan review",
		}); err != nil {
			return err
		}
		return partialErr
	}
	fmt.Fprintf(out, "二次采集完成：模块=gpu，模式=%s\n", mode)
	if opts.mock {
		fmt.Fprintln(out, "提示：当前为模拟数据（仅流程验证，不进入正式报告）。")
	}
	fmt.Fprintf(out, "运行目录: %s\n", runDir)
	fmt.Fprintf(out, "二次报告: %s\n", secondPath)
	fmt.Fprintf(out, "二次采集业务快照: %s\n", metaPath)
	eccLine := fmt.Sprintf("压测后 ECC: %s（%d 张 GPU；命令 %s；采集时间 %s）", eccStatusLabel(eccMeta), eccMeta.GPUs, eccMeta.Command, eccMeta.CapturedAt)
	if eccMeta.Status == "failed" {
		eccLine += "：" + eccMeta.Error
	} else if eccMeta.Note != "" {
		eccLine += "；" + eccMeta.Note
	}
	fmt.Fprintln(out, eccLine)
	xidLine := "压测后 Xid: " + xidSnapshotLabel(xidSnap)
	if xidSnap.Source != "" {
		xidLine += fmt.Sprintf("（来源: %s；命令: %s）", xidSnap.Source, xidSnap.Command)
	}
	if xidSnap.Reason != "" {
		xidLine += "（" + xidSnap.Reason + "）"
	}
	if xidSnap.Status == XidStatusFailed {
		xidLine += "：" + xidSnap.Error
	} else if xidSnap.Status == XidStatusClean && xidSnap.FilteredCount > 0 {
		xidLine += fmt.Sprintf("（已按压测前基线过滤 %d 条历史 NVRM Xid）", xidSnap.FilteredCount)
	}
	fmt.Fprintln(out, xidLine)
	RenderGPUCompareTable(out, rows)
	return partialErr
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
		if row.Diff && isECCCompareField(row.Field) {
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

// CompareGPUModules 比较两个 GPU 模块的扁平字段值；仅 ECC 相关字段在一侧缺失或值不同时标记 Diff。
// 温度、功耗、PCIe 链路等瞬时字段仍展示前后值，但不标记差异。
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
		if isPostStressIgnoredField(k) {
			continue
		}
		fv, fok := ff[k]
		sv, sok := sf[k]
		row := GPUCompareRow{Field: k}
		if fok {
			row.First = fv
		}
		if sok {
			row.Second = sv
		}
		row.Diff = isECCCompareField(k) && (!fok || !sok || fv != sv)
		rows = append(rows, row)
	}
	return rows
}

// isECCCompareField 判断扁平字段路径是否为 ECC 相关字段（如 gpus[0].ecc_mode_current）。
func isECCCompareField(field string) bool {
	name := field
	if i := strings.LastIndex(name, "."); i >= 0 {
		name = name[i+1:]
	}
	return strings.HasPrefix(name, "ecc_")
}

// isPostStressIgnoredField 判断是否为压测后复查不需要的拓扑/NVLink 类字段。
func isPostStressIgnoredField(field string) bool {
	name := field
	if i := strings.LastIndex(name, "."); i >= 0 {
		name = name[i+1:]
	}
	switch name {
	case "nvlink_status", "nvlink_topology", "p2p_nvlink", "p2p_pcie":
		return true
	}
	return false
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
