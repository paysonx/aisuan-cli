package task

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// syncBuffer 是可并发写入的缓冲区，记录每次 Write 调用，用于验证流式写入。
type syncBuffer struct {
	mu         sync.Mutex
	buf        bytes.Buffer
	writeCalls int
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.writeCalls++
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *syncBuffer) WriteCallCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.writeCalls
}

func TestExecRun(t *testing.T) {
	ex := NewExecutor()

	out, code, err := ex.Run(context.Background(), []string{"sh", "-c", "echo hello; echo err >&2; exit 3"}, "", nil)
	if err != nil {
		t.Fatalf("Run() err = %v, want nil for non-zero exit", err)
	}
	if code != 3 {
		t.Fatalf("Run() exitCode = %d, want 3", code)
	}
	if !strings.Contains(out, "hello") || !strings.Contains(out, "err") {
		t.Fatalf("Run() output = %q, want both hello and err", out)
	}

	out, code, err = ex.Run(context.Background(), []string{"/nonexistent/aisuan-no-such-command"}, "", nil)
	if code != -1 {
		t.Fatalf("Run() missing command exitCode = %d, want -1", code)
	}
	if err == nil {
		t.Fatalf("Run() missing command err = nil, want non-nil (output=%q)", out)
	}
}

func TestExecRunCWDAndEnv(t *testing.T) {
	ex := NewExecutor()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "marker.txt"), []byte("cwd-ok"), 0o644); err != nil {
		t.Fatalf("write marker: %v", err)
	}
	env := append(os.Environ(), "AISUAN_TEST_ENV=env-ok")
	out, code, err := ex.Run(context.Background(), []string{"sh", "-c", `cat marker.txt; printf '|%s' "$AISUAN_TEST_ENV"`}, dir, env)
	if err != nil || code != 0 {
		t.Fatalf("Run() = (%q, %d, %v), want success", out, code, err)
	}
	if out != "cwd-ok|env-ok" {
		t.Fatalf("Run() output = %q, want %q", out, "cwd-ok|env-ok")
	}
}

func TestExecExecuteStreams(t *testing.T) {
	ex := NewExecutor()

	t.Run("streams two lines into shared buffer", func(t *testing.T) {
		out := &syncBuffer{}
		marker := filepath.Join(t.TempDir(), "release")
		// 第一行输出后等待测试放行，确保两行由不同 Write 调用实时写入，
		// 而不是在进程退出时一次性缓冲输出。
		cmd := []string{"sh", "-c", `echo line1; while [ ! -f "$1" ]; do sleep 0.01; done; echo line2`, "sh", marker}

		type result struct {
			code int
			err  error
		}
		done := make(chan result, 1)
		go func() {
			code, err := ex.Execute(context.Background(), cmd, "", nil, out, out)
			done <- result{code: code, err: err}
		}()

		deadline := time.After(2 * time.Second)
		for !strings.Contains(out.String(), "line1") {
			select {
			case r := <-done:
				t.Fatalf("Execute finished before first line was observed: code=%d err=%v output=%q", r.code, r.err, out.String())
			case <-deadline:
				t.Fatalf("timed out waiting for first streamed line; output=%q", out.String())
			case <-time.After(5 * time.Millisecond):
			}
		}
		if strings.Contains(out.String(), "line2") {
			t.Fatalf("line2 visible before stream was released: %q", out.String())
		}
		if err := os.WriteFile(marker, []byte("go"), 0o644); err != nil {
			t.Fatalf("release stream: %v", err)
		}

		select {
		case r := <-done:
			if r.err != nil || r.code != 0 {
				t.Fatalf("Execute() = (%d, %v), want (0, nil)", r.code, r.err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("Execute did not return after stream was released")
		}
		got := out.String()
		if !strings.Contains(got, "line1") || !strings.Contains(got, "line2") {
			t.Fatalf("final output = %q, want both line1 and line2", got)
		}
		if calls := out.WriteCallCount(); calls < 2 {
			t.Fatalf("Write calls = %d, want >= 2 (streamed, not buffered)", calls)
		}
	})

	t.Run("brief command output", func(t *testing.T) {
		out := &syncBuffer{}
		code, err := ex.Execute(context.Background(), []string{"sh", "-c", "echo line1; sleep 0.05; echo line2"}, "", nil, out, out)
		if err != nil || code != 0 {
			t.Fatalf("Execute() = (%d, %v), want (0, nil)", code, err)
		}
		got := out.String()
		if !strings.Contains(got, "line1") || !strings.Contains(got, "line2") {
			t.Fatalf("output = %q, want both line1 and line2", got)
		}
	})

	t.Run("non-zero exit returns code and nil error", func(t *testing.T) {
		code, err := ex.Execute(context.Background(), []string{"sh", "-c", "exit 7"}, "", nil, io.Discard, io.Discard)
		if err != nil {
			t.Fatalf("Execute() err = %v, want nil", err)
		}
		if code != 7 {
			t.Fatalf("Execute() exitCode = %d, want 7", code)
		}
	})

	t.Run("start failure returns -1 and error", func(t *testing.T) {
		code, err := ex.Execute(context.Background(), []string{"/nonexistent/aisuan-no-such-command"}, "", nil, io.Discard, io.Discard)
		if err == nil {
			t.Fatal("Execute() err = nil, want non-nil")
		}
		if code != -1 {
			t.Fatalf("Execute() exitCode = %d, want -1", code)
		}
	})

	t.Run("cwd and env", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "marker.txt"), []byte("cwd-ok"), 0o644); err != nil {
			t.Fatalf("write marker: %v", err)
		}
		env := append(os.Environ(), "AISUAN_TEST_ENV=env-ok")
		out := &syncBuffer{}
		code, err := ex.Execute(context.Background(), []string{"sh", "-c", `cat marker.txt; printf '|%s' "$AISUAN_TEST_ENV"`}, dir, env, out, out)
		if err != nil || code != 0 {
			t.Fatalf("Execute() = (%d, %v), want success", code, err)
		}
		if got, want := out.String(), "cwd-ok|env-ok"; got != want {
			t.Fatalf("output = %q, want %q", got, want)
		}
	})
}

