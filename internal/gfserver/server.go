// Package gfserver 是 AISUAN 交付服务端基于 GoFrame (gogf/gf/v2) 的演示实现。
//
// 它复用 internal/server 的 SQLite 持久层（OpenStore / Store 及 Node / ExecResult /
// Report 类型）与 internal/contract 的心跳载荷，用 ghttp 重写 HTTP API，并内嵌一套
// 重设计的后台管理前端。本包仅用于演示 GoFrame 作为服务端框架的可行性，不替代
// internal/server 的生产实现。
package gfserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"

	"aisuan/internal/contract"
	"aisuan/internal/server"
)

const (
	defaultOnlineWindowS = 90
	minOnlineWindowS     = 10
	maxOnlineWindowS     = 604800
	defaultExecTimeoutS  = 60
	minExecTimeoutS      = 5
	maxExecTimeoutS      = 3600

	settingOnlineWindowS = "online_window_s"
	settingExecTimeoutS  = "exec_timeout_s"

	version       = "demo-gf-0.1.0"
	maxLogEntries = 500
)

// Config 暴露给前端「系统设置」区块的运行配置。
type Config struct {
	Listen        string `json:"listen"`
	DataDir       string `json:"data_dir"`
	OnlineWindowS int    `json:"online_window_s"`
	ExecTimeoutS  int    `json:"exec_timeout_s"`
	Version       string `json:"version"`
}

// LogEntry 是「采集日志」区块展示的服务器事件。
type LogEntry struct {
	Time    string `json:"time"`
	Level   string `json:"level"` // info | success | warning | error
	Source  string `json:"source"`
	Message string `json:"message"`
}

// Server 持有存储、运行配置与内存事件日志。
type Server struct {
	store *server.Store
	cfg   Config
	cfgMu sync.RWMutex

	dialer         server.Dialer
	terminalDialer server.Dialer
	now            func() time.Time
	startedAt      time.Time

	// sessions 是内存登录会话（token→会话），重启后失效。
	sessions *sessionStore
	// taskMu 保护 taskCancels（任务 ID→取消函数）。
	taskMu      sync.Mutex
	taskCancels map[int64]context.CancelFunc
	// pollInterval 是轮询远端压测任务状态的间隔（默认 2s，测试可缩短）。
	pollInterval time.Duration
	// logPollInterval 是运行中压测任务同步完整日志的间隔（默认 30s，测试可缩短）。
	logPollInterval time.Duration
	// taskRefreshers 是运行中压测任务的手动日志刷新函数（任务 ID→读取远端 run.log）。
	taskRefreshers map[int64]func(context.Context) string

	mu   sync.Mutex
	logs []LogEntry
}

// New 创建演示服务端实例；seed 为 true 且库为空时写入演示种子数据。
func New(store *server.Store, cfg Config, seed bool) *Server {
	if cfg.DataDir == "" {
		cfg.DataDir = store.DataDir()
	}
	if cfg.Listen == "" {
		cfg.Listen = ":8080"
	}
	if cfg.OnlineWindowS <= 0 {
		cfg.OnlineWindowS = defaultOnlineWindowS
	}
	if cfg.ExecTimeoutS <= 0 {
		cfg.ExecTimeoutS = defaultExecTimeoutS
	}
	cfg.Version = version
	s := &Server{
		store:           store,
		cfg:             cfg,
		dialer:          server.RealDialer{},
		terminalDialer:  &terminalDialer{store: store},
		now:             time.Now,
		sessions:        newSessionStore(),
		taskCancels:     make(map[int64]context.CancelFunc),
		taskRefreshers:  make(map[int64]func(context.Context) string),
		pollInterval:    defaultPollInterval,
		logPollInterval: defaultStressLogPollInterval,
	}
	s.loadSettings()
	s.startedAt = s.now().UTC()
	s.logf("info", "server", "AISUAN 交付服务端（GoFrame 演示）启动，监听 %s", cfg.Listen)
	if seed {
		s.seed()
	}
	s.seedDefaults()
	s.resumeRunningTasks()
	return s
}

// loadSettings 从 Store 读取持久化配置；无法解析或越界的值忽略并沿用当前值。
func (s *Server) loadSettings() {
	if v, err := s.store.GetSetting(settingOnlineWindowS); err == nil {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil &&
			n >= minOnlineWindowS && n <= maxOnlineWindowS {
			s.cfg.OnlineWindowS = n
		}
	}
	if v, err := s.store.GetSetting(settingExecTimeoutS); err == nil {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil &&
			n >= minExecTimeoutS && n <= maxExecTimeoutS {
			s.cfg.ExecTimeoutS = n
		}
	}
}

func (s *Server) onlineWindow() time.Duration {
	s.cfgMu.RLock()
	defer s.cfgMu.RUnlock()
	return time.Duration(s.cfg.OnlineWindowS) * time.Second
}

func (s *Server) execTimeout() time.Duration {
	s.cfgMu.RLock()
	defer s.cfgMu.RUnlock()
	return time.Duration(s.cfg.ExecTimeoutS) * time.Second
}

// Run 配置并启动 GoFrame HTTP 服务器，阻塞直到收到退出信号并完成优雅关闭。
func (s *Server) Run() error {
	srv := g.Server()
	srv.SetAddr(s.cfg.Listen)
	srv.SetAccessLogEnabled(false)
	srv.SetErrorLogEnabled(false)
	s.routes(srv)
	s.logf("info", "server", "Web 界面就绪：http://%s/", displayAddr(s.cfg.Listen))
	srv.Run()
	return nil
}

// ---- 路由 ----

