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
	"sort"
	"strings"
	"time"

	"github.com/gogf/gf/v2/net/ghttp"

	"aisuan/internal/contract"
	"aisuan/internal/delivery"
	"aisuan/internal/server"
)

const (
	// defaultStressLogPollInterval 是运行中压测任务的日志同步间隔。
	defaultStressLogPollInterval = 30 * time.Second
	// stressLogRefreshTimeout 是手动刷新压测日志时读取远端日志的超时。
	stressLogRefreshTimeout = 15 * time.Second
	// remoteEvidenceDirName 是节点侧任务证据根目录名（<root>/evidence/<task-id>/run.log）。
	remoteEvidenceDirName = "evidence"
)

// ---- 结构化任务结果 ----

type precheckOutput struct {
	SchemaVersion string                       `json:"schema_version"`
	Tools         map[string]contract.ToolInfo `json:"tools"`
	Required      []string                     `json:"required"`
	Missing       []string                     `json:"missing"`
	OK            bool                         `json:"ok"`
	ExitCode      int                          `json:"exit_code"`
}

type secondCollectOutput struct {
	SchemaVersion string                `json:"schema_version"`
	RunDir        string                `json:"run_dir"`
	Rows          []gpuCompareRow       `json:"rows"`
	GPUStatus     contract.ModuleStatus `json:"gpu_status"`
}

type gpuCompareRow struct {
	Field  string `json:"field"`
	First  string `json:"first"`
	Second string `json:"second"`
	Diff   bool   `json:"diff"`
}

type reportOutput struct {
	SchemaVersion    string `json:"schema_version"`
	RunDir           string `json:"run_dir"`
	PDFPath          string `json:"pdf_path"`
	ConfigSheetPath  string `json:"config_sheet_path"`
	EvidencePath     string `json:"evidence_path"`
	EvidenceArchive  string `json:"evidence_archive"`
	ConfigSheetItems int    `json:"config_sheet_items"`
	AnomalyCount     int    `json:"anomaly_count"`
	UnverifiedCount  int    `json:"unverified_count"`
}

func baseTaskResult(kind string, status server.TaskStatus, summary, taskError string) map[string]any {
	m := map[string]any{
		"kind":    kind,
		"status":  status,
		"summary": summary,
	}
	if taskError != "" {
		m["error"] = taskError
	}
	return m
}

func failedTaskError(status server.TaskStatus, detail string) string {
	if status == server.TaskFailed || status == server.TaskCanceled {
		return strings.TrimSpace(detail)
	}
	return ""
}

func marshalTaskResult(m map[string]any) json.RawMessage {
	raw, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	return raw
}

func precheckTaskResult(out precheckOutput, status server.TaskStatus, detail string) json.RawMessage {
	tools := make([]map[string]any, 0, len(out.Tools))
	names := make([]string, 0, len(out.Tools))
	for name := range out.Tools {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		info := out.Tools[name]
		tools = append(tools, map[string]any{
			"name":    name,
			"present": info.Present,
			"version": info.Version,
		})
	}
	summary := fmt.Sprintf("预检查完成：%d 项工具检查通过", len(tools))
	if status == server.TaskFailed || len(out.Missing) > 0 || !out.OK {
		summary = "预检查未通过"
		if len(out.Missing) > 0 {
			summary += "：缺失 " + strings.Join(out.Missing, "、")
		} else if detail != "" {
			summary += "：" + detail
		}
	}
	m := baseTaskResult("precheck", status, summary, failedTaskError(status, detail))
	m["tools"] = tools
	m["required"] = out.Required
	m["missing"] = out.Missing
	m["ok"] = out.OK
	return marshalTaskResult(m)
}

func collectTaskResult(report *contract.Report, status server.TaskStatus, detail string) json.RawMessage {
	modules := make([]map[string]any, 0, len(report.Modules))
	names := make([]string, 0, len(report.Modules))
	for name := range report.Modules {
		names = append(names, name)
	}
	sort.Strings(names)
	abnormal := make([]string, 0)
	for _, name := range names {
		mod := report.Modules[name]
		if mod == nil {
			continue
		}
		entry := map[string]any{
			"name":   name,
			"status": mod.Status,
		}
		if len(mod.Warnings) > 0 {
			entry["warnings"] = mod.Warnings
		}
		modules = append(modules, entry)
		if mod.Status != contract.ModuleOK {
			abnormal = append(abnormal, name)
		}
	}
	summary := fmt.Sprintf("采集完成：%d 个模块全部正常", len(modules))
	if status == server.TaskPartialSuccess || len(abnormal) > 0 {
		summary = "部分成功"
		if len(abnormal) > 0 {
			summary += "：" + strings.Join(abnormal, "、")
		}
	} else if status == server.TaskFailed || status == server.TaskCanceled {
		summary = "采集失败"
	}
	m := baseTaskResult("collect", status, summary, failedTaskError(status, detail))
	m["modules"] = modules
	m["modules_total"] = len(modules)
	m["abnormal_modules"] = abnormal
	return marshalTaskResult(m)
}

