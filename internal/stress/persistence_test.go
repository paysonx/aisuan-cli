package stress

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
)

type execRecord struct {
	command []string
	cwd     string
	env     []string
}

type scriptedResponse struct {
	stdout   string
	exitCode int
	err      error
}

// scriptedExecutor 按调用顺序返回预设结果，并记录命令、cwd 与 env。
type scriptedExecutor struct {
	calls     []execRecord
	responses []scriptedResponse
	next      int
}

func (e *scriptedExecutor) Run(ctx context.Context, command []string, cwd string, env []string) (string, int, error) {
	e.calls = append(e.calls, execRecord{
		command: append([]string(nil), command...),
		cwd:     cwd,
		env:     env,
	})
	if e.next >= len(e.responses) {
		return "", -1, fmt.Errorf("未预期的命令: %v", command)
	}
	resp := e.responses[e.next]
	e.next++
	return resp.stdout, resp.exitCode, resp.err
}

func (e *scriptedExecutor) Execute(ctx context.Context, command []string, cwd string, env []string, stdout, stderr io.Writer) (int, error) {
	return -1, errors.New("Execute 不应被调用")
}

func TestEnablePersistenceWithoutGPUIds(t *testing.T) {
	exec := &scriptedExecutor{responses: []scriptedResponse{
		{stdout: "Persistence mode is now enabled\n", exitCode: 0},
		{stdout: "Enabled\nEnabled\n", exitCode: 0},
	}}
	var log bytes.Buffer

	if err := EnablePersistence(context.Background(), exec, nil, &log); err != nil {
		t.Fatalf("EnablePersistence() error = %v", err)
	}

	wantCalls := [][]string{
		{"nvidia-smi", "-pm", "1"},
		{"nvidia-smi", "--query-gpu=persistence_mode", "--format=csv,noheader"},
	}
	if len(exec.calls) != len(wantCalls) {
		t.Fatalf("Run 调用次数 = %d, want %d", len(exec.calls), len(wantCalls))
	}
	for i, want := range wantCalls {
		if !reflect.DeepEqual(exec.calls[i].command, want) {
			t.Errorf("调用 %d 命令 = %v, want %v", i, exec.calls[i].command, want)
		}
		if exec.calls[i].cwd != "" {
			t.Errorf("调用 %d cwd = %q, want empty", i, exec.calls[i].cwd)
		}
		if exec.calls[i].env != nil {
			t.Errorf("调用 %d env = %v, want nil", i, exec.calls[i].env)
		}
	}

	wantLog := "$ nvidia-smi -pm 1\n" +
		"Persistence mode is now enabled\n" +
		"退出码: 0\n" +
		"$ nvidia-smi --query-gpu=persistence_mode --format=csv,noheader\n" +
		"Enabled\nEnabled\n" +
		"退出码: 0\n"
	if got := log.String(); got != wantLog {
		t.Errorf("日志内容 = %q, want %q", got, wantLog)
	}
}

func TestEnablePersistenceWithGPUIds(t *testing.T) {
	exec := &scriptedExecutor{responses: []scriptedResponse{
		{stdout: "Enabled\n", exitCode: 0},
		{stdout: "Enabled\n", exitCode: 0},
	}}
	var log bytes.Buffer

	if err := EnablePersistence(context.Background(), exec, []int{0, 1}, &log); err != nil {
		t.Fatalf("EnablePersistence() error = %v", err)
	}

	wantCalls := [][]string{
		{"nvidia-smi", "-i", "0,1", "-pm", "1"},
		{"nvidia-smi", "-i", "0,1", "--query-gpu=persistence_mode", "--format=csv,noheader"},
	}
	if len(exec.calls) != len(wantCalls) {
		t.Fatalf("Run 调用次数 = %d, want %d", len(exec.calls), len(wantCalls))
	}
	for i, want := range wantCalls {
		if !reflect.DeepEqual(exec.calls[i].command, want) {
			t.Errorf("调用 %d 命令 = %v, want %v", i, exec.calls[i].command, want)
		}
	}
	if !strings.Contains(log.String(), "$ nvidia-smi -i 0,1 -pm 1\n") {
		t.Errorf("日志未包含带 -i 的开启命令: %q", log.String())
	}
}

