package gfserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"aisuan/internal/server"
)

// doAs 以指定令牌发起请求；token 为空表示不带 Authorization 头（不自动附加测试令牌）。
func doAs(t *testing.T, method, url, token string, body any) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("序列化请求体失败: %v", err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("构造请求失败: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s 请求失败: %v", method, url, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("读取响应失败: %v", err)
	}
	return resp.StatusCode, b
}

// loginAs 通过 /api/v1/auth/login 登录并返回令牌。
func loginAs(t *testing.T, base, username, password string) string {
	t.Helper()
	status, body := doAs(t, "POST", base+"/api/v1/auth/login", "", map[string]any{
		"username": username, "password": password,
	})
	if status != 200 {
		t.Fatalf("登录 %s 失败: %d %s", username, status, body)
	}
	var resp struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &resp); err != nil || resp.Token == "" {
		t.Fatalf("解析登录响应失败: %v %s", err, body)
	}
	return resp.Token
}

// mustCreateUser 在存储中直接创建一个 bcrypt 密码用户。
func mustCreateUser(t *testing.T, s *Server, username, password string, role server.Role) server.User {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("bcrypt: %v", err)
	}
	u, err := s.store.CreateUser(username, string(hash), role)
	if err != nil {
		t.Fatalf("创建用户 %s 失败: %v", username, err)
	}
	return u
}

func TestAuthLoginMeLogoutAndHealth(t *testing.T) {
	fixed := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	_, base := startTestServer(t, true, func() time.Time { return fixed })

	// 健康检查公开
	if status, _ := doAs(t, "GET", base+"/api/v1/health", "", nil); status != 200 {
		t.Fatalf("health 应公开 200，得到 %d", status)
	}
	// 未登录访问受保护端点 → 401
	if status, _ := doAs(t, "GET", base+"/api/v1/nodes", "", nil); status != 401 {
		t.Fatalf("未登录 GET /nodes 应 401，得到 %d", status)
	}
	// 错误密码 → 401
	if status, _ := doAs(t, "POST", base+"/api/v1/auth/login", "", map[string]any{"username": "admin", "password": "wrong"}); status != 401 {
		t.Fatalf("错误密码登录应 401，得到 %d", status)
	}
	// 空用户名密码 → 400
	if status, _ := doAs(t, "POST", base+"/api/v1/auth/login", "", map[string]any{"username": "", "password": ""}); status != 400 {
		t.Fatalf("空凭据登录应 400，得到 %d", status)
	}

	token := loginAs(t, base, "admin", "admin123")
	// me
	status, body := doAs(t, "GET", base+"/api/v1/auth/me", token, nil)
	if status != 200 {
		t.Fatalf("me 失败: %d %s", status, body)
	}
	me := decodeBody[struct {
		Username string `json:"username"`
		Role     string `json:"role"`
	}](t, body)
	if me.Username != "admin" || me.Role != "admin" {
		t.Fatalf("me 返回不符: %+v", me)
	}
	// 登出后令牌失效
	if status, _ := doAs(t, "POST", base+"/api/v1/auth/logout", token, nil); status != 200 {
		t.Fatalf("logout 失败: %d", status)
	}
	if status, _ := doAs(t, "GET", base+"/api/v1/auth/me", token, nil); status != 401 {
		t.Fatalf("登出后 me 应 401，得到 %d", status)
	}
}

