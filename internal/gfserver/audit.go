package gfserver

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gogf/gf/v2/net/ghttp"

	"aisuan/internal/server"
)

const (
	auditDefaultLimit = 50
	auditMaxLimit     = 200
	// auditDetailMaxLen 限制审计 detail 字段长度，避免超长文本撑大审计表。
	auditDetailMaxLen = 500
)

// auditWith 追加一条只追加的审计记录（服务端生成时间，无更新/删除接口）。
// 审计写入失败只记录服务日志，不改变业务请求结果。
func (s *Server) auditWith(actor, action, target, machineID, detail, result string) {
	actor = strings.TrimSpace(actor)
	if actor == "" {
		actor = "system"
	}
	if len(detail) > auditDetailMaxLen {
		detail = detail[:auditDetailMaxLen]
	}
	if _, err := s.store.AppendAudit(server.AuditEntry{
		Actor:     actor,
		Action:    action,
		Target:    target,
		MachineID: machineID,
		Detail:    detail,
		Result:    result,
	}); err != nil {
		s.logf("error", "audit", "写入审计失败（%s %s）：%v", action, target, err)
	}
}

// audit 以当前登录用户为操作者追加审计记录。
func (s *Server) audit(r *ghttp.Request, action, target, machineID, detail, result string) {
	s.auditWith(actorOf(r), action, target, machineID, detail, result)
}

// parseIntDefault 解析非负整数，失败返回默认值。
func parseIntDefault(raw string, def int) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return n
}

// pathID 解析路径参数 :id 为正整数。
func pathID(r *ghttp.Request) (int64, bool) {
	raw := strings.TrimSpace(r.Get("id").String())
	if raw == "" {
		return 0, false
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

// handleListAudit 处理 GET /api/v1/audit（仅 admin）。
func (s *Server) handleListAudit(r *ghttp.Request) {
	limit := parseIntDefault(r.GetQuery("limit").String(), auditDefaultLimit)
	if limit <= 0 {
		limit = auditDefaultLimit
	}
	if limit > auditMaxLimit {
		limit = auditMaxLimit
	}
	entries, err := s.store.ListAudit(limit, strings.TrimSpace(r.GetQuery("actor").String()), strings.TrimSpace(r.GetQuery("action").String()))
	if err != nil {
		writeErr(r, http.StatusInternalServerError, "查询审计日志失败："+err.Error())
		return
	}
	if entries == nil {
		entries = []server.AuditEntry{}
	}
	writeJSON(r, http.StatusOK, map[string]any{"entries": entries})
}
