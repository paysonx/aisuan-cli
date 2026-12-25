package gfserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gogf/gf/v2/net/ghttp"

	"aisuan/internal/contract"
	"aisuan/internal/delivery"
	"aisuan/internal/server"
)

const (
	// syncStepTimeout 是同步流程步骤（precheck/collect/second-collect/report）的长超时。
	syncStepTimeout = 2 * time.Hour
	// launchTimeout 是启动压测（--detach）的短超时。
	launchTimeout = 2 * time.Minute
	// stressSyncTimeout 是回退为同步执行压测计划（--plan）时的长超时。
	stressSyncTimeout = 48 * time.Hour
	// defaultStressPreset 是未指定 preset 时使用的内置档位。
	defaultStressPreset = "burn-30m"
	// stepDetailMaxBytes 限制步骤 detail 长度。
	stepDetailMaxBytes = 500
)

// deliverySteps 是交付流程的五步（展示顺序）：压测计划与压力测试合并为 GPU 压测。
var deliverySteps = []server.DeliveryStep{
	server.StepPrecheck,
	server.StepCollect,
	server.StepStress,
	server.StepSecondCollect,
	server.StepReview,
}

// mergeLegacySteps 合并历史六步记录：旧 stress-plan 与 stress 合并为单个 stress 状态。
// 优先保留已写过的 stress 记录；仅存在 stress-plan 时映射为 stress。
func mergeLegacySteps(states []server.DeliveryStepState) []server.DeliveryStepState {
	out := make([]server.DeliveryStepState, 0, len(states))
	stressIdx := -1
	legacyPlanIdx := -1
	for _, st := range states {
		switch st.Step {
		case server.StepStressPlan:
			if legacyPlanIdx < 0 {
				legacyPlanIdx = len(out)
				legacy := st
				legacy.Step = server.StepStress
				out = append(out, legacy)
			}
			continue
		case server.StepStress:
			stressIdx = len(out)
		}
		out = append(out, st)
	}
	if stressIdx < 0 || legacyPlanIdx < 0 || stressIdx == legacyPlanIdx {
		return out
	}
	// 旧 stress-plan 与 stress 都存在：保留 stress 记录，丢弃映射的 legacy 项。
	merged := out[:0]
	for i, st := range out {
		if i == legacyPlanIdx {
			continue
		}
		merged = append(merged, st)
	}
	return merged
}

// stepForRunParam 把 POST /nodes/:id/steps/:step/run 的步骤参数映射为任务类型与交付步骤。
// stress-plan 作为旧前端别名仍映射到合并后的 stress 步骤。
func stepForRunParam(raw string) (kind string, step server.DeliveryStep, hasStep bool, ok bool) {
	switch strings.TrimSpace(raw) {
	case "precheck":
		return "precheck", server.StepPrecheck, true, true
	case "collect":
		return "collect", server.StepCollect, true, true
	case "stress", "stress-plan":
		return "stress", server.StepStress, true, true
	case "second-collect":
		return "second-collect", server.StepSecondCollect, true, true
	case "report":
		return "report", "", false, true
	default:
		return "", "", false, false
	}
}

// sshTarget 根据节点与凭据构造 SSH 目标（沿用既有执行记录重跑的选择规则）。
func sshTarget(node server.Node, creds server.Credentials) server.Target {
	host := ""
	for _, ip := range node.IPs {
		if ip = strings.TrimSpace(ip); ip != "" {
			host = ip
			break
		}
	}
	if host == "" {
		host = node.Hostname
	}
	return server.Target{
		MachineID:   node.MachineID,
		Host:        host,
		Port:        22,
		Username:    creds.Username,
		Credentials: creds,
	}
}

func (s *Server) dialTaskConn(ctx context.Context, node server.Node, creds server.Credentials) (server.SSHConn, error) {
	return s.dialer.Dial(ctx, sshTarget(node, creds))
}

// truncateText 保留头部并截断到 max 字节（按 UTF-8 边界）。
func truncateText(text string, max int) string {
	if max <= 0 || len(text) <= max {
		return text
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + "…"
}

// truncateTail 保留尾部并截断到 max 字节（按 UTF-8 边界），用于任务日志。
func truncateTail(text string, max int) string {
	if max <= 0 || len(text) <= max {
		return text
	}
	start := len(text) - max
	for start < len(text) && !utf8.RuneStart(text[start]) {
		start++
	}
	return "…(截断)…\n" + text[start:]
}

// combinedOutput 合并 stdout/stderr 作为任务 log 字段内容（保留完整输出，不再截断）。
func combinedOutput(stdout, stderr string) string {
	out := strings.TrimSpace(stdout)
	errOut := strings.TrimSpace(stderr)
	if errOut != "" {
		if out != "" {
			out += "\n"
		}
		out += errOut
	}
	return out
}

// setStep 写入步骤状态；startedAt 为空时保留已有开始时间。
func (s *Server) setStep(machineID string, step server.DeliveryStep, status server.StepStatus, detail string, startedAt *time.Time) {
	detail = truncateText(detail, stepDetailMaxBytes)
	if err := s.store.UpsertStep(server.DeliveryStepState{
		MachineID: machineID,
		Step:      step,
		Status:    status,
		Detail:    detail,
		StartedAt: startedAt,
	}); err != nil {
		s.logf("error", "delivery", "更新步骤状态失败（%s %s）：%v", machineID, step, err)
	}
}

// sanitizeMachineID 复刻 delivery.sanitizeID：保留字母数字 . - _，其余替换为 _。
func sanitizeMachineID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return "unknown"
	}
	var b strings.Builder
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), ".")
	if out == "" {
		return "unknown"
	}
	return out
}

