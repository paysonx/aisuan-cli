package gfserver

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gogf/gf/v2/net/ghttp"
	"golang.org/x/crypto/bcrypt"

	"aisuan/internal/server"
)

const (
	// sessionTTL 是内存登录会话的有效期。
	sessionTTL = 24 * time.Hour
	// ctxKeySession / ctxKeyToken 保存认证中间件写入请求上下文的会话与令牌。
	ctxKeySession = "gfserver.session"
	ctxKeyToken   = "gfserver.token"
	// sessionPruneThreshold 是触发过期会话清理的会话数量阈值。
	sessionPruneThreshold = 256
	// maxPasswordBytes 是 bcrypt 能处理的最大密码字节数。
	maxPasswordBytes = 72
	// maxUsernameBytes 是用户名字节上限。
	maxUsernameBytes = 64

	defaultAdminUsername = "admin"
	defaultAdminPassword = "admin123"
)

// session 是保存在内存中的一次登录会话。
type session struct {
	Username  string
	Role      server.Role
	ExpiresAt time.Time
}

func (s session) expired(now time.Time) bool { return !now.Before(s.ExpiresAt) }

// sessionStore 是并发安全的 token→会话 映射（重启后会话自然失效）。
type sessionStore struct {
	mu     sync.Mutex
	tokens map[string]session
}

func newSessionStore() *sessionStore {
	return &sessionStore{tokens: make(map[string]session)}
}

func (st *sessionStore) create(username string, role server.Role, now time.Time) (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	token := hex.EncodeToString(buf)
	sess := session{Username: username, Role: role, ExpiresAt: now.Add(sessionTTL)}
	st.mu.Lock()
	defer st.mu.Unlock()
	st.pruneLocked(now)
	st.tokens[token] = sess
	return token, nil
}

func (st *sessionStore) pruneLocked(now time.Time) {
	if len(st.tokens) < sessionPruneThreshold {
		return
	}
	for token, sess := range st.tokens {
		if sess.expired(now) {
			delete(st.tokens, token)
		}
	}
}

