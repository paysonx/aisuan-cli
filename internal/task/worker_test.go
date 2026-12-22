package task

import (
	"context"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"aisuan/internal/contract"
)

var (
	testWorkerNow       = time.Date(2026, 12, 22, 11, 0, 0, 0, time.UTC)
	testWorkerStartedAt = time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
)

const workerTestID = "task-11111111-1111-4111-8111-111111111111"

type fakePreRunCall struct {
	exec Executor
	task *Task
	log  io.Writer
}

// fakeAdapter 是可注入的 Adapter 假实现，记录 PreRun 与 ParseSummary 调用。
type fakeAdapter struct {
	mu       sync.Mutex
	typ      string
	desc     string
	workDir  string
	env      []string
	preRunFn func(ctx context.Context, exec Executor, t *Task, log io.Writer) error
	wrapFn   func(dst io.Writer) io.Writer
	parseFn  func(output string) map[string]any

	preRunCalls []fakePreRunCall
	parseInputs []string
}

func (a *fakeAdapter) Type() string {
	if a.typ != "" {
		return a.typ
	}
	return "fake"
}

func (a *fakeAdapter) Description() string {
	if a.desc != "" {
		return a.desc
	}
	return "测试工具"
}

func (a *fakeAdapter) RequiredTools() []string { return nil }

func (a *fakeAdapter) Validate(params Params) error { return nil }

func (a *fakeAdapter) Build(ctx context.Context, in BuildInput) (BuildResult, error) {
	return BuildResult{}, nil
}

func (a *fakeAdapter) Env(t *Task) []string { return a.env }

func (a *fakeAdapter) PreRun(ctx context.Context, exec Executor, t *Task, log io.Writer) error {
	a.mu.Lock()
	a.preRunCalls = append(a.preRunCalls, fakePreRunCall{exec: exec, task: t, log: log})
	a.mu.Unlock()
	if a.preRunFn != nil {
		return a.preRunFn(ctx, exec, t, log)
	}
	return nil
}

func (a *fakeAdapter) WorkDir(toolPath string) string { return a.workDir }

func (a *fakeAdapter) WrapStdout(dst io.Writer) io.Writer {
	if a.wrapFn != nil {
		return a.wrapFn(dst)
	}
	return nil
}

func (a *fakeAdapter) ParseSummary(output string) map[string]any {
	a.mu.Lock()
	a.parseInputs = append(a.parseInputs, output)
	a.mu.Unlock()
	if a.parseFn != nil {
		return a.parseFn(output)
	}
	return nil
}

func (a *fakeAdapter) preRunCallsCopy() []fakePreRunCall {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]fakePreRunCall(nil), a.preRunCalls...)
}

func (a *fakeAdapter) parseInputsCopy() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.parseInputs...)
}

type fakeExecuteCall struct {
	command []string
	cwd     string
	env     []string
	stdout  io.Writer
	stderr  io.Writer
}

// fakeExecutor 是可注入的 Executor 假实现。
type fakeExecutor struct {
	mu           sync.Mutex
	executeFn    func(ctx context.Context, command []string, cwd string, env []string, stdout, stderr io.Writer) (int, error)
	executeCalls []fakeExecuteCall
	runCalls     int
}

func (f *fakeExecutor) Run(ctx context.Context, command []string, cwd string, env []string) (string, int, error) {
	f.mu.Lock()
	f.runCalls++
	f.mu.Unlock()
	return "", -1, errors.New("worker 不应调用 Executor.Run")
}

func (f *fakeExecutor) Execute(ctx context.Context, command []string, cwd string, env []string, stdout, stderr io.Writer) (int, error) {
	f.mu.Lock()
	f.executeCalls = append(f.executeCalls, fakeExecuteCall{
		command: append([]string(nil), command...),
		cwd:     cwd,
		env:     append([]string(nil), env...),
		stdout:  stdout,
		stderr:  stderr,
	})
	fn := f.executeFn
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, command, cwd, env, stdout, stderr)
	}
	return 0, nil
}

func (f *fakeExecutor) calls() []fakeExecuteCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeExecuteCall(nil), f.executeCalls...)
}

// workerStreamSpy 记录 Write 与 Close(normal) 调用，模拟 gpuburn 进度写入器。
type workerStreamSpy struct {
	mu         sync.Mutex
	dst        io.Writer
	writes     int
	closeCalls []bool
}

func (s *workerStreamSpy) Write(p []byte) (int, error) {
	s.mu.Lock()
	s.writes++
	dst := s.dst
	s.mu.Unlock()
	if dst != nil {
		return dst.Write(p)
	}
	return len(p), nil
}

func (s *workerStreamSpy) Close(normal bool) error {
	s.mu.Lock()
	s.closeCalls = append(s.closeCalls, normal)
	s.mu.Unlock()
	return nil
}