// ---- 步骤列表 ----

// handleListSteps 处理 GET /api/v1/nodes/:id/steps：返回五步状态，缺步按 pending 补齐。
func (s *Server) handleListSteps(r *ghttp.Request) {
	machineID := r.Get("id").String()
	if _, err := s.store.GetNode(machineID); err != nil {
		if errors.Is(err, server.ErrNotFound) {
			writeErr(r, http.StatusNotFound, "节点不存在")
			return
		}
		writeErr(r, http.StatusInternalServerError, "查询节点失败："+err.Error())
		return
	}
	states, err := s.store.ListSteps(machineID)
	if err != nil {
		writeErr(r, http.StatusInternalServerError, "查询交付步骤失败："+err.Error())
		return
	}
	byStep := make(map[server.DeliveryStep]server.DeliveryStepState, len(states))
	for _, st := range mergeLegacySteps(states) {
		byStep[st.Step] = st
	}
	now := s.now().UTC()
	out := make([]server.DeliveryStepState, 0, len(deliverySteps))
	for _, step := range deliverySteps {
		if st, ok := byStep[step]; ok {
			out = append(out, st)
			continue
		}
		out = append(out, server.DeliveryStepState{
			MachineID: machineID,
			Step:      step,
			Status:    server.StepPending,
			UpdatedAt: now,
		})
	}
	writeJSON(r, http.StatusOK, map[string]any{"steps": out})
}

// ---- 采集报告查询 ----

