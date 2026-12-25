package cli

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"aisuan/internal/contract"
	"aisuan/internal/delivery"
	"aisuan/internal/flow"
	"aisuan/internal/pdf"
	"aisuan/internal/report"
	"aisuan/internal/task"
)

// newReportCmd 构建 `aisuan report` 子命令：Z6 生成实测配置单、五章 PDF、证据包清单并打包。
func newReportCmd(out io.Writer, opts *rootOpts, rt *runtime) *cobra.Command {
	var runSpec string
	cmd := &cobra.Command{
		Use:   "report",
		Short: "生成正式交付报告：配置单、五章 PDF 与证据包",
		Long: "读取指定运行目录（--run，默认最近一次运行）的 collect-1/report.json（仅接受 real 模式采集报告，拒绝 mock），\n" +
			"按规则表提取实测配置单 config-sheet.json，归集异常（仅模块状态 error；missing、limited（检测受限）、unsupported、partial 与 warnings 不计入异常），\n" +
			"保留未实机验证声明至证据包，渲染五章中文 PDF（report.pdf：封面、硬件清单、压测结果、复查 GPU、异常清单），\n" +
			"写出 evidence-package.json 并打包 evidence-package.tar.gz，最后把 Z6 生成报告分区标记为已完成。\n" +
			"使用 --json 时输出结构化结果（产物路径、条目计数与状态）。",
		Example: "  aisuan report\n" +
			"  aisuan report --json\n" +
			"  aisuan report --run 2 --json",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.run = runSpec
			return runReport(out, opts, rt)
		},
	}
	cmd.Flags().StringVar(&runSpec, "run", "", "指定运行编号或运行目录绝对路径（如 2、002 或 /路径/002；默认最近一次运行）")
	return cmd
}

// reportJSON 是 `aisuan report --json` 的输出结构。
type reportJSON struct {
	SchemaVersion    string               `json:"schema_version"`
	MachineID        string               `json:"machine_id"`
	MachineIDSource  string               `json:"machine_id_source"`
	RunDir           string               `json:"run_dir"`
	Mode             contract.Mode        `json:"mode"`
	ConfigSheetPath  string               `json:"config_sheet_path"`
	PDFPath          string               `json:"pdf_path"`
	EvidencePath     string               `json:"evidence_path"`
	EvidenceArchive  string               `json:"evidence_archive"`
	ConfigSheetItems int                  `json:"config_sheet_items"`
	AnomalyCount     int                  `json:"anomaly_count"`
	UnverifiedCount  int                  `json:"unverified_count"`
	Phase            contract.Phase       `json:"phase"`
	PhaseStatus      contract.PhaseStatus `json:"phase_status"`
	NextCommand      string               `json:"next_command"`
}

// reportStressArtifacts 汇总压测计划与压测产物（plan、温度 CSV、Xid、日志摘要）。
type reportStressArtifacts struct {
	TaskID       string
	TaskDetail   string
	Tools        []pdf.StressToolInfo
	Samples      []pdf.TempSample
	Threshold    float64
	XidLines     []string
	XidSummary   string
	LogSummaries []string
	ToolReports  []pdf.StressToolReport
	XidRecords   []pdf.XidQueryRecord
}