func (s *workerStreamSpy) setDst(dst io.Writer) {
	s.mu.Lock()
	s.dst = dst
	s.mu.Unlock()
}

func (s *workerStreamSpy) closes() []bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]bool(nil), s.closeCalls...)
}

func (s *workerStreamSpy) writeCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writes
}

func newWorkerTestTask(store *Store) *Task {
	return &Task{
		ID:           workerTestID,
		Type:         "fake",
		Params:       Params{},
		Status:       contract.TaskRunning,
		StartedAt:    testWorkerStartedAt,
		Tool:         "/fake/tool/bin",
		Command:      []string{"/fake/tool/bin", "-d", "60"},
		LogPath:      store.LogPath(workerTestID),
		EvidencePath: store.EvidencePath(workerTestID),
		Summary:      map[string]any{},
	}
}

func newWorkerFixture(t *testing.T, adapter *fakeAdapter, exec Executor) (*Worker, *Store, *Task, string) {
	t.Helper()
	if adapter == nil {
		adapter = &fakeAdapter{}
	}
	if exec == nil {
		exec = &fakeExecutor{}
	}
	store := NewStore(t.TempDir())
	task := newWorkerTestTask(store)
	if err := store.Save(task); err != nil {
		t.Fatalf("Save() err = %v", err)
	}
	w := NewWorker(store, map[string]Adapter{adapter.Type(): adapter}, exec)
	w.Now = func() time.Time { return testWorkerNow }
	return w, store, task, store.LogPath(task.ID)
}

func mustLoadWorkerTask(t *testing.T, store *Store, id string) *Task {
	t.Helper()
	got, err := store.Load(id)
	if err != nil {
		t.Fatalf("Load(%s) err = %v", id, err)
	}
	return got
}

func readWorkerLog(t *testing.T, logPath string) string {
	t.Helper()
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("ReadFile(%s) err = %v", logPath, err)
	}
	return string(data)
}

func workerHeader(id, typ, desc, command, workDir, startedAt string) string {
	return "===== aisuan task =====\n" +
		"任务 ID: " + id + "\n" +
		"工具: " + typ + " - " + desc + "\n" +
		"原始命令: " + command + "\n" +
		"工作目录: " + workDir + "\n" +
		"开始时间: " + startedAt + "\n" +
		"========================\n"
}

func envContains(env []string, want string) bool {
	for _, kv := range env {
		if kv == want {
			return true
		}
	}
	return false
}

func TestWorkerWritesTaskHeaderAndOrderedLog(t *testing.T) {
	adapter := &fakeAdapter{
		desc:    "测试工具",
		workDir: "/fake/tool",
		env:     []string{"CUDA_VISIBLE_DEVICES=0"},
		preRunFn: func(ctx context.Context, exec Executor, task *Task, log io.Writer) error {
			_, err := io.WriteString(log, "持久模式记录: OK\n")
			return err
		},
	}
	exec := &fakeExecutor{executeFn: func(ctx context.Context, command []string, cwd string, env []string, stdout, stderr io.Writer) (int, error) {
		if _, err := io.WriteString(stdout, "工具标准输出\n"); err != nil {
			return -1, err
		}
		if _, err := io.WriteString(stderr, "工具标准错误\n"); err != nil {
			return -1, err
		}
		return 0, nil
	}}
	w, store, task, logPath := newWorkerFixture(t, adapter, exec)

	if err := w.Run(context.Background(), task.ID); err != nil {
		t.Fatalf("Run() err = %v", err)
	}

	wantLog := workerHeader(task.ID, "fake", "测试工具", "/fake/tool/bin -d 60", "/fake/tool", testWorkerStartedAt.Format(time.RFC3339)) +
		"持久模式记录: OK\n" +
		"工具标准输出\n" +
		"工具标准错误\n"
	if got := readWorkerLog(t, logPath); got != wantLog {
		t.Errorf("run.log =\n%q\nwant:\n%q", got, wantLog)
	}

	calls := exec.calls()
	if len(calls) != 1 {
		t.Fatalf("Execute called %d times, want 1", len(calls))
	}
	if !reflect.DeepEqual(calls[0].command, task.Command) {
		t.Errorf("Execute command = %v, want %v", calls[0].command, task.Command)
	}
	if calls[0].cwd != "/fake/tool" {
		t.Errorf("Execute cwd = %q, want %q", calls[0].cwd, "/fake/tool")
	}
	if !envContains(calls[0].env, "CUDA_VISIBLE_DEVICES=0") {
		t.Errorf("Execute env does not contain CUDA_VISIBLE_DEVICES=0: %v", calls[0].env)
	}

	preCalls := adapter.preRunCallsCopy()
	if len(preCalls) != 1 {
		t.Fatalf("PreRun called %d times, want 1", len(preCalls))
	}
	if preCalls[0].exec != Executor(exec) {
		t.Errorf("PreRun exec = %v, want worker Executor", preCalls[0].exec)
	}
	if preCalls[0].task == nil || preCalls[0].task.ID != task.ID {
		t.Errorf("PreRun task = %v, want task %s", preCalls[0].task, task.ID)
	}

	got := mustLoadWorkerTask(t, store, task.ID)
	if got.Status != contract.TaskCompleted {
		t.Errorf("Status = %s, want completed", got.Status)
	}
	if got.FinishedAt == nil || !got.FinishedAt.Equal(testWorkerNow) {
		t.Errorf("FinishedAt = %v, want %v", got.FinishedAt, testWorkerNow)
	}
	if got.ExitCode == nil || *got.ExitCode != 0 {
		t.Errorf("ExitCode = %v, want 0", got.ExitCode)
	}
	if got.Error != "" {
		t.Errorf("Error = %q, want empty", got.Error)
	}
	if got.Summary == nil || len(got.Summary) != 0 {
		t.Errorf("Summary = %#v, want empty non-nil map", got.Summary)
	}
}