// handleCollectReport 处理 GET /api/v1/nodes/:id/report?step=collect（仅 admin/operator）：
// 读取 delivery_reports 中保存的完整采集报告，并附上各已知模块的字段 schema。
func (s *Server) handleCollectReport(r *ghttp.Request) {
	machineID := r.Get("id").String()
	step := strings.TrimSpace(r.Get("step").String())
	if step == "" {
		step = "collect"
	}
	if step != "collect" {
		writeErr(r, http.StatusBadRequest, "不支持的报告步骤："+step+"（仅支持 collect）")
		return
	}
	if _, err := s.store.GetNode(machineID); err != nil {
		if errors.Is(err, server.ErrNotFound) {
			writeErr(r, http.StatusNotFound, "节点不存在")
			return
		}
		writeErr(r, http.StatusInternalServerError, "查询节点失败："+err.Error())
		return
	}
	reportJSON, err := s.store.GetDeliveryReport(machineID, step)
	if errors.Is(err, server.ErrNotFound) {
		writeErr(r, http.StatusNotFound, "该节点尚无 collect 报告")
		return
	}
	if err != nil {
		writeErr(r, http.StatusInternalServerError, "查询采集报告失败："+err.Error())
		return
	}
	var report contract.Report
	if err := json.Unmarshal([]byte(reportJSON), &report); err != nil {
		writeErr(r, http.StatusInternalServerError, "报告解析失败："+err.Error())
		return
	}
	keys := make([]string, 0, len(report.Modules))
	for key := range report.Modules {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	schema := make(map[string][]contract.ModuleField, len(keys))
	for _, key := range keys {
		if fields, ok := contract.ModuleSchema(key); ok {
			schema[key] = fields
		}
	}
	writeJSON(r, http.StatusOK, map[string]any{"report": report, "schema": schema})
}

// ---- 执行流程步骤 ----

type runStepRequest struct {
	Preset  string   `json:"preset"`
	Modules []string `json:"modules"`
}

// handleRunStep 处理 POST /api/v1/nodes/:id/steps/:step/run（仅 admin/operator）。
// 创建后台任务并立即返回 {task}；远端执行由 goroutine 异步完成。
func (s *Server) handleRunStep(r *ghttp.Request) {
	machineID := r.Get("id").String()
	rawStep := r.Get("step").String()
	kind, step, hasStep, ok := stepForRunParam(rawStep)
	if !ok {
		writeErr(r, http.StatusBadRequest, "不支持的流程步骤："+rawStep+"（仅支持 precheck、collect、stress、second-collect、report）")
		return
	}
	node, err := s.store.GetNode(machineID)
	if errors.Is(err, server.ErrNotFound) {
		writeErr(r, http.StatusNotFound, "节点不存在")
		return
	}
	if err != nil {
		writeErr(r, http.StatusInternalServerError, "查询节点失败："+err.Error())
		return
	}
	creds, err := s.store.GetCredentials(machineID)
	if errors.Is(err, server.ErrNotFound) {
		writeErr(r, http.StatusBadRequest, "该节点尚未登记 SSH 凭据，无法执行流程步骤")
		return
	}
	if err != nil {
		writeErr(r, http.StatusInternalServerError, "查询凭据失败："+err.Error())
		return
	}
	var req runStepRequest
	if err := decodeJSON(r, &req); err != nil && !errors.Is(err, errEmptyBody) {
		writeErr(r, http.StatusBadRequest, "JSON 解析失败："+err.Error())
		return
	}

	active, err := s.store.HasActiveTask(machineID, kind)
	if err != nil {
		writeErr(r, http.StatusInternalServerError, "查询进行中任务失败："+err.Error())
		return
	}
	if active {
		writeErr(r, http.StatusConflict, "该节点已有进行中的同类型任务")
		return
	}

	var (
		cmd        string
		presetName string
		profile    contract.StressProfile
	)
	if kind == "stress" {
		presetName = strings.TrimSpace(req.Preset)
		if presetName == "" {
			presetName = defaultStressPreset
		}
		preset, perr := s.store.GetPreset(presetName)
		if errors.Is(perr, server.ErrNotFound) {
			writeErr(r, http.StatusNotFound, "压测档位不存在："+presetName)
			return
		}
		if perr != nil {
			writeErr(r, http.StatusInternalServerError, "查询压测档位失败："+perr.Error())
			return
		}
		profile = preset.Profile
	} else {
		switch kind {
		case "precheck":
			cmd = precheckCommand()
		case "collect":
			if len(req.Modules) > 0 {
				moduleCmd, cerr := collectCommandModules(req.Modules)
				if cerr != nil {
					writeErr(r, http.StatusBadRequest, "采集模块校验失败："+cerr.Error())
					return
				}
				cmd = moduleCmd
			} else {
				cmd = collectCommand()
			}
		case "second-collect":
			cmd = secondCollectCommand()
		case "report":
			cmd = reportCommand()
		}
	}

	task, err := s.store.CreateTask(server.Task{
		MachineID: machineID,
		Kind:      kind,
		Status:    server.TaskRunning,
	})
	if err != nil {
		writeErr(r, http.StatusInternalServerError, "创建后台任务失败："+err.Error())
		return
	}
	auditDetail := "步骤=" + kind + " 任务=#" + itoa64(task.ID)
	if kind == "stress" {
		auditDetail += " 档位=" + presetName
	}
	s.audit(r, "step.run", machineID, machineID, auditDetail, "success")
	s.logf("info", "delivery", "下发流程步骤：%s %s（任务 #%d）", machineID, kind, task.ID)

	ctx, cancel := context.WithCancel(context.Background())
	s.registerCancel(task.ID, cancel)
	taskCopy := task
	if kind == "stress" {
		go func() {
			defer cancel()
			s.runStressTask(ctx, taskCopy, node, creds, presetName, profile)
		}()
	} else {
		go func() {
			defer cancel()
			s.runSyncCommandTask(ctx, taskCopy, node, creds, cmd, step, hasStep, req.Modules)
		}()
	}
	writeJSON(r, http.StatusOK, map[string]any{"task": task})
}

// markTaskCanceled 把任务与被取消的步骤标记为取消/失败。
func (s *Server) markTaskCanceled(task server.Task, step server.DeliveryStep, hasStep bool) {
	s.updateTask(task.ID, server.TaskCanceled, "", "任务已取消")
	if hasStep {
		s.setStep(task.MachineID, step, server.StepFailed, "任务已取消", nil)
	}
	s.logf("warning", "tasks", "任务 #%d（%s %s）已取消", task.ID, task.Kind, task.MachineID)
}

// runSyncCommandTask 在新连接上同步执行一条白名单命令（长超时），并更新任务与步骤状态。
func (s *Server) runSyncCommandTask(parent context.Context, task server.Task, node server.Node, creds server.Credentials, cmd string, step server.DeliveryStep, hasStep bool, modules []string) {
	defer s.unregisterCancel(task.ID)
	started := s.now().UTC()
	if hasStep {
		s.setStep(task.MachineID, step, server.StepRunning, "执行中："+cmd, &started)
	}
	s.logf("info", "tasks", "开始任务 #%d（%s %s）：%s", task.ID, task.Kind, task.MachineID, cmd)

	fail := func(detail, logText string) {
		s.updateTaskWithResult(task.ID, server.TaskFailed, "", logText, genericTaskResult(task.Kind, server.TaskFailed, detail))
		if hasStep {
			s.setStep(task.MachineID, step, server.StepFailed, detail, nil)
		}
		s.logf("error", "tasks", "任务 #%d（%s %s）失败：%s", task.ID, task.Kind, task.MachineID, detail)
	}

	ctx, cancel := context.WithTimeout(parent, syncStepTimeout)
	defer cancel()
	conn, err := s.dialer.Dial(ctx, sshTarget(node, creds))
	if err != nil {
		if parent.Err() != nil {
			s.markTaskCanceled(task, step, hasStep)
			return
		}
		detail := "连接节点失败：" + err.Error()
		if errors.Is(err, context.DeadlineExceeded) {
			detail = "连接节点超时"
		}
		fail(detail, detail)
		return
	}
	defer conn.Close()

	res, execErr := conn.Exec(ctx, cmd)
	if parent.Err() != nil {
		s.markTaskCanceled(task, step, hasStep)
		return
	}
	output := combinedOutput(res.Stdout, res.Stderr)
	if execErr != nil {
		detail := "执行失败：" + execErr.Error()
		if errors.Is(execErr, context.DeadlineExceeded) || errors.Is(execErr, server.ErrExecTimeout) {
			detail = "执行超时"
		}
		logText := output
		if logText == "" {
			logText = detail
		} else {
			logText = truncateTail(logText+"\n"+detail, maxTaskLogBytes)
		}
		fail(detail, logText)
		return
	}
	if task.Kind == "collect" && len(modules) > 0 && (res.ExitCode == 0 || isPartialExit(res.ExitCode)) {
		// 仅重试异常模块：把本次结果合并进旧报告，保留未重试模块的成功结果。
		newReport, perr := parseCollectReport(res.Stdout)
		if perr != nil {
			fail("采集报告解析失败："+perr.Error(), output)
			return
		}
		var oldReport *contract.Report
		oldJSON, gerr := s.store.GetDeliveryReport(task.MachineID, string(step))
		if gerr != nil && !errors.Is(gerr, server.ErrNotFound) {
			fail("读取历史采集报告失败："+gerr.Error(), output)
			return
		}
		if gerr == nil {
			oldReport, perr = parseCollectReport(oldJSON)
			if perr != nil {
				fail("历史采集报告解析失败："+perr.Error(), output)
				return
			}
		}
		merged := mergeReports(oldReport, newReport, modules)
		mergedJSON, merr := json.Marshal(merged)
		if merr != nil {
			fail("合并采集报告失败："+merr.Error(), output)
			return
		}
		if err := s.store.SaveDeliveryReport(task.MachineID, string(step), string(mergedJSON)); err != nil {
			s.logf("error", "delivery", "保存采集报告失败（%s）：%v", task.MachineID, err)
		}
		logText := output
		if logText == "" {
			logText = "退出码 0"
		}
		if summary := collectPartialSummary(merged); len(summary) > 0 {
			detail := "部分成功：异常模块 " + strings.Join(summary, "、")
			s.updateTaskWithResult(task.ID, server.TaskPartialSuccess, "", logText, buildTaskResult(task.Kind, server.TaskPartialSuccess, detail, string(mergedJSON), res.Stderr))
			if hasStep {
				s.setStep(task.MachineID, step, server.StepPartialSuccess, detail, nil)
			}
			s.logf("warning", "tasks", "任务 #%d（%s %s）部分成功：%s", task.ID, task.Kind, task.MachineID, detail)
			return
		}
		s.updateTaskWithResult(task.ID, server.TaskSuccess, "", logText, buildTaskResult(task.Kind, server.TaskSuccess, "命令完成（退出码 0）", string(mergedJSON), res.Stderr))
		if hasStep {
			s.setStep(task.MachineID, step, server.StepSuccess, "命令完成（退出码 0）", nil)
		}
		s.logf("success", "tasks", "任务 #%d（%s %s）完成", task.ID, task.Kind, task.MachineID)
		return
	}
	if isPartialOutcome(task.Kind, res.ExitCode) {
		// collect/second-collect 退出码 2 表示存在异常模块：标记 partial_success；
		// 报告解析必须使用干净的 res.Stdout（output 已被合并与截断）。
		report, perr := parseCollectReport(res.Stdout)
		if perr != nil {
			fail("采集报告解析失败："+perr.Error(), output)
			return
		}
		detail := "部分成功（退出码 2）"
		if summary := collectPartialSummary(report); len(summary) > 0 {
			detail = "部分成功：异常模块 " + strings.Join(summary, "、")
		}
		if task.Kind == "collect" {
			if err := s.store.SaveDeliveryReport(task.MachineID, string(step), strings.TrimSpace(res.Stdout)); err != nil {
				s.logf("error", "delivery", "保存采集报告失败（%s）：%v", task.MachineID, err)
			}
		}
		s.updateTaskWithResult(task.ID, server.TaskPartialSuccess, "", output, buildTaskResult(task.Kind, server.TaskPartialSuccess, detail, res.Stdout, res.Stderr))
		if hasStep {
			s.setStep(task.MachineID, step, server.StepPartialSuccess, detail, nil)
		}
		s.logf("warning", "tasks", "任务 #%d（%s %s）部分成功：%s", task.ID, task.Kind, task.MachineID, detail)
		return
	}
	if res.ExitCode != 0 {
		detail := "执行失败（退出码 " + itoa(res.ExitCode) + "）"
		logText := output
		if logText == "" {
			logText = "退出码 " + itoa(res.ExitCode)
		}
		fail(detail, logText)
		return
	}
	logText := output
	if logText == "" {
		logText = "退出码 0"
	}
	if task.Kind == "collect" && len(modules) == 0 {
		// 完整采集（无 --modules 过滤）退出码 0：与部分成功分支一致落盘报告；
		// 解析或保存失败只记录日志，不回退任务成功状态。
		if _, perr := parseCollectReport(res.Stdout); perr != nil {
			s.logf("warning", "delivery", "采集报告解析失败，未保存报告（%s）：%v", task.MachineID, perr)
		} else if err := s.store.SaveDeliveryReport(task.MachineID, string(step), strings.TrimSpace(res.Stdout)); err != nil {
			s.logf("error", "delivery", "保存采集报告失败（%s）：%v", task.MachineID, err)
		}
	}
	if task.Kind == "report" {
		// 验收报告 PDF 由任务 stdout 指明远端路径；归档到本地 reports 目录并写入 reports 表，
		// 这样节点详情 recent_reports 与“下载最新报告”在刷新后可见。
		// 归档失败只记日志，不改变任务成功状态。
		s.archiveAcceptanceReport(conn, task.MachineID, res.Stdout)
	}
	s.updateTaskWithResult(task.ID, server.TaskSuccess, "", logText, buildTaskResult(task.Kind, server.TaskSuccess, "命令完成（退出码 0）", res.Stdout, res.Stderr))
	if hasStep {
		s.setStep(task.MachineID, step, server.StepSuccess, "命令完成（退出码 0）", nil)
	}
	if task.Kind == "report" {
		// 报告生成后进入待人工复核：review 步置 "review"。
		s.setStep(task.MachineID, server.StepReview, server.StepReviewPending, "报告已生成，待人工复核", nil)
	}
	s.logf("success", "tasks", "任务 #%d（%s %s）完成", task.ID, task.Kind, task.MachineID)
}

type generatedReportOutput struct {
	RunDir           string `json:"run_dir"`
	PDFPath          string `json:"pdf_path"`
	ConfigSheetPath  string `json:"config_sheet_path"`
	EvidencePath     string `json:"evidence_path"`
	EvidenceArchive  string `json:"evidence_archive"`
	ConfigSheetItems int    `json:"config_sheet_items"`
	AnomalyCount     int    `json:"anomaly_count"`
	UnverifiedCount  int    `json:"unverified_count"`
}

type acceptanceReportManifest struct {
	Kind             string `json:"kind"`
	RunDir           string `json:"run_dir"`
	PDFPath          string `json:"pdf_path"`
	ConfigSheetPath  string `json:"config_sheet_path,omitempty"`
	EvidencePath     string `json:"evidence_path,omitempty"`
	EvidenceArchive  string `json:"evidence_archive,omitempty"`
	ConfigSheetItems int    `json:"config_sheet_items"`
	AnomalyCount     int    `json:"anomaly_count"`
	UnverifiedCount  int    `json:"unverified_count"`
}

// acceptancePDFPathPattern 限定验收报告 PDF 只能来自既有交付运行目录的 report.pdf。
var acceptancePDFPathPattern = regexp.MustCompile(`^/var/lib/aisuan/delivery/[A-Za-z0-9._-]+/[0-9]+/report\.pdf$`)

// archiveAcceptanceReport 把报告任务在节点上生成的 PDF 下载归档到本地 reports 目录，
// 并登记到 reports 表，供节点详情 recent_reports 与下载端点使用。
func (s *Server) archiveAcceptanceReport(conn server.SSHConn, machineID, stdout string) {
	var out generatedReportOutput
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &out); err != nil {
		s.logf("warning", "delivery", "解析验收报告输出失败（%s）：%v", machineID, err)
		return
	}
	pdfPath := strings.TrimSpace(out.PDFPath)
	if !acceptancePDFPathPattern.MatchString(pdfPath) {
		s.logf("warning", "delivery", "验收报告 PDF 路径不合法（%s）：%q", machineID, pdfPath)
		return
	}
	sftp, err := conn.SFTP()
	if err != nil {
		s.logf("warning", "delivery", "打开 SFTP 下载验收报告失败（%s）：%v", machineID, err)
		return
	}
	defer sftp.Close()

	reportsDir := s.store.ReportsDir()
	if err := os.MkdirAll(reportsDir, 0o700); err != nil {
		s.logf("error", "delivery", "创建报告归档目录失败（%s）：%v", machineID, err)
		return
	}
	tmp, err := os.CreateTemp(reportsDir, ".acceptance-*.tmp")
	if err != nil {
		s.logf("error", "delivery", "创建报告临时文件失败（%s）：%v", machineID, err)
		return
	}
	tmpName := tmp.Name()
	n, dlErr := sftp.Download(pdfPath, tmp)
	closeErr := tmp.Close()
	if dlErr != nil || closeErr != nil || n <= 0 {
		_ = os.Remove(tmpName)
		if dlErr == nil {
			dlErr = closeErr
		}
		if dlErr == nil {
			dlErr = fmt.Errorf("下载文件为空")
		}
		s.logf("warning", "delivery", "下载验收报告 PDF 失败（%s）：%v", machineID, dlErr)
		return
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		s.logf("warning", "delivery", "设置验收报告权限失败（%s）：%v", machineID, err)
	}
	runBase := sanitizeMachineID(path.Base(path.Clean(strings.TrimSpace(out.RunDir))))
	baseName := fmt.Sprintf("%s_%s_acceptance_%s", sanitizeMachineID(machineID), runBase, s.now().UTC().Format("20060102_150405"))
	filename := baseName + ".pdf"
	for suffix := 2; ; suffix++ {
		if _, statErr := os.Stat(filepath.Join(reportsDir, filename)); errors.Is(statErr, os.ErrNotExist) {
			break
		}
		filename = fmt.Sprintf("%s_%d.pdf", baseName, suffix)
	}
	dest := filepath.Join(reportsDir, filename)
	if err := os.Rename(tmpName, dest); err != nil {
		_ = os.Remove(tmpName)
		s.logf("error", "delivery", "保存验收报告文件失败（%s）：%v", machineID, err)
		return
	}
	manifest, err := json.Marshal(acceptanceReportManifest{
		Kind:             "acceptance_report",
		RunDir:           out.RunDir,
		PDFPath:          pdfPath,
		ConfigSheetPath:  out.ConfigSheetPath,
		EvidencePath:     out.EvidencePath,
		EvidenceArchive:  out.EvidenceArchive,
		ConfigSheetItems: out.ConfigSheetItems,
		AnomalyCount:     out.AnomalyCount,
		UnverifiedCount:  out.UnverifiedCount,
	})
	if err != nil {
		_ = os.Remove(dest)
		s.logf("error", "delivery", "序列化验收报告 manifest 失败（%s）：%v", machineID, err)
		return
	}
	if _, err := s.store.SaveReport(machineID, filename, n, manifest, dest); err != nil {
		_ = os.Remove(dest)
		s.logf("error", "delivery", "登记验收报告失败（%s）：%v", machineID, err)
		return
	}
	s.logf("success", "delivery", "验收报告已归档（%s）：%s", machineID, filename)
}

