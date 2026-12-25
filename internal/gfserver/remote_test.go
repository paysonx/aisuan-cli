package gfserver

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"aisuan/internal/server"
)

// ---- 白名单单元测试 ----

func TestRemoteWhitelist(t *testing.T) {
	goodPlan := "/var/lib/aisuan/delivery/m1/001/stress-plan.json"
	for _, p := range []string{
		goodPlan,
		"/var/lib/aisuan/delivery/srv-gpu_001/012/stress-plan.json",
		"/a/b/stress-plan.json",
	} {
		if err := validatePlanPath(p); err != nil {
			t.Errorf("合法计划路径 %q 被拒绝: %v", p, err)
		}
	}
	for _, p := range []string{
		"",
		"stress-plan.json",
		"relative/stress-plan.json",
		"/var/lib/aisuan/delivery/m1/001/",
		"/var/lib/aisuan/delivery/m1/001/other.json",
		"/var/lib/aisuan/delivery/../001/stress-plan.json",
		"/var/lib/aisuan/delivery/m1/001/../002/stress-plan.json",
		"/var/lib/aisuan/delivery/m 1/001/stress-plan.json",
		"/var/lib/aisuan/delivery/m1/001/stress-plan.json;rm -rf /",
		"/var/lib/aisuan/delivery/m1/001/stress-plan.json\n",
		"/var/lib/aisuan/delivery/$(id)/001/stress-plan.json",
		"/var/lib/aisuan/delivery/m1/001/stress-plan.json'",
	} {
		if err := validatePlanPath(p); err == nil {
			t.Errorf("非法计划路径 %q 应被拒绝", p)
		}
	}

	cmd, err := stressCommand(goodPlan)
	if err != nil || cmd != "aisuan gpu stress --plan "+goodPlan+" --detach --json --no-pager" {
		t.Fatalf("stressCommand 不符: %q %v", cmd, err)
	}
	if _, err := stressCommand("/evil/path;rm -rf /"); err == nil {
		t.Fatalf("非法计划路径应使 stressCommand 报错")
	}
	syncCmd, err := stressSyncCommand(goodPlan)
	if err != nil || syncCmd != "aisuan gpu stress --plan "+goodPlan+" --no-pager" {
		t.Fatalf("stressSyncCommand 不符: %q %v", syncCmd, err)
	}
	if precheckCommand() != "aisuan precheck --json --no-pager" ||
		collectCommand() != "aisuan collect --all --json --no-pager" ||
		secondCollectCommand() != "aisuan second-collect --json --no-pager" ||
		reportCommand() != "aisuan report --json --no-pager" {
		t.Fatalf("固定步骤命令模板不符")
	}

	uuid := "11111111-1111-1111-1111-111111111111"
	for _, id := range []string{uuid, "task-" + uuid, "TASK-" + strings.ToUpper(uuid)} {
		if strings.HasPrefix(id, "TASK-") {
			continue // task- 前缀区分大小写，仅接受小写 task-
		}
		if err := validateRemoteTaskID(id); err != nil {
			t.Errorf("合法任务 ID %q 被拒绝: %v", id, err)
		}
	}
	for _, id := range []string{
		"", "task-", "abc", "task-123",
		"task-" + uuid + "; rm -rf /",
		"task-" + uuid + " --force",
		"$(id)",
		"task-11111111-1111-1111-1111-11111111111g",
	} {
		if err := validateRemoteTaskID(id); err == nil {
			t.Errorf("非法任务 ID %q 应被拒绝", id)
		}
		if _, err := taskShowCommand(id); err == nil {
			t.Errorf("非法任务 ID %q 应使 taskShowCommand 报错", id)
		}
		if _, err := taskCancelCommand(id); err == nil {
			t.Errorf("非法任务 ID %q 应使 taskCancelCommand 报错", id)
		}
	}
	show, err := taskShowCommand("task-" + uuid)
	if err != nil || show != "aisuan task show task-"+uuid+" --json --no-pager" {
		t.Fatalf("taskShowCommand 不符: %q %v", show, err)
	}
	cancel, err := taskCancelCommand(uuid)
	if err != nil || cancel != "aisuan task cancel "+uuid+" --json --no-pager" {
		t.Fatalf("taskCancelCommand 不符: %q %v", cancel, err)
	}

	// 远端任务 ID 解析
	if got := extractRemoteTaskID(`{"task_id":"task-` + uuid + `"}`); got != "task-"+uuid {
		t.Fatalf("解析 task_id 失败: %q", got)
	}
	if got := extractRemoteTaskID("启动中...\n" + `{"id":"` + uuid + `","status":"running"}`); got != "task-"+uuid {
		t.Fatalf("解析 id 失败: %q", got)
	}
	if got := extractRemoteTaskID("noise task-" + uuid + " trailing"); got != "task-"+uuid {
		t.Fatalf("正则解析失败: %q", got)
	}
	if got := extractRemoteTaskID(`{"task_id":"not-a-task"}` + "\n"); got != "" {
		t.Fatalf("非法任务 ID 不应被解析: %q", got)
	}

	// 状态映射
	cases := map[string]server.TaskStatus{
		"pending": server.TaskRunning, "running": server.TaskRunning,
		"completed": server.TaskSuccess, "canceled": server.TaskCanceled, "cancelled": server.TaskCanceled,
		"failed": server.TaskFailed, "timeout": server.TaskFailed, "interrupted": server.TaskFailed,
		"needs_review": server.TaskFailed,
	}
	for remote, want := range cases {
		if got := mapRemoteStatus(remote); got != want {
			t.Errorf("mapRemoteStatus(%q) = %q，期望 %q", remote, got, want)
		}
	}

	st, ok := parseRemoteTaskStatus(`{"id":"task-x","status":"completed","error":"","summary":{"a":1}}`)
	if !ok || st.Status != "completed" || st.Summary == nil {
		t.Fatalf("parseRemoteTaskStatus 失败: %+v %v", st, ok)
	}
	if _, ok := parseRemoteTaskStatus("not json"); ok {
		t.Fatalf("非法输出不应解析成功")
	}

	if !isPlanDetachUnsupported("错误：--plan 计划模式按顺序执行全部工具，不支持 --detach") {
		t.Fatalf("应识别计划模式不支持 --detach")
	}
	if isPlanDetachUnsupported("错误：连接超时") {
		t.Fatalf("普通错误不应误判为计划模式不支持")
	}

	if _, err := planPathForRun("relative/run"); err == nil {
		t.Fatalf("相对运行目录应拒绝")
	}
	p, err := planPathForRun("/var/lib/aisuan/delivery/m1/001")
	if err != nil || p != goodPlan {
		t.Fatalf("planPathForRun 不符: %q %v", p, err)
	}
}