func runReport(out io.Writer, opts *rootOpts, rt *runtime) error {
	if opts == nil {
		opts = &rootOpts{}
	}
	if rt == nil {
		rt = defaultRuntime()
	}
	root := rt.Store.Root()
	id := machineID(opts)
	runDir, err := delivery.ResolveRun(root, id, opts.run)
	if err != nil {
		if errors.Is(err, delivery.ErrNoRun) {
			return &exitError{code: contract.ExitError, msg: "未找到交付运行目录，请先运行 `aisuan collect` 或 `aisuan precheck`"}
		}
		if errors.Is(err, delivery.ErrRunNotFound) {
			return &exitError{code: contract.ExitError, msg: fmt.Sprintf("定位指定运行目录失败: %v", err)}
		}
		return &exitError{code: contract.ExitError, msg: fmt.Sprintf("定位最近运行目录失败: %v", err)}
	}
	collect1 := delivery.CollectDir(runDir, delivery.StageCollect1)
	firstPath := filepath.Join(collect1, "report.json")
	rep := &contract.Report{}
	if err := delivery.ReadJSON(firstPath, rep); err != nil {
		return &exitError{code: contract.ExitError, msg: fmt.Sprintf("未找到首次采集报告 %s，请先运行 `aisuan collect`：%v", firstPath, err)}
	}
	if rep.Mode == contract.ModeMock {
		return &exitError{
			code: contract.ExitError,
			msg:  "拒绝生成正式报告：collect-1/report.json 为模拟数据（mode=mock），mock 数据不得进入正式报告；请使用真实采集重新运行 `aisuan collect`",
		}
	}
	if rep.Mode != contract.ModeReal {
		return &exitError{
			code: contract.ExitError,
			msg:  fmt.Sprintf("拒绝生成正式报告：仅接受 real 模式采集数据（当前 mode=%q）", rep.Mode),
		}
	}

	now := time.Now()
	if rt.Now != nil {
		now = rt.Now()
	}
	sheet, err := report.BuildConfigSheet(rep, now)
	if err != nil {
		return &exitError{code: contract.ExitError, msg: fmt.Sprintf("提取实测配置单失败: %v", err)}
	}
	anomalies := report.CollectAnomalies(rep)
	unverified := report.DefaultUnverified()

	state, err := flow.LoadState(root, id)
	if err != nil {
		return &exitError{code: contract.ExitError, msg: fmt.Sprintf("加载交付状态失败: %v", err)}
	}

	var plan *delivery.StressPlan
	planPath := delivery.StressPlanPath(runDir)
	if _, statErr := os.Stat(planPath); statErr == nil {
		p, perr := delivery.ReadStressPlan(planPath)
		if perr != nil {
			return &exitError{code: contract.ExitError, msg: fmt.Sprintf("读取压测计划 %s 失败: %v", planPath, perr)}
		}
		plan = &p
	}

	stress, err := reportLoadStressWithStore(runDir, state, plan, rt.Store)
	if err != nil {
		return &exitError{code: contract.ExitError, msg: err.Error()}
	}
	afterSnapshot, secondECC, err := reportCompareRuns(runDir)
	if err != nil {
		return &exitError{code: contract.ExitError, msg: err.Error()}
	}

	input := buildReportInput(rep, state, sheet, anomalies, unverified, stress, afterSnapshot, secondECC, now)

	sheetPath := filepath.Join(runDir, "config-sheet.json")
	pdfPath := filepath.Join(runDir, "report.pdf")
	evidencePath := filepath.Join(runDir, "evidence-package.json")
	if err := delivery.WriteJSON(sheetPath, sheet); err != nil {
		return &exitError{code: contract.ExitError, msg: fmt.Sprintf("写入配置单失败: %v", err)}
	}
	if err := pdf.Render(pdfPath, input); err != nil {
		return &exitError{code: contract.ExitError, msg: fmt.Sprintf("生成 PDF 报告失败: %v", err)}
	}
	evidence := report.BuildEvidencePackage(report.EvidenceInput{
		RunDir:      runDir,
		Sheet:       sheet,
		Anomalies:   anomalies,
		Unverified:  unverified,
		PDF:         "report.pdf",
		RawLogs:     delivery.RawDirName,
		ConfigSheet: "config-sheet.json",
	})
	if err := delivery.WriteJSON(evidencePath, evidence); err != nil {
		return &exitError{code: contract.ExitError, msg: fmt.Sprintf("写入证据包清单失败: %v", err)}
	}
	archive, err := delivery.PackageEvidence(runDir)
	if err != nil {
		return &exitError{code: contract.ExitError, msg: fmt.Sprintf("打包证据包失败: %v", err)}
	}

	detail := fmt.Sprintf("配置单 %d 项，异常 %d 条，未验证声明 %d 条，证据包 %s",
		len(sheet.Items), len(anomalies), len(unverified), filepath.Base(archive))
	flow.MarkPhase(state, contract.PhaseReport, contract.PhaseDone, detail)
	if err := saveDeliveryState(rt, state); err != nil {
		return &exitError{code: contract.ExitError, msg: fmt.Sprintf("保存交付状态失败: %v", err)}
	}

	if opts.json {
		id := machineIDResult(opts)
		return writeJSONResult(out, reportJSON{
			SchemaVersion:    jsonSchemaVersion,
			MachineID:        id.ID,
			MachineIDSource:  id.Source,
			RunDir:           runDir,
			Mode:             rep.Mode,
			ConfigSheetPath:  sheetPath,
			PDFPath:          pdfPath,
			EvidencePath:     evidencePath,
			EvidenceArchive:  archive,
			ConfigSheetItems: len(sheet.Items),
			AnomalyCount:     len(anomalies),
			UnverifiedCount:  len(unverified),
			Phase:            contract.PhaseReport,
			PhaseStatus:      contract.PhaseDone,
			NextCommand:      "aisuan agent --server <url>",
		})
	}
	fmt.Fprintln(out, "正式报告已生成（仅使用 real 模式实测数据）")
	fmt.Fprintf(out, "运行目录: %s\n", runDir)
	fmt.Fprintf(out, "实测配置单: %s（%d 项）\n", sheetPath, len(sheet.Items))
	fmt.Fprintf(out, "PDF 报告: %s（五章：封面/硬件清单/压测结果/复查 GPU/异常）\n", pdfPath)
	fmt.Fprintf(out, "证据包清单: %s（异常 %d 条，未实机验证声明 %d 条，仅存证据包）\n", evidencePath, len(anomalies), len(unverified))
	fmt.Fprintf(out, "证据包归档: %s\n", archive)
	fmt.Fprintf(out, "分区状态: Z6 %s 已完成。下一步：`aisuan agent --server <url>` 上报节点心跳\n", contract.PhaseReport.Label())
	return nil
}