// prepareRemotePlan 在节点上准备交付运行目录并上传 stress-plan.json。
// 与 CLI stress-prep/second-collect 的 ensureRun 对齐：复用最近一次运行目录，
// 仅在尚无运行目录时创建 001，保证首次采集、压测与二次采集落在同一 run。
func (s *Server) prepareRemotePlan(ctx context.Context, conn server.SSHConn, machineID string, profile contract.StressProfile) (string, string, error) {
	sftp, err := conn.SFTP()
	if err != nil {
		return "", "", fmt.Errorf("打开 SFTP 失败：%w", err)
	}
	defer sftp.Close()

	base := path.Join(remoteDeliveryRoot, "delivery", sanitizeMachineID(machineID))
	if err := sftp.MkdirAll(base); err != nil {
		return "", "", fmt.Errorf("创建交付目录 %s 失败：%w", base, err)
	}
	entries, err := sftp.ReadDir(base)
	if err != nil {
		return "", "", fmt.Errorf("读取交付目录 %s 失败：%w", base, err)
	}
	latest := 0
	for _, entry := range entries {
		if entry == nil || !entry.IsDir() {
			continue
		}
		n, convErr := strconv.Atoi(entry.Name())
		if convErr != nil || n < 1 {
			continue
		}
		if n > latest {
			latest = n
		}
	}
	if latest == 0 {
		latest = 1
	}
	runDir := path.Join(base, fmt.Sprintf("%03d", latest))
	for _, sub := range []string{"raw", "stress", "collect-1/raw", "collect-2/raw"} {
		if err := sftp.MkdirAll(path.Join(runDir, sub)); err != nil {
			return "", "", fmt.Errorf("初始化运行目录 %s 失败：%w", runDir, err)
		}
	}
	planPath := path.Join(runDir, remoteStressPlanFile)
	plan := delivery.StressPlan{
		SchemaVersion: "1.0",
		Profile:       profile,
		TempGuard:     contract.DefaultTempGuard(),
		RunDir:        runDir,
		CreatedAt:     s.now().UTC().Format(time.RFC3339),
	}
	raw, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		return "", "", fmt.Errorf("序列化压测计划失败：%w", err)
	}
	raw = append(raw, '\n')
	if _, err := sftp.Upload(planPath, bytes.NewReader(raw)); err != nil {
		return "", "", fmt.Errorf("上传压测计划 %s 失败：%w", planPath, err)
	}
	return runDir, planPath, nil
}

