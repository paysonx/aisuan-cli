package gfserver

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
)

// ErrCommandNotAllowed 表示待执行命令或参数未通过白名单校验。
var ErrCommandNotAllowed = errors.New("命令不在白名单内")

const (
	// remoteDeliveryRoot 是节点侧 AISUAN 存根（task.DefaultStore 默认根目录）下的交付根。
	remoteDeliveryRoot = "/var/lib/aisuan"
	// remoteReportDirName 是压测计划在运行目录中的文件名（与 delivery.StressPlanFileName 一致）。
	remoteStressPlanFile = "stress-plan.json"
)

var (
	// 远端任务 ID：task-<uuid> 或 <uuid>（internal/task.NormalizeID 的合法形态）。
	remoteTaskIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	// 服务端生成的压测计划绝对路径：仅允许安全字符、无 .. 段、以 /stress-plan.json 结尾。
	planPathPattern = regexp.MustCompile(`^/(?:[A-Za-z0-9._-]+/)*[A-Za-z0-9._-]+/stress-plan\.json$`)
)

// ---- 固定白名单命令模板（契约 §5）----
//
// 所有远端命令只能来自下列函数，绝不拼接用户输入：
//   - 流程步骤命令为固定字符串；
//   - stress 只接受服务端生成并校验过的压测计划绝对路径；
//   - task show / task cancel 只接受严格校验的远端任务 ID。
// 禁止 stress-prep、review、presets add/remove、tui、flow 等运维命令。

// precheckCommand 返回预检命令。
func precheckCommand() string {
	return "aisuan precheck --json --no-pager"
}

// collectCommand 返回第一批采集命令。
func collectCommand() string {
	return "aisuan collect --all --json --no-pager"
}

// collectModules 是采集模块白名单（固定顺序，与 CLI 查询 flag 的声明顺序一致）。
var collectModules = []string{"cpu", "memory", "disk", "network", "gpu", "bmc", "raid", "oem", "psu"}

// collectCommandModules 返回仅采集指定模块的命令（白名单校验、固定顺序、去重）。
// 模块名必须精确命中白名单；任一非法名或空列表直接返回 ErrCommandNotAllowed，绝不拼接用户输入。
func collectCommandModules(names []string) (string, error) {
	if len(names) == 0 {
		return "", fmt.Errorf("%w：模块列表不能为空", ErrCommandNotAllowed)
	}
	allowed := make(map[string]bool, len(collectModules))
	for _, m := range collectModules {
		allowed[m] = true
	}
	want := make(map[string]bool, len(names))
	for _, n := range names {
		if !allowed[n] {
			return "", fmt.Errorf("%w：非法模块名 %q", ErrCommandNotAllowed, n)
		}
		want[n] = true
	}
	flags := make([]string, 0, len(want))
	for _, m := range collectModules {
		if want[m] {
			flags = append(flags, "--"+m)
		}
	}
	return "aisuan collect " + strings.Join(flags, " ") + " --json --no-pager", nil
}

// secondCollectCommand 返回第二批采集命令。
func secondCollectCommand() string {
	return "aisuan second-collect --json --no-pager"
}

// reportCommand 返回报告生成命令。
func reportCommand() string {
	return "aisuan report --json --no-pager"
}

// validatePlanPath 校验服务端生成的压力计划绝对路径。
func validatePlanPath(planPath string) error {
	if planPath == "" {
		return fmt.Errorf("%w：压测计划路径不能为空", ErrCommandNotAllowed)
	}
	if strings.ContainsAny(planPath, " \t\r\n'\"\\`$&|;<>") {
		return fmt.Errorf("%w：压测计划路径包含非法字符", ErrCommandNotAllowed)
	}
	if path.Clean(planPath) != planPath || strings.Contains(planPath, "..") {
		return fmt.Errorf("%w：压测计划路径必须是规范化的绝对路径", ErrCommandNotAllowed)
	}
	if !planPathPattern.MatchString(planPath) {
		return fmt.Errorf("%w：压测计划路径必须位于交付运行目录且名为 %s", ErrCommandNotAllowed, remoteStressPlanFile)
	}
	return nil
}

// stressCommand 返回按契约 §5 模板启动压测的命令（--detach --json，随后轮询任务状态）。
func stressCommand(planPath string) (string, error) {
	if err := validatePlanPath(planPath); err != nil {
		return "", err
	}
	return "aisuan gpu stress --plan " + planPath + " --detach --json --no-pager", nil
}

// stressSyncCommand 返回同步压测命令，仅作为远端 CLI 计划模式拒绝 --detach/--json 时的回退。
func stressSyncCommand(planPath string) (string, error) {
	if err := validatePlanPath(planPath); err != nil {
		return "", err
	}
	return "aisuan gpu stress --plan " + planPath + " --no-pager", nil
}

// validateRemoteTaskID 校验远端任务 ID：仅接受 task-<uuid> 或 <uuid> 形态。
func validateRemoteTaskID(id string) error {
	raw := strings.TrimSpace(id)
	if raw == "" {
		return fmt.Errorf("%w：任务 ID 不能为空", ErrCommandNotAllowed)
	}
	if strings.HasPrefix(raw, "task-") {
		raw = strings.TrimPrefix(raw, "task-")
	}
	if !remoteTaskIDPattern.MatchString(raw) {
		return fmt.Errorf("%w：任务 ID 非法：%q", ErrCommandNotAllowed, id)
	}
	if strings.ContainsAny(id, " \t\r\n'\"\\`$&|;<>") {
		return fmt.Errorf("%w：任务 ID 包含非法字符", ErrCommandNotAllowed)
	}
	return nil
}

// taskShowCommand 返回查询远端任务状态的命令。
func taskShowCommand(remoteID string) (string, error) {
	if err := validateRemoteTaskID(remoteID); err != nil {
		return "", err
	}
	return "aisuan task show " + strings.TrimSpace(remoteID) + " --json --no-pager", nil
}

// taskCancelCommand 返回取消远端任务的命令。
func taskCancelCommand(remoteID string) (string, error) {
	if err := validateRemoteTaskID(remoteID); err != nil {
		return "", err
	}
	return "aisuan task cancel " + strings.TrimSpace(remoteID) + " --json --no-pager", nil
}

// planPathForRun 返回某运行目录下的压测计划绝对路径，并校验其合法。
func planPathForRun(runDir string) (string, error) {
	if !strings.HasPrefix(runDir, "/") {
		return "", fmt.Errorf("%w：运行目录必须是绝对路径", ErrCommandNotAllowed)
	}
	p := path.Join(runDir, remoteStressPlanFile)
	if err := validatePlanPath(p); err != nil {
		return "", err
	}
	return p, nil
}