// ---- 内存 SFTP / 假远端连接 ----

type memFileInfo struct {
	name string
	dir  bool
}

func (f memFileInfo) Name() string { return f.name }
func (f memFileInfo) Size() int64  { return 0 }
func (f memFileInfo) Mode() os.FileMode {
	if f.dir {
		return os.ModeDir | 0755
	}
	return 0644
}
func (f memFileInfo) ModTime() time.Time { return time.Unix(0, 0) }
func (f memFileInfo) IsDir() bool        { return f.dir }
func (f memFileInfo) Sys() any           { return nil }

type memSFTP struct {
	mu    sync.Mutex
	dirs  map[string]bool
	files map[string][]byte
}

func newMemSFTP() *memSFTP {
	return &memSFTP{dirs: map[string]bool{"/": true}, files: map[string][]byte{}}
}

func (m *memSFTP) Getwd() (string, error) { return "/", nil }

func (m *memSFTP) ReadDir(p string) ([]os.FileInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	prefix := strings.TrimSuffix(p, "/") + "/"
	seen := map[string]bool{}
	var out []os.FileInfo
	for d := range m.dirs {
		if strings.HasPrefix(d, prefix) {
			rest := strings.TrimPrefix(d, prefix)
			if rest != "" && !strings.Contains(rest, "/") && !seen[rest] {
				seen[rest] = true
				out = append(out, memFileInfo{name: rest, dir: true})
			}
		}
	}
	for f := range m.files {
		if strings.HasPrefix(f, prefix) {
			rest := strings.TrimPrefix(f, prefix)
			if rest != "" && !strings.Contains(rest, "/") && !seen[rest] {
				seen[rest] = true
				out = append(out, memFileInfo{name: rest})
			}
		}
	}
	return out, nil
}