func (s *Server) routes(srv *ghttp.Server) {
	srv.BindHandler("GET:/api/v1/terminal", s.handleTerminal)
	// 公开端点：探活与节点心跳（心跳由节点 CLI 周期上报，无人类会话）。
	srv.BindHandler("GET:/api/v1/health", s.handleHealth)
	srv.BindHandler("POST:/api/v1/beacon", s.handleBeacon)

	// 认证：登录公开；登出与 me 需要已登录会话。
	srv.BindHandler("POST:/api/v1/auth/login", s.handleLogin)
	srv.BindHandler("POST:/api/v1/auth/logout", s.requireAuth(s.handleLogout))
	srv.BindHandler("GET:/api/v1/auth/me", s.requireAuth(s.handleMe))

	// 账号管理：仅 admin（契约 §1）。
	srv.BindHandler("GET:/api/v1/users", s.requireRole(rolesAdminOnly, s.handleListUsers))
	srv.BindHandler("POST:/api/v1/users", s.requireRole(rolesAdminOnly, s.handleCreateUser))
	srv.BindHandler("PUT:/api/v1/users/:id", s.requireRole(rolesAdminOnly, s.handleUpdateUser))
	srv.BindHandler("DELETE:/api/v1/users/:id", s.requireRole(rolesAdminOnly, s.handleDeleteUser))

	// 压测档位：读需登录；写限 admin/reviewer。
	srv.BindHandler("GET:/api/v1/presets", s.requireAuth(s.handleListPresets))
	srv.BindHandler("POST:/api/v1/presets", s.requireRole(rolesAdminReviewer, s.handleCreatePreset))
	srv.BindHandler("PUT:/api/v1/presets/:name", s.requireRole(rolesAdminReviewer, s.handleUpdatePreset))
	srv.BindHandler("DELETE:/api/v1/presets/:name", s.requireRole(rolesAdminReviewer, s.handleDeletePreset))

	// 交付流程与任务：读需登录；跑步骤/取消任务限 admin/operator；复核限 admin/reviewer。
	srv.BindHandler("GET:/api/v1/nodes/:id/steps", s.requireAuth(s.handleListSteps))
	srv.BindHandler("GET:/api/v1/nodes/:id/report", s.requireRole(rolesAdminOperator, s.handleCollectReport))
	srv.BindHandler("POST:/api/v1/nodes/:id/steps/:step/run", s.requireRole(rolesAdminOperator, s.handleRunStep))
	srv.BindHandler("POST:/api/v1/nodes/:id/review", s.requireRole(rolesAdminReviewer, s.handleReview))
	srv.BindHandler("GET:/api/v1/tasks", s.requireAuth(s.handleListTasks))
	srv.BindHandler("GET:/api/v1/tasks/:id", s.requireAuth(s.handleGetTask))
	srv.BindHandler("GET:/api/v1/tasks/:id/log/download", s.requireAuth(s.handleDownloadTaskLog))
	srv.BindHandler("POST:/api/v1/tasks/:id/log/refresh", s.requireAuth(s.handleRefreshTaskLog))
	srv.BindHandler("POST:/api/v1/tasks/:id/cancel", s.requireRole(rolesAdminOperator, s.handleCancelTask))

	// 审计日志：仅 admin。
	srv.BindHandler("GET:/api/v1/audit", s.requireRole(rolesAdminOnly, s.handleListAudit))

	// 既有端点：除 /health 与 /beacon 外全部需登录；写操作按 §1 权限矩阵限权。
	srv.BindHandler("GET:/api/v1/nodes", s.requireAuth(s.handleListNodes))
	srv.BindHandler("GET:/api/v1/nodes/:id", s.requireAuth(s.handleGetNode))
	srv.BindHandler("DELETE:/api/v1/nodes/:id", s.requireRole(rolesAdminOperator, s.handleDeleteNode))
	srv.BindHandler("POST:/api/v1/nodes/:id/credentials", s.requireRole(rolesAdminOperator, s.handleSaveCredentials))
	srv.BindHandler("GET:/api/v1/exec", s.requireAuth(s.handleListExec))
	srv.BindHandler("GET:/api/v1/exec/:id", s.requireAuth(s.handleGetExec))
	srv.BindHandler("DELETE:/api/v1/exec/:id", s.requireRole(rolesAdminOperator, s.handleDeleteExec))
	srv.BindHandler("POST:/api/v1/exec/:id/retry", s.requireRole(rolesAdminOperator, s.handleRetryExec))
	srv.BindHandler("GET:/api/v1/reports", s.requireAuth(s.handleListReports))
	srv.BindHandler("GET:/api/v1/reports/:id", s.requireAuth(s.handleGetReport))
	srv.BindHandler("DELETE:/api/v1/reports/:id", s.requireRole(rolesAdminOperator, s.handleDeleteReport))
	srv.BindHandler("GET:/api/v1/reports/:id/download", s.requireAuth(s.handleDownloadReport))
	srv.BindHandler("GET:/api/v1/logs", s.requireAuth(s.handleLogs))
	srv.BindHandler("GET:/api/v1/config", s.requireAuth(s.handleConfig))
	srv.BindHandler("PUT:/api/v1/config", s.requireRole(rolesAdminOnly, s.handleUpdateConfig))
	srv.BindHandler("GET:/api/v1/dashboard", s.requireAuth(s.handleDashboard))
	registerStatic(srv)
}

// ---- 通用响应辅助 ----

func writeJSON(r *ghttp.Request, status int, v any) {
	r.Response.WriteHeader(status)
	r.Response.WriteJson(v)
}

func writeErr(r *ghttp.Request, status int, msg string) {
	writeJSON(r, status, map[string]string{"error": msg})
}

// decodeJSON 读取并限制 JSON 请求体（与 internal/server 一致，上限 1 MiB）。
func decodeJSON(r *ghttp.Request, dst any) error {
	body := io.LimitReader(r.Body, 1<<20)
	dec := json.NewDecoder(body)
	if err := dec.Decode(dst); err != nil {
		if err == io.EOF {
			return errEmptyBody
		}
		return err
	}
	return nil
}

var errEmptyBody = errors.New("请求体不能为空")

