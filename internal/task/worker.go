package task

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"aisuan/internal/contract"
)

// Worker 执行单个任务状态文件所描述的工具命令，并实时写入任务日志。
type Worker struct {
	Store    *Store
	Adapters map[string]Adapter
	Exec     Executor
	Now      func() time.Time
}

// NewWorker 返回使用给定 Store、适配器表与执行器的 Worker。
func NewWorker(store *Store, adapters map[string]Adapter, exec Executor) *Worker {
	return &Worker{Store: store, Adapters: adapters, Exec: exec}
}

func (w *Worker) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

// Run 执行任务 id：写任务头、运行 PreRun、流式执行工具并落盘终态。
// 状态已非 running（例如已被取消）时直接返回 nil；任务终态只会由 running 写入，
// 且写入前在锁内重读状态，避免覆盖并发取消结果。
func (w *Worker) Run(ctx context.Context, id string) error {
	t, err := w.Store.Load(id)
	if err != nil {
		return err
	}
	if t.Status != contract.TaskRunning {
		return nil
	}
	adapter, ok := w.Adapters[t.Type]
	if !ok || adapter == nil {
		return fmt.Errorf("任务 %s 的类型 %q 没有对应的适配器", t.ID, t.Type)
	}

	if err := w.Store.EnsureEvidence(t.ID); err != nil {
		return err
	}
	logPath := w.Store.LogPath(t.ID)
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("打开任务日志 %s 失败: %w", logPath, err)
	}
	defer logFile.Close()

	workDir := adapter.WorkDir(t.Tool)
	if workDir == "" {
		workDir = "-"
	}
	header := fmt.Sprintf("===== aisuan task =====\n任务 ID: %s\n工具: %s - %s\n原始命令: %s\n工作目录: %s\n开始时间: %s\n========================\n",
		t.ID, t.Type, adapter.Description(), strings.Join(t.Command, " "), workDir, t.StartedAt.Format(time.RFC3339))
	if _, err := io.WriteString(logFile, header); err != nil {
		return fmt.Errorf("写入任务日志头失败: %w", err)
	}

	preSize := logSize(logFile)
	if err := adapter.PreRun(ctx, w.Exec, t, logFile); err != nil {
		errMsg := fmt.Sprintf("持久模式失败: %v", err)
		// PreRun 未向日志写入任何内容时，由 worker 补写错误行。
		if logSize(logFile) == preSize {
			_, _ = io.WriteString(logFile, errMsg+"\n")
		}
		return w.finish(t.ID, contract.TaskFailed, nil, errMsg, nil)
	}

	// 记录工具输出起点，摘要解析只读取此偏移之后的内容。
	startOffset := logSize(logFile)

	runCtx := ctx
	if d, ok := workerTimeout(t.Params); ok {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, d)
		defer cancel()
	}

	stdout := adapter.WrapStdout(logFile)
	if stdout == nil {
		stdout = logFile
	}
	env := append(os.Environ(), adapter.Env(t)...)
	exitCode, execErr := w.Exec.Execute(runCtx, t.Command, adapter.WorkDir(t.Tool), env, stdout, logFile)
	if sc, ok := stdout.(streamCloser); ok {
		normal := execErr == nil && exitCode == 0 && runCtx.Err() == nil
		_ = sc.Close(normal)
	}

	status := contract.TaskCompleted
	errMsg := ""
	switch {
	case errors.Is(runCtx.Err(), context.DeadlineExceeded):
		status = contract.TaskTimeout
		errMsg = fmt.Sprintf("任务执行超时: %v", runCtx.Err())
	case execErr != nil:
		status = contract.TaskFailed
		errMsg = fmt.Sprintf("执行工具失败: %v", execErr)
	case exitCode != 0:
		status = contract.TaskFailed
		errMsg = fmt.Sprintf("工具执行失败，退出码 %d", exitCode)
	}

	summary := w.parseSummary(adapter, t.ID, startOffset)
	return w.finish(t.ID, status, &exitCode, errMsg, summary)
}

// workerTimeout 从任务参数中解析 timeout_min（分钟，兼容 int/int64/float64）。
// 非正值、缺失或类型不符时返回 (0, false)。
func workerTimeout(params Params) (time.Duration, bool) {
	if params == nil {
		return 0, false
	}
	raw, ok := params["timeout_min"]
	if !ok {
		return 0, false
	}
	var mins float64
	switch v := raw.(type) {
	case int:
		mins = float64(v)
	case int64:
		mins = float64(v)
	case float64:
		mins = v
	default:
		return 0, false
	}
	if mins <= 0 {
		return 0, false
	}
	return time.Duration(mins * float64(time.Minute)), true
}

func logSize(f *os.File) int64 {
	info, err := f.Stat()
	if err != nil {
		return 0
	}
	return info.Size()
}

// parseSummary 读取 run.log 从工具输出起点到结尾的文本并解析摘要；
// 读取失败或解析 panic 均不影响终态。
func (w *Worker) parseSummary(adapter Adapter, id string, offset int64) map[string]any {
	data, err := os.ReadFile(w.Store.LogPath(id))
	if err != nil {
		return nil
	}
	var snippet string
	if offset >= 0 && offset < int64(len(data)) {
		snippet = string(data[offset:])
	}
	return safeParseSummary(adapter, snippet)
}

func safeParseSummary(adapter Adapter, output string) (summary map[string]any) {
	defer func() {
		_ = recover()
	}()
	return adapter.ParseSummary(output)
}

// finish 在锁内重读任务，仅当状态仍为 running 时写入终态；已被取消等则保持原状态。
func (w *Worker) finish(id string, status contract.TaskStatus, exitCode *int, errMsg string, summary map[string]any) error {
	finished := w.now()
	return w.Store.WithLock(func() error {
		cur, err := w.Store.Load(id)
		if err != nil {
			return err
		}
		if cur.Status != contract.TaskRunning {
			return nil
		}
		if !contract.CanTransition(cur.Status, status) {
			return fmt.Errorf("任务 %s 不能从状态 %s 迁移到 %s", cur.ID, cur.Status, status)
		}
		cur.Status = status
		cur.FinishedAt = &finished
		cur.ExitCode = exitCode
		cur.Error = errMsg
		if len(summary) > 0 {
			cur.Summary = summary
		}
		if cur.Summary == nil {
			cur.Summary = map[string]any{}
		}
		return w.Store.Save(cur)
	})
}
