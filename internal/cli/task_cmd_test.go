package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"aisuan/internal/contract"
	"aisuan/internal/stress"
	"aisuan/internal/task"
)

const (
	testUUID1 = "11111111-1111-4111-8111-111111111111"
	testUUID2 = "22222222-2222-4222-8222-222222222222"
	testUUID3 = "33333333-3333-4333-8333-333333333333"
)

// cliFakeSystemd 是可注入的 Systemd 假实现。
type cliFakeSystemd struct {
	mu     sync.Mutex
	active map[string]bool
	starts []string
	stops  []string
}

func newCLIFakeSystemd() *cliFakeSystemd {
	return &cliFakeSystemd{active: map[string]bool{}}
}

func (f *cliFakeSystemd) Start(unit, executable, taskID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.starts = append(f.starts, unit)
	f.active[unit] = true
	return nil
}

func (f *cliFakeSystemd) Stop(unit string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stops = append(f.stops, unit)
	delete(f.active, unit)
	return nil
}

func (f *cliFakeSystemd) Active(unit string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.active[unit], nil
}

func (f *cliFakeSystemd) setTaskActive(id string, active bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.active[task.UnitName(id)] = active
}

func (f *cliFakeSystemd) stoppedUnits() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.stops...)
}

type cliFakeExecCall struct {
	command []string
	cwd     string
}

// cliFakeExecutor 是可注入的 Executor 假实现，默认无操作成功。
type cliFakeExecutor struct {
	mu          sync.Mutex
	runFn       func(ctx context.Context, command []string, cwd string, env []string) (string, int, error)
	executeFn   func(ctx context.Context, command []string, cwd string, env []string, stdout, stderr io.Writer) (int, error)
	executeList []cliFakeExecCall
}

func (f *cliFakeExecutor) Run(ctx context.Context, command []string, cwd string, env []string) (string, int, error) {
	f.mu.Lock()
	fn := f.runFn
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, command, cwd, env)
	}
	return "", 0, nil
}

func (f *cliFakeExecutor) Execute(ctx context.Context, command []string, cwd string, env []string, stdout, stderr io.Writer) (int, error) {
	f.mu.Lock()
	f.executeList = append(f.executeList, cliFakeExecCall{command: append([]string(nil), command...), cwd: cwd})
	fn := f.executeFn
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, command, cwd, env, stdout, stderr)
	}
	return 0, nil
}

func (f *cliFakeExecutor) calls() []cliFakeExecCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]cliFakeExecCall(nil), f.executeList...)
}

// cliFakeAdapter 是供隐藏 __worker 测试使用的假适配器。
type cliFakeAdapter struct {
	typ          string
	description  string
	summary      map[string]any
	preRunOutput string
}

func (a *cliFakeAdapter) Type() string {
	if a.typ != "" {
		return a.typ
	}
	return "fake"
}

func (a *cliFakeAdapter) Description() string {
	if a.description != "" {
		return a.description
	}
	return "假压测工具（测试）"
}

func (a *cliFakeAdapter) RequiredTools() []string { return nil }

func (a *cliFakeAdapter) Validate(task.Params) error { return nil }

func (a *cliFakeAdapter) Build(ctx context.Context, in task.BuildInput) (task.BuildResult, error) {
	return task.BuildResult{Command: []string{"/opt/aisuan/tools/fake/fake_tool"}}, nil
}

func (a *cliFakeAdapter) Env(t *task.Task) []string { return nil }

func (a *cliFakeAdapter) PreRun(ctx context.Context, exec task.Executor, t *task.Task, log io.Writer) error {
	if a.preRunOutput == "" {
		return nil
	}
	_, err := io.WriteString(log, a.preRunOutput)
	return err
}

func (a *cliFakeAdapter) WorkDir(toolPath string) string { return "" }

func (a *cliFakeAdapter) WrapStdout(dst io.Writer) io.Writer { return dst }

func (a *cliFakeAdapter) ParseSummary(output string) map[string]any { return a.summary }