func (s *Server) online(lastSeen time.Time) bool {
	return s.now().Sub(lastSeen) <= s.onlineWindow()
}

// ---- 节点视图 ----

type nodeView struct {
	server.Node
	Online         bool `json:"online"`
	HasCredentials bool `json:"has_credentials"`
}

func (s *Server) viewOf(n server.Node) nodeView {
	hasCredentials := false
	if _, err := s.store.GetCredentials(n.MachineID); err == nil {
		hasCredentials = true
	}
	return nodeView{Node: n, Online: s.online(n.LastSeen), HasCredentials: hasCredentials}
}

// ---- 心跳上报 ----

func (s *Server) handleBeacon(r *ghttp.Request) {
	var rep contract.NodeReport
	if err := decodeJSON(r, &rep); err != nil {
		writeErr(r, 400, "JSON 解析失败："+err.Error())
		return
	}
	if strings.TrimSpace(rep.MachineID) == "" {
		writeErr(r, 400, "machine_id 不能为空")
		return
	}
	if err := s.store.UpsertNode(rep); err != nil {
		writeErr(r, 500, "记录心跳失败："+err.Error())
		return
	}
	s.logf("success", "beacon", "收到心跳：%s（%s）", rep.MachineID, rep.Hostname)
	writeJSON(r, 200, map[string]any{"ok": true, "machine_id": rep.MachineID})
}

// ---- 机器列表 / 详情 ----

// parsePage 解析列表分页参数：非法值回退默认值，page_size 上限 100。
func parsePage(r *ghttp.Request, defaultSize int) (page, size int) {
	page = r.Get("page").Int()
	if page < 1 {
		page = 1
	}
	size = r.Get("page_size").Int()
	if size < 1 {
		size = defaultSize
	}
	if size > 100 {
		size = 100
	}
	return page, size
}

// pageSlice 按 1 起始页码切片；越界或空结果返回非 nil 空切片。
func pageSlice[T any](items []T, page, size int) []T {
	if page < 1 || size < 1 {
		return []T{}
	}
	// 先判断页码范围再相乘，避免极大 page 导致整数溢出回绕。
	if page-1 > len(items)/size {
		return []T{}
	}
	start := (page - 1) * size
	if start >= len(items) {
		return []T{}
	}
	end := start + size
	if end > len(items) {
		end = len(items)
	}
	out := make([]T, end-start)
	copy(out, items[start:end])
	return out
}

// nodeMatchesQuery 判断节点是否命中 q（小写子串匹配 machine_id / hostname / 任一 IP / os）。
func nodeMatchesQuery(n server.Node, q string) bool {
	if q == "" {
		return true
	}
	if strings.Contains(strings.ToLower(n.MachineID), q) ||
		strings.Contains(strings.ToLower(n.Hostname), q) ||
		strings.Contains(strings.ToLower(n.OS), q) {
		return true
	}
	for _, ip := range n.IPs {
		if strings.Contains(strings.ToLower(ip), q) {
			return true
		}
	}
	return false
}

func (s *Server) handleListNodes(r *ghttp.Request) {
	nodes, err := s.store.ListNodes()
	if err != nil {
		writeErr(r, 500, "查询节点列表失败："+err.Error())
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.Get("q").String()))
	status := r.Get("status").String()
	sortKey := r.Get("sort").String()

	views := make([]nodeView, 0, len(nodes))
	for _, n := range nodes {
		v := s.viewOf(n)
		if status == "online" && !v.Online {
			continue
		}
		if status == "offline" && v.Online {
			continue
		}
		if !nodeMatchesQuery(v.Node, q) {
			continue
		}
		views = append(views, v)
	}

	switch sortKey {
	case "last_seen_asc":
		sort.SliceStable(views, func(i, j int) bool {
			if views[i].LastSeen.Equal(views[j].LastSeen) {
				return views[i].MachineID < views[j].MachineID
			}
			return views[i].LastSeen.Before(views[j].LastSeen)
		})
	case "machine_id_asc":
		sort.SliceStable(views, func(i, j int) bool {
			return views[i].MachineID < views[j].MachineID
		})
	case "machine_id_desc":
		sort.SliceStable(views, func(i, j int) bool {
			return views[i].MachineID > views[j].MachineID
		})
	default: // last_seen_desc 及未知排序回退
		sort.SliceStable(views, func(i, j int) bool {
			if views[i].LastSeen.Equal(views[j].LastSeen) {
				return views[i].MachineID < views[j].MachineID
			}
			return views[i].LastSeen.After(views[j].LastSeen)
		})
	}

	page, size := parsePage(r, 10)
	writeJSON(r, 200, map[string]any{
		"nodes":     pageSlice(views, page, size),
		"total":     len(views),
		"page":      page,
		"page_size": size,
	})
}

type nodeDetail struct {
	nodeView
	RecentReports []server.Report     `json:"recent_reports"`
	RecentExecs   []server.ExecResult `json:"recent_execs"`
}

func (s *Server) handleGetNode(r *ghttp.Request) {
	id := r.Get("id").String()
	node, err := s.store.GetNode(id)
	if err == server.ErrNotFound {
		writeErr(r, 404, "节点不存在")
		return
	}
	if err != nil {
		writeErr(r, 500, "查询节点失败："+err.Error())
		return
	}
	reports, err := s.store.RecentReports(id, 5)
	if err != nil {
		writeErr(r, 500, "查询最近报告失败："+err.Error())
		return
	}
	for i := range reports {
		reports[i].Manifest = nil
		reports[i].StoredPath = ""
	}
	execs, err := s.store.ListExecResults(id, 10)
	if err != nil {
		writeErr(r, 500, "查询执行历史失败："+err.Error())
		return
	}
	writeJSON(r, 200, nodeDetail{
		nodeView:      s.viewOf(node),
		RecentReports: reports,
		RecentExecs:   execs,
	})
}