func TestEnablePersistenceVerificationCaseInsensitive(t *testing.T) {
	exec := &scriptedExecutor{responses: []scriptedResponse{
		{stdout: "done\n", exitCode: 0},
		{stdout: "enabled\nENABLED\n", exitCode: 0},
	}}
	var log bytes.Buffer
	if err := EnablePersistence(context.Background(), exec, nil, &log); err != nil {
		t.Fatalf("EnablePersistence() error = %v, want nil for case-insensitive Enabled", err)
	}
}

func TestEnablePersistenceVerificationDisabled(t *testing.T) {
	exec := &scriptedExecutor{responses: []scriptedResponse{
		{stdout: "Enabled\n", exitCode: 0},
		{stdout: "Enabled\nDisabled\n", exitCode: 0},
	}}
	var log bytes.Buffer

	err := EnablePersistence(context.Background(), exec, nil, &log)
	if err == nil {
		t.Fatalf("EnablePersistence() error = nil, want error for Disabled")
	}
	if !strings.Contains(err.Error(), "Disabled") {
		t.Errorf("error %q 未包含 Disabled", err.Error())
	}
	wantLogPart := "$ nvidia-smi --query-gpu=persistence_mode --format=csv,noheader\nEnabled\nDisabled\n退出码: 0\n"
	if !strings.Contains(log.String(), wantLogPart) {
		t.Errorf("日志未包含验证命令/输出/退出码: %q", log.String())
	}
}

func TestEnablePersistenceVerificationEmpty(t *testing.T) {
	for _, out := range []string{"", "\n \n"} {
		exec := &scriptedExecutor{responses: []scriptedResponse{
			{stdout: "Enabled\n", exitCode: 0},
			{stdout: out, exitCode: 0},
		}}
		var log bytes.Buffer
		if err := EnablePersistence(context.Background(), exec, nil, &log); err == nil {
			t.Errorf("EnablePersistence(output=%q) error = nil, want error for empty verification output", out)
		}
	}
}

func TestEnablePersistenceEnableCommandExitNonZero(t *testing.T) {
	exec := &scriptedExecutor{responses: []scriptedResponse{
		{stdout: "Failed to set persistence mode\n", exitCode: 1},
	}}
	var log bytes.Buffer

	err := EnablePersistence(context.Background(), exec, nil, &log)
	if err == nil {
		t.Fatalf("EnablePersistence() error = nil, want error for exit 1")
	}
	if !strings.Contains(err.Error(), "1") || !strings.Contains(err.Error(), "Failed to set persistence mode") {
		t.Errorf("error %q 未包含退出码与输出", err.Error())
	}
	if len(exec.calls) != 1 {
		t.Errorf("Run 调用次数 = %d, want 1 (验证不应继续)", len(exec.calls))
	}
	wantLogPart := "$ nvidia-smi -pm 1\nFailed to set persistence mode\n退出码: 1\n"
	if !strings.Contains(log.String(), wantLogPart) {
		t.Errorf("日志未包含失败命令/输出/退出码: %q", log.String())
	}
}

func TestEnablePersistenceEnableCommandRunError(t *testing.T) {
	exec := &scriptedExecutor{responses: []scriptedResponse{
		{stdout: "No devices were found", exitCode: -1, err: errors.New("boom")},
	}}
	var log bytes.Buffer

	err := EnablePersistence(context.Background(), exec, nil, &log)
	if err == nil {
		t.Fatalf("EnablePersistence() error = nil, want error for Run error")
	}
	if !strings.Contains(err.Error(), "No devices were found") || !strings.Contains(err.Error(), "-1") {
		t.Errorf("error %q 未包含输出与退出码", err.Error())
	}
	if len(exec.calls) != 1 {
		t.Errorf("Run 调用次数 = %d, want 1", len(exec.calls))
	}
	wantLogPart := "$ nvidia-smi -pm 1\nNo devices were found\n退出码: -1\n"
	if !strings.Contains(log.String(), wantLogPart) {
		t.Errorf("日志未包含失败命令/输出/退出码: %q", log.String())
	}
}