type testRuntimeConfig struct {
	systemd        *cliFakeSystemd
	exec           *cliFakeExecutor
	adapters       []task.Adapter
	now            time.Time
	followInterval time.Duration
}

type testRuntimeOption func(*testRuntimeConfig)

func withTestSystemd(s *cliFakeSystemd) testRuntimeOption {
	return func(c *testRuntimeConfig) { c.systemd = s }
}

func withTestExecutor(e *cliFakeExecutor) testRuntimeOption {
	return func(c *testRuntimeConfig) { c.exec = e }
}

func withTestAdapters(adapters ...task.Adapter) testRuntimeOption {
	return func(c *testRuntimeConfig) { c.adapters = adapters }
}

// testRuntime 构造使用临时 Store、假 systemd/executor、固定时钟与短跟随间隔的 runtime。
func testRuntime(t *testing.T, opts ...testRuntimeOption) *runtime {
	t.Helper()
	cfg := &testRuntimeConfig{
		systemd:        newCLIFakeSystemd(),
		exec:           &cliFakeExecutor{},
		adapters:       stress.Registry(),
		now:            time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC),
		followInterval: 5 * time.Millisecond,
	}
	for _, opt := range opts {
		opt(cfg)
	}
	if cfg.adapters == nil {
		cfg.adapters = stress.Registry()
	}
	return &runtime{
		Store:          task.NewStore(t.TempDir()),
		Systemd:        cfg.systemd,
		Exec:           cfg.exec,
		Adapters:       cfg.adapters,
		Executable:     func() (string, error) { return "/usr/local/bin/aisuan", nil },
		Now:            func() time.Time { return cfg.now },
		FollowInterval: cfg.followInterval,
		Stat: func(string) (os.FileInfo, error) {
			return nil, os.ErrNotExist
		},
		StressConfig: func(string, bool) (stress.Config, error) {
			return stress.Config{}, nil
		},
	}
}

func runWithRuntime(rt *runtime, args ...string) (int, string) {
	var buf bytes.Buffer
	code := executeWithRuntime(args, &buf, strings.NewReader(""), rt)
	return code, buf.String()
}

// seedStoredTask 用默认字段补齐后写入任务状态文件，并返回重新加载的任务。
func seedStoredTask(t *testing.T, store *task.Store, input task.Task) *task.Task {
	t.Helper()
	tsk := input
	if tsk.ID == "" {
		tsk.ID = "task-" + testUUID1
	}
	if tsk.Type == "" {
		tsk.Type = "fake"
	}
	if tsk.Status == "" {
		tsk.Status = contract.TaskCompleted
	}
	if tsk.StartedAt.IsZero() {
		tsk.StartedAt = time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	}
	if tsk.Params == nil {
		tsk.Params = task.Params{}
	}
	if tsk.Summary == nil {
		tsk.Summary = map[string]any{}
	}
	if tsk.Tool == "" {
		tsk.Tool = "/opt/aisuan/tools/fake/fake_tool"
	}
	if tsk.Command == nil {
		tsk.Command = []string{tsk.Tool}
	}
	if tsk.LogPath == "" {
		tsk.LogPath = store.LogPath(tsk.ID)
	}
	if tsk.EvidencePath == "" {
		tsk.EvidencePath = store.EvidencePath(tsk.ID)
	}
	if err := store.Save(&tsk); err != nil {
		t.Fatalf("seed task %s: %v", tsk.ID, err)
	}
	loaded, err := store.Load(tsk.ID)
	if err != nil {
		t.Fatalf("load seeded task %s: %v", tsk.ID, err)
	}
	return loaded
}

// finishStoredTask 在锁内把任务置为指定终态，模拟 worker 落盘。
func finishStoredTask(store *task.Store, id string, status contract.TaskStatus, exitCode int) error {
	return store.WithLock(func() error {
		cur, err := store.Load(id)
		if err != nil {
			return err
		}
		finished := time.Date(2026, 12, 22, 12, 30, 0, 0, time.UTC)
		code := exitCode
		cur.Status = status
		cur.FinishedAt = &finished
		cur.ExitCode = &code
		return store.Save(cur)
	})
}