func TestWorkerHeaderWorkDirFallbackToDash(t *testing.T) {
	adapter := &fakeAdapter{workDir: ""}
	exec := &fakeExecutor{}
	w, _, task, logPath := newWorkerFixture(t, adapter, exec)

	if err := w.Run(context.Background(), task.ID); err != nil {
		t.Fatalf("Run() err = %v", err)
	}
	wantHeader := workerHeader(task.ID, "fake", "测试工具", "/fake/tool/bin -d 60", "-", testWorkerStartedAt.Format(time.RFC3339))
	if got := readWorkerLog(t, logPath); !strings.HasPrefix(got, wantHeader) {
		t.Errorf("run.log = %q, want prefix %q", got, wantHeader)
	}
	calls := exec.calls()
	if len(calls) != 1 || calls[0].cwd != "" {
		t.Errorf("Execute calls = %+v, want cwd %q", calls, "")
	}
}

func TestWorkerTerminalStatusFromExitCodeAndError(t *testing.T) {
	tests := []struct {
		name        string
		exitCode    int
		execErr     error
		wantStatus  contract.TaskStatus
		wantExit    int
		wantErrText string
	}{
		{
			name:       "exit 0 completed",
			exitCode:   0,
			wantStatus: contract.TaskCompleted,
			wantExit:   0,
		},
		{
			name:        "exit 2 failed",
			exitCode:    2,
			wantStatus:  contract.TaskFailed,
			wantExit:    2,
			wantErrText: "2",
		},
		{
			name:        "executor error failed",
			exitCode:    -1,
			execErr:     errors.New("启动工具进程失败"),
			wantStatus:  contract.TaskFailed,
			wantExit:    -1,
			wantErrText: "启动工具进程失败",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			adapter := &fakeAdapter{}
			exec := &fakeExecutor{executeFn: func(ctx context.Context, command []string, cwd string, env []string, stdout, stderr io.Writer) (int, error) {
				return tt.exitCode, tt.execErr
			}}
			w, store, task, _ := newWorkerFixture(t, adapter, exec)

			if err := w.Run(context.Background(), task.ID); err != nil {
				t.Fatalf("Run() err = %v", err)
			}
			got := mustLoadWorkerTask(t, store, task.ID)
			if got.Status != tt.wantStatus {
				t.Errorf("Status = %s, want %s", got.Status, tt.wantStatus)
			}
			if got.FinishedAt == nil || !got.FinishedAt.Equal(testWorkerNow) {
				t.Errorf("FinishedAt = %v, want %v", got.FinishedAt, testWorkerNow)
			}
			if got.ExitCode == nil || *got.ExitCode != tt.wantExit {
				t.Errorf("ExitCode = %v, want %d", got.ExitCode, tt.wantExit)
			}
			if tt.wantErrText == "" {
				if got.Error != "" {
					t.Errorf("Error = %q, want empty", got.Error)
				}
			} else if !strings.Contains(got.Error, tt.wantErrText) {
				t.Errorf("Error = %q, want containing %q", got.Error, tt.wantErrText)
			}
			if got.Summary == nil {
				t.Errorf("Summary = nil, want empty map")
			}
		})
	}
}