func (m *memSFTP) Stat(p string) (os.FileInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dirs[p] {
		return memFileInfo{name: p, dir: true}, nil
	}
	if _, ok := m.files[p]; ok {
		return memFileInfo{name: p}, nil
	}
	return nil, os.ErrNotExist
}

func (m *memSFTP) MkdirAll(p string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur := p
	for cur != "" && cur != "/" {
		m.dirs[cur] = true
		idx := strings.LastIndex(cur, "/")
		if idx <= 0 {
			break
		}
		cur = cur[:idx]
	}
	return nil
}

func (m *memSFTP) Upload(p string, r io.Reader) (int64, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return 0, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if parent := p[:strings.LastIndex(p, "/")]; parent != "" && !m.dirs[parent] {
		return 0, fmt.Errorf("目录不存在: %s", parent)
	}
	m.files[p] = b
	return int64(len(b)), nil
}

func (m *memSFTP) Download(p string, w io.Writer) (int64, error) {
	m.mu.Lock()
	b, ok := m.files[p]
	m.mu.Unlock()
	if !ok {
		return 0, os.ErrNotExist
	}
	n, err := w.Write(b)
	return int64(n), err
}

func (m *memSFTP) Close() error { return nil }

type fakeRemoteConn struct {
	sftp   *memSFTP
	exec   func(ctx context.Context, cmd string) (server.SSHExec, error)
	closed bool
}

func (c *fakeRemoteConn) Shell(string, int, int) (server.ShellSession, error) {
	return nil, fmt.Errorf("not implemented")
}

func (c *fakeRemoteConn) Exec(ctx context.Context, cmd string) (server.SSHExec, error) {
	return c.exec(ctx, cmd)
}

func (c *fakeRemoteConn) SFTP() (server.SFTPClient, error) { return c.sftp, nil }

func (c *fakeRemoteConn) Close() error {
	c.closed = true
	return nil
}

const testTaskUUID = "11111111-1111-1111-1111-111111111111"
const testTaskID = "task-" + testTaskUUID

// prepareRemoteNode 创建节点与 SSH 凭据，返回 base。
func prepareRemoteNode(t *testing.T, base, machineID string) {
	t.Helper()
	admin := loginAs(t, base, "admin", "admin123")
	if status, body := doAs(t, "POST", base+"/api/v1/beacon", "", map[string]any{
		"machine_id": machineID, "hostname": "host-" + machineID, "ips": []string{"10.9.0.1"}, "os": "linux",
	}); status != 200 {
		t.Fatalf("beacon 失败: %d %s", status, body)
	}
	if status, body := doAs(t, "POST", base+"/api/v1/nodes/"+machineID+"/credentials", admin, map[string]any{
		"username": "root", "auth_type": "password", "password": "pw",
	}); status != 200 {
		t.Fatalf("登记凭据失败: %d %s", status, body)
	}
}