func TestTaskList(t *testing.T) {
	systemd := newCLIFakeSystemd()
	rt := testRuntime(t, withTestSystemd(systemd))
	base := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	runningID := "task-" + testUUID1
	completedID := "task-" + testUUID2
	failedID := "task-" + testUUID3
	seedStoredTask(t, rt.Store, task.Task{ID: runningID, Type: "gpuburn", Status: contract.TaskRunning, StartedAt: base})
	seedStoredTask(t, rt.Store, task.Task{ID: completedID, Type: "dcgm", Status: contract.TaskCompleted, StartedAt: base.Add(time.Minute)})
	seedStoredTask(t, rt.Store, task.Task{ID: failedID, Type: "nccl-test", Status: contract.TaskFailed, StartedAt: base.Add(2 * time.Minute)})
	systemd.setTaskActive(runningID, true)

	code, out := runWithRuntime(rt, "task", "list")
	if code != contract.ExitOK {
		t.Fatalf("task list exit = %d, want 0; output=%s", code, out)
	}
	for _, want := range []string{
		runningID, completedID, failedID,
		"gpuburn", "dcgm", "nccl-test",
		"运行中", "已完成", "失败",
		"ID", "类型", "状态", "开始时间", "结束时间", "退出码",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("task list output missing %q:\n%s", want, out)
		}
	}

	code, jsonOut := runWithRuntime(rt, "task", "list", "--json")
	if code != contract.ExitOK {
		t.Fatalf("task list --json exit = %d, want 0; output=%s", code, jsonOut)
	}
	var got struct {
		Tasks []task.Task `json:"tasks"`
	}
	if err := json.Unmarshal([]byte(jsonOut), &got); err != nil {
		t.Fatalf("unmarshal task list json: %v\n%s", err, jsonOut)
	}
	if len(got.Tasks) != 3 {
		t.Fatalf("len(tasks) = %d, want 3; output=%s", len(got.Tasks), jsonOut)
	}
	wantOrder := []string{failedID, completedID, runningID}
	for i, want := range wantOrder {
		if got.Tasks[i].ID != want {
			t.Errorf("tasks[%d].ID = %q, want %q (started_at desc)", i, got.Tasks[i].ID, want)
		}
	}
	if strings.Contains(jsonOut, `"summary": null`) || strings.Contains(jsonOut, `"params": null`) {
		t.Errorf("task list json must not have null summary/params:\n%s", jsonOut)
	}
}

func TestTaskListEmptyStore(t *testing.T) {
	rt := testRuntime(t)
	if _, err := os.Stat(rt.Store.StateDir()); !os.IsNotExist(err) {
		t.Fatalf("state dir should not exist before task list, stat err=%v", err)
	}

	code, out := runWithRuntime(rt, "task", "list")
	if code != contract.ExitOK {
		t.Fatalf("task list empty exit = %d, want 0; output=%s", code, out)
	}
	if _, err := os.Stat(rt.Store.StateDir()); err != nil {
		t.Errorf("state dir not created by task list: %v", err)
	}
	if strings.TrimSpace(out) == "" {
		t.Errorf("empty task list should output a readable hint, got empty output")
	}

	code, jsonOut := runWithRuntime(rt, "task", "list", "--json")
	if code != contract.ExitOK {
		t.Fatalf("task list --json empty exit = %d, want 0; output=%s", code, jsonOut)
	}
	var got struct {
		Tasks []task.Task `json:"tasks"`
	}
	if err := json.Unmarshal([]byte(jsonOut), &got); err != nil {
		t.Fatalf("unmarshal empty task list json: %v\n%s", err, jsonOut)
	}
	if len(got.Tasks) != 0 {
		t.Errorf("len(tasks) = %d, want 0", len(got.Tasks))
	}
	if !strings.Contains(jsonOut, `"tasks": []`) {
		t.Errorf("empty list json should contain an empty tasks array:\n%s", jsonOut)
	}
}