func TestRBACMatrix(t *testing.T) {
	fixed := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, true, func() time.Time { return fixed })
	mustCreateUser(t, s, "viewer1", "pw123456", server.RoleViewer)
	mustCreateUser(t, s, "operator1", "pw123456", server.RoleOperator)
	mustCreateUser(t, s, "reviewer1", "pw123456", server.RoleReviewer)

	admin := loginAs(t, base, "admin", "admin123")
	viewer := loginAs(t, base, "viewer1", "pw123456")
	operator := loginAs(t, base, "operator1", "pw123456")
	reviewer := loginAs(t, base, "reviewer1", "pw123456")

	// 提供节点与凭据，用于观测“放行后进入业务校验”的 4xx（404/400）与 403 的区别。
	seedNode := func(id string) {
		if status, body := doAs(t, "POST", base+"/api/v1/beacon", "", map[string]any{
			"machine_id": id, "hostname": "host-" + id, "ips": []string{"10.0.0.1"}, "os": "linux",
		}); status != 200 {
			t.Fatalf("beacon 失败: %d %s", status, body)
		}
	}
	seedNode("n1")

	type check struct {
		name   string
		token  string
		method string
		path   string
		body   any
		want   int // 0 表示只要求“非 403 且非 401”
	}
	unknownNode := "no-such-node"
	checks := []check{
		// viewer：只读
		{"viewer read nodes", viewer, "GET", "/api/v1/nodes", nil, 200},
		{"viewer read presets", viewer, "GET", "/api/v1/presets", nil, 200},
		{"viewer read steps", viewer, "GET", "/api/v1/nodes/n1/steps", nil, 200},
		{"viewer read tasks", viewer, "GET", "/api/v1/tasks", nil, 200},
		{"viewer read audit", viewer, "GET", "/api/v1/audit", nil, 403},
		{"viewer write preset", viewer, "POST", "/api/v1/presets", map[string]any{"name": "x", "profile": map[string]any{"name": "gpuburn", "tools": []any{map[string]any{"name": "gpuburn", "duration": 60}}}}, 403},
		{"viewer run step", viewer, "POST", "/api/v1/nodes/n1/steps/precheck/run", nil, 403},
		{"viewer review", viewer, "POST", "/api/v1/nodes/n1/review", map[string]any{"conclusion": "pass"}, 403},
		{"viewer cancel task", viewer, "POST", "/api/v1/tasks/1/cancel", nil, 403},
		{"viewer delete node", viewer, "DELETE", "/api/v1/nodes/" + unknownNode, nil, 403},
		{"viewer credentials", viewer, "POST", "/api/v1/nodes/n1/credentials", map[string]any{"username": "root", "auth_type": "password", "password": "x"}, 403},
		{"viewer update config", viewer, "PUT", "/api/v1/config", map[string]any{"online_window_s": 90}, 403},
		{"viewer list users", viewer, "GET", "/api/v1/users", nil, 403},
		// operator：读 + 执行 + 取消，不可复核/管档位/管账号/改配置
		{"operator run unknown node", operator, "POST", "/api/v1/nodes/" + unknownNode + "/steps/precheck/run", nil, 404},
		{"operator run unknown step", operator, "POST", "/api/v1/nodes/n1/steps/nope/run", nil, 400},
		{"operator review", operator, "POST", "/api/v1/nodes/n1/review", map[string]any{"conclusion": "pass"}, 403},
		{"operator delete node", operator, "DELETE", "/api/v1/nodes/" + unknownNode, nil, 404},
		{"operator preset", operator, "POST", "/api/v1/presets", map[string]any{"name": "op-p", "profile": map[string]any{"name": "gpuburn", "tools": []any{map[string]any{"name": "gpuburn", "duration": 60}}}}, 403},
		{"operator list users", operator, "GET", "/api/v1/users", nil, 403},
		{"operator update config", operator, "PUT", "/api/v1/config", map[string]any{"online_window_s": 90}, 403},
		// reviewer：复核 + 管档位，不可执行/管账号/改配置
		{"reviewer review unknown node", reviewer, "POST", "/api/v1/nodes/" + unknownNode + "/review", map[string]any{"conclusion": "pass"}, 404},
		{"reviewer run step", reviewer, "POST", "/api/v1/nodes/n1/steps/precheck/run", nil, 403},
		{"reviewer delete node", reviewer, "DELETE", "/api/v1/nodes/n1", nil, 403},
		{"reviewer list users", reviewer, "GET", "/api/v1/users", nil, 403},
		{"reviewer update config", reviewer, "PUT", "/api/v1/config", map[string]any{"online_window_s": 90}, 403},
		// admin：全权
		{"admin list users", admin, "GET", "/api/v1/users", nil, 200},
		{"admin read audit", admin, "GET", "/api/v1/audit", nil, 200},
		{"admin update config", admin, "PUT", "/api/v1/config", map[string]any{"online_window_s": 90}, 200},
	}
	for _, c := range checks {
		status, body := doAs(t, c.method, base+c.path, c.token, c.body)
		if status == 401 {
			t.Errorf("%s: 不应 401（%s）", c.name, body)
			continue
		}
		if c.want != 0 {
			if status != c.want {
				t.Errorf("%s: 期望 %d 得到 %d（%s）", c.name, c.want, status, body)
			}
		} else if status == 403 {
			t.Errorf("%s: 不应 403（%s）", c.name, body)
		}
	}
}

