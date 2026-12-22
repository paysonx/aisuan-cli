// Package server 实现 AISUAN 交付服务端：HTTP API、SQLite 存储、SSH/SFTP 下发与
// WebSocket PTY 终端转发。服务器端不主动发现节点，全部节点信息来自被测机主动上报。
package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"aisuan/internal/contract"
	"aisuan/internal/webui"
)

const (
	defaultOnlineWindow = 90 * time.Second
	defaultExecTimeout  = 60 * time.Second
	maxExecTimeout      = 600 * time.Second
	maxJSONBodyBytes    = 1 << 20
)

// Option 用于定制 Server 的可注入依赖（时钟、拨号器、在线判定窗口等）。
type Option func(*Server)

// WithClock 注入时钟（测试用）。
func WithClock(now func() time.Time) Option { return func(s *Server) { s.now = now } }

// WithOnlineWindow 设置心跳在线判定窗口，默认 90 秒。
func WithOnlineWindow(d time.Duration) Option {
	return func(s *Server) {
		if d > 0 {
			s.onlineWindow = d
		}
	}
}

// WithWebHandler 覆盖静态前端处理器（传 nil 表示不挂载前端，仅提供 API）。
func WithWebHandler(h http.Handler) Option { return func(s *Server) { s.web = h } }

// Server 持有存储、SSH 拨号器与 HTTP 路由。
type Server struct {
	store        *Store
	dialer       Dialer
	now          func() time.Time
	onlineWindow time.Duration
	web          http.Handler
	mux          *http.ServeMux
}

// New 创建服务端实例。dialer 为空时使用 RealDialer（不校验证书的内网第一版）。
func New(store *Store, dialer Dialer, opts ...Option) *Server {
	if store == nil {
		panic("server.New: store 不能为空")
	}
	if dialer == nil {
		dialer = RealDialer{}
	}
	s := &Server{
		store:        store,
		dialer:       dialer,
		now:          time.Now,
		onlineWindow: defaultOnlineWindow,
	}
	for _, opt := range opts {
		opt(s)
	}
	if s.web == nil {
		s.web = webui.Handler()
	}
	s.mux = http.NewServeMux()
	s.routes()
	return s
}

// Handler 返回挂载全部 API 与内嵌前端的 http.Handler。
func (s *Server) Handler() http.Handler { return s.mux }

func (s *Server) routes() {
	m := s.mux
	m.HandleFunc("POST /api/v1/beacon", s.handleBeacon)
	m.HandleFunc("GET /api/v1/nodes", s.handleListNodes)
	m.HandleFunc("GET /api/v1/nodes/{id}", s.handleGetNode)
	m.HandleFunc("POST /api/v1/nodes/{id}/credentials", s.handleSaveCredentials)
	m.HandleFunc("POST /api/v1/nodes/{id}/exec", s.handleExec)
	m.HandleFunc("GET /api/v1/nodes/{id}/exec", s.handleExecHistory)
	m.HandleFunc("GET /api/v1/nodes/{id}/files", s.handleListFiles)
	m.HandleFunc("POST /api/v1/nodes/{id}/files/upload", s.handleUploadFile)
	m.HandleFunc("GET /api/v1/nodes/{id}/files/download", s.handleDownloadFile)
	m.HandleFunc("GET /api/v1/ws/ssh", s.handleSSHWebSocket)
	m.HandleFunc("POST /api/v1/reports", s.handleUploadReport)
	m.HandleFunc("GET /api/v1/reports", s.handleListReports)
	m.HandleFunc("GET /api/v1/reports/{id}", s.handleGetReport)
	m.HandleFunc("GET /api/v1/reports/{id}/download", s.handleDownloadReport)
	m.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "server_time": s.now().UTC()})
	})
	m.Handle("GET /", s.web)
}

// ---- 通用响应辅助 ----

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// decodeJSON 读取并解析 JSON 请求体（限制体积）。
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return errors.New("请求体过大")
		}
		if errors.Is(err, io.EOF) {
			return errors.New("请求体不能为空")
		}
		return errors.New("JSON 解析失败: " + err.Error())
	}
	return nil
}

// ---- 节点视图 ----

type nodeView struct {
	Node
	Online              bool       `json:"online"`
	HasCredentials      bool       `json:"has_credentials"`
	CredentialUsername  string     `json:"credential_username,omitempty"`
	CredentialAuthType  string     `json:"credential_auth_type,omitempty"`
	CredentialUpdatedAt *time.Time `json:"credential_updated_at,omitempty"`
}

type nodeDetail struct {
	nodeView
	RecentReports []Report     `json:"recent_reports"`
	RecentExecs   []ExecResult `json:"recent_execs"`
}

func (s *Server) isOnline(n Node) bool {
	return s.now().UTC().Sub(n.LastSeen) <= s.onlineWindow
}

func (s *Server) viewOf(n Node) (nodeView, error) {
	v := nodeView{Node: n, Online: s.isOnline(n)}
	cred, err := s.store.GetCredentials(n.MachineID)
	switch {
	case err == nil:
		v.HasCredentials = true
		v.CredentialUsername = cred.Username
		v.CredentialAuthType = cred.AuthType
		t := cred.UpdatedAt
		v.CredentialUpdatedAt = &t
	case errors.Is(err, ErrNotFound):
		// 未登记凭据属于正常状态
	default:
		return v, err
	}
	return v, nil
}

// ---- 心跳上报 ----