// handleDeleteNode 删除节点及其凭据；历史执行记录与报告保留。
func (s *Server) handleDeleteNode(r *ghttp.Request) {
	id := r.Get("id").String()
	if err := s.store.DeleteNode(id); err != nil {
		if errors.Is(err, server.ErrNotFound) {
			writeErr(r, 404, "节点不存在")
			return
		}
		writeErr(r, 500, "删除节点失败："+err.Error())
		return
	}
	s.logf("success", "nodes", "删除节点：%s", id)
	s.audit(r, "node.delete", id, id, "删除节点及其 SSH 凭据", "success")
	writeJSON(r, 200, map[string]any{"ok": true})
}

type credentialRequest struct {
	Username   string `json:"username"`
	AuthType   string `json:"auth_type"`
	Password   string `json:"password"`
	PrivateKey string `json:"private_key"`
}

// handleSaveCredentials 登记（覆盖）节点 SSH 凭据；响应绝不回显密码或私钥。
func (s *Server) handleSaveCredentials(r *ghttp.Request) {
	id := r.Get("id").String()
	var req credentialRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(r, 400, "JSON 解析失败："+err.Error())
		return
	}
	if _, err := s.store.GetNode(id); err != nil {
		if errors.Is(err, server.ErrNotFound) {
			writeErr(r, 404, "节点不存在")
			return
		}
		writeErr(r, 500, "查询节点失败："+err.Error())
		return
	}
	username := strings.TrimSpace(req.Username)
	if username == "" {
		writeErr(r, 400, "username 不能为空")
		return
	}
	if req.AuthType != "password" && req.AuthType != "key" {
		writeErr(r, 400, "auth_type 仅支持 password 或 key")
		return
	}
	if req.AuthType == "password" && req.Password == "" {
		writeErr(r, 400, "密码不能为空")
		return
	}
	if req.AuthType == "key" && req.PrivateKey == "" {
		writeErr(r, 400, "私钥不能为空")
		return
	}
	creds := server.Credentials{
		MachineID: id,
		Username:  username,
		AuthType:  req.AuthType,
	}
	if req.AuthType == "password" {
		creds.Password = req.Password
	} else {
		creds.PrivateKey = req.PrivateKey
	}
	if err := s.store.SaveCredentials(creds); err != nil {
		writeErr(r, 500, "保存凭据失败："+err.Error())
		return
	}
	s.logf("success", "credentials", "登记 SSH 凭据：%s（%s@%s）", id, username, req.AuthType)
	s.audit(r, "credentials.save", id, id, "登记 SSH 凭据（"+req.AuthType+"）", "success")
	writeJSON(r, 200, map[string]any{
		"ok":         true,
		"machine_id": id,
		"username":   username,
		"auth_type":  req.AuthType,
	})
}

// ---- 执行历史 ----

// execMatchesQuery 判断执行记录是否命中 q（小写子串匹配 cmd / machine_id）。
func execMatchesQuery(r server.ExecResult, q string) bool {
	if q == "" {
		return true
	}
	return strings.Contains(strings.ToLower(r.Cmd), q) ||
		strings.Contains(strings.ToLower(r.MachineID), q)
}

func (s *Server) handleListExec(r *ghttp.Request) {
	results, err := s.store.ListAllExecResults(1000)
	if err != nil {
		writeErr(r, 500, "查询执行历史失败："+err.Error())
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.Get("q").String()))
	status := r.Get("status").String()
	machineID := r.Get("machine_id").String()
	sortKey := r.Get("sort").String()

	filtered := make([]server.ExecResult, 0, len(results))
	for _, item := range results {
		if status == "success" && item.ExitCode != 0 {
			continue
		}
		if status == "failed" && item.ExitCode == 0 {
			continue
		}
		if machineID != "" && item.MachineID != machineID {
			continue
		}
		if !execMatchesQuery(item, q) {
			continue
		}
		filtered = append(filtered, item)
	}

	switch sortKey {
	case "created_asc":
		sort.SliceStable(filtered, func(i, j int) bool {
			if filtered[i].CreatedAt.Equal(filtered[j].CreatedAt) {
				return filtered[i].ID < filtered[j].ID
			}
			return filtered[i].CreatedAt.Before(filtered[j].CreatedAt)
		})
	case "duration_desc":
		sort.SliceStable(filtered, func(i, j int) bool {
			if filtered[i].DurationMs == filtered[j].DurationMs {
				if filtered[i].CreatedAt.Equal(filtered[j].CreatedAt) {
					return filtered[i].ID > filtered[j].ID
				}
				return filtered[i].CreatedAt.After(filtered[j].CreatedAt)
			}
			return filtered[i].DurationMs > filtered[j].DurationMs
		})
	case "duration_asc":
		sort.SliceStable(filtered, func(i, j int) bool {
			if filtered[i].DurationMs == filtered[j].DurationMs {
				if filtered[i].CreatedAt.Equal(filtered[j].CreatedAt) {
					return filtered[i].ID < filtered[j].ID
				}
				return filtered[i].CreatedAt.Before(filtered[j].CreatedAt)
			}
			return filtered[i].DurationMs < filtered[j].DurationMs
		})
	default: // created_desc 及未知排序回退
		sort.SliceStable(filtered, func(i, j int) bool {
			if filtered[i].CreatedAt.Equal(filtered[j].CreatedAt) {
				return filtered[i].ID > filtered[j].ID
			}
			return filtered[i].CreatedAt.After(filtered[j].CreatedAt)
		})
	}

	page, size := parsePage(r, 10)
	writeJSON(r, 200, map[string]any{
		"results":   pageSlice(filtered, page, size),
		"total":     len(filtered),
		"page":      page,
		"page_size": size,
	})
}