func TestWorkerTimeoutMapsToTimeout(t *testing.T) {
	waitForDone := func(ctx context.Context, command []string, cwd string, env []string, stdout, stderr io.Writer) (int, error) {
		select {
		case <-ctx.Done():
			return -1, ctx.Err()
		case <-time.After(2 * time.Second):
			return -1, errors.New("Execute 未收到超时/取消信号")
		}
	}

	t.Run("timeout_min from params", func(t *testing.T) {
		adapter := &fakeAdapter{}
		exec := &fakeExecutor{executeFn: waitForDone}
		w, store, task, _ := newWorkerFixture(t, adapter, exec)
		task.Params = Params{"timeout_min": 0.001}
		if err := store.Save(task); err != nil {
			t.Fatalf("Save() err = %v", err)
		}

		start := time.Now()
		if err := w.Run(context.Background(), task.ID); err != nil {
			t.Fatalf("Run() err = %v", err)
		}
		if elapsed := time.Since(start); elapsed > 2*time.Second {
			t.Fatalf("Run() took %s, want < 2s", elapsed)
		}
		got := mustLoadWorkerTask(t, store, task.ID)
		if got.Status != contract.TaskTimeout {
			t.Errorf("Status = %s, want timeout", got.Status)
		}
		if !strings.Contains(got.Error, "超时") {
			t.Errorf("Error = %q, want containing %q", got.Error, "超时")
		}
		if got.FinishedAt == nil || !got.FinishedAt.Equal(testWorkerNow) {
			t.Errorf("FinishedAt = %v, want %v", got.FinishedAt, testWorkerNow)
		}
	})

	t.Run("caller context deadline", func(t *testing.T) {
		adapter := &fakeAdapter{}
		exec := &fakeExecutor{executeFn: waitForDone}
		w, store, task, _ := newWorkerFixture(t, adapter, exec)
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()

		if err := w.Run(ctx, task.ID); err != nil {
			t.Fatalf("Run() err = %v", err)
		}
		got := mustLoadWorkerTask(t, store, task.ID)
		if got.Status != contract.TaskTimeout {
			t.Errorf("Status = %s, want timeout", got.Status)
		}
		if !strings.Contains(got.Error, "超时") {
			t.Errorf("Error = %q, want containing %q", got.Error, "超时")
		}
	})
}