// buildReportInput 构造 PDF 渲染输入：展示层时间统一为中文格式、落款统一为交付实施部。
func buildReportInput(rep *contract.Report, state *contract.DeliveryState, sheet *contract.ConfigSheet, anomalies []contract.Anomaly, unverified []string, stress reportStressArtifacts, afterSnapshot pdf.HardwareSnapshot, secondECC pdf.ECCListTable, now time.Time) pdf.ReportInput {
	device := rep.Device
	device.CollectedAt = report.FormatTimeCN(rep.Device.CollectedAt)
	verdict, reason, reviewedAt := "未复核", "", ""
	if state != nil && state.Review != nil {
		verdict = state.Review.Verdict.Label()
		reason = state.Review.Reason
		reviewedAt = report.FormatTimeCN(state.Review.ReviewedAt)
	}
	return pdf.ReportInput{
		Device:            device,
		ModuleStatuses:    reportModuleStatuses(rep),
		Sheet:             sheet,
		Hardware:          buildHardwareSections(rep),
		Anomalies:         anomalies,
		Unverified:        unverified,
		Verdict:           verdict,
		Reviewer:          "交付实施部",
		ReviewReason:      reason,
		ReviewedAt:        reviewedAt,
		GeneratedAt:       report.FormatTimeCN(now.Format(time.RFC3339)),
		StressTools:       stress.Tools,
		StressToolReports: stress.ToolReports,
		StressTaskID:      stress.TaskID,
		StressTaskDetail:  stress.TaskDetail,
		TempSamples:       stress.Samples,
		TempThreshold:     stress.Threshold,
		XidLines:          stress.XidLines,
		XidSummary:        stress.XidSummary,
		LogSummaries:      stress.LogSummaries,
		AfterSnapshot:     afterSnapshot,
		SecondECC:         secondECC,
		XidQueryRecords:   stress.XidRecords,
	}
}

// reportModuleStatuses 从采集报告提取模块状态映射，供 PDF 硬件清单章使用。
func reportModuleStatuses(rep *contract.Report) map[string]contract.ModuleStatus {
	out := make(map[string]contract.ModuleStatus)
	if rep == nil {
		return out
	}
	for name, mod := range rep.Modules {
		if mod == nil {
			continue
		}
		out[name] = mod.Status
	}
	return out
}

// reportLoadStress 汇总 stress-plan.json、温度采样 CSV 与 Xid 文件，构建压测章节输入。
// 兼容旧调用方：任务日志/摘要使用默认任务存储读取；正式流程使用 reportLoadStressWithStore(rt.Store)。
func reportLoadStress(runDir string, state *contract.DeliveryState, plan *delivery.StressPlan) (reportStressArtifacts, error) {
	return reportLoadStressWithStore(runDir, state, plan, task.DefaultStore())
}