func secondCollectTaskResult(out secondCollectOutput, status server.TaskStatus, detail string) json.RawMessage {
	rows := make([]map[string]any, 0, len(out.Rows))
	diffCount := 0
	for _, row := range out.Rows {
		rows = append(rows, map[string]any{
			"field":  row.Field,
			"first":  row.First,
			"second": row.Second,
			"diff":   row.Diff,
		})
		if row.Diff {
			diffCount++
		}
	}
	summary := fmt.Sprintf("二次采集完成：对比 %d 项，%d 项有差异", len(rows), diffCount)
	if status == server.TaskPartialSuccess {
		summary = fmt.Sprintf("二次采集部分成功：对比 %d 项，%d 项有差异", len(rows), diffCount)
	} else if status == server.TaskFailed || status == server.TaskCanceled {
		summary = "二次采集失败"
	}
	if out.GPUStatus != "" {
		summary += "；GPU 状态：" + string(out.GPUStatus)
	}
	m := baseTaskResult("second-collect", status, summary, failedTaskError(status, detail))
	m["rows"] = rows
	m["diff_count"] = diffCount
	if out.GPUStatus != "" {
		m["gpu_status"] = out.GPUStatus
	}
	return marshalTaskResult(m)
}

func reportTaskResult(out reportOutput, status server.TaskStatus, detail string) json.RawMessage {
	summary := fmt.Sprintf("验收报告已生成：异常 %d 项，未实机验证 %d 项，配置表 %d 项",
		out.AnomalyCount, out.UnverifiedCount, out.ConfigSheetItems)
	if status == server.TaskFailed || status == server.TaskCanceled {
		summary = "验收报告生成失败"
	}
	m := baseTaskResult("report", status, summary, failedTaskError(status, detail))
	m["run_dir"] = out.RunDir
	m["config_sheet_items"] = out.ConfigSheetItems
	m["anomaly_count"] = out.AnomalyCount
	m["unverified_count"] = out.UnverifiedCount
	return marshalTaskResult(m)
}

func genericTaskResult(kind string, status server.TaskStatus, detail string) json.RawMessage {
	summary := "任务完成"
	if kind == "stress" && status == server.TaskSuccess {
		summary = "压测完成"
	} else if status == server.TaskPartialSuccess {
		summary = "任务部分成功"
	} else if status == server.TaskFailed || status == server.TaskCanceled {
		summary = "任务失败"
		if detail != "" {
			summary += "：" + detail
		}
	}
	return marshalTaskResult(baseTaskResult(kind, status, summary, failedTaskError(status, detail)))
}

// buildTaskResult 把流程任务的输出归一化为结构化结果；解析失败时回退为通用结果。
func buildTaskResult(kind string, status server.TaskStatus, detail, stdout, stderr string) json.RawMessage {
	trimmed := strings.TrimSpace(stdout)
	switch kind {
	case "precheck":
		var out precheckOutput
		if json.Unmarshal([]byte(trimmed), &out) == nil {
			return precheckTaskResult(out, status, detail)
		}
	case "collect":
		if report, err := parseCollectReport(trimmed); err == nil {
			return collectTaskResult(report, status, detail)
		}
	case "second-collect":
		var out secondCollectOutput
		if json.Unmarshal([]byte(trimmed), &out) == nil {
			return secondCollectTaskResult(out, status, detail)
		}
	case "report":
		var out reportOutput
		if json.Unmarshal([]byte(trimmed), &out) == nil {
			return reportTaskResult(out, status, detail)
		}
	}
	return genericTaskResult(kind, status, detail)
}

// ---- 压测原始日志 ----

func normalizeRemoteTaskID(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if err := validateRemoteTaskID(raw); err != nil {
		return "", err
	}
	if !strings.HasPrefix(raw, "task-") {
		raw = "task-" + raw
	}
	return raw, nil
}