func TestTaskListMarksInactiveRunningInterrupted(t *testing.T) {
	rt := testRuntime(t)
	id := "task-" + testUUID1
	seedStoredTask(t, rt.Store, task.Task{ID: id, Status: contract.TaskRunning})

	code, out := runWithRuntime(rt, "task", "list")
	if code != contract.ExitOK {
		t.Fatalf("task list exit = %d, want 0; output=%s", code, out)
	}
	if !strings.Contains(out, "中断") {
		t.Errorf("inactive running task should be shown as 中断:\n%s", out)
	}
	loaded, err := rt.Store.Load(id)
	if err != nil {
		t.Fatalf("reload task: %v", err)
	}
	if loaded.Status != contract.TaskInterrupted {
		t.Errorf("status = %s, want interrupted", loaded.Status)
	}
	if loaded.FinishedAt == nil {
		t.Errorf("interrupted task finished_at is nil")
	}
	if loaded.Error == "" {
		t.Errorf("interrupted task error is empty")
	}
}

func TestTaskShow(t *testing.T) {
	rt := testRuntime(t)
	base := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	finished := base.Add(time.Minute)
	exitCode := 2
	tsk := seedStoredTask(t, rt.Store, task.Task{
		ID:          "task-" + testUUID1,
		Type:        "fake",
		Params:      task.Params{"duration_sec": 60, "gpu_ids": []int{0, 1}},
		Status:      contract.TaskFailed,
		StartedAt:   base,
		FinishedAt:  &finished,
		ExitCode:    &exitCode,
		Tool:        "/opt/aisuan/tools/fake/fake_tool",
		ToolVersion: "v1.2.3",
		Command:     []string{"/opt/aisuan/tools/fake/fake_tool", "-d", "60"},
		Error:       "工具执行失败，退出码 2",
		Summary:     map[string]any{"result": "fail"},
	})
	paramsJSON, err := json.Marshal(tsk.Params)
	if err != nil {
		t.Fatal(err)
	}
	summaryJSON, err := json.Marshal(tsk.Summary)
	if err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{tsk.ID, testUUID1} {
		code, out := runWithRuntime(rt, "task", "show", id)
		if code != contract.ExitOK {
			t.Fatalf("task show %s exit = %d, want 0; output=%s", id, code, out)
		}
		for _, want := range []string{
			tsk.ID, "fake", "失败",
			"任务 ID", "类型", "状态", "参数", "退出码", "命令", "日志路径", "摘要", "错误",
			string(paramsJSON), string(summaryJSON),
			"/opt/aisuan/tools/fake/fake_tool -d 60",
			tsk.LogPath, "工具执行失败，退出码 2", "2",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("task show %s output missing %q:\n%s", id, want, out)
			}
		}
	}

	code, jsonOut := runWithRuntime(rt, "task", "show", tsk.ID, "--json")
	if code != contract.ExitOK {
		t.Fatalf("task show --json exit = %d, want 0; output=%s", code, jsonOut)
	}
	var got task.Task
	if err := json.Unmarshal([]byte(jsonOut), &got); err != nil {
		t.Fatalf("unmarshal task show json: %v\n%s", err, jsonOut)
	}
	if got.ID != tsk.ID || got.Type != tsk.Type || got.Status != tsk.Status {
		t.Errorf("show json identity mismatch: %+v", got)
	}
	if got.ExitCode == nil || *got.ExitCode != exitCode {
		t.Errorf("show json exit_code = %v, want %d", got.ExitCode, exitCode)
	}
	if got.Error != tsk.Error || got.ToolVersion != "v1.2.3" {
		t.Errorf("show json error/tool_version = %q/%q", got.Error, got.ToolVersion)
	}
	if got.Summary["result"] != "fail" || got.Params["duration_sec"] != float64(60) {
		t.Errorf("show json params/summary = %v/%v", got.Params, got.Summary)
	}
	if strings.Join(got.Command, " ") != "/opt/aisuan/tools/fake/fake_tool -d 60" {
		t.Errorf("show json command = %v", got.Command)
	}

	code, out := runWithRuntime(rt, "task", "show", "00000000-0000-4000-8000-000000000000")
	if code != contract.ExitError {
		t.Errorf("task show unknown id exit = %d, want 1; output=%s", code, out)
	}
}