// runStressTask 执行合并后的 GPU 压测步骤：准备计划（写 stress-plan.json）→
// --detach 启动并轮询（不支持时回退为同步 --plan）；运行期间每 30s 从节点 run.log 同步完整日志。
func (s *Server) runStressTask(parent context.Context, task server.Task, node server.Node, creds server.Credentials, presetName string, profile contract.StressProfile) {
	defer s.unregisterCancel(task.ID)
	defer s.unregisterTaskRefresher(task.ID)
	started := s.now().UTC()
	s.setStep(task.MachineID, server.StepStress, server.StepRunning, "准备压测计划："+presetName, &started)
	s.logf("info", "tasks", "开始压测任务 #%d（%s 档位 %s）", task.ID, task.MachineID, presetName)

	failPlan := func(detail string) {
		s.updateTaskWithResult(task.ID, server.TaskFailed, "", detail, genericTaskResult("stress", server.TaskFailed, detail))
		s.setStep(task.MachineID, server.StepStress, server.StepFailed, detail, nil)
		s.logf("error", "tasks", "压测任务 #%d 准备失败：%s", task.ID, detail)
	}
	failStress := func(detail, logText string) {
		s.updateTaskWithResult(task.ID, server.TaskFailed, "", logText, genericTaskResult("stress", server.TaskFailed, detail))
		s.setStep(task.MachineID, server.StepStress, server.StepFailed, detail, nil)
		s.logf("error", "tasks", "压测任务 #%d 失败：%s", task.ID, detail)
	}

	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	conn, err := s.dialer.Dial(ctx, sshTarget(node, creds))
	if err != nil {
		if parent.Err() != nil {
			s.markTaskCanceled(task, server.StepStress, true)
			return
		}
		failPlan("连接节点失败：" + err.Error())
		return
	}
	defer conn.Close()
	runDir := ""
	defer func() {
		if runDir != "" {
			s.finalizeStressTaskLog(task.ID, conn, runDir)
		}
	}()

	var planPath string
	runDir, planPath, err = s.prepareRemotePlan(ctx, conn, task.MachineID, profile)
	if err != nil {
		if parent.Err() != nil {
			s.markTaskCanceled(task, server.StepStress, true)
			return
		}
		failPlan("准备压测计划失败：" + err.Error())
		return
	}
	s.registerTaskRefresher(task.ID, func(refreshCtx context.Context) string {
		logText, _ := s.readStressRunLogFromRemote(refreshCtx, node, creds, runDir)
		return logText
	})
	s.startStressLogPoller(ctx, task.ID, node, creds, runDir)

	stressStarted := s.now().UTC()
	s.setStep(task.MachineID, server.StepStress, server.StepRunning, "启动压测计划："+presetName+"（目录 "+runDir+"）", &stressStarted)
	cmd, err := stressCommand(planPath)
	if err != nil {
		failStress("压测命令校验失败："+err.Error(), err.Error())
		return
	}
	launchCtx, cancelLaunch := context.WithTimeout(ctx, launchTimeout)
	res, execErr := conn.Exec(launchCtx, cmd)
	cancelLaunch()
	if parent.Err() != nil {
		s.markTaskCanceled(task, server.StepStress, true)
		return
	}
	output := combinedOutput(res.Stdout, res.Stderr)
	if execErr != nil {
		detail := "启动压测失败：" + execErr.Error()
		if errors.Is(execErr, context.DeadlineExceeded) || errors.Is(execErr, server.ErrExecTimeout) {
			detail = "启动压测超时"
		}
		logText := output
		if logText == "" {
			logText = detail
		}
		failStress(detail, logText)
		return
	}
	if res.ExitCode != 0 {
		if isPlanDetachUnsupported(output) {
			s.runStressPlanFallback(parent, task, conn, planPath, output)
			return
		}
		detail := "启动压测失败（退出码 " + itoa(res.ExitCode) + "）"
		logText := output
		if logText == "" {
			logText = detail
		}
		failStress(detail, logText)
		return
	}
	remoteID := extractRemoteTaskID(output)
	if remoteID == "" {
		detail := "启动压测后未解析到远端任务 ID"
		logText := output
		if logText == "" {
			logText = detail
		} else {
			logText = logText + "\n" + detail
		}
		failStress(detail, logText)
		return
	}
	task = s.updateTaskWithResult(task.ID, "", remoteID, output, nil)
	s.setStep(task.MachineID, server.StepStress, server.StepRunning, "压测中：远端任务 "+remoteID, nil)
	s.logf("info", "tasks", "压测任务 #%d 已启动：远端任务 %s", task.ID, remoteID)
	s.pollRemoteTask(ctx, task, node, creds, conn, server.StepStress, true)
}