func TestUserCRUDAndAudit(t *testing.T) {
	fixed := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	_, base := startTestServer(t, true, func() time.Time { return fixed })
	admin := loginAs(t, base, "admin", "admin123")

	// 创建用户
	status, body := doAs(t, "POST", base+"/api/v1/users", admin, map[string]any{
		"username": "alice", "password": "secret1", "role": "viewer",
	})
	if status != 200 {
		t.Fatalf("创建用户失败: %d %s", status, body)
	}
	created := decodeBody[struct {
		User server.User `json:"user"`
	}](t, body)
	if created.User.ID <= 0 || created.User.Username != "alice" || created.User.Role != server.RoleViewer {
		t.Fatalf("创建用户返回不符: %+v", created.User)
	}
	if created.User.PasswordHash != "" {
		t.Fatalf("响应不应泄露密码哈希")
	}
	// 重复用户名 → 400
	if status, _ := doAs(t, "POST", base+"/api/v1/users", admin, map[string]any{
		"username": "alice", "password": "secret1", "role": "viewer",
	}); status != 400 {
		t.Fatalf("重复用户名应 400，得到 %d", status)
	}
	// 非法角色 → 400
	if status, _ := doAs(t, "POST", base+"/api/v1/users", admin, map[string]any{
		"username": "bob", "password": "secret1", "role": "root",
	}); status != 400 {
		t.Fatalf("非法角色应 400，得到 %d", status)
	}

	// 列表含 alice
	status, body = doAs(t, "GET", base+"/api/v1/users", admin, nil)
	if status != 200 {
		t.Fatalf("用户列表失败: %d %s", status, body)
	}
	list := decodeBody[struct {
		Users []server.User `json:"users"`
	}](t, body)
	found := false
	for _, u := range list.Users {
		if u.Username == "alice" {
			found = true
		}
		if u.PasswordHash != "" {
			t.Fatalf("列表不应包含密码哈希")
		}
	}
	if !found {
		t.Fatalf("用户列表缺少 alice")
	}

	// 改角色（密码不变）
	path := fmt.Sprintf("%s/api/v1/users/%d", base, created.User.ID)
	if status, body := doAs(t, "PUT", path, admin, map[string]any{"role": "reviewer"}); status != 200 {
		t.Fatalf("改角色失败: %d %s", status, body)
	}
	aliceLogin := loginAs(t, base, "alice", "secret1")
	status, body = doAs(t, "GET", base+"/api/v1/auth/me", aliceLogin, nil)
	if status != 200 {
		t.Fatalf("alice me 失败: %d %s", status, body)
	}
	me := decodeBody[struct {
		Role string `json:"role"`
	}](t, body)
	if me.Role != "reviewer" {
		t.Fatalf("alice 角色应为 reviewer，得到 %s", me.Role)
	}

	// 重置密码
	if status, body := doAs(t, "PUT", path, admin, map[string]any{"password": "newpass1"}); status != 200 {
		t.Fatalf("重置密码失败: %d %s", status, body)
	}
	if status, _ := doAs(t, "POST", base+"/api/v1/auth/login", "", map[string]any{"username": "alice", "password": "secret1"}); status != 401 {
		t.Fatalf("旧密码应失效，得到 %d", status)
	}
	_ = loginAs(t, base, "alice", "newpass1")

	// 删除用户
	if status, body := doAs(t, "DELETE", path, admin, nil); status != 200 {
		t.Fatalf("删除用户失败: %d %s", status, body)
	}
	if status, _ := doAs(t, "POST", base+"/api/v1/auth/login", "", map[string]any{"username": "alice", "password": "newpass1"}); status != 401 {
		t.Fatalf("删除后登录应 401，得到 %d", status)
	}

	// 审计：包含登录/用户操作，支持 actor/action 过滤
	status, body = doAs(t, "GET", base+"/api/v1/audit?limit=200", admin, nil)
	if status != 200 {
		t.Fatalf("审计列表失败: %d %s", status, body)
	}
	audit := decodeBody[struct {
		Entries []server.AuditEntry `json:"entries"`
	}](t, body)
	actions := map[string]int{}
	for _, e := range audit.Entries {
		actions[e.Action]++
	}
	for _, want := range []string{"login", "user.create", "user.update", "user.delete"} {
		if actions[want] == 0 {
			t.Errorf("审计缺少 action=%s，现有 %v", want, actions)
		}
	}
	status, body = doAs(t, "GET", base+"/api/v1/audit?actor=admin&action=user.create", admin, nil)
	if status != 200 {
		t.Fatalf("审计过滤失败: %d %s", status, body)
	}
	filtered := decodeBody[struct {
		Entries []server.AuditEntry `json:"entries"`
	}](t, body)
	if len(filtered.Entries) == 0 {
		t.Fatalf("审计过滤应有结果")
	}
	for _, e := range filtered.Entries {
		if e.Actor != "admin" || e.Action != "user.create" {
			t.Fatalf("审计过滤结果不符: %+v", e)
		}
	}
}

