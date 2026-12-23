// Package gfserver 是 AISUAN 交付服务端基于 GoFrame (gogf/gf/v2) 的演示实现。
//
// 它复用 internal/server 的 SQLite 持久层（OpenStore / Store 及 Node / ExecResult /
// Report 类型）与 internal/contract 的心跳载荷，用 ghttp 重写 HTTP API，并内嵌一套
// 重设计的后台管理前端。本包仅用于演示 GoFrame 作为服务端框架的可行性，不替代
// internal/server 的生产实现。
package gfserver

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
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

	dialer    server.Dialer
	now       func() time.Time
	startedAt time.Time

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
		store:  store,
		cfg:    cfg,
		dialer: server.RealDialer{},
		now:    time.Now,
	}
	s.loadSettings()
	s.startedAt = s.now().UTC()
	s.logf("info", "server", "AISUAN 交付服务端（GoFrame 演示）启动，监听 %s", cfg.Listen)
	if seed {
		s.seed()
	}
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
	srv.BindHandler("POST:/api/v1/beacon", s.handleBeacon)
	srv.BindHandler("GET:/api/v1/nodes", s.handleListNodes)
	srv.BindHandler("GET:/api/v1/nodes/:id", s.handleGetNode)
	srv.BindHandler("GET:/api/v1/exec", s.handleListExec)
	srv.BindHandler("GET:/api/v1/reports", s.handleListReports)
	srv.BindHandler("GET:/api/v1/reports/:id", s.handleGetReport)
	srv.BindHandler("GET:/api/v1/reports/:id/download", s.handleDownloadReport)
	srv.BindHandler("GET:/api/v1/logs", s.handleLogs)
	srv.BindHandler("GET:/api/v1/config", s.handleConfig)
	srv.BindHandler("PUT:/api/v1/config", s.handleUpdateConfig)
	srv.BindHandler("GET:/api/v1/health", s.handleHealth)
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
	Online bool `json:"online"`
}

func (s *Server) viewOf(n server.Node) nodeView {
	return nodeView{Node: n, Online: s.online(n.LastSeen)}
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

func (s *Server) handleListNodes(r *ghttp.Request) {
	nodes, err := s.store.ListNodes()
	if err != nil {
		writeErr(r, 500, "查询节点列表失败："+err.Error())
		return
	}
	views := make([]nodeView, 0, len(nodes))
	for _, n := range nodes {
		views = append(views, s.viewOf(n))
	}
	writeJSON(r, 200, map[string]any{"nodes": views})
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
		nodeView:       s.viewOf(node),
		RecentReports:  reports,
		RecentExecs:    execs,
	})
}

// ---- 执行历史（全局最近） ----

func (s *Server) handleListExec(r *ghttp.Request) {
	results, err := s.store.ListAllExecResults(50)
	if err != nil {
		writeErr(r, 500, "查询执行历史失败："+err.Error())
		return
	}
	writeJSON(r, 200, map[string]any{"results": results})
}

// ---- 报告 ----

func (s *Server) handleListReports(r *ghttp.Request) {
	reports, err := s.store.ListReports()
	if err != nil {
		writeErr(r, 500, "查询报告失败："+err.Error())
		return
	}
	for i := range reports {
		reports[i].StoredPath = ""
	}
	writeJSON(r, 200, map[string]any{"reports": reports})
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

// ---- 采集日志 / 配置 / 健康 ----

func (s *Server) handleLogs(r *ghttp.Request) {
	s.mu.Lock()
	out := make([]LogEntry, len(s.logs))
	copy(out, s.logs)
	s.mu.Unlock()
	writeJSON(r, 200, map[string]any{"logs": out})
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
			writeErr(r, 500, "保存配置失败："+err.Error())
			return
		}
		s.cfg.OnlineWindowS = *req.OnlineWindowS
	}
	if req.ExecTimeoutS != nil {
		if err := s.store.SetSetting(settingExecTimeoutS, strconv.Itoa(*req.ExecTimeoutS)); err != nil {
			s.cfgMu.Unlock()
			writeErr(r, 500, "保存配置失败："+err.Error())
			return
		}
		s.cfg.ExecTimeoutS = *req.ExecTimeoutS
	}
	s.cfgMu.Unlock()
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