func reportLoadStressWithStore(runDir string, state *contract.DeliveryState, plan *delivery.StressPlan, store *task.Store) (reportStressArtifacts, error) {
	if store == nil {
		store = task.DefaultStore()
	}
	var art reportStressArtifacts
	art.Threshold = 85
	art.TaskDetail = "尚未执行压测任务"
	if plan != nil {
		if plan.TempGuard.MaxCelsius > 0 {
			art.Threshold = float64(plan.TempGuard.MaxCelsius)
		}
		for _, tool := range plan.Profile.Tools {
			params := "默认参数"
			if len(tool.Args) > 0 {
				params = "参数 " + strings.Join(tool.Args, " ")
			}
			art.Tools = append(art.Tools, pdf.StressToolInfo{Name: tool.Name, DurationSec: tool.Duration, Params: params})
		}
		summary := fmt.Sprintf("压测预设: %s", plan.Profile.Name)
		if len(plan.Profile.Tools) > 0 {
			names := make([]string, 0, len(plan.Profile.Tools))
			for _, tool := range plan.Profile.Tools {
				names = append(names, tool.Name)
			}
			summary += "；工具: " + strings.Join(names, ", ")
		}
		art.LogSummaries = append(art.LogSummaries, summary)
	}

	if state != nil {
		if rec, ok := state.Phases[contract.PhaseStress]; ok {
			if rec.TaskID != "" {
				art.TaskID = rec.TaskID
				detail := strings.TrimSpace(rec.Detail)
				// 旧版本会把任务 ID 写进分区详情；正文不允许出现任务 ID，
				// 检测到旧格式（含 "task-" 前缀）时改用干净描述（原始记录仍完整保留在证据包）。
				if strings.Contains(detail, "task-") {
					if plan != nil && plan.Profile.Name != "" {
						detail = "计划 " + plan.Profile.Name + "；压测执行记录详见证据包"
					} else {
						detail = "压测任务已记录（详见证据包）"
					}
				}
				if detail == "" {
					detail = "压测任务已记录（详见证据包）"
				}
				art.TaskDetail = detail
			}
		}
	}

	stressDir := delivery.StressDir(runDir)
	tempPath := ""
	if art.TaskID != "" {
		p := delivery.TempCSVPath(runDir, art.TaskID)
		if _, err := os.Stat(p); err == nil {
			tempPath = p
		}
	}
	if tempPath == "" {
		if p, ok := reportLatestFile(stressDir, "temp-", ".csv"); ok {
			tempPath = p
			if art.TaskID == "" {
				art.TaskID = reportTaskIDFromName(filepath.Base(p), "temp-", ".csv")
			}
		}
	}
	if tempPath != "" {
		samples, err := reportReadTempCSV(tempPath)
		if err != nil {
			return art, fmt.Errorf("读取温度采样 CSV %s 失败: %w", tempPath, err)
		}
		art.Samples = samples
		art.LogSummaries = append(art.LogSummaries,
			fmt.Sprintf("温度/功耗采样 %d 条（原始 CSV 归档于证据包）", len(samples)))
	} else {
		art.LogSummaries = append(art.LogSummaries, "未找到温度采样 CSV（压测可能尚未执行）")
	}

	xidPath := ""
	if art.TaskID != "" {
		p := delivery.XidPath(runDir, art.TaskID)
		if _, err := os.Stat(p); err == nil {
			xidPath = p
		}
	}
	if xidPath == "" {
		if p, ok := reportLatestFile(stressDir, "xid-", ".txt"); ok {
			xidPath = p
			if art.TaskID == "" {
				art.TaskID = reportTaskIDFromName(filepath.Base(p), "xid-", ".txt")
			}
		}
	}
	if xidPath != "" {
		lines, count, summary, err := reportXidFileSummary(xidPath)
		if err != nil {
			return art, fmt.Errorf("读取 Xid 记录 %s 失败: %w", xidPath, err)
		}
		art.XidLines = lines
		art.XidSummary = summary
		if strings.HasPrefix(summary, "Xid 检查失败") {
			art.LogSummaries = append(art.LogSummaries, "NVRM Xid 检查失败（dmesg 采集失败，原始记录归档于证据包）")
		} else {
			art.LogSummaries = append(art.LogSummaries, fmt.Sprintf("NVRM Xid 记录 %d 条（原始记录归档于证据包）", count))
		}
	} else {
		art.XidSummary = "未检查：未找到任务级 Xid 记录文件（压测可能尚未执行）；不能判定为无异常。"
		art.LogSummaries = append(art.LogSummaries, "未找到任务级 Xid 记录文件（未检查）")
	}
	if plan != nil && len(plan.Profile.Tools) > 0 {
		reports, err := reportBuildStressToolReports(runDir, plan, state, store, art.TaskID, art.Threshold)
		if err != nil {
			return art, err
		}
		art.ToolReports = reports
	}
	xidRecords, err := reportBuildXidRecords(runDir, plan, store)
	if err != nil {
		return art, err
	}
	art.XidRecords = xidRecords
	return art, nil
}