func (s *Server) handleGetExec(r *ghttp.Request) {
	exec, err := s.store.GetExecResult(r.Get("id").Int64())
	if errors.Is(err, server.ErrNotFound) {
		writeErr(r, 404, "执行记录不存在")
		return
	}
	if err != nil {
		writeErr(r, 500, "查询执行记录失败："+err.Error())
		return
	}
	writeJSON(r, 200, exec)
}

func (s *Server) handleDeleteExec(r *ghttp.Request) {
	id := r.Get("id").Int64()
	if err := s.store.DeleteExecResult(id); err != nil {
		if errors.Is(err, server.ErrNotFound) {
			writeErr(r, 404, "执行记录不存在")
			return
		}
		writeErr(r, 500, "删除执行记录失败："+err.Error())
		return
	}
	s.logf("success", "exec", "删除执行记录：#%d", id)
	writeJSON(r, 200, map[string]any{"ok": true})
}

// handleRetryExec 使用已登记凭据对原命令发起一次真实 SSH 重跑，并保存为一条新执行记录；
// 原记录保持不变。非零退出码视为正常结果（200 + 落库），仅拨号/执行通道错误或超时映射为 502/504。
func (s *Server) handleRetryExec(r *ghttp.Request) {
	orig, err := s.store.GetExecResult(r.Get("id").Int64())
	if errors.Is(err, server.ErrNotFound) {
		writeErr(r, 404, "执行记录不存在")
		return
	}
	if err != nil {
		writeErr(r, 500, "查询执行记录失败："+err.Error())
		return
	}

	node, err := s.store.GetNode(orig.MachineID)
	if errors.Is(err, server.ErrNotFound) {
		writeErr(r, 404, "节点不存在")
		return
	}
	if err != nil {
		writeErr(r, 500, "查询节点失败："+err.Error())
		return
	}

	creds, err := s.store.GetCredentials(orig.MachineID)
	if errors.Is(err, server.ErrNotFound) {
		writeErr(r, 400, "该节点尚未登记 SSH 凭据，无法重跑")
		return
	}
	if err != nil {
		writeErr(r, 500, "查询凭据失败："+err.Error())
		return
	}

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
	target := server.Target{
		MachineID:   orig.MachineID,
		Host:        host,
		Port:        22,
		Username:    creds.Username,
		Credentials: creds,
	}

	ctx, cancel := context.WithTimeout(r.Context(), s.execTimeout())
	defer cancel()

	conn, err := s.dialer.Dial(ctx, target)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			writeErr(r, 504, "重跑超时："+err.Error())
			return
		}
		writeErr(r, 502, "SSH 连接失败："+err.Error())
		return
	}
	defer conn.Close()

	res, err := conn.Exec(ctx, orig.Cmd)
	if err != nil {
		if errors.Is(err, server.ErrExecTimeout) || errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			writeErr(r, 504, "重跑超时："+err.Error())
			return
		}
		writeErr(r, 502, "SSH 执行失败："+err.Error())
		return
	}

	saved, err := s.store.SaveExecResult(orig.MachineID, orig.Cmd, res.ExitCode, res.Stdout, res.Stderr, res.Duration.Milliseconds())
	if err != nil {
		writeErr(r, 500, "保存执行结果失败："+err.Error())
		return
	}
	s.logf("success", "retry", "重跑执行记录 #%d → 新记录 #%d：%s（退出码 %d）", orig.ID, saved.ID, orig.MachineID, saved.ExitCode)
	writeJSON(r, 200, saved)
}

// ---- 报告 ----

// reportMatchesQuery 判断报告是否命中 q（小写子串匹配 filename / machine_id）。
func reportMatchesQuery(rep server.Report, q string) bool {
	if q == "" {
		return true
	}
	return strings.Contains(strings.ToLower(rep.Filename), q) ||
		strings.Contains(strings.ToLower(rep.MachineID), q)
}

func (s *Server) handleListReports(r *ghttp.Request) {
	reports, err := s.store.ListReports()
	if err != nil {
		writeErr(r, 500, "查询报告失败："+err.Error())
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.Get("q").String()))
	machineID := r.Get("machine_id").String()

	filtered := make([]server.Report, 0, len(reports))
	for _, rep := range reports {
		if machineID != "" && rep.MachineID != machineID {
			continue
		}
		if !reportMatchesQuery(rep, q) {
			continue
		}
		// 列表项不返回 manifest 与归档路径；Manifest 为 nil 时由 omitempty 抑制。
		rep.Manifest = nil
		rep.StoredPath = ""
		filtered = append(filtered, rep)
	}

	page, size := parsePage(r, 10)
	writeJSON(r, 200, map[string]any{
		"reports":   pageSlice(filtered, page, size),
		"total":     len(filtered),
		"page":      page,
		"page_size": size,
	})
}

// handleDeleteReport 删除报告元数据并清理对应归档文件；DB 删除是权威结果，
// 归档文件缺失忽略，其他删除错误仅记录 warning 日志不影响成功响应。
func (s *Server) handleDeleteReport(r *ghttp.Request) {
	id := r.Get("id").Int64()
	report, err := s.store.GetReport(id)
	if errors.Is(err, server.ErrNotFound) {
		writeErr(r, 404, "报告不存在")
		return
	}
	if err != nil {
		writeErr(r, 500, "查询报告失败："+err.Error())
		return
	}
	if err := s.store.DeleteReport(id); err != nil {
		if errors.Is(err, server.ErrNotFound) {
			writeErr(r, 404, "报告不存在")
			return
		}
		writeErr(r, 500, "删除报告失败："+err.Error())
		return
	}
	if report.StoredPath != "" {
		if err := os.Remove(report.StoredPath); err != nil && !os.IsNotExist(err) {
			// 不记录归档路径与底层错误文本，避免经 /api/v1/logs 泄漏内部路径。
			s.logf("warning", "reports", "删除报告归档文件失败 #%d（%s）", id, report.Filename)
		}
	}
	s.logf("success", "reports", "删除报告 #%d（%s）", id, report.Filename)
	s.audit(r, "report.delete", fmt.Sprintf("report#%d", id), report.MachineID, "删除报告："+report.Filename, "success")
	writeJSON(r, 200, map[string]any{"ok": true})
}

