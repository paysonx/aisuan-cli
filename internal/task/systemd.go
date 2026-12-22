package task

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// Systemd 抽象任务对应 transient unit 的控制，测试可注入假实现。
type Systemd interface {
	Start(unit, executable, taskID string) error
	Stop(unit string) error
	Active(unit string) (bool, error)
}

// systemdRunFunc 执行外部命令并返回合并输出、退出码与启动错误。
// 非零退出通过退出码表达（err 为 nil）；无法启动命令时 exitCode 为 -1 且 err 非 nil。
type systemdRunFunc func(name string, args ...string) (output string, exitCode int, err error)

// ExecSystemd 通过 systemd-run 与 systemctl 控制 transient unit。
// runCommand 为 nil 时使用真实 os/exec，测试可注入。
type ExecSystemd struct {
	runCommand systemdRunFunc
}

// NewSystemd 返回使用真实 systemd-run/systemctl 的 Systemd。
func NewSystemd() Systemd {
	return &ExecSystemd{}
}

func (s *ExecSystemd) runner() systemdRunFunc {
	if s != nil && s.runCommand != nil {
		return s.runCommand
	}
	return runSystemdCommand
}

func runSystemdCommand(name string, args ...string) (string, int, error) {
	cmd := exec.Command(name, args...)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return string(out), exitErr.ExitCode(), nil
	}
	return string(out), -1, err
}

// Start 启动 transient unit：
// systemd-run --unit=<unit> --collect --quiet -- <executable> task __worker <taskID>。
func (s *ExecSystemd) Start(unit, executable, taskID string) error {
	args := []string{"--unit=" + unit, "--collect", "--quiet", "--", executable, "task", "__worker", taskID}
	output, code, err := s.runner()("systemd-run", args...)
	if err != nil {
		return fmt.Errorf("执行 systemd-run 启动任务失败: %w", err)
	}
	if code != 0 {
		return commandExitError("启动 systemd 任务", output, code)
	}
	return nil
}

// Stop 停止 unit：systemctl stop <unit>。
func (s *ExecSystemd) Stop(unit string) error {
	output, code, err := s.runner()("systemctl", "stop", unit)
	if err != nil {
		return fmt.Errorf("执行 systemctl stop 失败: %w", err)
	}
	if code != 0 {
		return commandExitError("停止 systemd 任务", output, code)
	}
	return nil
}

// Active 查询 unit 是否活跃。
// systemctl is-active 输出 active/activating 视为活跃；非零退出（inactive/unknown 等）
// 返回 false, nil；无法启动 systemctl 时返回错误。
func (s *ExecSystemd) Active(unit string) (bool, error) {
	output, code, err := s.runner()("systemctl", "is-active", unit)
	if err != nil {
		return false, fmt.Errorf("执行 systemctl is-active 失败: %w", err)
	}
	if code != 0 {
		return false, nil
	}
	return parseActiveStatus(output), nil
}

func parseActiveStatus(output string) bool {
	switch strings.ToLower(strings.TrimSpace(output)) {
	case "active", "activating":
		return true
	default:
		return false
	}
}

func commandExitError(action, output string, exitCode int) error {
	detail := strings.TrimSpace(output)
	if detail == "" {
		return fmt.Errorf("%s失败（退出码 %d）", action, exitCode)
	}
	return fmt.Errorf("%s失败（退出码 %d）: %s", action, exitCode, detail)
}