// reportReadTempCSV 解析 A6 生成的温度/功耗采样 CSV（timestamp,gpu,temp_c,power_w）。
func reportReadTempCSV(path string) ([]pdf.TempSample, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	var samples []pdf.TempSample
	row := 0
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		row++
		if row == 1 {
			continue // 表头
		}
		if len(rec) < 3 {
			continue
		}
		gpu, gerr := strconv.Atoi(strings.TrimSpace(rec[1]))
		if gerr != nil {
			continue
		}
		s := pdf.TempSample{Timestamp: strings.TrimSpace(rec[0]), GPU: gpu}
		if v, perr := strconv.ParseFloat(strings.TrimSpace(rec[2]), 64); perr == nil && !isNaNOrInf(v) {
			s.TempC = v
			s.HasTemp = true
		}
		if len(rec) >= 4 {
			if p, perr := strconv.ParseFloat(strings.TrimSpace(rec[3]), 64); perr == nil && !isNaNOrInf(p) {
				s.PowerW = p
			}
		}
		samples = append(samples, s)
	}
	return samples, nil
}

func isNaNOrInf(v float64) bool {
	return v != v || v > 1e308 || v < -1e308
}

// reportReadXidFile 解析 A6 生成的 Xid 摘要文件，返回 NVRM Xid 行与条数。
func reportReadXidFile(path string) ([]string, int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, err
	}
	var lines []string
	count := -1
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			if idx := strings.Index(line, "NVRM Xid 条数:"); idx >= 0 {
				numText := strings.TrimSpace(line[idx+len("NVRM Xid 条数:"):])
				if n, perr := strconv.Atoi(numText); perr == nil {
					count = n
				}
			}
			continue
		}
		if strings.Contains(line, "未发现 NVRM Xid") || strings.Contains(line, "dmesg 采集失败") {
			continue
		}
		lines = append(lines, line)
	}
	if count < 0 {
		count = len(lines)
	}
	return lines, count, nil
}

// reportLatestFile 在目录中按文件名排序取最后一个匹配 prefix/suffix 的普通文件。
func reportLatestFile(dir, prefix, suffix string) (string, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, prefix) && strings.HasSuffix(name, suffix) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return "", false
	}
	sort.Strings(names)
	return filepath.Join(dir, names[len(names)-1]), true
}

// reportTaskIDFromName 从 temp-<taskid>.csv / xid-<taskid>.txt 文件名提取任务 ID。
func reportTaskIDFromName(name, prefix, suffix string) string {
	id := strings.TrimPrefix(name, prefix)
	id = strings.TrimSuffix(id, suffix)
	return id
}

const (
	gpuSnapshotTitleAfter = "表 4-1 复查 GPU 硬件快照（二次采集 collect-2）"
)

// gpuSnapshotHeaders 是第四章 GPU 复查硬件快照表的中文展示字段。
var gpuSnapshotHeaders = []string{
	"GPU",
	"总线地址",
	"型号",
	"架构",
	"显存",
	"序列号",
	"PCIe 链路",
	"温度 摄氏度",
	"功耗",
	"功耗上限",
	"VBIOS 版本",
}