func (st *sessionStore) lookup(token string, now time.Time) (session, bool) {
	token = strings.TrimSpace(token)
	if token == "" {
		return session{}, false
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	sess, ok := st.tokens[token]
	if !ok {
		return session{}, false
	}
	if sess.expired(now) {
		delete(st.tokens, token)
		return session{}, false
	}
	return sess, true
}

func (st *sessionStore) delete(token string) {
	token = strings.TrimSpace(token)
	if token == "" {
		return
	}
	st.mu.Lock()
	delete(st.tokens, token)
	st.mu.Unlock()
}

// roleSets 对应契约 §1 权限矩阵中的三组写权限。
var (
	rolesAdminOnly     = []server.Role{server.RoleAdmin}
	rolesAdminOperator = []server.Role{server.RoleAdmin, server.RoleOperator}
	rolesAdminReviewer = []server.Role{server.RoleAdmin, server.RoleReviewer}
)

func validRole(role server.Role) bool {
	switch role {
	case server.RoleAdmin, server.RoleOperator, server.RoleReviewer, server.RoleViewer:
		return true
	}
	return false
}

func validUsername(username string) bool {
	if username == "" || len(username) > maxUsernameBytes {
		return false
	}
	for i := 0; i < len(username); i++ {
		c := username[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '.', c == '_', c == '-':
		default:
			return false
		}
	}
	return true
}

// bearerToken 从 Authorization 头中提取 Bearer 令牌。
func (s *Server) bearerToken(r *ghttp.Request) string {
	raw := strings.TrimSpace(r.Header.Get("Authorization"))
	if raw == "" {
		return ""
	}
	parts := strings.Fields(raw)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return parts[1]
}

// sessionOf 返回认证中间件写入当前请求上下文的登录会话。
func sessionOf(r *ghttp.Request) (session, bool) {
	v := r.GetCtxVar(ctxKeySession)
	if v == nil || v.IsNil() {
		return session{}, false
	}
	sess, ok := v.Val().(session)
	return sess, ok
}

// actorOf 返回当前请求的操作者用户名；无会话（公开端点/CLI 后台动作）记为 system。
func actorOf(r *ghttp.Request) string {
	if sess, ok := sessionOf(r); ok && sess.Username != "" {
		return sess.Username
	}
	return "system"
}

// requireAuth 校验 Authorization: Bearer <token>，未登录或会话失效返回 401。
func (s *Server) requireAuth(next ghttp.HandlerFunc) ghttp.HandlerFunc {
	return func(r *ghttp.Request) {
		token := s.bearerToken(r)
		sess, ok := s.sessions.lookup(token, s.now())
		if !ok {
			writeErr(r, http.StatusUnauthorized, "未登录或登录已过期")
			return
		}
		r.SetCtxVar(ctxKeySession, sess)
		r.SetCtxVar(ctxKeyToken, token)
		next(r)
	}
}

// requireRole 在认证之上校验角色：未认证 401，角色不在允许集合内返回 403。
func (s *Server) requireRole(roles []server.Role, next ghttp.HandlerFunc) ghttp.HandlerFunc {
	return s.requireAuth(func(r *ghttp.Request) {
		sess, _ := sessionOf(r)
		for _, role := range roles {
			if sess.Role == role {
				next(r)
				return
			}
		}
		writeErr(r, http.StatusForbidden, "当前账号无权访问该接口")
	})
}

// seedDefaults 幂等写入内置数据：accounts 表为空时创建默认管理员 admin/admin123，
// presets 表为空时写入三个内置压测档位。与演示节点种子 seed() 相互独立。
func (s *Server) seedDefaults() {
	users, err := s.store.ListUsers()
	if err == nil && len(users) == 0 {
		hash, herr := bcrypt.GenerateFromPassword([]byte(defaultAdminPassword), bcrypt.DefaultCost)
		if herr != nil {
			s.logf("error", "seed", "生成默认管理员密码哈希失败：%v", herr)
		} else if _, cerr := s.store.CreateUser(defaultAdminUsername, string(hash), server.RoleAdmin); cerr != nil {
			s.logf("error", "seed", "创建默认管理员失败：%v", cerr)
		} else {
			s.logf("info", "seed", "已创建默认管理员账号：%s", defaultAdminUsername)
		}
	} else if err != nil {
		s.logf("warning", "seed", "读取账号列表失败：%v", err)
	}

	presets, perr := s.store.ListPresets()
	if perr == nil && len(presets) == 0 {
		builtin := builtinPresets()
		for _, preset := range builtin {
			if err := s.store.UpsertPreset(preset); err != nil {
				s.logf("error", "seed", "写入内置档位 %s 失败：%v", preset.Name, err)
			}
		}
		s.logf("info", "seed", "已写入 %d 个内置压测档位", len(builtin))
	} else if perr != nil {
		s.logf("warning", "seed", "读取档位列表失败：%v", perr)
	}
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// handleLogin 处理 POST /api/v1/auth/login（公开）。
func (s *Server) handleLogin(r *ghttp.Request) {
	var req loginRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(r, http.StatusBadRequest, "JSON 解析失败："+err.Error())
		return
	}
	username := strings.TrimSpace(req.Username)
	if username == "" || req.Password == "" {
		writeErr(r, http.StatusBadRequest, "用户名和密码不能为空")
		return
	}
	user, err := s.store.GetUserByUsername(username)
	if errors.Is(err, server.ErrNotFound) {
		s.auditWith(username, "login", username, "", "用户不存在", "failed")
		writeErr(r, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	if err != nil {
		writeErr(r, http.StatusInternalServerError, "查询账号失败："+err.Error())
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)) != nil {
		s.auditWith(username, "login", username, "", "密码错误", "failed")
		writeErr(r, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	token, err := s.sessions.create(user.Username, user.Role, s.now())
	if err != nil {
		writeErr(r, http.StatusInternalServerError, "创建登录会话失败："+err.Error())
		return
	}
	s.auditWith(user.Username, "login", user.Username, "", "登录成功", "success")
	s.logf("info", "auth", "用户登录：%s（%s）", user.Username, user.Role)
	writeJSON(r, http.StatusOK, map[string]any{
		"token":    token,
		"username": user.Username,
		"role":     user.Role,
	})
}

// handleLogout 处理 POST /api/v1/auth/logout。
func (s *Server) handleLogout(r *ghttp.Request) {
	sess, _ := sessionOf(r)
	if v := r.GetCtxVar(ctxKeyToken); v != nil && !v.IsNil() {
		s.sessions.delete(v.String())
	}
	s.audit(r, "logout", sess.Username, "", "退出登录", "success")
	writeJSON(r, http.StatusOK, map[string]any{"ok": true})
}

// handleMe 处理 GET /api/v1/auth/me。
func (s *Server) handleMe(r *ghttp.Request) {
	sess, _ := sessionOf(r)
	writeJSON(r, http.StatusOK, map[string]any{
		"username": sess.Username,
		"role":     sess.Role,
	})
}

// handleListUsers 处理 GET /api/v1/users（仅 admin）。
func (s *Server) handleListUsers(r *ghttp.Request) {
	users, err := s.store.ListUsers()
	if err != nil {
		writeErr(r, http.StatusInternalServerError, "查询账号列表失败："+err.Error())
		return
	}
	if users == nil {
		users = []server.User{}
	}
	writeJSON(r, http.StatusOK, map[string]any{"users": users})
}

type createUserRequest struct {
	Username string      `json:"username"`
	Password string      `json:"password"`
	Role     server.Role `json:"role"`
}

// handleCreateUser 处理 POST /api/v1/users（仅 admin）。
func (s *Server) handleCreateUser(r *ghttp.Request) {
	var req createUserRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(r, http.StatusBadRequest, "JSON 解析失败："+err.Error())
		return
	}
	username := strings.TrimSpace(req.Username)
	if !validUsername(username) {
		writeErr(r, http.StatusBadRequest, "用户名仅支持字母、数字、点、下划线与连字符（1-64 位）")
		return
	}
	if req.Password == "" {
		writeErr(r, http.StatusBadRequest, "密码不能为空")
		return
	}
	if len(req.Password) > maxPasswordBytes {
		writeErr(r, http.StatusBadRequest, "密码长度不能超过 72 字节")
		return
	}
	if !validRole(req.Role) {
		writeErr(r, http.StatusBadRequest, "role 仅支持 admin、operator、reviewer 或 viewer")
		return
	}
	if _, err := s.store.GetUserByUsername(username); err == nil {
		writeErr(r, http.StatusBadRequest, "用户名已存在："+username)
		return
	} else if !errors.Is(err, server.ErrNotFound) {
		writeErr(r, http.StatusInternalServerError, "查询账号失败："+err.Error())
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		writeErr(r, http.StatusInternalServerError, "生成密码哈希失败："+err.Error())
		return
	}
	user, err := s.store.CreateUser(username, string(hash), req.Role)
	if err != nil {
		s.audit(r, "user.create", username, "", "role="+string(req.Role), "failed")
		writeErr(r, http.StatusInternalServerError, "创建账号失败："+err.Error())
		return
	}
	s.audit(r, "user.create", user.Username, "", "role="+string(user.Role), "success")
	s.logf("info", "auth", "创建账号：%s（%s）", user.Username, user.Role)
	writeJSON(r, http.StatusOK, map[string]any{"user": user})
}

type updateUserRequest struct {
	Role     *string `json:"role"`
	Password *string `json:"password"`
}

// handleUpdateUser 处理 PUT /api/v1/users/:id（仅 admin）。
func (s *Server) handleUpdateUser(r *ghttp.Request) {
	id, ok := pathID(r)
	if !ok {
		writeErr(r, http.StatusBadRequest, "用户 ID 无效")
		return
	}
	user, err := s.store.GetUser(id)
	if errors.Is(err, server.ErrNotFound) {
		writeErr(r, http.StatusNotFound, "用户不存在")
		return
	}
	if err != nil {
		writeErr(r, http.StatusInternalServerError, "查询账号失败："+err.Error())
		return
	}
	var req updateUserRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(r, http.StatusBadRequest, "JSON 解析失败："+err.Error())
		return
	}
	var role *server.Role
	if req.Role != nil {
		trimmed := strings.TrimSpace(*req.Role)
		parsed := server.Role(trimmed)
		if !validRole(parsed) {
			writeErr(r, http.StatusBadRequest, "role 仅支持 admin、operator、reviewer 或 viewer")
			return
		}
		role = &parsed
	}
	var passwordHash *string
	if req.Password != nil {
		if *req.Password == "" {
			writeErr(r, http.StatusBadRequest, "密码不能为空")
			return
		}
		if len(*req.Password) > maxPasswordBytes {
			writeErr(r, http.StatusBadRequest, "密码长度不能超过 72 字节")
			return
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(*req.Password), bcrypt.DefaultCost)
		if err != nil {
			writeErr(r, http.StatusInternalServerError, "生成密码哈希失败："+err.Error())
			return
		}
		encoded := string(hash)
		passwordHash = &encoded
	}
	if role == nil && passwordHash == nil {
		writeJSON(r, http.StatusOK, map[string]any{"user": user})
		return
	}
	updated, err := s.store.UpdateUser(id, passwordHash, role)
	if err != nil {
		s.audit(r, "user.update", user.Username, "", "更新账号失败："+err.Error(), "failed")
		writeErr(r, http.StatusInternalServerError, "更新账号失败："+err.Error())
		return
	}
	detail := ""
	if role != nil {
		detail = "role: " + string(user.Role) + "→" + string(*role)
	}
	if passwordHash != nil {
		if detail != "" {
			detail += "；"
		}
		detail += "重置密码"
	}
	s.audit(r, "user.update", user.Username, "", detail, "success")
	s.logf("info", "auth", "更新账号：%s（%s）", user.Username, detail)
	writeJSON(r, http.StatusOK, map[string]any{"user": updated})
}

// handleDeleteUser 处理 DELETE /api/v1/users/:id（仅 admin）。
func (s *Server) handleDeleteUser(r *ghttp.Request) {
	id, ok := pathID(r)
	if !ok {
		writeErr(r, http.StatusBadRequest, "用户 ID 无效")
		return
	}
	user, err := s.store.GetUser(id)
	if errors.Is(err, server.ErrNotFound) {
		writeErr(r, http.StatusNotFound, "用户不存在")
		return
	}
	if err != nil {
		writeErr(r, http.StatusInternalServerError, "查询账号失败："+err.Error())
		return
	}
	if err := s.store.DeleteUser(id); err != nil {
		writeErr(r, http.StatusInternalServerError, "删除账号失败："+err.Error())
		return
	}
	s.audit(r, "user.delete", user.Username, "", "删除账号", "success")
	s.logf("info", "auth", "删除账号：%s", user.Username)
	writeJSON(r, http.StatusOK, map[string]any{"ok": true})
}
