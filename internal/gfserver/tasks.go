package gfserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/gogf/gf/v2/net/ghttp"

	"aisuan/internal/server"
)

const (
	// defaultPollInterval 是轮询远端压测任务状态的默认间隔。
	defaultPollInterval = 2 * time.Second
	// maxPollFailures 是连续查询远端任务状态失败多少次后判定任务失败。
	maxPollFailures = 10
	// maxTaskLogBytes 是任务 log 字段保留的最大字节数（保留尾部，错误通常在末尾）。
	maxTaskLogBytes = 8000
)

var remoteTaskIDRe = regexp.MustCompile(`task-[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

func (s *Server) registerCancel(taskID int64, cancel context.CancelFunc) {
	s.taskMu.Lock()
	if s.taskCancels == nil {
		s.taskCancels = make(map[int64]context.CancelFunc)
	}
	s.taskCancels[taskID] = cancel
	s.taskMu.Unlock()
}

func (s *Server) unregisterCancel(taskID int64) {
	s.taskMu.Lock()
	delete(s.taskCancels, taskID)
	s.taskMu.Unlock()
}

func (s *Server) cancelFuncOf(taskID int64) context.CancelFunc {
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	return s.taskCancels[taskID]
}

// updateTask 局部更新任务：status/remoteID/logText 为空时保留原值。
func (s *Server) updateTask(taskID int64, status server.TaskStatus, remoteID, logText string) server.Task {
	return s.updateTaskWithResult(taskID, status, remoteID, logText, nil)
}

// updateTaskWithResult 局部更新任务并写入结构化结果（result 为空时保留原值）。
// 压测任务日志不再截断；任务进入终态时把完整原始日志落盘供下载。
func (s *Server) updateTaskWithResult(taskID int64, status server.TaskStatus, remoteID, logText string, result json.RawMessage) server.Task {
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	t, err := s.store.GetTask(taskID)
	if err != nil {
		s.logf("error", "tasks", "读取任务 #%d 失败：%v", taskID, err)
		return server.Task{ID: taskID}
	}
	if status != "" {
		t.Status = status
	}
	if remoteID != "" {
		t.RemoteID = remoteID
	}
	if logText != "" {
		t.Log = logText
	}
	if len(result) > 0 {
		t.Result = result
	}
	if err := s.store.UpdateTask(t); err != nil {
		s.logf("error", "tasks", "更新任务 #%d 失败：%v", taskID, err)
		if status == "" {
			t.Status = ""
		}
		return t
	}
	if t.Kind == "stress" && isTerminalTaskStatus(t.Status) && t.Log != "" {
		s.writeTaskLogFile(t.ID, t.Log)
	}
	return t
}

// mapRemoteStatus 把远端 CLI 任务状态映射为服务端后台任务状态。
func mapRemoteStatus(raw string) server.TaskStatus {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "pending", "running":
		return server.TaskRunning
	case "completed":
		return server.TaskSuccess
	case "canceled", "cancelled":
		return server.TaskCanceled
	default: // failed / timeout / interrupted / needs_review 及未知终态
		return server.TaskFailed
	}
}

func isTerminalTaskStatus(status server.TaskStatus) bool {
	switch status {
	case server.TaskSuccess, server.TaskFailed, server.TaskCanceled, server.TaskPartialSuccess:
		return true
	}
	return false
}

// extractRemoteTaskID 从压测启动输出（JSON 行或普通文本）中提取远端任务 ID。
func extractRemoteTaskID(output string) string {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(line), &obj) != nil {
			continue
		}
		for _, key := range []string{"task_id", "id", "taskId"} {
			raw, ok := obj[key].(string)
			if !ok {
				continue
			}
			raw = strings.TrimSpace(raw)
			if validateRemoteTaskID(raw) == nil {
				if strings.HasPrefix(raw, "task-") {
					return raw
				}
				return "task-" + raw
			}
		}
	}
	if m := remoteTaskIDRe.FindString(output); m != "" {
		return m
	}
	return ""
}

type remoteTaskStatus struct {
	Status  string `json:"status"`
	Error   string `json:"error"`
	LogPath string `json:"log_path"`
	Summary any    `json:"summary"`
}

// parseRemoteTaskStatus 解析 `aisuan task show <id> --json` 输出中的任务状态。
func parseRemoteTaskStatus(output string) (remoteTaskStatus, bool) {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return remoteTaskStatus{}, false
	}
	var st remoteTaskStatus
	if json.Unmarshal([]byte(trimmed), &st) == nil && strings.TrimSpace(st.Status) != "" {
		return st, true
	}
	lines := strings.Split(trimmed, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var candidate remoteTaskStatus
		if json.Unmarshal([]byte(line), &candidate) == nil && strings.TrimSpace(candidate.Status) != "" {
			return candidate, true
		}
	}
	return remoteTaskStatus{}, false
}

// isPlanDetachUnsupported 判断远端 CLI 是否拒绝了 `gpu stress --plan --detach --json`。
// 已确认 internal/cli/stress_plan.go 的计划模式不支持 --detach 与 --json。
func isPlanDetachUnsupported(output string) bool {
	if !strings.Contains(output, "计划模式") {
		return false
	}
	return strings.Contains(output, "不支持") ||
		strings.Contains(output, "--detach") ||
		strings.Contains(output, "--json") ||
		strings.Contains(output, "unknown flag")
}

func taskLogLevel(status server.TaskStatus) string {
	if status == server.TaskSuccess {
		return "success"
	}
	return "error"
}

// pollRemoteTask 轮询远端压测任务直到终态（或被取消），同步更新 task 与步骤状态。
// existingConn 非空时复用该连接；否则首次轮询时惰性建立并在返回时关闭。
func (s *Server) pollRemoteTask(parent context.Context, task server.Task, node server.Node, creds server.Credentials, existingConn server.SSHConn, step server.DeliveryStep, hasStep bool) {
	showCmd, err := taskShowCommand(task.RemoteID)
	if err != nil {
		s.updateTask(task.ID, server.TaskFailed, "", "远端任务 ID 非法："+err.Error())
		if hasStep {
			s.setStep(task.MachineID, step, server.StepFailed, "远端任务 ID 非法", nil)
		}
		return
	}
	interval := s.pollInterval
	if interval <= 0 {
		interval = defaultPollInterval
	}
	conn := existingConn
	owned := false
	defer func() {
		if owned && conn != nil {
			conn.Close()
		}
	}()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	failures := 0
	for {
		select {
		case <-parent.Done():
			s.updateTask(task.ID, server.TaskCanceled, "", "任务已取消（远端 "+task.RemoteID+"）")
			if hasStep {
				s.setStep(task.MachineID, step, server.StepFailed, "任务已取消", nil)
			}
			s.logf("warning", "tasks", "压测任务 #%d 已取消（远端 %s）", task.ID, task.RemoteID)
			return
		case <-ticker.C:
		}

		if conn == nil {
			c, derr := s.dialTaskConn(parent, node, creds)
			if derr != nil {
				if parent.Err() != nil {
					continue
				}
				failures++
				if failures >= maxPollFailures {
					s.updateTask(task.ID, server.TaskFailed, "", "查询远端任务状态失败："+derr.Error())
					if hasStep {
						s.setStep(task.MachineID, step, server.StepFailed, "查询远端任务状态失败："+truncateText(derr.Error(), 200), nil)
					}
					s.logf("error", "tasks", "压测任务 #%d 查询状态失败：%v", task.ID, derr)
					return
				}
				continue
			}
			conn = c
			owned = true
		}

		execCtx, cancel := context.WithTimeout(parent, s.execTimeout())
		res, execErr := conn.Exec(execCtx, showCmd)
		cancel()
		if parent.Err() != nil {
			continue
		}
		if execErr != nil {
			failures++
			if failures >= maxPollFailures {
				output := execErr.Error()
				s.updateTask(task.ID, server.TaskFailed, "", "查询远端任务状态失败："+output)
				if hasStep {
					s.setStep(task.MachineID, step, server.StepFailed, "查询远端任务状态失败："+truncateText(output, 200), nil)
				}
				s.logf("error", "tasks", "压测任务 #%d 查询状态失败：%v", task.ID, execErr)
				return
			}
			// 连接可能已断开，下次重连。
			if owned && conn != nil {
				conn.Close()
			}
			conn = nil
			owned = false
			continue
		}
		output := combinedOutput(res.Stdout, res.Stderr)
		st, ok := parseRemoteTaskStatus(output)
		if res.ExitCode != 0 || !ok {
			failures++
			if failures >= maxPollFailures {
				logText := output
				if logText == "" {
					logText = "查询远端任务状态失败（退出码 " + itoa(res.ExitCode) + "）"
				}
				s.updateTask(task.ID, server.TaskFailed, "", logText)
				if hasStep {
					s.setStep(task.MachineID, step, server.StepFailed, "查询远端任务状态失败", nil)
				}
				s.logf("error", "tasks", "压测任务 #%d 查询状态失败（退出码 %d）", task.ID, res.ExitCode)
				return
			}
			continue
		}
		failures = 0
		mapped := mapRemoteStatus(st.Status)
		if mapped == server.TaskRunning {
			// 运行中压测日志由 run.log 轮询/手动刷新维护，不用 task show 的 JSON 覆盖。
			continue
		}
		logText := output
		if st.Error != "" && !strings.Contains(output, st.Error) {
			logText = strings.TrimSpace(output + "\n" + st.Error)
		}
		detail := "远端任务状态：" + st.Status
		if st.Error != "" {
			detail = "远端任务失败：" + truncateText(st.Error, 200)
		}
		if mapped == server.TaskSuccess {
			detail = "压测完成"
		} else if mapped == server.TaskCanceled {
			detail = "任务已取消"
		}
		s.updateTaskWithResult(task.ID, mapped, "", logText, genericTaskResult("stress", mapped, detail))
		if hasStep {
			stepStatus := server.StepFailed
			if mapped == server.TaskSuccess {
				stepStatus = server.StepSuccess
			}
			s.setStep(task.MachineID, step, stepStatus, detail, nil)
		}
		s.logf(taskLogLevel(mapped), "tasks", "压测任务 #%d 结束：%s（远端 %s）", task.ID, st.Status, task.RemoteID)
		return
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// resumeRunningTasks 在服务启动时恢复对远端压测任务的轮询：
// 有 remote_id 的 running 任务重新拉起轮询；无 remote_id 的同步任务无法恢复，标记为失败。
func (s *Server) resumeRunningTasks() {
	tasks, err := s.store.ListTasks("", 200)
	if err != nil {
		s.logf("warning", "tasks", "读取待恢复任务失败：%v", err)
		return
	}
	for _, t := range tasks {
		if t.Status != server.TaskRunning {
			continue
		}
		step, hasStep := stepForKind(t.Kind)
		if t.RemoteID == "" {
			s.updateTask(t.ID, server.TaskFailed, "", "服务重启，任务中断")
			if hasStep {
				s.setStep(t.MachineID, step, server.StepFailed, "服务重启，任务中断", nil)
			}
			s.logf("warning", "tasks", "服务重启，任务 #%d（%s）标记为失败", t.ID, t.Kind)
			continue
		}
		node, err := s.store.GetNode(t.MachineID)
		if err != nil {
			s.updateTask(t.ID, server.TaskFailed, "", "恢复任务失败：节点不存在")
			if hasStep {
				s.setStep(t.MachineID, step, server.StepFailed, "恢复任务失败：节点不存在", nil)
			}
			continue
		}
		creds, err := s.store.GetCredentials(t.MachineID)
		if err != nil {
			s.updateTask(t.ID, server.TaskFailed, "", "恢复任务失败：节点未登记 SSH 凭据")
			if hasStep {
				s.setStep(t.MachineID, step, server.StepFailed, "恢复任务失败：节点未登记 SSH 凭据", nil)
			}
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		s.registerCancel(t.ID, cancel)
		taskCopy := t
		go func() {
			defer s.unregisterCancel(taskCopy.ID)
			defer cancel()
			s.logf("info", "tasks", "恢复轮询压测任务 #%d（远端 %s）", taskCopy.ID, taskCopy.RemoteID)
			s.pollRemoteTask(ctx, taskCopy, node, creds, nil, step, hasStep)
		}()
	}
}

// ---- 任务查询 / 取消端点 ----

// stepForKind 返回任务类型对应的交付步骤（report 无对应步骤）。
func stepForKind(kind string) (server.DeliveryStep, bool) {
	switch strings.TrimSpace(kind) {
	case "precheck":
		return server.StepPrecheck, true
	case "collect":
		return server.StepCollect, true
	case "stress":
		return server.StepStress, true
	case "second-collect":
		return server.StepSecondCollect, true
	default:
		return "", false
	}
}

// handleListTasks 处理 GET /api/v1/tasks?machine_id=&limit=。
func (s *Server) handleListTasks(r *ghttp.Request) {
	limit := parseIntDefault(r.GetQuery("limit").String(), 50)
	if limit < 1 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	tasks, err := s.store.ListTasks(strings.TrimSpace(r.GetQuery("machine_id").String()), limit)
	if err != nil {
		writeErr(r, http.StatusInternalServerError, "查询任务列表失败："+err.Error())
		return
	}
	if tasks == nil {
		tasks = []server.Task{}
	}
	writeJSON(r, http.StatusOK, map[string]any{"tasks": tasks})
}

// handleGetTask 处理 GET /api/v1/tasks/:id。
func (s *Server) handleGetTask(r *ghttp.Request) {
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
	writeJSON(r, http.StatusOK, map[string]any{"task": task})
}

// handleCancelTask 处理 POST /api/v1/tasks/:id/cancel（仅 admin/operator）。
// 远端压测任务先执行白名单命令 `aisuan task cancel <remote_id>`，再停止本地轮询。
func (s *Server) handleCancelTask(r *ghttp.Request) {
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
	if isTerminalTaskStatus(task.Status) {
		writeErr(r, http.StatusBadRequest, "任务已结束，无法取消")
		return
	}

	if task.RemoteID != "" {
		node, err := s.store.GetNode(task.MachineID)
		if errors.Is(err, server.ErrNotFound) {
			writeErr(r, http.StatusNotFound, "节点不存在")
			return
		}
		if err != nil {
			writeErr(r, http.StatusInternalServerError, "查询节点失败："+err.Error())
			return
		}
		creds, err := s.store.GetCredentials(task.MachineID)
		if errors.Is(err, server.ErrNotFound) {
			writeErr(r, http.StatusBadRequest, "该节点尚未登记 SSH 凭据，无法取消远端任务")
			return
		}
		if err != nil {
			writeErr(r, http.StatusInternalServerError, "查询凭据失败："+err.Error())
			return
		}
		cmd, cerr := taskCancelCommand(task.RemoteID)
		if cerr != nil {
			writeErr(r, http.StatusInternalServerError, "构造取消失败："+cerr.Error())
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), s.execTimeout())
		defer cancel()
		conn, derr := s.dialTaskConn(ctx, node, creds)
		if derr != nil {
			writeErr(r, http.StatusBadGateway, "连接节点失败："+derr.Error())
			return
		}
		defer conn.Close()
		res, xerr := conn.Exec(ctx, cmd)
		if xerr != nil {
			writeErr(r, http.StatusBadGateway, "取消远端任务失败："+xerr.Error())
			return
		}
		if res.ExitCode != 0 {
			out := combinedOutput(res.Stdout, res.Stderr)
			if out == "" {
				out = "退出码 " + itoa(res.ExitCode)
			}
			writeErr(r, http.StatusBadGateway, "取消远端任务失败："+truncateText(out, 300))
			return
		}
	}

	cancel := s.cancelFuncOf(task.ID)
	if cancel != nil {
		cancel()
	}
	step, hasStep := stepForKind(task.Kind)
	updated := s.updateTask(task.ID, server.TaskCanceled, "", "任务已取消")
	if hasStep {
		s.setStep(task.MachineID, step, server.StepFailed, "任务已取消", nil)
	}
	s.audit(r, "task.cancel", "task#"+itoa64(task.ID), task.MachineID, "kind="+task.Kind+" remote_id="+task.RemoteID, "success")
	s.logf("warning", "tasks", "取消任务 #%d（%s %s）", task.ID, task.Kind, task.MachineID)
	writeJSON(r, http.StatusOK, map[string]any{"task": updated})
}

func itoa64(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [24]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
