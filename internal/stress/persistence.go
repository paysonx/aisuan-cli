package stress

import (
	"context"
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
		return fmt.Errorf("开启 GPU 持久模式失败（退出码 %d）: %s", code, describeFailure(err, out))
	}

	verifyCmd := toolCommand("nvidia-smi", gpuIDs, "--query-gpu=persistence_mode", "--format=csv,noheader")
	out, code, err = runLogged(ctx, exec, verifyCmd, log)
	if err != nil || code != 0 {
		return fmt.Errorf("验证 GPU 持久模式失败（退出码 %d）: %s", code, describeFailure(err, out))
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
func runLogged(ctx context.Context, exec task.Executor, command []string, log io.Writer) (string, int, error) {
	if log != nil {
		_, _ = io.WriteString(log, "$ "+strings.Join(command, " ")+"\n")
	}
	stdout, exitCode, err := exec.Run(ctx, command, "", nil)
	if log != nil {
		_, _ = io.WriteString(log, stdout)
		if stdout != "" && !strings.HasSuffix(stdout, "\n") {
			_, _ = io.WriteString(log, "\n")
		}
		_, _ = fmt.Fprintf(log, "退出码: %d\n", exitCode)
	}
	return stdout, exitCode, err
}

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