func TestTaskLogs(t *testing.T) {
	rt := testRuntime(t)
	id := "task-" + testUUID1
	seedStoredTask(t, rt.Store, task.Task{ID: id, Status: contract.TaskCompleted})
	content := "第一行日志\nhello world\n中文行\n"
	if err := rt.Store.EnsureEvidence(id); err != nil {
		t.Fatalf("EnsureEvidence: %v", err)
	}
	if err := rt.Store.AppendLog(id, []byte(content)); err != nil {
		t.Fatalf("AppendLog: %v", err)
	}

	code, out := runWithRuntime(rt, "task", "logs", id)
	if code != contract.ExitOK {
		t.Fatalf("task logs exit = %d, want 0; output=%s", code, out)
	}
	if out != content {
		t.Errorf("task logs raw output = %q, want %q", out, content)
	}

	code, jsonOut := runWithRuntime(rt, "task", "logs", id, "--json")
	if code != contract.ExitOK {
		t.Fatalf("task logs --json exit = %d, want 0; output=%s", code, jsonOut)
	}
	var got struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal([]byte(jsonOut), &got); err != nil {
		t.Fatalf("unmarshal task logs json: %v\n%s", err, jsonOut)
	}
	if got.Content != content {
		t.Errorf("task logs json content = %q, want %q", got.Content, content)
	}

	code, out = runWithRuntime(rt, "task", "logs", testUUID1)
	if code != contract.ExitOK || out != content {
		t.Errorf("task logs <uuid> = (%d, %q), want (0, %q)", code, out, content)
	}
}

func TestTaskLogsCreatesMissingLog(t *testing.T) {
	rt := testRuntime(t)
	id := "task-" + testUUID1
	seedStoredTask(t, rt.Store, task.Task{ID: id, Status: contract.TaskCompleted})
	logPath := rt.Store.LogPath(id)
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		t.Fatalf("run.log should not exist before task logs, stat err=%v", err)
	}

	code, out := runWithRuntime(rt, "task", "logs", id)
	if code != contract.ExitOK {
		t.Fatalf("task logs missing log exit = %d, want 0; output=%s", code, out)
	}
	if out != "" {
		t.Errorf("task logs missing log output = %q, want empty", out)
	}
	info, err := os.Stat(logPath)
	if err != nil {
		t.Fatalf("run.log was not created: %v", err)
	}
	if info.Size() != 0 {
		t.Errorf("created run.log size = %d, want 0", info.Size())
	}

	code, out = runWithRuntime(rt, "task", "logs", "00000000-0000-4000-8000-000000000000")
	if code != contract.ExitError {
		t.Errorf("task logs unknown id exit = %d, want 1; output=%s", code, out)
	}
}

