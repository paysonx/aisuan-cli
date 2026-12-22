package task

import (
	"context"
	"io"
)

// BuildInput 是适配器构造工具命令时可用的上下文。
type BuildInput struct {
	Tools    map[string]string
	Params   Params
	GPUIds   []int
	Executor Executor
}

// BuildResult 是适配器构造出的实际执行命令与工具信息。
type BuildResult struct {
	Command     []string
	Tool        string
	ToolVersion string
}

// Adapter 定义一个压测工具在任务框架中的接入方式。
type Adapter interface {
	Type() string
	Description() string
	RequiredTools() []string
	Validate(params Params) error
	Build(ctx context.Context, in BuildInput) (BuildResult, error)
	Env(t *Task) []string
	PreRun(ctx context.Context, exec Executor, t *Task, log io.Writer) error
	WorkDir(toolPath string) string
	WrapStdout(dst io.Writer) io.Writer
	ParseSummary(output string) map[string]any
}

// streamCloser 由需要感知工具是否正常结束的输出包装器实现。
type streamCloser interface {
	Close(normal bool) error
}