func TestEnablePersistenceVerificationCommandFailure(t *testing.T) {
	exec := &scriptedExecutor{responses: []scriptedResponse{
		{stdout: "Enabled\n", exitCode: 0},
		{stdout: "NVIDIA-SMI has failed\n", exitCode: 9},
	}}
	var log bytes.Buffer

	err := EnablePersistence(context.Background(), exec, nil, &log)
	if err == nil {
		t.Fatalf("EnablePersistence() error = nil, want error for verification failure")
	}
	if !strings.Contains(err.Error(), "9") || !strings.Contains(err.Error(), "NVIDIA-SMI has failed") {
		t.Errorf("error %q 未包含退出码与输出", err.Error())
	}
	wantLogPart := "$ nvidia-smi --query-gpu=persistence_mode --format=csv,noheader\nNVIDIA-SMI has failed\n退出码: 9\n"
	if !strings.Contains(log.String(), wantLogPart) {
		t.Errorf("日志未包含失败验证命令/输出/退出码: %q", log.String())
	}
}

// failingLogWriter 在第 failAt 次 Write 时失败（从 1 开始；0 表示首次写入即失败）。
type failingLogWriter struct {
	err    error
	failAt int
	calls  int
}

func (w *failingLogWriter) Write(p []byte) (int, error) {
	w.calls++
	if w.failAt == 0 || w.calls >= w.failAt {
		return 0, w.err
	}
	return len(p), nil
}

func TestEnablePersistenceLogWriteError(t *testing.T) {
	writeErr := errors.New("disk full")
	exec := &scriptedExecutor{responses: []scriptedResponse{
		{stdout: "Enabled\n", exitCode: 0},
		{stdout: "Enabled\n", exitCode: 0},
	}}
	log := &failingLogWriter{err: writeErr}

	err := EnablePersistence(context.Background(), exec, nil, log)
	if err == nil {
		t.Fatalf("EnablePersistence() error = nil, want log write error")
	}
	if !errors.Is(err, writeErr) {
		t.Errorf("error %q 未保留日志写入错误 %v", err.Error(), writeErr)
	}
	if !strings.Contains(err.Error(), "写入持久模式日志失败") {
		t.Errorf("error %q 未包含中文日志写入失败信息", err.Error())
	}
	if len(exec.calls) != 1 {
		t.Errorf("Run 调用次数 = %d, want 1", len(exec.calls))
	}
}

func TestEnablePersistenceLogWriteErrorDuringVerification(t *testing.T) {
	writeErr := errors.New("closed pipe")
	exec := &scriptedExecutor{responses: []scriptedResponse{
		{stdout: "Enabled\n", exitCode: 0},
		{stdout: "Enabled\n", exitCode: 0},
	}}
	// 第一条命令写日志 3 次（命令头、输出、退出码），第 4 次为验证命令命令头。
	log := &failingLogWriter{err: writeErr, failAt: 4}

	err := EnablePersistence(context.Background(), exec, nil, log)
	if err == nil {
		t.Fatalf("EnablePersistence() error = nil, want log write error during verification")
	}
	if !errors.Is(err, writeErr) {
		t.Errorf("error %q 未保留日志写入错误 %v", err.Error(), writeErr)
	}
	if !strings.Contains(err.Error(), "验证 GPU 持久模式失败") || !strings.Contains(err.Error(), "写入持久模式日志失败") {
		t.Errorf("error %q 未包含验证失败与日志写入失败信息", err.Error())
	}
	if len(exec.calls) != 2 {
		t.Errorf("Run 调用次数 = %d, want 2", len(exec.calls))
	}
}

func TestEnablePersistenceLogWriteErrorPreservesRunError(t *testing.T) {
	writeErr := errors.New("disk full")
	runErr := errors.New("boom")
	exec := &scriptedExecutor{responses: []scriptedResponse{
		{stdout: "No devices were found", exitCode: -1, err: runErr},
	}}
	log := &failingLogWriter{err: writeErr}

	err := EnablePersistence(context.Background(), exec, nil, log)
	if err == nil {
		t.Fatalf("EnablePersistence() error = nil, want combined log and run error")
	}
	if !errors.Is(err, writeErr) {
		t.Errorf("error %q 未保留日志写入错误 %v", err.Error(), writeErr)
	}
	if !errors.Is(err, runErr) {
		t.Errorf("error %q 未保留命令执行错误 %v", err.Error(), runErr)
	}
	for _, needle := range []string{"写入持久模式日志失败", "boom", "No devices were found", "退出码 -1"} {
		if !strings.Contains(err.Error(), needle) {
			t.Errorf("error %q 缺少 %q", err.Error(), needle)
		}
	}
}