func TestTaskLogsFollow(t *testing.T) {
	for _, asJSON := range []bool{false, true} {
		name := "text"
		if asJSON {
			name = "json"
		}
		t.Run(name, func(t *testing.T) {
			systemd := newCLIFakeSystemd()
			rt := testRuntime(t, withTestSystemd(systemd))
			id := "task-" + testUUID1
			seedStoredTask(t, rt.Store, task.Task{ID: id, Status: contract.TaskRunning})
			systemd.setTaskActive(id, true)
			initial := "初始日志\n"
			if err := rt.Store.EnsureEvidence(id); err != nil {
				t.Fatalf("EnsureEvidence: %v", err)
			}
			if err := rt.Store.AppendLog(id, []byte(initial)); err != nil {
				t.Fatalf("AppendLog initial: %v", err)
			}

			appended := []string{"追加第一段\n", "追加第二段\n"}
			errc := make(chan error, 1)
			go func() {
				time.Sleep(15 * time.Millisecond)
				if err := rt.Store.AppendLog(id, []byte(appended[0])); err != nil {
					errc <- err
					return
				}
				time.Sleep(15 * time.Millisecond)
				if err := rt.Store.AppendLog(id, []byte(appended[1])); err != nil {
					errc <- err
					return
				}
				if err := finishStoredTask(rt.Store, id, contract.TaskCompleted, 0); err != nil {
					errc <- err
					return
				}
				systemd.setTaskActive(id, false)
				errc <- nil
			}()

			args := []string{"task", "logs", id, "-f"}
			if asJSON {
				args = append(args, "--json")
			}
			code, out := runWithRuntime(rt, args...)
			if err := <-errc; err != nil {
				t.Fatalf("background task update: %v", err)
			}
			want := initial + appended[0] + appended[1]
			if code != contract.ExitOK {
				t.Fatalf("task logs -f exit = %d, want 0; output=%s", code, out)
			}
			if asJSON {
				var got struct {
					Content string `json:"content"`
				}
				if err := json.Unmarshal([]byte(out), &got); err != nil {
					t.Fatalf("unmarshal follow json: %v\n%s", err, out)
				}
				if got.Content != want {
					t.Errorf("follow json content = %q, want %q", got.Content, want)
				}
			} else if out != want {
				t.Errorf("follow output = %q, want %q", out, want)
			}
		})
	}
}

func TestTaskLogsFollowStopsOnContextCancel(t *testing.T) {
	systemd := newCLIFakeSystemd()
	rt := testRuntime(t, withTestSystemd(systemd))
	id := "task-" + testUUID1
	seedStoredTask(t, rt.Store, task.Task{ID: id, Status: contract.TaskRunning})
	systemd.setTaskActive(id, true)
	if err := rt.Store.EnsureEvidence(id); err != nil {
		t.Fatalf("EnsureEvidence: %v", err)
	}
	if err := rt.Store.AppendLog(id, []byte("持续运行中的日志\n")); err != nil {
		t.Fatalf("AppendLog: %v", err)
	}

	var buf bytes.Buffer
	root := newRootCmdWithRuntime(&buf, strings.NewReader(""), rt)
	root.SetArgs([]string{"task", "logs", id, "-f"})
	root.SetOut(&buf)
	root.SetErr(&buf)
	root.SilenceUsage = true
	root.SilenceErrors = true
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		time.Sleep(30 * time.Millisecond)
		cancel()
	}()
	if err := root.ExecuteContext(ctx); err != nil {
		t.Fatalf("canceled follow should return nil, got %v", err)
	}
	if !strings.Contains(buf.String(), "持续运行中的日志") {
		t.Errorf("follow output missing initial log content: %q", buf.String())
	}
}