func (s *Server) handleGetReport(r *ghttp.Request) {
	id := r.Get("id").Int64()
	report, err := s.store.GetReport(id)
	if err == server.ErrNotFound {
		writeErr(r, 404, "报告不存在")
		return
	}
	if err != nil {
		writeErr(r, 500, "查询报告失败："+err.Error())
		return
	}
	writeJSON(r, 200, report)
}

func (s *Server) handleDownloadReport(r *ghttp.Request) {
	id := r.Get("id").Int64()
	report, err := s.store.GetReport(id)
	if err == server.ErrNotFound {
		writeErr(r, 404, "报告不存在")
		return
	}
	if err != nil {
		writeErr(r, 500, "查询报告失败："+err.Error())
		return
	}
	if report.StoredPath == "" {
		writeErr(r, 404, "该报告暂无归档文件")
		return
	}
	r.Response.ServeFileDownload(report.StoredPath, report.Filename)
}

// ---- 仪表盘聚合 ----

// dashboardResponse 是 GET /api/v1/dashboard 的聚合响应，全部数据来自真实 Store 与运行时状态。
type dashboardResponse struct {
	GeneratedAt    time.Time           `json:"generated_at"`
	Nodes          dashboardNodes      `json:"nodes"`
	Execs          dashboardExecs      `json:"execs"`
	Reports        dashboardReports    `json:"reports"`
	Trend          []trendPoint        `json:"trend"`
	OsDistribution []osDistItem        `json:"os_distribution"`
	RecentExecs    []server.ExecResult `json:"recent_execs"`
	RecentReports  []server.Report     `json:"recent_reports"`
	RecentLogs     []LogEntry          `json:"recent_logs"`
	Deliveries     []dashboardDelivery `json:"deliveries"`
}

// dashboardDelivery 是首页机器清单的一行：机器当前交付阶段与查看入口所需信息。
type dashboardDelivery struct {
	MachineID      string                     `json:"machine_id"`
	Hostname       string                     `json:"hostname"`
	IPs            []string                   `json:"ips"`
	Online         bool                       `json:"online"`
	HasCredentials bool                       `json:"has_credentials"`
	Stage          string                     `json:"stage"`
	CurrentStep    string                     `json:"current_step"`
	StepStatus     string                     `json:"step_status"`
	NeedsAttention bool                       `json:"needs_attention"`
	Steps          []server.DeliveryStepState `json:"steps"`
}

type dashboardNodes struct {
	Total      int     `json:"total"`
	Online     int     `json:"online"`
	Offline    int     `json:"offline"`
	OnlineRate float64 `json:"online_rate"`
}

type dashboardExecs struct {
	Total       int     `json:"total"`
	Success     int     `json:"success"`
	Failed      int     `json:"failed"`
	SuccessRate float64 `json:"success_rate"`
}

type dashboardReports struct {
	Total     int   `json:"total"`
	TotalSize int64 `json:"total_size"`
}

type trendPoint struct {
	Date        string  `json:"date"`
	Execs       int     `json:"execs"`
	Success     int     `json:"success"`
	Failed      int     `json:"failed"`
	SuccessRate float64 `json:"success_rate"`
}

type osDistItem struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// round1 将数值四舍五入保留一位小数（用于百分比指标）。
func round1(x float64) float64 {
	return math.Round(x*10) / 10
}

// rate 返回 part/total 的百分比（0–100，保留一位小数）；空分母返回 0。
func rate(part, total int) float64 {
	if total == 0 {
		return 0
	}
	return round1(float64(part) / float64(total) * 100)
}

