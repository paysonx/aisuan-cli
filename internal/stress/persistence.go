package stress

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"aisuan/internal/task"
)

// EnablePersistence 开启并验证 GPU 持久模式。
// 执行 nvidia-smi [-i <ids>] -pm 1，再把命令、输出与退出码写入 log；
// 随后查询 persistence_mode，要求返回至少一行且每行（忽略大小写）均为 Enabled。
// 持久模式不会自动关闭。
func EnablePersistence(ctx context.Context, exec task.Executor, gpuIDs []int, log io.Writer) error {
	enableCmd := toolCommand("nvidia-smi", gpuIDs, "-pm", "1")
	out, code, err := runLogged(ctx, exec, enableCmd, log)
	if err != nil || code != 0 {
		return &persistenceError{action: "开启 GPU 持久模式失败", exitCode: code, cause: err, output: out}
	}

	verifyCmd := toolCommand("nvidia-smi", gpuIDs, "--query-gpu=persistence_mode", "--format=csv,noheader")
	out, code, err = runLogged(ctx, exec, verifyCmd, log)
	if err != nil || code != 0 {
		return &persistenceError{action: "验证 GPU 持久模式失败", exitCode: code, cause: err, output: out}
	}

	lines := nonEmptyLines(out)
	if len(lines) == 0 {
		return fmt.Errorf("验证 GPU 持久模式失败：nvidia-smi 未返回任何持久模式结果")
	}
	var bad []string
	for _, line := range lines {
		if !strings.EqualFold(line, "Enabled") {
			bad = append(bad, line)
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("GPU 持久模式未全部开启，当前状态: %s", strings.Join(bad, ", "))
	}
	return nil
}

// runLogged 执行命令并把固定格式 `$ <命令>\n<输出>\n退出码: <n>\n` 写入 log。
// 写入日志失败不会吞掉：返回的错误会包含日志写入错误；若命令执行同时失败，
// 两个错误都会保留在返回的错误链中。
func runLogged(ctx context.Context, exec task.Executor, command []string, log io.Writer) (string, int, error) {
	var logErr error
	writeLog := func(s string) {
		if log == nil || s == "" || logErr != nil {
			return
		}
		if _, err := io.WriteString(log, s); err != nil {
			logErr = fmt.Errorf("写入持久模式日志失败: %w", err)
		}
	}

	writeLog("$ " + strings.Join(command, " ") + "\n")
	stdout, exitCode, err := exec.Run(ctx, command, "", nil)
	writeLog(stdout)
	if stdout != "" && !strings.HasSuffix(stdout, "\n") {
		writeLog("\n")
	}
	writeLog(fmt.Sprintf("退出码: %d\n", exitCode))

	if logErr != nil {
		if err != nil {
			return stdout, exitCode, errors.Join(err, logErr)
		}
		return stdout, exitCode, logErr
	}
	return stdout, exitCode, err
}

// persistenceError 生成中文持久模式错误信息，同时保留底层错误链以便 errors.Is/As。
type persistenceError struct {
	action   string
	exitCode int
	cause    error
	output   string
}

func (e *persistenceError) Error() string {
	return fmt.Sprintf("%s（退出码 %d）: %s", e.action, e.exitCode, describeFailure(e.cause, e.output))
}

func (e *persistenceError) Unwrap() error { return e.cause }

// describeFailure 汇总错误与命令输出，保证错误信息包含退出码与输出。
func describeFailure(err error, output string) string {
	out := strings.TrimSpace(output)
	switch {
	case err != nil && out != "":
		return fmt.Sprintf("%v，输出: %s", err, out)
	case err != nil:
		return err.Error()
	case out != "":
		return out
	default:
		return "无输出"
	}
}

// nonEmptyLines 按行拆分并去除首尾空白，忽略空行。
func nonEmptyLines(s string) []string {
	var lines []string
	for _, raw := range strings.Split(s, "\n") {
		line := strings.TrimSpace(raw)
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}