func TestTaskCancel(t *testing.T) {
	systemd := newCLIFakeSystemd()
	rt := testRuntime(t, withTestSystemd(systemd))
	id := "task-" + testUUID1
	seedStoredTask(t, rt.Store, task.Task{ID: id, Status: contract.TaskRunning})
	systemd.setTaskActive(id, true)

	code, out := runWithRuntime(rt, "task", "cancel", id)
	if code != contract.ExitOK {
		t.Fatalf("task cancel exit = %d, want 0; output=%s", code, out)
	}
	if !strings.Contains(out, id) || !strings.Contains(out, "已取消") {
		t.Errorf("task cancel output missing id/已取消:\n%s", out)
	}
	got, err := rt.Store.Load(id)
	if err != nil {
		t.Fatalf("reload canceled task: %v", err)
	}
	if got.Status != contract.TaskCanceled {
		t.Errorf("status = %s, want canceled", got.Status)
	}
	if got.FinishedAt == nil {
		t.Errorf("canceled task finished_at is nil")
	}
	stops := systemd.stoppedUnits()
	if len(stops) != 1 || stops[0] != task.UnitName(id) {
		t.Errorf("systemd Stop calls = %v, want [%s]", stops, task.UnitName(id))
	}

	// --json 输出更新后的任务对象，且 <uuid> 形式可用。
	id2 := "task-" + testUUID2
	seedStoredTask(t, rt.Store, task.Task{ID: id2, Status: contract.TaskRunning})
	systemd.setTaskActive(id2, true)
	code, jsonOut := runWithRuntime(rt, "task", "cancel", testUUID2, "--json")
	if code != contract.ExitOK {
		t.Fatalf("task cancel --json exit = %d, want 0; output=%s", code, jsonOut)
	}
	var got2 task.Task
	if err := json.Unmarshal([]byte(jsonOut), &got2); err != nil {
		t.Fatalf("unmarshal cancel json: %v\n%s", err, jsonOut)
	}
	if got2.ID != id2 || got2.Status != contract.TaskCanceled || got2.FinishedAt == nil {
		t.Errorf("cancel json task = %+v, want id=%s status=canceled finished_at set", got2, id2)
	}

	// 已完成任务不可取消，返回 1 且不调用 Stop。
	completedID := "task-" + testUUID3
	seedStoredTask(t, rt.Store, task.Task{ID: completedID, Status: contract.TaskCompleted})
	stopsBefore := len(systemd.stoppedUnits())
	code, out = runWithRuntime(rt, "task", "cancel", completedID)
	if code != contract.ExitError {
		t.Errorf("task cancel completed exit = %d, want 1; output=%s", code, out)
	}
	if !strings.Contains(out, completedID) {
		t.Errorf("task cancel completed error should mention task id:\n%s", out)
	}
	if len(systemd.stoppedUnits()) != stopsBefore {
		t.Errorf("task cancel completed should not call systemd Stop")
	}
}

func TestTaskWorker(t *testing.T) {
	adapter := &cliFakeAdapter{
		typ:          "fake",
		description:  "假压测工具（测试）",
		summary:      map[string]any{"result": "pass"},
		preRunOutput: "持久模式: 已开启并验证 Enabled\n",
	}
	exec := &cliFakeExecutor{
		executeFn: func(ctx context.Context, command []string, cwd string, env []string, stdout, stderr io.Writer) (int, error) {
			_, _ = io.WriteString(stdout, "工具 stdout 输出\n")
			_, _ = io.WriteString(stderr, "工具 stderr 输出\n")
			return 0, nil
		},
	}
	rt := testRuntime(t, withTestAdapters(adapter), withTestExecutor(exec))
	id := "task-" + testUUID1
	seedStoredTask(t, rt.Store, task.Task{
		ID:      id,
		Type:    "fake",
		Status:  contract.TaskRunning,
		Tool:    "/opt/aisuan/tools/fake/fake_tool",
		Command: []string{"/opt/aisuan/tools/fake/fake_tool", "-d", "60"},
	})

	code, out := runWithRuntime(rt, "task", "__worker", id)
	if code != contract.ExitOK {
		t.Fatalf("task __worker exit = %d, want 0; output=%s", code, out)
	}
	got, err := rt.Store.Load(id)
	if err != nil {
		t.Fatalf("reload worker task: %v", err)
	}
	if got.Status != contract.TaskCompleted {
		t.Errorf("worker task status = %s, want completed", got.Status)
	}
	if got.ExitCode == nil || *got.ExitCode != 0 {
		t.Errorf("worker task exit_code = %v, want 0", got.ExitCode)
	}
	if got.FinishedAt == nil {
		t.Errorf("worker task finished_at is nil")
	}
	if got.Error != "" {
		t.Errorf("worker task error = %q, want empty", got.Error)
	}
	if got.Summary["result"] != "pass" {
		t.Errorf("worker task summary = %v, want result=pass", got.Summary)
	}
	logText, err := rt.Store.ReadLog(id)
	if err != nil {
		t.Fatalf("ReadLog: %v", err)
	}
	for _, want := range []string{
		"任务 ID: " + id,
		"假压测工具（测试）",
		"原始命令: /opt/aisuan/tools/fake/fake_tool -d 60",
		"持久模式: 已开启并验证 Enabled",
		"工具 stdout 输出\n",
		"工具 stderr 输出\n",
	} {
		if !strings.Contains(logText, want) {
			t.Errorf("run.log missing %q:\n%s", want, logText)
		}
	}
	calls := exec.calls()
	if len(calls) != 1 {
		t.Fatalf("Execute calls = %d, want 1", len(calls))
	}
	if strings.Join(calls[0].command, " ") != "/opt/aisuan/tools/fake/fake_tool -d 60" {
		t.Errorf("Execute command = %v, want [/opt/aisuan/tools/fake/fake_tool -d 60]", calls[0].command)
	}

	code, out = runWithRuntime(rt, "task", "__worker", "00000000-0000-4000-8000-000000000000")
	if code != contract.ExitError {
		t.Errorf("task __worker unknown id exit = %d, want 1; output=%s", code, out)
	}
}