func (s *Server) handleBeacon(w http.ResponseWriter, r *http.Request) {
	var rep contract.NodeReport
	if err := decodeJSON(w, r, &rep); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(rep.MachineID) == "" {
		writeErr(w, http.StatusBadRequest, "machine_id 不能为空")
		return
	}
	if err := s.store.UpsertNode(rep); err != nil {
		writeErr(w, http.StatusInternalServerError, "记录心跳失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "machine_id": rep.MachineID})
}

// ---- 机器列表 / 详情 ----

func (s *Server) handleListNodes(w http.ResponseWriter, r *http.Request) {
	nodes, err := s.store.ListNodes()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询节点列表失败："+err.Error())
		return
	}
	views := make([]nodeView, 0, len(nodes))
	for _, n := range nodes {
		v, err := s.viewOf(n)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "查询凭据状态失败："+err.Error())
			return
		}
		views = append(views, v)
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodes": views})
}

func (s *Server) handleGetNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	node, err := s.store.GetNode(id)
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "节点不存在")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询节点失败："+err.Error())
		return
	}
	view, err := s.viewOf(node)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询凭据状态失败："+err.Error())
		return
	}
	reports, err := s.store.RecentReports(id, 5)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询最近报告失败："+err.Error())
		return
	}
	for i := range reports {
		reports[i].Manifest = nil // 详情页仅展示摘要，清单走报告详情接口
	}
	execs, err := s.store.ListExecResults(id, 10)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询执行历史失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, nodeDetail{nodeView: view, RecentReports: reports, RecentExecs: execs})
}

// ---- 凭据登记 ----

type credentialRequest struct {
	Username   string `json:"username"`
	AuthType   string `json:"auth_type"`
	Password   string `json:"password"`
	PrivateKey string `json:"private_key"`
}

func (s *Server) handleSaveCredentials(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.store.GetNode(id); errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "节点不存在")
		return
	} else if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询节点失败："+err.Error())
		return
	}
	var req credentialRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	req.AuthType = strings.TrimSpace(req.AuthType)
	if req.Username == "" {
		writeErr(w, http.StatusBadRequest, "username 不能为空")
		return
	}
	switch req.AuthType {
	case "password":
		if req.Password == "" {
			writeErr(w, http.StatusBadRequest, "密码认证需要填写 password")
			return
		}
		req.PrivateKey = "" // 密码认证不保留旧私钥
	case "key":
		if strings.TrimSpace(req.PrivateKey) == "" {
			writeErr(w, http.StatusBadRequest, "密钥认证需要填写 private_key")
			return
		}
		req.Password = ""
	default:
		writeErr(w, http.StatusBadRequest, "auth_type 只能是 password 或 key")
		return
	}
	err := s.store.SaveCredentials(Credentials{
		MachineID: id, Username: req.Username, AuthType: req.AuthType,
		Password: req.Password, PrivateKey: req.PrivateKey,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "保存凭据失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "machine_id": id, "username": req.Username, "auth_type": req.AuthType,
	})
}

// ---- SSH 目标组装 ----

var errNoCredentials = errors.New("该节点尚未登记 SSH 凭据，请先在节点详情页登记")

func (s *Server) targetFor(n Node, overrideUser string) (Target, error) {
	cred, err := s.store.GetCredentials(n.MachineID)
	if errors.Is(err, ErrNotFound) {
		return Target{}, errNoCredentials
	}
	if err != nil {
		return Target{}, err
	}
	host := ""
	for _, ip := range n.IPs {
		if v := strings.TrimSpace(ip); v != "" {
			host = v
			break
		}
	}
	if host == "" {
		host = strings.TrimSpace(n.Hostname)
	}
	if host == "" {
		return Target{}, errors.New("节点没有可用的 IP 或主机名")
	}
	user := strings.TrimSpace(overrideUser)
	if user == "" {
		user = cred.Username
	}
	return Target{
		MachineID: n.MachineID, Host: host, Port: 22,
		Username: user, Credentials: cred,
	}, nil
}

// ---- SSH 下发执行 ----

type execRequest struct {
	Cmd      string  `json:"cmd"`
	TimeoutS float64 `json:"timeout_s"`
}

func (s *Server) handleExec(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	node, err := s.store.GetNode(id)
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "节点不存在")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询节点失败："+err.Error())
		return
	}
	target, err := s.targetFor(node, "")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var req execRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Cmd = strings.TrimSpace(req.Cmd)
	if req.Cmd == "" {
		writeErr(w, http.StatusBadRequest, "cmd 不能为空")
		return
	}
	timeout := defaultExecTimeout
	if req.TimeoutS > 0 {
		timeout = time.Duration(req.TimeoutS * float64(time.Second))
	}
	if timeout > maxExecTimeout {
		timeout = maxExecTimeout
	}

	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	start := s.now()
	conn, err := s.dialer.Dial(ctx, target)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			writeErr(w, http.StatusGatewayTimeout, "SSH 连接超时")
			return
		}
		writeErr(w, http.StatusBadGateway, "SSH 连接失败："+err.Error())
		return
	}
	defer conn.Close()
	res, err := conn.Exec(ctx, req.Cmd)
	if err != nil {
		if errors.Is(err, ErrExecTimeout) || errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			writeErr(w, http.StatusGatewayTimeout, "远程命令执行超时")
			return
		}
		writeErr(w, http.StatusBadGateway, "远程命令执行失败："+err.Error())
		return
	}
	dur := res.Duration
	if dur <= 0 {
		dur = s.now().Sub(start)
	}
	if dur < 0 {
		dur = 0
	}
	stored, err := s.store.SaveExecResult(id, req.Cmd, res.ExitCode, res.Stdout, res.Stderr, dur.Milliseconds())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "保存执行结果失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stored)
}

func (s *Server) handleExecHistory(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.store.GetNode(id); errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "节点不存在")
		return
	} else if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询节点失败："+err.Error())
		return
	}
	list, err := s.store.ListExecResults(id, 20)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询执行历史失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": list})
}

// parseID 解析路径中的正整数 ID。
func parseID(raw string) (int64, bool) {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}