// runStressPlanFallback 在远端 CLI 计划模式不支持 --detach/--json 时，回退为同步执行 --plan。
// 这是白名单内的固定回退模板，仍只携带服务端校验过的计划路径，不引入用户输入。
func (s *Server) runStressPlanFallback(parent context.Context, task server.Task, conn server.SSHConn, planPath, firstOutput string) {
	fallbackCmd, err := stressSyncCommand(planPath)
	if err != nil {
		s.updateTaskWithResult(task.ID, server.TaskFailed, "", firstOutput+"\n"+err.Error(), genericTaskResult("stress", server.TaskFailed, "压测命令校验失败："+err.Error()))
		s.setStep(task.MachineID, server.StepStress, server.StepFailed, "压测命令校验失败："+err.Error(), nil)
		return
	}
	s.logf("warning", "tasks", "压测任务 #%d：远端 CLI 计划模式不支持 --detach/--json，回退为同步 --plan 执行", task.ID)
	s.setStep(task.MachineID, server.StepStress, server.StepRunning, "同步执行压测计划（远端 CLI 计划模式不支持 --detach/--json）", nil)

	runCtx, cancel := context.WithTimeout(parent, stressSyncTimeout)
	res, execErr := conn.Exec(runCtx, fallbackCmd)
	cancel()
	if parent.Err() != nil {
		s.markTaskCanceled(task, server.StepStress, true)
		return
	}
	output := combinedOutput(res.Stdout, res.Stderr)
	if output == "" {
		output = firstOutput
	}
	if execErr != nil {
		detail := "执行压测失败：" + execErr.Error()
		if errors.Is(execErr, context.DeadlineExceeded) || errors.Is(execErr, server.ErrExecTimeout) {
			detail = "压测执行超时"
		}
		logText := output
		if logText == "" {
			logText = detail
		} else {
			logText = logText + "\n" + detail
		}
		s.updateTaskWithResult(task.ID, server.TaskFailed, "", logText, genericTaskResult("stress", server.TaskFailed, detail))
		s.setStep(task.MachineID, server.StepStress, server.StepFailed, detail, nil)
		s.logf("error", "tasks", "压测任务 #%d 失败：%s", task.ID, detail)
		return
	}
	if res.ExitCode != 0 {
		detail := "压测失败（退出码 " + itoa(res.ExitCode) + "）"
		logText := output
		if logText == "" {
			logText = detail
		}
		s.updateTaskWithResult(task.ID, server.TaskFailed, "", logText, genericTaskResult("stress", server.TaskFailed, detail))
		s.setStep(task.MachineID, server.StepStress, server.StepFailed, detail, nil)
		s.logf("error", "tasks", "压测任务 #%d 失败：%s", task.ID, detail)
		return
	}
	logText := output
	if logText == "" {
		logText = "压测完成（同步计划模式）"
	}
	s.updateTaskWithResult(task.ID, server.TaskSuccess, "", logText, genericTaskResult("stress", server.TaskSuccess, "压测完成（同步计划模式）"))
	s.setStep(task.MachineID, server.StepStress, server.StepSuccess, "压测完成（同步计划模式）", nil)
	s.logf("success", "tasks", "压测任务 #%d 完成（同步计划模式）", task.ID)
}