// handleDashboard 聚合节点在线情况、执行成败、报告体量、近 7 天趋势、OS 分布与最新动态。
func (s *Server) handleDashboard(r *ghttp.Request) {
	now := s.now()

	nodes, err := s.store.ListNodes()
	if err != nil {
		writeErr(r, 500, "查询节点列表失败："+err.Error())
		return
	}
	allSteps, err := s.store.ListAllSteps()
	if err != nil {
		writeErr(r, 500, "查询交付步骤失败："+err.Error())
		return
	}
	stepsByMachine := make(map[string][]server.DeliveryStepState, len(nodes))
	for _, stepState := range allSteps {
		stepsByMachine[stepState.MachineID] = append(stepsByMachine[stepState.MachineID], stepState)
	}
	for machineID, states := range stepsByMachine {
		stepsByMachine[machineID] = mergeLegacySteps(states)
	}
	execs, err := s.store.ListAllExecResults(1000)
	if err != nil {
		writeErr(r, 500, "查询执行历史失败："+err.Error())
		return
	}
	reports, err := s.store.ListReports()
	if err != nil {
		writeErr(r, 500, "查询报告失败："+err.Error())
		return
	}

	nodeAgg := dashboardNodes{Total: len(nodes)}
	for _, n := range nodes {
		if s.online(n.LastSeen) {
			nodeAgg.Online++
		}
	}
	nodeAgg.Offline = nodeAgg.Total - nodeAgg.Online
	nodeAgg.OnlineRate = rate(nodeAgg.Online, nodeAgg.Total)

	execAgg := dashboardExecs{Total: len(execs)}
	for _, e := range execs {
		if e.ExitCode == 0 {
			execAgg.Success++
		} else {
			execAgg.Failed++
		}
	}
	execAgg.SuccessRate = rate(execAgg.Success, execAgg.Total)

	reportAgg := dashboardReports{Total: len(reports)}
	for _, rep := range reports {
		reportAgg.TotalSize += rep.Size
	}

	// 近 7 天趋势：按 now 所在时区的自然日分桶（今天往前 6 天，固定 7 项）。
	loc := now.Location()
	trend := make([]trendPoint, 7)
	dayIndex := make(map[string]int, 7)
	for i := 0; i < 7; i++ {
		date := now.AddDate(0, 0, i-6).Format("2006-01-02")
		trend[i] = trendPoint{Date: date}
		dayIndex[date] = i
	}
	for _, e := range execs {
		i, ok := dayIndex[e.CreatedAt.In(loc).Format("2006-01-02")]
		if !ok {
			continue // 7 天之外的执行只计入总数，不计入趋势
		}
		trend[i].Execs++
		if e.ExitCode == 0 {
			trend[i].Success++
		} else {
			trend[i].Failed++
		}
	}
	for i := range trend {
		trend[i].SuccessRate = rate(trend[i].Success, trend[i].Execs)
	}

	// OS 分布：数量降序，数量相同按名称升序。
	osCounts := make(map[string]int, len(nodes))
	for _, n := range nodes {
		osCounts[n.OS]++
	}
	osDist := make([]osDistItem, 0, len(osCounts))
	for name, count := range osCounts {
		osDist = append(osDist, osDistItem{Name: name, Count: count})
	}
	sort.Slice(osDist, func(i, j int) bool {
		if osDist[i].Count != osDist[j].Count {
			return osDist[i].Count > osDist[j].Count
		}
		return osDist[i].Name < osDist[j].Name
	})

	// 最新执行 5 条（ListAllExecResults 已是最新在前）。
	recentExecs := make([]server.ExecResult, 0, 5)
	for i := 0; i < len(execs) && i < 5; i++ {
		recentExecs = append(recentExecs, execs[i])
	}

	// 最新报告 5 条（ListReports 已是最新在前），列表不返回 manifest 与归档路径。
	recentReports := make([]server.Report, 0, 5)
	for i := 0; i < len(reports) && i < 5; i++ {
		rep := reports[i]
		rep.Manifest = nil
		rep.StoredPath = ""
		recentReports = append(recentReports, rep)
	}

	// 最新日志 5 条：s.logs 按追加顺序（最旧→最新）保存，这里在锁内逆序拷贝。
	s.mu.Lock()
	n := len(s.logs)
	recentLogs := make([]LogEntry, 0, 5)
	for i := n - 1; i >= 0 && len(recentLogs) < 5; i-- {
		recentLogs = append(recentLogs, s.logs[i])
	}
	s.mu.Unlock()

	deliveries := make([]dashboardDelivery, 0, len(nodes))
	for _, n := range nodes {
		v := s.viewOf(n)
		machineSteps := stepsByMachine[n.MachineID]
		if machineSteps == nil {
			machineSteps = []server.DeliveryStepState{}
		}
		ips := n.IPs
		if ips == nil {
			ips = []string{}
		}
		stage, curStep, stepStatus := deliveryStage(machineSteps)
		deliveries = append(deliveries, dashboardDelivery{
			MachineID:      n.MachineID,
			Hostname:       n.Hostname,
			IPs:            ips,
			Online:         v.Online,
			HasCredentials: v.HasCredentials,
			Stage:          stage,
			CurrentStep:    curStep,
			StepStatus:     stepStatus,
			NeedsAttention: stage == "待复核" || stage == "失败待重跑",
			Steps:          machineSteps,
		})
	}

	writeJSON(r, 200, dashboardResponse{
		GeneratedAt:    now.UTC(),
		Nodes:          nodeAgg,
		Execs:          execAgg,
		Reports:        reportAgg,
		Trend:          trend,
		OsDistribution: osDist,
		RecentExecs:    recentExecs,
		RecentReports:  recentReports,
		RecentLogs:     recentLogs,
		Deliveries:     deliveries,
	})
}

var deliveryStepOrder = []server.DeliveryStep{
	server.StepPrecheck,
	server.StepCollect,
	server.StepStress,
	server.StepSecondCollect,
	server.StepReview,
}

var deliveryStepShortNames = map[server.DeliveryStep]string{
	server.StepPrecheck:      "预检",
	server.StepCollect:       "采集",
	server.StepStress:        "压测",
	server.StepSecondCollect: "二次采集",
	server.StepReview:        "复核",
}

// deliveryStage 按五步交付流程计算机器当前阶段、当前步骤与步骤状态。
func deliveryStage(steps []server.DeliveryStepState) (stage, currentStep, stepStatus string) {
	if len(steps) == 0 {
		return "未开始", "", ""
	}
	byStep := make(map[server.DeliveryStep]server.DeliveryStepState, len(steps))
	for _, st := range steps {
		byStep[st.Step] = st
	}
	for _, step := range deliveryStepOrder {
		if st, ok := byStep[step]; ok && st.Status == server.StepFailed {
			return "失败待重跑", string(step), string(st.Status)
		}
	}
	// 有步骤正在执行时优先显示"进行中"：重跑早期步骤不会重置下游的 review 状态，
	// 若不先判断 running，会误显示"待复核"。
	for _, step := range deliveryStepOrder {
		if st, ok := byStep[step]; ok && st.Status == server.StepRunning {
			return deliveryStepShortNames[step] + "中", string(step), string(st.Status)
		}
	}
	if st, ok := byStep[server.StepReview]; ok && st.Status == server.StepReviewPending {
		return "待复核", string(server.StepReview), string(st.Status)
	}
	completed := 0
	for _, step := range deliveryStepOrder {
		st, ok := byStep[step]
		short := deliveryStepShortNames[step]
		if ok && st.Status == server.StepSuccess {
			completed++
			continue
		}
		if completed == 0 {
			if ok {
				return "未开始", string(step), string(st.Status)
			}
			return "未开始", "", ""
		}
		if ok {
			return "待" + short, string(step), string(st.Status)
		}
		return "待" + short, string(step), string(server.StepPending)
	}
	return "已完成", "", ""
}

// ---- 采集日志 / 配置 / 健康 ----