func waitTaskTerminal(t *testing.T, base, token string, id int64, timeout time.Duration) server.Task {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		status, body := doAs(t, "GET", fmt.Sprintf("%s/api/v1/tasks/%d", base, id), token, nil)
		if status != 200 {
			t.Fatalf("查询任务失败: %d %s", status, body)
		}
		task := decodeBody[struct {
			Task server.Task `json:"task"`
		}](t, body).Task
		if task.Status != server.TaskRunning {
			return task
		}
		if time.Now().After(deadline) {
			t.Fatalf("任务超时未结束: %+v", task)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestStressStepUploadsPlanAndPollsRemoteTask(t *testing.T) {
	s, base := startTestServer(t, true, nil)
	admin := loginAs(t, base, "admin", "admin123")
	prepareRemoteNode(t, base, "m1")
	s.pollInterval = 5 * time.Millisecond

	fs := newMemSFTP()
	var mu sync.Mutex
	var cmds []string
	pollCount := 0
	s.dialer = &fakeDialer{dial: func(ctx context.Context, target server.Target) (server.SSHConn, error) {
		return &fakeRemoteConn{
			sftp: fs,
			exec: func(ctx context.Context, cmd string) (server.SSHExec, error) {
				mu.Lock()
				cmds = append(cmds, cmd)
				mu.Unlock()
				switch {
				case strings.Contains(cmd, "gpu stress --plan"):
					return server.SSHExec{ExitCode: 0, Stdout: `{"task_id":"` + testTaskID + `"}` + "\n"}, nil
				case strings.HasPrefix(cmd, "aisuan task show "):
					mu.Lock()
					pollCount++
					n := pollCount
					mu.Unlock()
					if n < 2 {
						return server.SSHExec{ExitCode: 0, Stdout: `{"id":"` + testTaskID + `","status":"running"}`}, nil
					}
					return server.SSHExec{ExitCode: 0, Stdout: `{"id":"` + testTaskID + `","status":"completed","summary":"ok"}`}, nil
				}
				return server.SSHExec{ExitCode: 1, Stderr: "unexpected: " + cmd}, nil
			},
		}, nil
	}}

	status, body := doAs(t, "POST", base+"/api/v1/nodes/m1/steps/stress/run", admin, map[string]any{"preset": "burn-30m"})
	if status != 200 {
		t.Fatalf("执行 stress 失败: %d %s", status, body)
	}
	runResp := decodeBody[struct {
		Task server.Task `json:"task"`
	}](t, body)
	task := waitTaskTerminal(t, base, admin, runResp.Task.ID, 5*time.Second)
	if task.Status != server.TaskSuccess {
		t.Fatalf("stress 任务应成功，得到 %+v", task)
	}
	if task.RemoteID != testTaskID {
		t.Fatalf("任务应记录远端 ID %s，得到 %q", testTaskID, task.RemoteID)
	}
	if len(task.Result) == 0 {
		t.Fatalf("stress 任务结束应写入结构化 result")
	}
	var stressResult struct {
		Kind    string `json:"kind"`
		Summary string `json:"summary"`
	}
	if err := json.Unmarshal(task.Result, &stressResult); err != nil || stressResult.Kind != "stress" || stressResult.Summary != "压测完成" {
		t.Fatalf("stress result 不符: %s", task.Result)
	}

	// 上传的 stress-plan.json 校验
	fs.mu.Lock()
	planRaw, ok := fs.files["/var/lib/aisuan/delivery/m1/001/stress-plan.json"]
	dirs := len(fs.dirs)
	fs.mu.Unlock()
	if !ok {
		t.Fatalf("未上传 /var/lib/aisuan/delivery/m1/001/stress-plan.json；已上传 %v", fs.files)
	}
	if dirs < 6 {
		t.Fatalf("应创建运行目录及子目录，当前目录数 %d", dirs)
	}
	var plan struct {
		SchemaVersion string `json:"schema_version"`
		RunDir        string `json:"run_dir"`
		Profile       struct {
			Name  string `json:"name"`
			Tools []struct {
				Name     string `json:"name"`
				Duration int    `json:"duration"`
			} `json:"tools"`
		} `json:"profile"`
	}
	if err := json.Unmarshal(planRaw, &plan); err != nil {
		t.Fatalf("压测计划 JSON 非法: %v %s", err, planRaw)
	}
	if plan.RunDir != "/var/lib/aisuan/delivery/m1/001" || plan.Profile.Name != "gpuburn" || len(plan.Profile.Tools) != 1 || plan.Profile.Tools[0].Name != "gpuburn" || plan.Profile.Tools[0].Duration != 1800 {
		t.Fatalf("压测计划内容不符: %s", planRaw)
	}

	mu.Lock()
	joined := strings.Join(cmds, "\n")
	mu.Unlock()
	if !strings.Contains(joined, "aisuan gpu stress --plan /var/lib/aisuan/delivery/m1/001/stress-plan.json --detach --json --no-pager") {
		t.Fatalf("应按模板执行 stress 命令，实际：%s", joined)
	}
	if !strings.Contains(joined, "aisuan task show "+testTaskID+" --json --no-pager") {
		t.Fatalf("应轮询远端任务状态，实际：%s", joined)
	}

	// 步骤状态
	status, body = doAs(t, "GET", base+"/api/v1/nodes/m1/steps", admin, nil)
	if status != 200 {
		t.Fatalf("步骤查询失败: %d %s", status, body)
	}
	steps := decodeBody[struct {
		Steps []server.DeliveryStepState `json:"steps"`
	}](t, body).Steps
	byStep := map[server.DeliveryStep]server.DeliveryStepState{}
	for _, st := range steps {
		byStep[st.Step] = st
	}
	if _, exists := byStep[server.StepStressPlan]; exists {
		t.Fatalf("合并后不应返回 stress-plan 步骤: %+v", byStep)
	}
	if byStep[server.StepStress].Status != server.StepSuccess {
		t.Fatalf("stress 步骤应 success: %+v", byStep[server.StepStress])
	}

	// 任务列表/详情/404
	status, body = doAs(t, "GET", base+"/api/v1/tasks?machine_id=m1", admin, nil)
	if status != 200 {
		t.Fatalf("任务列表失败: %d %s", status, body)
	}
	list := decodeBody[struct {
		Tasks []server.Task `json:"tasks"`
	}](t, body).Tasks
	found := false
	for _, tk := range list {
		if tk.ID == runResp.Task.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("任务列表缺少刚执行的任务")
	}
	if status, _ := doAs(t, "GET", base+"/api/v1/tasks/999999", admin, nil); status != 404 {
		t.Fatalf("未知任务应 404，得到 %d", status)
	}
}

func TestStressPlanReusesLatestRunDir(t *testing.T) {
	s, base := startTestServer(t, true, nil)
	admin := loginAs(t, base, "admin", "admin123")
	prepareRemoteNode(t, base, "m4")
	s.pollInterval = 5 * time.Millisecond

	fs := newMemSFTP()
	for _, name := range []string{"001", "003"} {
		if err := fs.MkdirAll("/var/lib/aisuan/delivery/m4/" + name + "/collect-1"); err != nil {
			t.Fatalf("预置运行目录 %s 失败: %v", name, err)
		}
	}
	s.dialer = &fakeDialer{dial: func(ctx context.Context, target server.Target) (server.SSHConn, error) {
		return &fakeRemoteConn{
			sftp: fs,
			exec: func(ctx context.Context, cmd string) (server.SSHExec, error) {
				switch {
				case strings.Contains(cmd, "gpu stress --plan"):
					return server.SSHExec{ExitCode: 0, Stdout: `{"task_id":"` + testTaskID + `"}` + "\n"}, nil
				case strings.HasPrefix(cmd, "aisuan task show "):
					return server.SSHExec{ExitCode: 0, Stdout: `{"id":"` + testTaskID + `","status":"completed","summary":"ok"}`}, nil
				}
				return server.SSHExec{ExitCode: 1, Stderr: "unexpected: " + cmd}, nil
			},
		}, nil
	}}

	status, body := doAs(t, "POST", base+"/api/v1/nodes/m4/steps/stress/run", admin, map[string]any{"preset": "burn-30m"})
	if status != 200 {
		t.Fatalf("执行 stress 失败: %d %s", status, body)
	}
	runResp := decodeBody[struct {
		Task server.Task `json:"task"`
	}](t, body)
	if task := waitTaskTerminal(t, base, admin, runResp.Task.ID, 5*time.Second); task.Status != server.TaskSuccess {
		t.Fatalf("stress 任务应成功，得到 %+v", task)
	}

	fs.mu.Lock()
	defer fs.mu.Unlock()
	planPath := "/var/lib/aisuan/delivery/m4/003/stress-plan.json"
	raw, ok := fs.files[planPath]
	if !ok {
		t.Fatalf("压测计划应复用最新运行目录 003，实际文件: %v", fs.files)
	}
	if _, exists := fs.files["/var/lib/aisuan/delivery/m4/004/stress-plan.json"]; exists {
		t.Fatalf("不应新建运行目录 004；已上传文件: %v", fs.files)
	}
	var plan struct {
		RunDir string `json:"run_dir"`
	}
	if err := json.Unmarshal(raw, &plan); err != nil {
		t.Fatalf("压测计划 JSON 非法: %v %s", err, raw)
	}
	if plan.RunDir != "/var/lib/aisuan/delivery/m4/003" {
		t.Fatalf("计划 run_dir 应为复用目录 003，实际 %q", plan.RunDir)
	}
}

func TestStressPlanFallsBackToSyncWhenDetachUnsupported(t *testing.T) {
	s, base := startTestServer(t, true, nil)
	admin := loginAs(t, base, "admin", "admin123")
	prepareRemoteNode(t, base, "m2")
	s.pollInterval = 5 * time.Millisecond

	fs := newMemSFTP()
	var mu sync.Mutex
	var cmds []string
	s.dialer = &fakeDialer{dial: func(ctx context.Context, target server.Target) (server.SSHConn, error) {
		return &fakeRemoteConn{
			sftp: fs,
			exec: func(ctx context.Context, cmd string) (server.SSHExec, error) {
				mu.Lock()
				cmds = append(cmds, cmd)
				mu.Unlock()
				switch {
				case strings.Contains(cmd, "--detach"):
					return server.SSHExec{ExitCode: 2, Stderr: "错误：--plan 计划模式按顺序执行全部工具，不支持 --detach"}, nil
				case strings.Contains(cmd, "gpu stress --plan"):
					return server.SSHExec{ExitCode: 0, Stdout: `{"status":"completed"}`}, nil
				}
				return server.SSHExec{ExitCode: 1, Stderr: "unexpected: " + cmd}, nil
			},
		}, nil
	}}

	status, body := doAs(t, "POST", base+"/api/v1/nodes/m2/steps/stress/run", admin, map[string]any{"preset": "burn-30m"})
	if status != 200 {
		t.Fatalf("执行 stress 失败: %d %s", status, body)
	}
	runResp := decodeBody[struct {
		Task server.Task `json:"task"`
	}](t, body)
	task := waitTaskTerminal(t, base, admin, runResp.Task.ID, 5*time.Second)
	if task.Status != server.TaskSuccess {
		t.Fatalf("回退同步压测应成功，得到 %+v", task)
	}
	mu.Lock()
	joined := strings.Join(cmds, "\n")
	mu.Unlock()
	if !strings.Contains(joined, "aisuan gpu stress --plan /var/lib/aisuan/delivery/m2/001/stress-plan.json --no-pager") {
		t.Fatalf("应回退到同步命令，实际：%s", joined)
	}
	// 同步回退不应发起 task show 轮询
	if strings.Contains(joined, "aisuan task show") {
		t.Fatalf("回退同步模式不应轮询远端任务: %s", joined)
	}
	status, body = doAs(t, "GET", base+"/api/v1/nodes/m2/steps", admin, nil)
	steps := decodeBody[struct {
		Steps []server.DeliveryStepState `json:"steps"`
	}](t, body).Steps
	for _, st := range steps {
		if st.Step == server.StepStress && st.Status != server.StepSuccess {
			t.Fatalf("回退成功后 stress 步骤应 success: %+v", st)
		}
	}
}

func TestCancelRemoteTaskEndpoint(t *testing.T) {
	s, base := startTestServer(t, true, nil)
	admin := loginAs(t, base, "admin", "admin123")
	prepareRemoteNode(t, base, "m3")
	s.pollInterval = 10 * time.Millisecond

	fs := newMemSFTP()
	var mu sync.Mutex
	cancelCalls := 0
	s.dialer = &fakeDialer{dial: func(ctx context.Context, target server.Target) (server.SSHConn, error) {
		return &fakeRemoteConn{
			sftp: fs,
			exec: func(ctx context.Context, cmd string) (server.SSHExec, error) {
				switch {
				case strings.Contains(cmd, "gpu stress --plan"):
					return server.SSHExec{ExitCode: 0, Stdout: `{"task_id":"` + testTaskID + `"}`}, nil
				case strings.HasPrefix(cmd, "aisuan task show "):
					return server.SSHExec{ExitCode: 0, Stdout: `{"id":"` + testTaskID + `","status":"running"}`}, nil
				case strings.HasPrefix(cmd, "aisuan task cancel "):
					mu.Lock()
					cancelCalls++
					mu.Unlock()
					return server.SSHExec{ExitCode: 0, Stdout: `{"id":"` + testTaskID + `","status":"canceled"}`}, nil
				}
				return server.SSHExec{ExitCode: 1, Stderr: "unexpected: " + cmd}, nil
			},
		}, nil
	}}

	status, body := doAs(t, "POST", base+"/api/v1/nodes/m3/steps/stress/run", admin, map[string]any{"preset": "burn-30m"})
	if status != 200 {
		t.Fatalf("执行 stress 失败: %d %s", status, body)
	}
	runResp := decodeBody[struct {
		Task server.Task `json:"task"`
	}](t, body)

	// 等待远端任务 ID 被记录（说明已进入轮询）
	deadline := time.Now().Add(3 * time.Second)
	for {
		st, b := doAs(t, "GET", fmt.Sprintf("%s/api/v1/tasks/%d", base, runResp.Task.ID), admin, nil)
		if st == 200 {
			tk := decodeBody[struct {
				Task server.Task `json:"task"`
			}](t, b).Task
			if tk.RemoteID == testTaskID {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待远端任务 ID 超时")
		}
		time.Sleep(5 * time.Millisecond)
	}

	status, body = doAs(t, "POST", fmt.Sprintf("%s/api/v1/tasks/%d/cancel", base, runResp.Task.ID), admin, nil)
	if status != 200 {
		t.Fatalf("取消任务失败: %d %s", status, body)
	}
	canceled := decodeBody[struct {
		Task server.Task `json:"task"`
	}](t, body).Task
	if canceled.Status != server.TaskCanceled {
		t.Fatalf("取消后任务应 canceled，得到 %+v", canceled)
	}
	task := waitTaskTerminal(t, base, admin, runResp.Task.ID, 3*time.Second)
	if task.Status != server.TaskCanceled {
		t.Fatalf("最终任务状态应 canceled，得到 %+v", task)
	}
	mu.Lock()
	calls := cancelCalls
	mu.Unlock()
	if calls != 1 {
		t.Fatalf("应调用远端取消命令 1 次，实际 %d", calls)
	}
	// 步骤应 failed 且 detail 说明取消
	status, body = doAs(t, "GET", base+"/api/v1/nodes/m3/steps", admin, nil)
	steps := decodeBody[struct {
		Steps []server.DeliveryStepState `json:"steps"`
	}](t, body).Steps
	for _, st := range steps {
		if st.Step == server.StepStress && st.Status != server.StepFailed {
			t.Fatalf("取消后 stress 步骤应 failed: %+v", st)
		}
	}
	// 再次取消已终态任务 → 400
	if status, _ := doAs(t, "POST", fmt.Sprintf("%s/api/v1/tasks/%d/cancel", base, runResp.Task.ID), admin, nil); status != 400 {
		t.Fatalf("终态任务再次取消应 400，得到 %d", status)
	}
}