func TestTaskHelpHidesWorkerAndServerCommands(t *testing.T) {
	rt := testRuntime(t)
	for _, args := range [][]string{{"task", "--help"}, {"task"}} {
		code, out := runWithRuntime(rt, args...)
		if code != contract.ExitOK {
			t.Fatalf("%v exit = %d, want 0; output=%s", args, code, out)
		}
		for _, hidden := range []string{"show", "cancel", "__worker"} {
			if strings.Contains(out, hidden) {
				t.Errorf("%v output leaks hidden %q:\n%s", args, hidden, out)
			}
		}
		for _, want := range []string{"list", "logs"} {
			if !strings.Contains(out, want) {
				t.Errorf("%v task help missing visible subcommand %q:\n%s", args, want, out)
			}
		}
	}
	// 顶层帮助隐藏面向 TUI/服务端的集成命令。
	code, out := runWithRuntime(rt)
	if code != contract.ExitOK {
		t.Fatalf("root help exit = %d, want 0; output=%s", code, out)
	}
	for _, hidden := range []string{"\n  agent", "\n  flow"} {
		if strings.Contains(out, hidden) {
			t.Errorf("root help leaks hidden command %q:\n%s", hidden, out)
		}
	}
	for _, want := range []string{"check-tools", "collect", "gpu", "task", "report"} {
		if !strings.Contains(out, want) {
			t.Errorf("root help missing visible command %q:\n%s", want, out)
		}
	}
}

func TestTaskMockRejected(t *testing.T) {
	rt := testRuntime(t)
	id := "task-" + testUUID1
	for _, args := range [][]string{
		{"task", "list", "--mock"},
		{"task", "show", id, "--mock"},
		{"task", "logs", id, "--mock"},
		{"task", "cancel", id, "--mock"},
		{"task", "__worker", id, "--mock"},
		{"task", "--mock"},
	} {
		code, out := runWithRuntime(rt, args...)
		if code != contract.ExitError {
			t.Errorf("%v exit = %d, want 1; output=%s", args, code, out)
		}
		if !strings.Contains(out, "mock") {
			t.Errorf("%v output should mention mock:\n%s", args, out)
		}
	}
}

func TestTaskGlobalFlagsAnyPosition(t *testing.T) {
	rt := testRuntime(t)
	seedStoredTask(t, rt.Store, task.Task{ID: "task-" + testUUID1})

	for _, args := range [][]string{
		{"task", "list", "--json"},
		{"--json", "task", "list"},
		{"task", "--json", "list"},
	} {
		code, out := runWithRuntime(rt, args...)
		if code != contract.ExitOK {
			t.Fatalf("%v exit = %d, want 0; output=%s", args, code, out)
		}
		var got struct {
			Tasks []task.Task `json:"tasks"`
		}
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Errorf("%v output is not JSON: %v\n%s", args, err, out)
		}
		if len(got.Tasks) != 1 {
			t.Errorf("%v tasks = %d, want 1", args, len(got.Tasks))
		}
	}

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"tools":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"task", "list", "--config", cfgPath},
		{"--config", cfgPath, "task", "list"},
	} {
		code, out := runWithRuntime(rt, args...)
		if code != contract.ExitOK {
			t.Fatalf("%v exit = %d, want 0; output=%s", args, code, out)
		}
	}
}