// handleLogs 返回采集日志的筛选分页结果。s.logs 按追加顺序保存（最旧→最新），
// 这里在锁内逆序拷贝后再于锁外过滤与分页，保证输出按最新在前且不持有锁做字符串处理。
func (s *Server) handleLogs(r *ghttp.Request) {
	s.mu.Lock()
	n := len(s.logs)
	all := make([]LogEntry, n)
	for i := 0; i < n; i++ {
		all[n-1-i] = s.logs[i]
	}
	s.mu.Unlock()

	q := strings.ToLower(strings.TrimSpace(r.Get("q").String()))
	level := r.Get("level").String()
	switch level {
	case "info", "success", "warning", "error":
	default: // 未知 level 回退为不过滤
		level = ""
	}
	source := r.Get("source").String()

	filtered := make([]LogEntry, 0, len(all))
	for _, entry := range all {
		if level != "" && entry.Level != level {
			continue
		}
		if source != "" && entry.Source != source {
			continue
		}
		if q != "" &&
			!strings.Contains(strings.ToLower(entry.Message), q) &&
			!strings.Contains(strings.ToLower(entry.Source), q) {
			continue
		}
		filtered = append(filtered, entry)
	}

	page, size := parsePage(r, 50)
	writeJSON(r, 200, map[string]any{
		"logs":      pageSlice(filtered, page, size),
		"total":     len(filtered),
		"page":      page,
		"page_size": size,
	})
}

type configView struct {
	Config
	UptimeS    int64     `json:"uptime_s"`
	ServerTime time.Time `json:"server_time"`
}

func (s *Server) snapshotConfig() configView {
	s.cfgMu.RLock()
	cfg := s.cfg
	s.cfgMu.RUnlock()
	now := s.now().UTC()
	uptime := now.Sub(s.startedAt)
	if uptime < 0 {
		uptime = 0
	}
	return configView{
		Config:     cfg,
		UptimeS:    int64(uptime.Seconds()),
		ServerTime: now,
	}
}

func (s *Server) handleConfig(r *ghttp.Request) {
	writeJSON(r, 200, s.snapshotConfig())
}

func (s *Server) handleUpdateConfig(r *ghttp.Request) {
	var req struct {
		OnlineWindowS *int `json:"online_window_s"`
		ExecTimeoutS  *int `json:"exec_timeout_s"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(r, 400, "JSON 解析失败："+err.Error())
		return
	}

	// 整个读取-校验-落库-更新内存流程持写锁，避免并发 PUT 互相覆盖或丢失更新。
	s.cfgMu.Lock()
	if req.OnlineWindowS != nil {
		if *req.OnlineWindowS < minOnlineWindowS || *req.OnlineWindowS > maxOnlineWindowS {
			s.cfgMu.Unlock()
			writeErr(r, 400, "在线判定窗口必须在 10–604800 秒之间")
			return
		}
	}
	if req.ExecTimeoutS != nil {
		if *req.ExecTimeoutS < minExecTimeoutS || *req.ExecTimeoutS > maxExecTimeoutS {
			s.cfgMu.Unlock()
			writeErr(r, 400, "执行超时必须在 5–3600 秒之间")
			return
		}
	}
	if req.OnlineWindowS != nil {
		if err := s.store.SetSetting(settingOnlineWindowS, strconv.Itoa(*req.OnlineWindowS)); err != nil {
			s.cfgMu.Unlock()
			s.audit(r, "config.update", "config", "", "online_window_s="+strconv.Itoa(*req.OnlineWindowS), "failed")
			writeErr(r, 500, "保存配置失败："+err.Error())
			return
		}
		s.cfg.OnlineWindowS = *req.OnlineWindowS
	}
	if req.ExecTimeoutS != nil {
		if err := s.store.SetSetting(settingExecTimeoutS, strconv.Itoa(*req.ExecTimeoutS)); err != nil {
			s.cfgMu.Unlock()
			s.audit(r, "config.update", "config", "", "exec_timeout_s="+strconv.Itoa(*req.ExecTimeoutS), "failed")
			writeErr(r, 500, "保存配置失败："+err.Error())
			return
		}
		s.cfg.ExecTimeoutS = *req.ExecTimeoutS
	}
	s.cfgMu.Unlock()
	changes := make([]string, 0, 2)
	if req.OnlineWindowS != nil {
		changes = append(changes, "online_window_s="+strconv.Itoa(*req.OnlineWindowS))
	}
	if req.ExecTimeoutS != nil {
		changes = append(changes, "exec_timeout_s="+strconv.Itoa(*req.ExecTimeoutS))
	}
	if len(changes) > 0 {
		s.audit(r, "config.update", "config", "", strings.Join(changes, "，"), "success")
		s.logf("info", "config", "更新系统设置：%s", strings.Join(changes, "，"))
	}
	writeJSON(r, 200, s.snapshotConfig())
}

func (s *Server) handleHealth(r *ghttp.Request) {
	writeJSON(r, 200, map[string]any{"ok": true, "server_time": s.now().UTC()})
}

// ---- 内存事件日志 ----

func (s *Server) logf(level, source, format string, args ...any) {
	msg := format
	if len(args) > 0 {
		msg = fmt.Sprintf(format, args...)
	}
	s.mu.Lock()
	s.logs = append(s.logs, LogEntry{
		Time:    s.now().UTC().Format(time.RFC3339),
		Level:   level,
		Source:  source,
		Message: msg,
	})
	if len(s.logs) > maxLogEntries {
		s.logs = s.logs[len(s.logs)-maxLogEntries:]
	}
	s.mu.Unlock()
	log.Printf("[%s] %s", level, msg)
}

// displayAddr 将监听地址转换为便于访问的主机形式（0.0.0.0/:port → 127.0.0.1:port）。
func displayAddr(listen string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return listen
	}
	if host == "" || host == "::" || host == "0.0.0.0" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}
