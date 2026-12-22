package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"aisuan/internal/contract"
	"aisuan/internal/task"
)

type fakeStressCanceler struct {
	mu    sync.Mutex
	calls []string
	err   error
}

func (f *fakeStressCanceler) Cancel(ctx context.Context, id string) (*task.Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, id)
	if f.err != nil {
		return nil, f.err
	}
	return &task.Task{ID: id, Status: contract.TaskCanceled}, nil
}

func (f *fakeStressCanceler) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func TestParseTempReadings(t *testing.T) {
	t.Run("normal", func(t *testing.T) {
		readings, err := parseTempReadings("35, 123.4\r\n40, 130.0\n\n")
		if err != nil {
			t.Fatalf("parseTempReadings error = %v", err)
		}
		if len(readings) != 2 {
			t.Fatalf("readings len = %d, want 2", len(readings))
		}
		if readings[0].GPU != 0 || !readings[0].TempValid || readings[0].TempC != 35 || readings[0].TempRaw != "35" || readings[0].PowerRaw != "123.4" {
			t.Errorf("readings[0] = %+v", readings[0])
		}
		if readings[1].GPU != 1 || !readings[1].TempValid || readings[1].TempC != 40 || readings[1].PowerRaw != "130.0" {
			t.Errorf("readings[1] = %+v", readings[1])
		}
	})
	t.Run("na_temp_and_power", func(t *testing.T) {
		readings, err := parseTempReadings("[N/A], [N/A]\n50, 200\n")
		if err != nil {
			t.Fatalf("parseTempReadings error = %v", err)
		}
		if len(readings) != 2 {
			t.Fatalf("readings len = %d, want 2", len(readings))
		}
		if readings[0].TempValid || readings[0].TempRaw != "[N/A]" || readings[0].PowerRaw != "[N/A]" {
			t.Errorf("readings[0] = %+v", readings[0])
		}
		if !readings[1].TempValid || readings[1].TempC != 50 {
			t.Errorf("readings[1] = %+v", readings[1])
		}
	})
	t.Run("empty", func(t *testing.T) {
		if _, err := parseTempReadings(" \n\n"); err == nil || !strings.Contains(err.Error(), "无输出") {
			t.Fatalf("error = %v, want 无输出", err)
		}
	})
	t.Run("malformed", func(t *testing.T) {
		for _, in := range []string{"35\n", "35, 20, extra\n"} {
			if _, err := parseTempReadings(in); err == nil || !strings.Contains(err.Error(), "无法解析") {
				t.Errorf("parseTempReadings(%q) error = %v, want 无法解析", in, err)
			}
		}
	})
}