// reportCompareRuns 为第四章“复查 GPU”构建二次采集（collect-2）的 GPU 硬件快照表
// 与二次采集 ECC 查询列表。二次采集缺失、为 mock 或非 real 模式时不生成快照与列表，
// 仅返回说明文字，不阻断报告。
func reportCompareRuns(runDir string) (pdf.HardwareSnapshot, pdf.ECCListTable, error) {
	after := pdf.HardwareSnapshot{Title: gpuSnapshotTitleAfter}
	secondPath := filepath.Join(delivery.CollectDir(runDir, delivery.StageCollect2), "report.json")
	if _, err := os.Stat(secondPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			after.Note = "未找到 collect-2/report.json（尚未执行二次采集），暂无法展示复查 GPU 硬件快照。"
			ecc := reportBuildSecondECCList(nil, "未找到 collect-2/report.json（尚未执行二次采集），二次采集 ECC 数据不可用。")
			return after, ecc, nil
		}
		return pdf.HardwareSnapshot{}, pdf.ECCListTable{}, fmt.Errorf("检查二次采集报告失败: %w", err)
	}
	second := &contract.Report{}
	if err := delivery.ReadJSON(secondPath, second); err != nil {
		return pdf.HardwareSnapshot{}, pdf.ECCListTable{}, fmt.Errorf("读取二次采集报告失败: %w", err)
	}
	if second.Mode == contract.ModeMock {
		after.Note = "collect-2 为模拟数据（mode=mock），已忽略，不纳入正式报告，不展示复查 GPU 硬件快照。"
		ecc := reportBuildSecondECCList(nil, "collect-2 为模拟数据（mode=mock），二次采集 ECC 数据不纳入正式报告。")
		return after, ecc, nil
	}
	if second.Mode != contract.ModeReal {
		after.Note = fmt.Sprintf("collect-2 模式为 %q，非 real，已忽略，不展示复查 GPU 硬件快照。", second.Mode)
		ecc := reportBuildSecondECCList(nil, fmt.Sprintf("collect-2 模式为 %q，非 real，二次采集 ECC 数据已忽略。", second.Mode))
		return after, ecc, nil
	}
	after = reportGPUSnapshot(second, gpuSnapshotTitleAfter)
	ecc := reportBuildSecondECCList(second, "")
	if meta, err := readSecondCollectMeta(runDir); err == nil && meta != nil {
		ecc = applySecondCollectMetaToECC(meta, ecc)
	}
	return after, ecc, nil
}

// applySecondCollectMetaToECC 让二次采集 ECC 表体现 second-collect 业务快照中的
// 采集时间与失败状态；快照记录采集失败时以失败说明替代数值列表，避免误导。
func applySecondCollectMetaToECC(meta *secondCollectMeta, ecc pdf.ECCListTable) pdf.ECCListTable {
	if meta == nil {
		return ecc
	}
	if meta.ECC.Status == "failed" {
		reason := strings.TrimSpace(meta.ECC.Error)
		if reason == "" {
			reason = "未知错误"
		}
		return reportBuildSecondECCList(nil, "压测后 ECC 查询失败："+reason)
	}
	if ecc.Note != "" && ecc.Title != "" {
		ecc.Note += fmt.Sprintf(" 二次采集快照：%s；ECC 状态：%s（采集时间 %s）。", meta.CollectedAt, eccStatusLabel(meta.ECC), meta.ECC.CapturedAt)
		if strings.TrimSpace(meta.ECC.Note) != "" {
			ecc.Note += strings.TrimSpace(meta.ECC.Note) + "。"
		}
	}
	return ecc
}

const (
	secondECCListTitle    = "表 4-2 二次采集 ECC 查询列表（collect-2，nvidia-smi -q -d ECC）"
	secondECCListBaseNote = "ECC 查询列表取自 collect-2/report.json 的 GPU 采集记录，与 CLI `aisuan gpu ecc` 展示一致：每行一个 ECC 参数（保留分组与缩进层级），每列一张 GPU；设备返回的 N/A、Not Supported 等原值照实展示，未采集到显示“-”。"
)