func TestPresetsCRUDAndBuiltinProtection(t *testing.T) {
	fixed := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	_, base := startTestServer(t, true, func() time.Time { return fixed })
	admin := loginAs(t, base, "admin", "admin123")

	listPresets := func() map[string]bool {
		status, body := doAs(t, "GET", base+"/api/v1/presets", admin, nil)
		if status != 200 {
			t.Fatalf("档位列表失败: %d %s", status, body)
		}
		resp := decodeBody[struct {
			Presets []server.StressPreset `json:"presets"`
		}](t, body)
		out := map[string]bool{}
		for _, p := range resp.Presets {
			if p.Builtin {
				out[p.Name] = true
			}
		}
		return out
	}
	builtins := listPresets()
	for _, name := range []string{"burn-30m", "full-delivery", "burn-24h"} {
		if !builtins[name] {
			t.Fatalf("缺少内置档位 %s，现有 %v", name, builtins)
		}
	}

	validProfile := map[string]any{
		"name":  "gpuburn",
		"tools": []any{map[string]any{"name": "gpuburn", "duration": 600}},
	}
	// 创建自定义档位
	if status, body := doAs(t, "POST", base+"/api/v1/presets", admin, map[string]any{"name": "custom-1", "profile": validProfile}); status != 200 {
		t.Fatalf("创建档位失败: %d %s", status, body)
	}
	if status, _ := doAs(t, "POST", base+"/api/v1/presets", admin, map[string]any{"name": "custom-1", "profile": validProfile}); status != 400 {
		t.Fatalf("重复档位应 400，得到 %d", status)
	}
	// 非法 profile
	if status, _ := doAs(t, "POST", base+"/api/v1/presets", admin, map[string]any{
		"name":    "bad-tool",
		"profile": map[string]any{"name": "x", "tools": []any{map[string]any{"name": "rm-rf"}}},
	}); status != 400 {
		t.Fatalf("未知工具应 400，得到 %d", status)
	}
	if status, _ := doAs(t, "POST", base+"/api/v1/presets", admin, map[string]any{"name": "empty", "profile": map[string]any{"name": "x"}}); status != 400 {
		t.Fatalf("空 tools 应 400，得到 %d", status)
	}
	// 更新自定义档位
	if status, body := doAs(t, "PUT", base+"/api/v1/presets/custom-1", admin, map[string]any{"profile": map[string]any{
		"name":  "full-delivery",
		"tools": []any{map[string]any{"name": "nvbandwidth"}},
	}}); status != 200 {
		t.Fatalf("更新档位失败: %d %s", status, body)
	}
	// 更新内置档位允许，删除禁止
	if status, body := doAs(t, "PUT", base+"/api/v1/presets/burn-30m", admin, map[string]any{"profile": validProfile}); status != 200 {
		t.Fatalf("更新内置档位应允许: %d %s", status, body)
	}
	if status, _ := doAs(t, "DELETE", base+"/api/v1/presets/burn-30m", admin, nil); status != 400 {
		t.Fatalf("删除内置档位应 400，得到 %d", status)
	}
	if status, _ := doAs(t, "DELETE", base+"/api/v1/presets/no-such", admin, nil); status != 404 {
		t.Fatalf("删除不存在档位应 404，得到 %d", status)
	}
	if status, _ := doAs(t, "DELETE", base+"/api/v1/presets/custom-1", admin, nil); status != 200 {
		t.Fatalf("删除自定义档位失败: %d", status)
	}
	if status, _ := doAs(t, "GET", base+"/api/v1/presets", admin, nil); status != 200 {
		t.Fatalf("删除后列表失败: %d", status)
	}
}