// ---- 人工复核 ----

type reviewRequest struct {
	Conclusion string `json:"conclusion"`
	Note       string `json:"note"`
}

// handleReview 处理 POST /api/v1/nodes/:id/review（仅 admin/reviewer）：
// pass → review 步 success，fail → failed，并写入审计。
func (s *Server) handleReview(r *ghttp.Request) {
	machineID := r.Get("id").String()
	if _, err := s.store.GetNode(machineID); err != nil {
		if errors.Is(err, server.ErrNotFound) {
			writeErr(r, http.StatusNotFound, "节点不存在")
			return
		}
		writeErr(r, http.StatusInternalServerError, "查询节点失败："+err.Error())
		return
	}
	var req reviewRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(r, http.StatusBadRequest, "JSON 解析失败："+err.Error())
		return
	}
	conclusion := strings.TrimSpace(req.Conclusion)
	var status server.StepStatus
	switch conclusion {
	case "pass":
		status = server.StepSuccess
	case "fail":
		status = server.StepFailed
	default:
		writeErr(r, http.StatusBadRequest, "conclusion 仅支持 pass 或 fail")
		return
	}
	note := strings.TrimSpace(req.Note)
	detail := "复核结论：" + conclusion
	if note != "" {
		detail += "；" + note
	}
	detail = truncateText(detail, stepDetailMaxBytes)
	if err := s.store.UpsertStep(server.DeliveryStepState{
		MachineID: machineID,
		Step:      server.StepReview,
		Status:    status,
		Detail:    detail,
	}); err != nil {
		writeErr(r, http.StatusInternalServerError, "更新复核状态失败："+err.Error())
		return
	}
	s.audit(r, "review.submit", machineID, machineID, detail, "success")
	s.logf("success", "delivery", "人工复核：%s → %s", machineID, conclusion)
	state := server.DeliveryStepState{
		MachineID: machineID,
		Step:      server.StepReview,
		Status:    status,
		Detail:    detail,
		UpdatedAt: s.now().UTC(),
	}
	writeJSON(r, http.StatusOK, map[string]any{"ok": true, "step": state})
}