// reportBuildSecondECCList 构建第四章的二次采集 ECC 查询列表（按 CLI 的 ECC
// 查询列表格式展示，而不是仅列前后对比值）。second 为 nil 或 unavailableNote
// 非空时返回带明确说明的空表，不 panic、不阻断报告。
func reportBuildSecondECCList(second *contract.Report, unavailableNote string) pdf.ECCListTable {
	table := pdf.ECCListTable{Title: secondECCListTitle}
	if strings.TrimSpace(unavailableNote) != "" {
		table.Note = "二次采集 ECC 数据不可用：" + strings.TrimSpace(unavailableNote)
		return table
	}
	gpus := reportGPUECCData(second)
	if len(gpus) == 0 {
		table.Note = "二次采集报告中未包含 GPU 采集记录，无法列出 ECC 查询列表。"
		return table
	}
	headers, rows := eccListTableRows(gpus)
	table.Headers = headers
	table.Rows = rows
	table.Note = secondECCListBaseNote
	return table
}

func reportGPUECCData(rep *contract.Report) []contract.Record {
	if rep == nil {
		return nil
	}
	mod := rep.Modules["gpu"]
	if mod == nil {
		return nil
	}
	return dataRecordSlice(hardwareNormalizeData(mod.Data), "gpus")
}

// reportGPUSnapshot 从采集报告整理一张 GPU 硬件快照表：每张 GPU 一行、中文字段一列。
func reportGPUSnapshot(rep *contract.Report, title string) pdf.HardwareSnapshot {
	snap := pdf.HardwareSnapshot{Title: title}
	if rep == nil {
		snap.Note = "未提供采集报告，无法展示 GPU 硬件快照。"
		return snap
	}
	mod := rep.Modules["gpu"]
	if mod == nil {
		snap.Note = "本次采集未返回 GPU 模块数据。"
		return snap
	}
	gpus := dataRecordSlice(hardwareNormalizeData(mod.Data), "gpus")
	if len(gpus) == 0 {
		if mod.Status != "" && mod.Status != contract.ModuleOK {
			snap.Note = fmt.Sprintf("GPU 模块状态为 %s（%s），未采集到可用硬件数据。", mod.Status.Label(), mod.Status)
		} else {
			snap.Note = "本次采集未包含 GPU 硬件数据。"
		}
		return snap
	}
	snap.Headers = append([]string(nil), gpuSnapshotHeaders...)
	snap.Rows = make([][]string, 0, len(gpus))
	for _, g := range gpus {
		snap.Rows = append(snap.Rows, []string{
			reportSnapshotCell(recordCell(g, "index")),
			reportSnapshotCell(shortPCIBusID(recordCell(g, "pci_bus_id"))),
			reportSnapshotCell(recordCell(g, "model")),
			reportSnapshotCell(recordCell(g, "architecture")),
			reportSnapshotCell(recordCell(g, "memory")),
			reportSnapshotCell(recordCell(g, "serial")),
			reportSnapshotCell(pcieLinkCell(g, "pcie_gen_current", "pcie_link_width_current")),
			reportSnapshotCell(reportSnapshotTemperature(g)),
			reportSnapshotCell(recordUnitCell(g, "power")),
			reportSnapshotCell(recordUnitCell(g, "current_power_limit")),
			reportSnapshotCell(recordCell(g, "vbios_version")),
		})
	}
	return snap
}

// reportSnapshotCell 清理快照单元格展示值：去 ANSI/多余空白，无有效实测值时统一显示 "-"。
func reportSnapshotCell(s string) string {
	s = strings.TrimSpace(stripANSI(s))
	if s == "" {
		return "-"
	}
	switch strings.ToLower(s) {
	case "n/a", "na", "[n/a]", "-", "unsupported", "(unsupported)", "(unknown)", "(missing)", "(error)", "(no_device)", "（无可信值）":
		return "-"
	}
	return strings.Join(strings.Fields(s), " ")
}

// reportSnapshotTemperature 返回不带单位的温度值；单位统一体现在表头“温度 摄氏度”中。
func reportSnapshotTemperature(g contract.Record) string {
	s := strings.TrimSpace(recordUnitCell(g, "temperature"))
	if s == "" || s == "-" {
		return "-"
	}
	for _, suffix := range []string{"°C", "℃", " C"} {
		if strings.HasSuffix(s, suffix) {
			return strings.TrimSpace(strings.TrimSuffix(s, suffix))
		}
	}
	return s
}