func downloadRemoteText(sftp server.SFTPClient, remotePath string) (string, error) {
	var buf bytes.Buffer
	if _, err := sftp.Download(remotePath, &buf); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// readStressRunLogFromSFTP 读取远端 <run>/stress-tasks.json，按工具顺序拼接各任务完整 run.log。
func readStressRunLogFromSFTP(sftp server.SFTPClient, runDir string) (string, error) {
	raw, err := downloadRemoteText(sftp, path.Join(runDir, delivery.StressTaskMapFileName))
	if err != nil {
		return "", err
	}
	var taskMap delivery.StressTaskMap
	if err := json.Unmarshal([]byte(raw), &taskMap); err != nil {
		return "", fmt.Errorf("解析 stress-tasks.json 失败：%w", err)
	}
	var b strings.Builder
	sections := 0
	for _, ref := range taskMap.Tasks {
		toolName := strings.TrimSpace(ref.Tool)
		if toolName == "" {
			toolName = "unknown"
		}
		normalized, nerr := normalizeRemoteTaskID(ref.TaskID)
		if nerr != nil {
			if msg := strings.TrimSpace(ref.Error); msg != "" {
				fmt.Fprintf(&b, "===== 工具 %d：%s（未执行）=====\n%s\n\n", ref.Index, toolName, msg)
				sections++
			}
			continue
		}
		logText, derr := downloadRemoteText(sftp, path.Join(remoteDeliveryRoot, remoteEvidenceDirName, normalized, "run.log"))
		if derr != nil {
			continue
		}
		fmt.Fprintf(&b, "===== 工具 %d：%s（%s）=====\n", ref.Index, toolName, normalized)
		b.WriteString(strings.TrimRight(logText, "\n"))
		b.WriteString("\n\n")
		sections++
	}
	if sections == 0 {
		return "", nil
	}
	return strings.TrimRight(b.String(), "\n") + "\n", nil
}

func (s *Server) readStressRunLogFromRemote(ctx context.Context, node server.Node, creds server.Credentials, runDir string) (string, error) {
	if strings.TrimSpace(runDir) == "" {
		return "", nil
	}
	conn, err := s.dialer.Dial(ctx, sshTarget(node, creds))
	if err != nil {
		return "", err
	}
	defer conn.Close()
	sftp, err := conn.SFTP()
	if err != nil {
		return "", err
	}
	defer sftp.Close()
	return readStressRunLogFromSFTP(sftp, runDir)
}

func (s *Server) taskLogFilePath(taskID int64) string {
	return filepath.Join(s.store.DataDir(), "task-logs", fmt.Sprintf("task-%d.log", taskID))
}

// writeTaskLogFile 将压测任务的完整原始日志写入本地文件，供下载与历史任务回看。
func (s *Server) writeTaskLogFile(taskID int64, logText string) {
	if strings.TrimSpace(logText) == "" {
		return
	}
	dir := filepath.Dir(s.taskLogFilePath(taskID))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		s.logf("warning", "tasks", "创建任务日志目录失败：%v", err)
		return
	}
	tmp, err := os.CreateTemp(dir, fmt.Sprintf(".task-%d-*.tmp", taskID))
	if err != nil {
		s.logf("warning", "tasks", "创建任务日志临时文件失败：%v", err)
		return
	}
	tmpName := tmp.Name()
	_, writeErr := tmp.WriteString(logText)
	closeErr := tmp.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(tmpName)
		s.logf("warning", "tasks", "写入任务日志文件失败：%v", writeErr)
		return
	}
	_ = os.Chmod(tmpName, 0o600)
	if err := os.Rename(tmpName, s.taskLogFilePath(taskID)); err != nil {
		_ = os.Remove(tmpName)
		s.logf("warning", "tasks", "保存任务日志文件失败：%v", err)
	}
}

// readTaskLogFile 优先读取压测任务落盘的完整日志；不存在时返回空。
func (s *Server) readTaskLogFile(taskID int64) string {
	raw, err := os.ReadFile(s.taskLogFilePath(taskID))
	if err != nil {
		return ""
	}
	return string(raw)
}

// ---- 压测任务日志刷新/轮询 ----

// registerTaskRefresher 登记运行中压测任务的手动刷新函数。
func (s *Server) registerTaskRefresher(taskID int64, fn func(context.Context) string) {
	s.taskMu.Lock()
	if s.taskRefreshers == nil {
		s.taskRefreshers = make(map[int64]func(context.Context) string)
	}
	s.taskRefreshers[taskID] = fn
	s.taskMu.Unlock()
}

func (s *Server) unregisterTaskRefresher(taskID int64) {
	s.taskMu.Lock()
	delete(s.taskRefreshers, taskID)
	s.taskMu.Unlock()
}

func (s *Server) refresherOf(taskID int64) func(context.Context) string {
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	return s.taskRefreshers[taskID]
}

