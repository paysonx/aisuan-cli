package stress

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"aisuan/internal/task"
)

// FieldDiag 是 NVIDIA Hopper HGX 8-GPU Field Diagnostics 现场诊断工具的适配器。
type FieldDiag struct{}

// Type 返回任务类型名。
func (FieldDiag) Type() string { return "fieldiag" }

// Description 返回工具说明，用于任务日志头与帮助文本。
func (FieldDiag) Description() string { return "Hopper HGX 8-GPU 现场诊断（fieldiag）" }

// RequiredTools 返回 fieldiag 所需的工具名。
func (FieldDiag) RequiredTools() []string { return []string{"nvidia-smi", "fieldiag"} }

// Validate 校验 fieldiag 参数：只用 timeout_min；不支持 --gpu-ids（整机 HGX 8-GPU 级诊断），
// 未知参数报错。
func (FieldDiag) Validate(params task.Params) error {
	for key, value := range params {
		switch key {
		case "timeout_min":
		case "gpu_ids":
			if !isEmptyGPUIDs(value) {
				return errors.New("fieldiag 不支持 --gpu-ids")
			}
		default:
			return fmt.Errorf("未知参数 %q", key)
		}
	}
	return nil
}

// isEmptyGPUIDs 判断 gpu_ids 参数是否为空（nil、空切片或空字符串）。
func isEmptyGPUIDs(raw any) bool {
	switch v := raw.(type) {
	case nil:
		return true
	case []int:
		return len(v) == 0
	case []any:
		return len(v) == 0
	case string:
		return strings.TrimSpace(v) == ""
	default:
		return false
	}
}

// Build 预检 fieldiag 包的可执行位与 Hopper HGX 8-GPU 平台，然后返回固定命令。
func (FieldDiag) Build(ctx context.Context, in task.BuildInput) (task.BuildResult, error) {
	tool := in.Tools["fieldiag"]
	if tool == "" {
		return task.BuildResult{}, errors.New("fieldiag.sh 不可执行：未解析到 fieldiag 工具路径；请先执行 chmod +x fieldiag.sh partnerdiag")
	}
	if err := checkFieldDiagExecutable(tool, "fieldiag.sh"); err != nil {
		return task.BuildResult{}, err
	}
	partner := filepath.Join(filepath.Dir(tool), "partnerdiag")
	if err := checkFieldDiagExecutable(partner, "partnerdiag"); err != nil {
		return task.BuildResult{}, err
	}

	nvidiaSmi := in.Tools["nvidia-smi"]
	if nvidiaSmi == "" {
		return task.BuildResult{}, errors.New("fieldiag 平台预检失败：未解析到 nvidia-smi 路径")
	}
	if in.Executor == nil {
		return task.BuildResult{}, errors.New("fieldiag 平台预检失败：未提供命令执行器")
	}
	caps, err := QueryComputeCaps(ctx, in.Executor, nvidiaSmi, nil)
	if err != nil {
		return task.BuildResult{}, fmt.Errorf("fieldiag 平台预检失败（nvidia-smi）: %w", err)
	}

	archs := make([]string, 0, len(caps))
	allHopper := true
	for _, capValue := range caps {
		arch, err := ArchFromComputeCap(capValue)
		if err != nil {
			return task.BuildResult{}, fmt.Errorf("fieldiag 仅支持 Hopper HGX 8-GPU（sm_90×8），当前检测到 %d 个 GPU，compute capability 无法解析: %w", len(caps), err)
		}
		archs = append(archs, arch)
		if arch != "sm_90" {
			allHopper = false
		}
	}
	if len(caps) != 8 || !allHopper {
		return task.BuildResult{}, fmt.Errorf("fieldiag 仅支持 Hopper HGX 8-GPU（sm_90×8），当前检测到 %d 个 GPU，架构: %s", len(caps), strings.Join(archs, ", "))
	}

	return task.BuildResult{
		Command: []string{"./fieldiag.sh", "--level2", "--no_bmc"},
		Tool:    tool,
	}, nil
}

// checkFieldDiagExecutable 检查 fieldiag.sh/partnerdiag 存在且具备执行权限。
func checkFieldDiagExecutable(path, name string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("%s 不可执行（%s 无法访问: %v）：请先执行 chmod +x fieldiag.sh partnerdiag", name, path, err)
	}
	if info.IsDir() {
		return fmt.Errorf("%s 不可执行（%s 是目录）：请先执行 chmod +x fieldiag.sh partnerdiag", name, path)
	}
	if info.Mode().Perm()&0o111 == 0 {
		return fmt.Errorf("%s 不可执行（%s 缺少执行权限）：请先执行 chmod +x fieldiag.sh partnerdiag", name, path)
	}
	return nil
}

// Env 返回 nil：fieldiag 作用于整机全部可见 GPU，不使用 CUDA_VISIBLE_DEVICES。
func (FieldDiag) Env(t *task.Task) []string { return nil }

// PreRun 在工具启动前开启并验证 GPU 持久模式。
func (FieldDiag) PreRun(ctx context.Context, exec task.Executor, t *task.Task, log io.Writer) error {
	return EnablePersistence(ctx, exec, GPUIdsFromTask(t), log)
}

// WorkDir 返回 fieldiag.sh 所在包目录：脚本通过 $PWD/partnerdiag 调用并在当前目录解包/生成日志。
func (FieldDiag) WorkDir(toolPath string) string { return filepath.Dir(toolPath) }

// WrapStdout 原样返回 dst：fieldiag 文本输出完整保留。
func (FieldDiag) WrapStdout(dst io.Writer) io.Writer { return dst }

var fieldDiagResultTokenPattern = regexp.MustCompile(`[A-Za-z0-9_]+`)

// ParseSummary 从 fieldiag 文本输出中识别独立的大写结果词 PASS/FAIL/RETEST，
// 以最后出现的结果为准；无匹配返回 nil。
func (FieldDiag) ParseSummary(output string) map[string]any {
	result := ""
	for _, token := range fieldDiagResultTokenPattern.FindAllString(output, -1) {
		switch token {
		case "PASS", "FAIL", "RETEST":
			result = token
		}
	}
	if result == "" {
		return nil
	}
	return map[string]any{"result": result}
}
