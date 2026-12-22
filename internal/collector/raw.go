package collector

import (
	"context"
	"sync"
)

// RawCommand 记录一次外部命令执行的原始输出，用于证据包 raw/ 归档。
type RawCommand struct {
	Module   string   `json:"module"`
	Name     string   `json:"name"`
	Args     []string `json:"args"`
	Stdout   string   `json:"stdout"`
	Stderr   string   `json:"stderr"`
	ExitCode int      `json:"exit_code"`
	Err      string   `json:"error,omitempty"`
}

// RawRecorder 线程安全地收集采集期间执行的外部命令及输出。
type RawRecorder struct {
	mu   sync.Mutex
	cmds []RawCommand
}

type rawRecorderKey struct{}
type moduleKey struct{}

// WithRawRecorder 返回附带原始命令记录器的 context。
// 采集器执行的外部命令（run/runCapture）会自动追加到记录器。
func WithRawRecorder(ctx context.Context) (context.Context, *RawRecorder) {
	r := &RawRecorder{}
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, rawRecorderKey{}, r), r
}

// withModule 标记当前采集器模块名，供原始命令记录归档使用。
func withModule(ctx context.Context, module string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, moduleKey{}, module)
}

// moduleFromContext 读取当前模块名。
func moduleFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if m, ok := ctx.Value(moduleKey{}).(string); ok {
		return m
	}
	return ""
}

// recordCommand 在存在 RawRecorder 时记录一次命令执行。
func recordCommand(ctx context.Context, name string, args []string, stdout, stderr string, exitCode int, err error) {
	if ctx == nil {
		return
	}
	r, _ := ctx.Value(rawRecorderKey{}).(*RawRecorder)
	if r == nil {
		return
	}
	cmd := RawCommand{
		Module:   moduleFromContext(ctx),
		Name:     name,
		Args:     append([]string(nil), args...),
		Stdout:   stdout,
		Stderr:   stderr,
		ExitCode: exitCode,
	}
	if err != nil {
		cmd.Err = err.Error()
	}
	r.mu.Lock()
	r.cmds = append(r.cmds, cmd)
	r.mu.Unlock()
}

// Commands 返回已记录命令的副本。
func (r *RawRecorder) Commands() []RawCommand {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]RawCommand, len(r.cmds))
	for i, c := range r.cmds {
		c.Args = append([]string(nil), c.Args...)
		out[i] = c
	}
	return out
}