func TestExecExecuteTimeoutKillsGroup(t *testing.T) {
	ex := NewExecutor()

	t.Run("deadline returns context error promptly", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		start := time.Now()
		code, err := ex.Execute(ctx, []string{"sh", "-c", "sleep 5 & wait"}, "", nil, io.Discard, io.Discard)
		elapsed := time.Since(start)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Execute() err = %v, want context.DeadlineExceeded", err)
		}
		if code != -1 {
			t.Fatalf("Execute() exitCode = %d, want -1", code)
		}
		if elapsed >= 2*time.Second {
			t.Fatalf("Execute() took %s, want < 2s", elapsed)
		}
	})

	t.Run("cancel kills shell and background child in process group", func(t *testing.T) {
		dir := t.TempDir()
		shellPIDFile := filepath.Join(dir, "shell.pid")
		childPIDFile := filepath.Join(dir, "child.pid")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		type result struct {
			code int
			err  error
		}
		done := make(chan result, 1)
		go func() {
			cmd := []string{
				"sh", "-c",
				`echo $$ > "$1"; sleep 5 & echo $! > "$2"; wait`,
				"sh", shellPIDFile, childPIDFile,
			}
			code, err := ex.Execute(ctx, cmd, "", nil, io.Discard, io.Discard)
			done <- result{code: code, err: err}
		}()

		shellPID := waitForPIDFile(t, shellPIDFile, 2*time.Second)
		childPID := waitForPIDFile(t, childPIDFile, 2*time.Second)
		if shellPID == childPID {
			t.Fatalf("shell and child share pid %d; test setup did not spawn a background child", shellPID)
		}
		cancel()

		select {
		case r := <-done:
			if !errors.Is(r.err, context.Canceled) {
				t.Fatalf("Execute() err = %v, want context.Canceled", r.err)
			}
			if r.code != -1 {
				t.Fatalf("Execute() exitCode = %d, want -1", r.code)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("Execute did not return within 2s after cancel")
		}

		for _, p := range []struct {
			name string
			pid  int
		}{
			{"shell", shellPID},
			{"background child", childPID},
		} {
			if err := waitForProcessGone(p.pid, 2*time.Second); err != nil {
				t.Fatalf("%s process %d still alive after Execute returned: %v", p.name, p.pid, err)
			}
		}
	})
}

func waitForPIDFile(t *testing.T, path string, timeout time.Duration) int {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		data, err := os.ReadFile(path)
		if err == nil {
			if pid, perr := strconv.Atoi(strings.TrimSpace(string(data))); perr == nil && pid > 0 {
				return pid
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for pid file %s (last read err=%v data=%q)", path, err, data)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// waitForProcessGone 等待 pid 对应进程退出（僵尸进程视为已退出）。
func waitForProcessGone(pid int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		if !processAlive(pid) {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("process still alive")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	if errors.Is(err, syscall.ESRCH) {
		return false
	}
	// Linux /proc/<pid>/stat: "<pid> (<comm>) <state> ..."；僵尸/死亡态视为不再运行。
	stat, readErr := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if readErr != nil {
		return false
	}
	stats := string(stat)
	if idx := strings.LastIndex(stats, ")"); idx >= 0 && idx+2 < len(stats) {
		state := stats[idx+2]
		if state == 'Z' || state == 'X' || state == 'x' {
			return false
		}
	}
	return true
}