// updateRunningTaskLog 只在任务仍运行时更新压测日志，避免覆盖终态日志。
func (s *Server) updateRunningTaskLog(taskID int64, logText string) {
	if strings.TrimSpace(logText) == "" {
		return
	}
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	t, err := s.store.GetTask(taskID)
	if err != nil || isTerminalTaskStatus(t.Status) || t.Log == logText {
		return
	}
	t.Log = logText
	if err := s.store.UpdateTask(t); err != nil {
		s.logf("error", "tasks", "更新运行中压测日志失败（任务 #%d）：%v", taskID, err)
	}
}

// startStressLogPoller 压测运行期间按固定间隔读取远端完整日志并更新任务记录。
func (s *Server) startStressLogPoller(ctx context.Context, taskID int64, node server.Node, creds server.Credentials, runDir string) {
	interval := s.logPollInterval
	if interval <= 0 {
		interval = defaultStressLogPollInterval
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				readCtx, cancel := context.WithTimeout(ctx, stressLogRefreshTimeout)
				logText, err := s.readStressRunLogFromRemote(readCtx, node, creds, runDir)
				cancel()
				if err != nil {
					continue
				}
				s.updateRunningTaskLog(taskID, logText)
			}
		}
	}()
}

// finalizeStressTaskLog 在压测结束后归档完整原始日志（覆盖轮询输出的 task show 日志）。
func (s *Server) finalizeStressTaskLog(taskID int64, conn server.SSHConn, runDir string) {
	if conn == nil || strings.TrimSpace(runDir) == "" {
		return
	}
	sftp, err := conn.SFTP()
	if err != nil {
		s.logf("warning", "tasks", "压测任务 #%d 归档完整日志失败：打开 SFTP 失败：%v", taskID, err)
		return
	}
	defer sftp.Close()
	logText, err := readStressRunLogFromSFTP(sftp, runDir)
	if err != nil {
		s.logf("warning", "tasks", "压测任务 #%d 读取完整日志失败：%v", taskID, err)
		return
	}
	if strings.TrimSpace(logText) == "" {
		return
	}
	s.updateTaskWithResult(taskID, "", "", logText, nil)
}

// handleRefreshTaskLog 处理 POST /api/v1/tasks/:id/log/refresh：
// 运行中的压测任务立即读取节点日志并更新任务记录；其他任务直接返回当前任务。
func (s *Server) handleRefreshTaskLog(r *ghttp.Request) {
	id, ok := pathID(r)
	if !ok {
		writeErr(r, http.StatusBadRequest, "任务 ID 无效")
		return
	}
	task, err := s.store.GetTask(id)
	if errors.Is(err, server.ErrNotFound) {
		writeErr(r, http.StatusNotFound, "任务不存在")
		return
	}
	if err != nil {
		writeErr(r, http.StatusInternalServerError, "查询任务失败："+err.Error())
		return
	}
	if !isTerminalTaskStatus(task.Status) && task.Kind == "stress" {
		if fn := s.refresherOf(task.ID); fn != nil {
			ctx, cancel := context.WithTimeout(context.Background(), stressLogRefreshTimeout)
			logText := fn(ctx)
			cancel()
			s.updateRunningTaskLog(task.ID, logText)
			if fresh, gerr := s.store.GetTask(task.ID); gerr == nil {
				task = fresh
			}
		}
	}
	writeJSON(r, http.StatusOK, map[string]any{"task": task})
}

// handleDownloadTaskLog 处理 GET /api/v1/tasks/:id/log/download：
// 压测任务下载落盘的完整原始日志，其他任务下载任务记录中的日志。
func (s *Server) handleDownloadTaskLog(r *ghttp.Request) {
	id, ok := pathID(r)
	if !ok {
		writeErr(r, http.StatusBadRequest, "任务 ID 无效")
		return
	}
	task, err := s.store.GetTask(id)
	if errors.Is(err, server.ErrNotFound) {
		writeErr(r, http.StatusNotFound, "任务不存在")
		return
	}
	if err != nil {
		writeErr(r, http.StatusInternalServerError, "查询任务失败："+err.Error())
		return
	}
	logText := strings.TrimSpace(task.Log)
	if task.Kind == "stress" {
		if full := s.readTaskLogFile(task.ID); strings.TrimSpace(full) != "" {
			logText = full
		}
	}
	if logText == "" {
		writeErr(r, http.StatusNotFound, "任务日志为空")
		return
	}
	if !strings.HasSuffix(logText, "\n") {
		logText += "\n"
	}
	filename := fmt.Sprintf("task-%d.log", task.ID)
	r.Response.Header().Set("Content-Type", "text/plain; charset=utf-8")
	r.Response.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	r.Response.Write(logText)
}
