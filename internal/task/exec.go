package task

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"syscall"
)

// Executor 抽象压测工具进程的执行，测试可注入假实现。
type Executor interface {
	// Run 以合并输出语义执行命令，返回合并后的输出与退出码。
	// 进程启动失败时 exitCode 为 -1 且 err 非 nil；非零退出返回 (exitCode, nil)。
	Run(ctx context.Context, command []string, cwd string, env []string) (stdout string, exitCode int, err error)
	// Execute 以流式方式执行命令，stdout/stderr 实时写入给定 writer。
	// 非零退出返回 (exitCode, nil)；启动失败返回 (-1, err)；
	// ctx 取消/超时会终止整个进程组并返回 (-1, ctx.Err())。
	Execute(ctx context.Context, command []string, cwd string, env []string, stdout, stderr io.Writer) (exitCode int, err error)
}

// ExecExecutor 是基于 os/exec 的真实进程执行器。
type ExecExecutor struct{}

// NewExecutor 返回使用 os/exec 的 Executor。
func NewExecutor() Executor {
	return &ExecExecutor{}
}

// Run 使用 CombinedOutput 语义返回 stdout+stderr 合并输出与退出码。
func (ExecExecutor) Run(ctx context.Context, command []string, cwd string, env []string) (string, int, error) {
	if len(command) == 0 {
		return "", -1, errors.New("命令不能为空")
	}
	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	cmd.Dir = cwd
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return string(out), -1, ctxErr
	}
	if err == nil {
		return string(out), 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return string(out), exitErr.ExitCode(), nil
	}
	return string(out), -1, fmt.Errorf("执行命令 %s 失败: %w", command[0], err)
}

// Execute 以流式方式执行命令；ctx 取消/超时时杀掉整个进程组。
func (ExecExecutor) Execute(ctx context.Context, command []string, cwd string, env []string, stdout, stderr io.Writer) (int, error) {
	if len(command) == 0 {
		return -1, errors.New("命令不能为空")
	}
	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	cmd.Dir = cwd
	cmd.Env = env
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	// 独立进程组，便于 ctx 取消/超时时连同子进程一起终止。
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return -1, fmt.Errorf("启动命令 %s 失败: %w", command[0], err)
	}
	pid := cmd.Process.Pid
	done := make(chan struct{})
	killDone := make(chan struct{})
	go func() {
		defer close(killDone)
		select {
		case <-ctx.Done():
			_ = syscall.Kill(-pid, syscall.SIGKILL)
		case <-done:
		}
	}()
	err := cmd.Wait()
	close(done)
	<-killDone
	// CommandContext 默认只杀主进程；若 Wait 与 ctx.Done 竞争导致上面的 goroutine
	// 未执行 group kill，这里同步再杀一次进程组，确保后台子进程不会残留。
	if ctxErr := ctx.Err(); ctxErr != nil {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		return -1, ctxErr
	}
	if err == nil {
		return 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), nil
	}
	return -1, fmt.Errorf("等待命令 %s 结束失败: %w", command[0], err)
}