func TestWorkerTimeoutDurationParsing(t *testing.T) {
	tests := []struct {
		name   string
		params Params
		want   time.Duration
		wantOK bool
	}{
		{name: "int", params: Params{"timeout_min": 2}, want: 2 * time.Minute, wantOK: true},
		{name: "int64", params: Params{"timeout_min": int64(3)}, want: 3 * time.Minute, wantOK: true},
		{name: "float64", params: Params{"timeout_min": 1.5}, want: 90 * time.Second, wantOK: true},
		{name: "zero", params: Params{"timeout_min": 0}, wantOK: false},
		{name: "negative", params: Params{"timeout_min": -1}, wantOK: false},
		{name: "missing", params: Params{}, wantOK: false},
		{name: "nil params", params: nil, wantOK: false},
		{name: "wrong type", params: Params{"timeout_min": "5"}, wantOK: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := workerTimeout(tt.params)
			if ok != tt.wantOK || got != tt.want {
				t.Errorf("workerTimeout(%v) = (%v, %v), want (%v, %v)", tt.params, got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

func TestWorkerPreRunFailureFailsWithoutExecutingTool(t *testing.T) {
	t.Run("preRun writes nothing so worker appends error line", func(t *testing.T) {
		preErr := errors.New("nvidia-smi -pm 1 失败: exit 1")
		adapter := &fakeAdapter{preRunFn: func(ctx context.Context, exec Executor, task *Task, log io.Writer) error {
			return preErr
		}}
		exec := &fakeExecutor{}
		w, store, task, logPath := newWorkerFixture(t, adapter, exec)

		if err := w.Run(context.Background(), task.ID); err != nil {
			t.Fatalf("Run() err = %v", err)
		}
		if calls := exec.calls(); len(calls) != 0 {
			t.Fatalf("Execute called %d times, want 0", len(calls))
		}
		got := mustLoadWorkerTask(t, store, task.ID)
		if got.Status != contract.TaskFailed {
			t.Errorf("Status = %s, want failed", got.Status)
		}
		if !strings.Contains(got.Error, preErr.Error()) {
			t.Errorf("Error = %q, want containing %q", got.Error, preErr.Error())
		}
		if !strings.Contains(got.Error, "持久模式") {
			t.Errorf("Error = %q, want containing 持久模式 failure info", got.Error)
		}
		if got.FinishedAt == nil || !got.FinishedAt.Equal(testWorkerNow) {
			t.Errorf("FinishedAt = %v, want %v", got.FinishedAt, testWorkerNow)
		}
		if got.ExitCode != nil {
			t.Errorf("ExitCode = %v, want nil (tool not executed)", *got.ExitCode)
		}
		log := readWorkerLog(t, logPath)
		if !strings.Contains(log, "===== aisuan task =====") {
			t.Errorf("run.log missing task header: %q", log)
		}
		if !strings.Contains(log, preErr.Error()) {
			t.Errorf("run.log missing preRun error line: %q", log)
		}
	})

	t.Run("preRun wrote details so worker does not duplicate error line", func(t *testing.T) {
		preErr := errors.New("持久模式验证失败: 仍为 Disabled")
		adapter := &fakeAdapter{preRunFn: func(ctx context.Context, exec Executor, task *Task, log io.Writer) error {
			if _, err := io.WriteString(log, "持久模式记录: Disabled\n"); err != nil {
				return err
			}
			return preErr
		}}
		exec := &fakeExecutor{}
		w, store, task, logPath := newWorkerFixture(t, adapter, exec)

		if err := w.Run(context.Background(), task.ID); err != nil {
			t.Fatalf("Run() err = %v", err)
		}
		got := mustLoadWorkerTask(t, store, task.ID)
		if got.Status != contract.TaskFailed {
			t.Errorf("Status = %s, want failed", got.Status)
		}
		if !strings.Contains(got.Error, preErr.Error()) {
			t.Errorf("Error = %q, want containing %q", got.Error, preErr.Error())
		}
		log := readWorkerLog(t, logPath)
		if !strings.HasSuffix(log, "持久模式记录: Disabled\n") {
			t.Errorf("run.log = %q, want suffix %q without worker-appended error line", log, "持久模式记录: Disabled\n")
		}
	})
}

func TestWorkerSummaryParsing(t *testing.T) {
	t.Run("summary map written to task", func(t *testing.T) {
		wantSummary := map[string]any{"gpu_ok": float64(8), "result": "pass"}
		adapter := &fakeAdapter{parseFn: func(output string) map[string]any { return wantSummary }}
		exec := &fakeExecutor{executeFn: func(ctx context.Context, command []string, cwd string, env []string, stdout, stderr io.Writer) (int, error) {
			_, err := io.WriteString(stdout, "Tested 1 GPU: OK\n")
			return 0, err
		}}
		w, store, task, _ := newWorkerFixture(t, adapter, exec)

		if err := w.Run(context.Background(), task.ID); err != nil {
			t.Fatalf("Run() err = %v", err)
		}
		got := mustLoadWorkerTask(t, store, task.ID)
		if got.Status != contract.TaskCompleted {
			t.Errorf("Status = %s, want completed", got.Status)
		}
		if !reflect.DeepEqual(got.Summary, wantSummary) {
			t.Errorf("Summary = %#v, want %#v", got.Summary, wantSummary)
		}
	})

	t.Run("nil summary keeps empty map and completed", func(t *testing.T) {
		adapter := &fakeAdapter{parseFn: func(output string) map[string]any { return nil }}
		exec := &fakeExecutor{}
		w, store, task, _ := newWorkerFixture(t, adapter, exec)

		if err := w.Run(context.Background(), task.ID); err != nil {
			t.Fatalf("Run() err = %v", err)
		}
		got := mustLoadWorkerTask(t, store, task.ID)
		if got.Status != contract.TaskCompleted {
			t.Errorf("Status = %s, want completed", got.Status)
		}
		if got.Summary == nil || len(got.Summary) != 0 {
			t.Errorf("Summary = %#v, want empty non-nil map", got.Summary)
		}
	})

	t.Run("parse only receives tool output segment", func(t *testing.T) {
		adapter := &fakeAdapter{
			preRunFn: func(ctx context.Context, exec Executor, task *Task, log io.Writer) error {
				_, err := io.WriteString(log, "PRERUN-MARKER\n")
				return err
			},
			parseFn: func(output string) map[string]any { return nil },
		}
		exec := &fakeExecutor{executeFn: func(ctx context.Context, command []string, cwd string, env []string, stdout, stderr io.Writer) (int, error) {
			_, err := io.WriteString(stdout, "TOOL-MARKER\n")
			return 0, err
		}}
		w, store, task, _ := newWorkerFixture(t, adapter, exec)

		if err := w.Run(context.Background(), task.ID); err != nil {
			t.Fatalf("Run() err = %v", err)
		}
		inputs := adapter.parseInputsCopy()
		if len(inputs) != 1 {
			t.Fatalf("ParseSummary called %d times, want 1", len(inputs))
		}
		if inputs[0] != "TOOL-MARKER\n" {
			t.Errorf("ParseSummary input = %q, want only tool output %q", inputs[0], "TOOL-MARKER\n")
		}
		if strings.Contains(inputs[0], "===== aisuan task =====") || strings.Contains(inputs[0], "任务 ID:") || strings.Contains(inputs[0], "PRERUN-MARKER") {
			t.Errorf("ParseSummary input %q contains header/preRun content", inputs[0])
		}
		if got := mustLoadWorkerTask(t, store, task.ID); got.Status != contract.TaskCompleted {
			t.Errorf("Status = %s, want completed", got.Status)
		}
	})

	t.Run("parse panic does not change terminal state", func(t *testing.T) {
		adapter := &fakeAdapter{parseFn: func(output string) map[string]any { panic("坏摘要") }}
		exec := &fakeExecutor{executeFn: func(ctx context.Context, command []string, cwd string, env []string, stdout, stderr io.Writer) (int, error) {
			_, err := io.WriteString(stdout, "some output\n")
			return 0, err
		}}
		w, store, task, _ := newWorkerFixture(t, adapter, exec)

		if err := w.Run(context.Background(), task.ID); err != nil {
			t.Fatalf("Run() err = %v, want nil after recovered parse panic", err)
		}
		got := mustLoadWorkerTask(t, store, task.ID)
		if got.Status != contract.TaskCompleted {
			t.Errorf("Status = %s, want completed", got.Status)
		}
		if got.Summary == nil || len(got.Summary) != 0 {
			t.Errorf("Summary = %#v, want empty non-nil map", got.Summary)
		}
	})

	t.Run("summary parsed on non-zero exit", func(t *testing.T) {
		wantSummary := map[string]any{"result": "fail"}
		adapter := &fakeAdapter{parseFn: func(output string) map[string]any { return wantSummary }}
		exec := &fakeExecutor{executeFn: func(ctx context.Context, command []string, cwd string, env []string, stdout, stderr io.Writer) (int, error) {
			_, err := io.WriteString(stdout, "FAIL\n")
			return 2, err
		}}
		w, store, task, _ := newWorkerFixture(t, adapter, exec)

		if err := w.Run(context.Background(), task.ID); err != nil {
			t.Fatalf("Run() err = %v", err)
		}
		got := mustLoadWorkerTask(t, store, task.ID)
		if got.Status != contract.TaskFailed {
			t.Errorf("Status = %s, want failed", got.Status)
		}
		if got.ExitCode == nil || *got.ExitCode != 2 {
			t.Errorf("ExitCode = %v, want 2", got.ExitCode)
		}
		if !reflect.DeepEqual(got.Summary, wantSummary) {
			t.Errorf("Summary = %#v, want %#v", got.Summary, wantSummary)
		}
	})
}

func TestWorkerTerminalStateProtection(t *testing.T) {
	adapter := &fakeAdapter{}
	cancelTime := testWorkerNow.Add(-time.Minute)
	var store *Store
	exec := &fakeExecutor{executeFn: func(ctx context.Context, command []string, cwd string, env []string, stdout, stderr io.Writer) (int, error) {
		if _, err := io.WriteString(stdout, "工具输出\n"); err != nil {
			return -1, err
		}
		// 模拟用户取消：在 worker 写入终态之前把状态改为 canceled。
		if err := store.WithLock(func() error {
			cur, err := store.Load(workerTestID)
			if err != nil {
				return err
			}
			cur.Status = contract.TaskCanceled
			cur.FinishedAt = &cancelTime
			return store.Save(cur)
		}); err != nil {
			return -1, err
		}
		return 0, nil
	}}
	w, s, task, logPath := newWorkerFixture(t, adapter, exec)
	store = s

	if err := w.Run(context.Background(), task.ID); err != nil {
		t.Fatalf("Run() err = %v", err)
	}
	got := mustLoadWorkerTask(t, store, task.ID)
	if got.Status != contract.TaskCanceled {
		t.Errorf("Status = %s, want canceled (worker must not overwrite cancel)", got.Status)
	}
	if got.FinishedAt == nil || !got.FinishedAt.Equal(cancelTime) {
		t.Errorf("FinishedAt = %v, want canceled time %v", got.FinishedAt, cancelTime)
	}
	if got.ExitCode != nil {
		t.Errorf("ExitCode = %v, want nil preserved from cancel", got.ExitCode)
	}
	if got.Error != "" {
		t.Errorf("Error = %q, want empty preserved from cancel", got.Error)
	}
	log := readWorkerLog(t, logPath)
	if !strings.Contains(log, "===== aisuan task =====") || !strings.Contains(log, "工具输出") {
		t.Errorf("run.log = %q, want header and tool output written", log)
	}
}

func TestWorkerAlreadyTerminalTaskIsUntouched(t *testing.T) {
	t.Run("existing log not modified", func(t *testing.T) {
		adapter := &fakeAdapter{}
		exec := &fakeExecutor{}
		w, store, task, logPath := newWorkerFixture(t, adapter, exec)
		finished := testWorkerNow.Add(-time.Hour)
		task.Status = contract.TaskCanceled
		task.FinishedAt = &finished
		task.Error = "已取消"
		task.Summary = map[string]any{"keep": true}
		if err := store.Save(task); err != nil {
			t.Fatalf("Save() err = %v", err)
		}
		if err := store.EnsureEvidence(task.ID); err != nil {
			t.Fatalf("EnsureEvidence() err = %v", err)
		}
		if err := store.AppendLog(task.ID, []byte("已有日志\n")); err != nil {
			t.Fatalf("AppendLog() err = %v", err)
		}

		if err := w.Run(context.Background(), task.ID); err != nil {
			t.Fatalf("Run() err = %v, want nil for terminal task", err)
		}
		if calls := exec.calls(); len(calls) != 0 {
			t.Errorf("Execute called %d times, want 0", len(calls))
		}
		if pre := adapter.preRunCallsCopy(); len(pre) != 0 {
			t.Errorf("PreRun called %d times, want 0", len(pre))
		}
		got := mustLoadWorkerTask(t, store, task.ID)
		if got.Status != contract.TaskCanceled {
			t.Errorf("Status = %s, want canceled", got.Status)
		}
		if got.FinishedAt == nil || !got.FinishedAt.Equal(finished) {
			t.Errorf("FinishedAt = %v, want %v", got.FinishedAt, finished)
		}
		if got.Error != "已取消" {
			t.Errorf("Error = %q, want %q", got.Error, "已取消")
		}
		if !reflect.DeepEqual(got.Summary, map[string]any{"keep": true}) {
			t.Errorf("Summary = %#v, want preserved", got.Summary)
		}
		if log := readWorkerLog(t, logPath); log != "已有日志\n" {
			t.Errorf("run.log = %q, want unchanged", log)
		}
	})

	t.Run("terminal task without evidence creates nothing", func(t *testing.T) {
		adapter := &fakeAdapter{}
		exec := &fakeExecutor{}
		w, store, task, logPath := newWorkerFixture(t, adapter, exec)
		finished := testWorkerNow.Add(-time.Hour)
		task.Status = contract.TaskFailed
		task.FinishedAt = &finished
		if err := store.Save(task); err != nil {
			t.Fatalf("Save() err = %v", err)
		}

		if err := w.Run(context.Background(), task.ID); err != nil {
			t.Fatalf("Run() err = %v, want nil for terminal task", err)
		}
		if _, err := os.Stat(logPath); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("stat(run.log) err = %v, want os.ErrNotExist (worker must not touch terminal task)", err)
		}
		if calls := exec.calls(); len(calls) != 0 {
			t.Errorf("Execute called %d times, want 0", len(calls))
		}
	})
}

func TestWorkerUnknownAdapterReturnsError(t *testing.T) {
	store := NewStore(t.TempDir())
	task := newWorkerTestTask(store)
	task.Type = "unknown"
	if err := store.Save(task); err != nil {
		t.Fatalf("Save() err = %v", err)
	}
	exec := &fakeExecutor{}
	w := NewWorker(store, map[string]Adapter{}, exec)
	w.Now = func() time.Time { return testWorkerNow }

	err := w.Run(context.Background(), task.ID)
	if err == nil {
		t.Fatal("Run() err = nil, want error for missing adapter")
	}
	if !strings.Contains(err.Error(), "unknown") {
		t.Errorf("Run() err = %q, want mention task type %q", err, "unknown")
	}
	if calls := exec.calls(); len(calls) != 0 {
		t.Errorf("Execute called %d times, want 0", len(calls))
	}
	got := mustLoadWorkerTask(t, store, task.ID)
	if got.Status != contract.TaskRunning || got.FinishedAt != nil {
		t.Errorf("task mutated: status=%s finished_at=%v", got.Status, got.FinishedAt)
	}
	if _, statErr := os.Stat(store.LogPath(task.ID)); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("stat(run.log) err = %v, want os.ErrNotExist", statErr)
	}
}

func TestWorkerMissingTaskReturnsError(t *testing.T) {
	store := NewStore(t.TempDir())
	exec := &fakeExecutor{}
	w := NewWorker(store, map[string]Adapter{"fake": &fakeAdapter{}}, exec)
	w.Now = func() time.Time { return testWorkerNow }

	err := w.Run(context.Background(), workerTestID)
	if err == nil {
		t.Fatal("Run() err = nil, want error for missing task")
	}
	if calls := exec.calls(); len(calls) != 0 {
		t.Errorf("Execute called %d times, want 0", len(calls))
	}
}

func TestWorkerStreamsLogInRealTime(t *testing.T) {
	adapter := &fakeAdapter{workDir: ""}
	var logPath string
	var observed string
	var observedErr error
	exec := &fakeExecutor{executeFn: func(ctx context.Context, command []string, cwd string, env []string, stdout, stderr io.Writer) (int, error) {
		if _, err := io.WriteString(stdout, "实时输出第一行\n"); err != nil {
			return -1, err
		}
		// 在 Execute 返回之前读取 run.log，证明输出在工具运行中即可见。
		data, err := os.ReadFile(logPath)
		observed = string(data)
		observedErr = err
		if err != nil {
			return -1, err
		}
		if _, err := io.WriteString(stderr, "实时错误第一行\n"); err != nil {
			return -1, err
		}
		return 0, nil
	}}
	w, store, task, lp := newWorkerFixture(t, adapter, exec)
	logPath = lp

	if err := w.Run(context.Background(), task.ID); err != nil {
		t.Fatalf("Run() err = %v", err)
	}
	if observedErr != nil {
		t.Fatalf("Execute 运行中读取 run.log 失败: %v", observedErr)
	}
	if !strings.Contains(observed, "===== aisuan task =====") {
		t.Errorf("Execute 运行中读到的日志缺少任务头: %q", observed)
	}
	if !strings.Contains(observed, "实时输出第一行") {
		t.Errorf("Execute 运行中读到的日志缺少刚写入的工具输出（未实时 flush）: %q", observed)
	}
	if strings.Contains(observed, "实时错误第一行") {
		t.Errorf("Execute 运行中读到的日志提前包含尚未写入的 stderr: %q", observed)
	}
	final := readWorkerLog(t, logPath)
	if !strings.Contains(final, "实时输出第一行") || !strings.Contains(final, "实时错误第一行") {
		t.Errorf("最终 run.log = %q, want both stdout and stderr lines", final)
	}
	if got := mustLoadWorkerTask(t, store, task.ID); got.Status != contract.TaskCompleted {
		t.Errorf("Status = %s, want completed", got.Status)
	}
}

func TestWorkerStreamCloserReceivesNormalFlag(t *testing.T) {
	tests := []struct {
		name       string
		params     Params
		exitCode   int
		execErr    error
		waitCancel bool
		wantNormal bool
		wantStatus contract.TaskStatus
	}{
		{
			name:       "normal completion closes true",
			exitCode:   0,
			wantNormal: true,
			wantStatus: contract.TaskCompleted,
		},
		{
			name:       "non-zero exit closes false",
			exitCode:   2,
			wantNormal: false,
			wantStatus: contract.TaskFailed,
		},
		{
			name:       "executor error closes false",
			exitCode:   -1,
			execErr:    errors.New("启动失败"),
			wantNormal: false,
			wantStatus: contract.TaskFailed,
		},
		{
			name:       "timeout closes false",
			params:     Params{"timeout_min": 0.001},
			exitCode:   -1,
			waitCancel: true,
			wantNormal: false,
			wantStatus: contract.TaskTimeout,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spy := &workerStreamSpy{}
			adapter := &fakeAdapter{wrapFn: func(dst io.Writer) io.Writer {
				spy.setDst(dst)
				return spy
			}}
			exec := &fakeExecutor{executeFn: func(ctx context.Context, command []string, cwd string, env []string, stdout, stderr io.Writer) (int, error) {
				if _, err := io.WriteString(stdout, "工具输出\n"); err != nil {
					return -1, err
				}
				if tt.waitCancel {
					select {
					case <-ctx.Done():
						return -1, ctx.Err()
					case <-time.After(2 * time.Second):
						return -1, errors.New("Execute 未收到超时信号")
					}
				}
				return tt.exitCode, tt.execErr
			}}
			w, store, task, logPath := newWorkerFixture(t, adapter, exec)
			if tt.params != nil {
				task.Params = tt.params
				if err := store.Save(task); err != nil {
					t.Fatalf("Save() err = %v", err)
				}
			}

			if err := w.Run(context.Background(), task.ID); err != nil {
				t.Fatalf("Run() err = %v", err)
			}
			closes := spy.closes()
			if len(closes) != 1 {
				t.Fatalf("Close called %d times, want 1", len(closes))
			}
			if closes[0] != tt.wantNormal {
				t.Errorf("Close(normal) normal = %v, want %v", closes[0], tt.wantNormal)
			}
			if spy.writeCount() == 0 {
				t.Errorf("wrapped stdout Write not called")
			}
			if got := mustLoadWorkerTask(t, store, task.ID); got.Status != tt.wantStatus {
				t.Errorf("Status = %s, want %s", got.Status, tt.wantStatus)
			}
			if log := readWorkerLog(t, logPath); !strings.Contains(log, "工具输出") {
				t.Errorf("run.log = %q, want wrapped stdout forwarded to log", log)
			}
		})
	}
}

func TestWorkerTimeoutWithRealExecutor(t *testing.T) {
	adapter := &fakeAdapter{workDir: ""}
	w, store, task, _ := newWorkerFixture(t, adapter, NewExecutor())
	task.Command = []string{"sh", "-c", "sleep 5 & wait"}
	if err := store.Save(task); err != nil {
		t.Fatalf("Save() err = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	start := time.Now()
	if err := w.Run(ctx, task.ID); err != nil {
		t.Fatalf("Run() err = %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("Run() took %s, want < 2s after timeout", elapsed)
	}
	got := mustLoadWorkerTask(t, store, task.ID)
	if got.Status != contract.TaskTimeout {
		t.Errorf("Status = %s, want timeout", got.Status)
	}
	if !strings.Contains(got.Error, "超时") {
		t.Errorf("Error = %q, want containing %q", got.Error, "超时")
	}
}