func TestStepsRunSyncCommandAndReview(t *testing.T) {
	fixed := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, true, func() time.Time { return fixed })
	admin := loginAs(t, base, "admin", "admin123")

	// 无节点
	if status, _ := doAs(t, "GET", base+"/api/v1/nodes/no-such/steps", admin, nil); status != 404 {
		t.Fatalf("未知节点步骤列表应 404，得到 %d", status)
	}
	// 建节点（心跳）与凭据
	if status, body := doAs(t, "POST", base+"/api/v1/beacon", "", map[string]any{
		"machine_id": "m1", "hostname": "host-m1", "ips": []string{"10.1.0.1"}, "os": "linux",
	}); status != 200 {
		t.Fatalf("beacon 失败: %d %s", status, body)
	}
	if status, body := doAs(t, "POST", base+"/api/v1/nodes/m1/credentials", admin, map[string]any{
		"username": "root", "auth_type": "password", "password": "pw",
	}); status != 200 {
		t.Fatalf("登记凭据失败: %d %s", status, body)
	}

	type stepsResp struct {
		Steps []server.DeliveryStepState `json:"steps"`
	}
	getSteps := func() []server.DeliveryStepState {
		status, body := doAs(t, "GET", base+"/api/v1/nodes/m1/steps", admin, nil)
		if status != 200 {
			t.Fatalf("步骤列表失败: %d %s", status, body)
		}
		return decodeBody[stepsResp](t, body).Steps
	}
	steps := getSteps()
	if len(steps) != 5 {
		t.Fatalf("应有 5 个步骤，得到 %d", len(steps))
	}
	for _, st := range steps {
		if st.Status != server.StepPending {
			t.Fatalf("初始步骤应为 pending，得到 %+v", st)
		}
	}

	// 用 fake dialer 让 precheck 成功：aisuan precheck --json --no-pager
	s.dialer = &fakeDialer{dial: func(ctx context.Context, target server.Target) (server.SSHConn, error) {
		return &fakeSSHConn{exec: func(ctx context.Context, cmd string) (server.SSHExec, error) {
			return server.SSHExec{ExitCode: 0, Stdout: `{"ok":true}`}, nil
		}}, nil
	}}

	status, body := doAs(t, "POST", base+"/api/v1/nodes/m1/steps/precheck/run", admin, nil)
	if status != 200 {
		t.Fatalf("执行 precheck 失败: %d %s", status, body)
	}
	runResp := decodeBody[struct {
		Task server.Task `json:"task"`
	}](t, body)
	if runResp.Task.ID <= 0 || runResp.Task.Status != server.TaskRunning || runResp.Task.Kind != "precheck" {
		t.Fatalf("执行步骤返回任务不符: %+v", runResp.Task)
	}

	// 等待任务完成
	deadline := time.Now().Add(3 * time.Second)
	var task server.Task
	for {
		status, body = doAs(t, "GET", fmt.Sprintf("%s/api/v1/tasks/%d", base, runResp.Task.ID), admin, nil)
		if status != 200 {
			t.Fatalf("查询任务失败: %d %s", status, body)
		}
		task = decodeBody[struct {
			Task server.Task `json:"task"`
		}](t, body).Task
		if task.Status != server.TaskRunning {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("任务未在超时内结束: %+v", task)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if task.Status != server.TaskSuccess {
		t.Fatalf("precheck 任务应成功，得到 %+v", task)
	}
	for _, st := range getSteps() {
		if st.Step == server.StepPrecheck && st.Status != server.StepSuccess {
			t.Fatalf("precheck 步骤应 success，得到 %+v", st)
		}
	}

	// 复核：非法结论 400；pass 成功；再复核 fail
	if status, _ := doAs(t, "POST", base+"/api/v1/nodes/m1/review", admin, map[string]any{"conclusion": "maybe"}); status != 400 {
		t.Fatalf("非法结论应 400，得到 %d", status)
	}
	if status, body := doAs(t, "POST", base+"/api/v1/nodes/m1/review", admin, map[string]any{"conclusion": "pass", "note": "验收通过"}); status != 200 {
		t.Fatalf("提交复核失败: %d %s", status, body)
	}
	reviewStatus := server.StepStatus("")
	for _, st := range getSteps() {
		if st.Step == server.StepReview {
			reviewStatus = st.Status
			if st.Detail == "" {
				t.Fatalf("复核步骤应有 detail")
			}
		}
	}
	if reviewStatus != server.StepSuccess {
		t.Fatalf("pass 后 review 步骤应 success，得到 %s", reviewStatus)
	}
	if status, body := doAs(t, "POST", base+"/api/v1/nodes/m1/review", admin, map[string]any{"conclusion": "fail"}); status != 200 {
		t.Fatalf("提交 fail 复核失败: %d %s", status, body)
	}
	for _, st := range getSteps() {
		if st.Step == server.StepReview && st.Status != server.StepFailed {
			t.Fatalf("fail 后 review 步骤应 failed，得到 %+v", st)
		}
	}

	// 未知步骤 400、缺凭据 400
	if status, _ := doAs(t, "POST", base+"/api/v1/nodes/m1/steps/bogus/run", admin, nil); status != 400 {
		t.Fatalf("未知步骤应 400，得到 %d", status)
	}
	if status, body := doAs(t, "POST", base+"/api/v1/beacon", "", map[string]any{
		"machine_id": "m2", "hostname": "host-m2", "ips": []string{"10.1.0.2"}, "os": "linux",
	}); status != 200 {
		t.Fatalf("beacon m2 失败: %d %s", status, body)
	}
	if status, _ := doAs(t, "POST", base+"/api/v1/nodes/m2/steps/precheck/run", admin, nil); status != 400 {
		t.Fatalf("缺凭据执行步骤应 400，得到 %d", status)
	}

	// 审计包含 step.run / review.submit
	status, body = doAs(t, "GET", base+"/api/v1/audit?action=review.submit", admin, nil)
	if status != 200 {
		t.Fatalf("审计查询失败: %d %s", status, body)
	}
	entries := decodeBody[struct {
		Entries []server.AuditEntry `json:"entries"`
	}](t, body).Entries
	if len(entries) < 2 {
		t.Fatalf("应有 2 条复核审计，得到 %d", len(entries))
	}
}