func TestExtractNVRNXids(t *testing.T) {
	dmesg := strings.Join([]string{
		"[   10.000000] NVRM: loading NVIDIA UNIX Open Kernel Module 580.65.06",
		"[   11.000000] NVRM: Xid (PCI:0000:3b:00): 79, pid=1234, name=gpu_burn",
		"[   12.000000] some other Xid text without driver prefix",
		"[   13.000000] NVRM: Xid (PCI:0000:3b:00): 13, pid=5678",
		"[   14.000000] nvidia: Xid ignored",
		"",
	}, "\n")
	got := extractNVRNXids(dmesg)
	want := []string{
		"[   11.000000] NVRM: Xid (PCI:0000:3b:00): 79, pid=1234, name=gpu_burn",
		"[   13.000000] NVRM: Xid (PCI:0000:3b:00): 13, pid=5678",
	}
	if len(got) != len(want) {
		t.Fatalf("extractNVRNXids = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	if got := extractNVRNXids(""); len(got) != 0 {
		t.Errorf("空输入应无结果，got %#v", got)
	}
}

func TestWriteXidReport(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(dir, "xid-task-a.txt")
	dmesg := "[ 1.0] NVRM: Xid (PCI:0000:01:00): 79, pid=42\n[ 2.0] NVRM: Xid (PCI:0000:01:00): 13, pid=43\n"
	if err := writeXidReport(path, "task-a", contract.TaskCompleted, dmesg, nil, now); err != nil {
		t.Fatalf("writeXidReport error = %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read xid report: %v", err)
	}
	text := string(data)
	for _, want := range []string{"task-a", "任务状态: completed", "采集时间: 2026-12-22T12:00:00Z", "NVRM Xid 条数: 2", "Xid (PCI:0000:01:00): 79", "Xid (PCI:0000:01:00): 13"} {
		if !strings.Contains(text, want) {
			t.Errorf("xid 文件缺少 %q:\n%s", want, text)
		}
	}

	pathErr := filepath.Join(dir, "xid-task-b.txt")
	if err := writeXidReport(pathErr, "task-b", contract.TaskCanceled, "", errors.New("dmesg: operation not permitted"), now); err != nil {
		t.Fatalf("writeXidReport error = %v", err)
	}
	data, _ = os.ReadFile(pathErr)
	text = string(data)
	for _, want := range []string{"NVRM Xid 条数: 0", "未发现 NVRM Xid", "dmesg 采集失败: dmesg: operation not permitted"} {
		if !strings.Contains(text, want) {
			t.Errorf("失败 xid 文件缺少 %q:\n%s", want, text)
		}
	}
}

func TestDefaultTempSamplerCommand(t *testing.T) {
	var got [][]string
	exec := &cliFakeExecutor{runFn: func(ctx context.Context, command []string, cwd string, env []string) (string, int, error) {
		got = append(got, append([]string(nil), command...))
		return "", 0, nil
	}}
	sampler := defaultTempSampler(exec, "/opt/nvidia-smi")
	if _, err := sampler(context.Background()); err != nil {
		t.Fatalf("sampler error = %v", err)
	}
	want := []string{"/opt/nvidia-smi", "--query-gpu=temperature.gpu,power.draw", "--format=csv,noheader,nounits"}
	if len(got) != 1 || strings.Join(got[0], "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("command = %#v, want %#v", got, want)
	}

	failExec := &cliFakeExecutor{runFn: func(ctx context.Context, command []string, cwd string, env []string) (string, int, error) {
		return "boom", 2, nil
	}}
	if _, err := defaultTempSampler(failExec, "nvidia-smi")(context.Background()); err == nil || !strings.Contains(err.Error(), "退出码 2") {
		t.Fatalf("nonzero exit error = %v, want 退出码 2", err)
	}
}

func TestStressMonitorCSVAndGuard(t *testing.T) {
	dir := t.TempDir()
	canceler := &fakeStressCanceler{}
	outputs := []string{
		"84.9, 300.5\n80, 250.0\n",
		"85, 299.0\n80, 250\n",
		"86, 310.0\n70, 200\n",
		"87, 320.0\n",
	}
	var mu sync.Mutex
	idx := 0
	sampler := func(ctx context.Context) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		out := outputs[idx]
		idx++
		return out, nil
	}
	ticks := make(chan time.Time, 8)
	sampled := make(chan struct{}, 8)
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	m, err := startStressMonitor(context.Background(), dir, "task-abc", contract.TempGuard{MaxCelsius: 85, SampleSec: 2}, monitorDeps{
		Sampler:  sampler,
		Now:      func() time.Time { return now },
		Ticks:    ticks,
		Canceler: canceler,
		OnSample: func() { sampled <- struct{}{} },
	})
	if err != nil {
		t.Fatalf("startStressMonitor error = %v", err)
	}
	wantCalls := []int{0, 0, 1, 1}
	for i, want := range wantCalls {
		ticks <- now
		select {
		case <-sampled:
		case <-time.After(2 * time.Second):
			t.Fatalf("第 %d 次采样超时", i+1)
		}
		if got := canceler.count(); got != want {
			t.Fatalf("第 %d 次采样后取消次数 = %d, want %d", i+1, got, want)
		}
	}
	m.Stop()
	if canceler.count() != 1 {
		t.Fatalf("总取消次数 = %d, want 1", canceler.count())
	}
	canceler.mu.Lock()
	callID := ""
	if len(canceler.calls) > 0 {
		callID = canceler.calls[0]
	}
	canceler.mu.Unlock()
	if callID != "task-abc" {
		t.Errorf("取消任务 ID = %q, want task-abc", callID)
	}
	data, err := os.ReadFile(filepath.Join(dir, "stress", "temp-task-abc.csv"))
	if err != nil {
		t.Fatalf("read csv: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if lines[0] != "timestamp,gpu,temp_c,power_w" {
		t.Errorf("CSV 表头 = %q", lines[0])
	}
	if len(lines) != 1+2+2+2+1 {
		t.Fatalf("CSV 行数 = %d, want 8:\n%s", len(lines), data)
	}
	for _, want := range []string{
		"2026-12-22T12:00:00Z,0,84.9,300.5",
		"2026-12-22T12:00:00Z,1,80,250.0",
		"2026-12-22T12:00:00Z,0,85,299.0",
		"2026-12-22T12:00:00Z,0,86,310.0",
		"2026-12-22T12:00:00Z,0,87,320.0",
	} {
		if !strings.Contains(string(data), want) {
			t.Errorf("CSV 缺少 %q:\n%s", want, data)
		}
	}
}

func TestStressMonitorSamplerErrorDoesNotCancel(t *testing.T) {
	dir := t.TempDir()
	canceler := &fakeStressCanceler{}
	ticks := make(chan time.Time, 2)
	sampled := make(chan struct{}, 2)
	m, err := startStressMonitor(context.Background(), dir, "task-err", contract.TempGuard{MaxCelsius: 85, SampleSec: 1}, monitorDeps{
		Sampler:  func(ctx context.Context) (string, error) { return "", errors.New("nvidia-smi 不可用") },
		Now:      func() time.Time { return time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC) },
		Ticks:    ticks,
		Canceler: canceler,
		OnSample: func() { sampled <- struct{}{} },
	})
	if err != nil {
		t.Fatalf("startStressMonitor error = %v", err)
	}
	ticks <- time.Now()
	select {
	case <-sampled:
	case <-time.After(2 * time.Second):
		t.Fatal("采样超时")
	}
	m.Stop()
	if canceler.count() != 0 {
		t.Fatalf("采样失败不应触发取消，调用 = %d", canceler.count())
	}
	data, err := os.ReadFile(filepath.Join(dir, "stress", "temp-task-err.csv"))
	if err != nil {
		t.Fatalf("read csv: %v", err)
	}
	if strings.TrimSpace(string(data)) != "timestamp,gpu,temp_c,power_w" {
		t.Errorf("采样失败时 CSV 应只有表头:\n%s", data)
	}
}
