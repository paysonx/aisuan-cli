package stress

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"

	"aisuan/internal/task"
)

// DCGM 是 dcgmi diag GPU 诊断工具的适配器。
type DCGM struct{}

// Type 返回任务类型名。
func (DCGM) Type() string { return "dcgm" }

// Description 返回工具说明，用于任务日志头与帮助文本。
func (DCGM) Description() string { return "GPU 诊断（dcgmi diag）" }

// RequiredTools 返回 dcgm 所需的工具名。
func (DCGM) RequiredTools() []string { return []string{"nvidia-smi", "dcgmi"} }

// Validate 校验 dcgm 参数：level 必须为 1-4 的整数（默认由 CLI 写入 4），
// gpu_ids 与 timeout_min 由公共层写入予以放行，其它未知 key 报错。
func (DCGM) Validate(params task.Params) error {
	for key := range params {
		switch key {
		case "level", "gpu_ids", "timeout_min":
		default:
			return fmt.Errorf("未知参数 %q", key)
		}
	}
	raw, ok := params["level"]
	if _, err := dcgmLevel(raw, ok); err != nil {
		return err
	}
	return nil
}

// Build 构造 dcgmi diag -r <级别> 命令；指定 GPU 时追加 -i <ids>，不传 -j。
func (DCGM) Build(ctx context.Context, in task.BuildInput) (task.BuildResult, error) {
	tool := in.Tools["dcgmi"]
	level := 4
	if raw, ok := in.Params["level"]; ok {
		parsed, err := dcgmLevel(raw, true)
		if err != nil {
			return task.BuildResult{}, err
		}
		level = parsed
	}
	command := []string{tool, "diag", "-r", strconv.Itoa(level)}
	if len(in.GPUIds) > 0 {
		command = append(command, "-i", formatGPUIDs(in.GPUIds))
	}
	return task.BuildResult{Command: command, Tool: tool}, nil
}

// dcgmLevel 解析诊断级别：接受 int/int64/float64 且须为 1-4 的整数。
// present 为 false 时报缺少参数（Validate 使用）；Build 对缺失场景自行采用默认 4。
func dcgmLevel(raw any, present bool) (int, error) {
	if !present {
		return 0, errors.New("缺少参数 level（诊断级别 1-4）")
	}
	switch v := raw.(type) {
	case int:
		return checkDCGMLevel(int64(v))
	case int64:
		return checkDCGMLevel(v)
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || v != math.Trunc(v) {
			return 0, fmt.Errorf("参数 level 必须为 1-4 的整数，当前为 %v", v)
		}
		if v < 1 || v > 4 {
			return 0, fmt.Errorf("参数 level 必须为 1-4 的整数，当前为 %v", v)
		}
		return int(v), nil
	default:
		return 0, fmt.Errorf("参数 level 必须为 1-4 的整数，当前类型为 %T", raw)
	}
}

func checkDCGMLevel(v int64) (int, error) {
	if v < 1 || v > 4 {
		return 0, fmt.Errorf("参数 level 必须为 1-4 的整数，当前为 %d", v)
	}
	return int(v), nil
}

// Env 为任务进程设置 CUDA_VISIBLE_DEVICES。
func (DCGM) Env(t *task.Task) []string { return CUDAVisibleDevicesEnv(t) }

// PreRun 在工具启动前开启并验证 GPU 持久模式。
func (DCGM) PreRun(ctx context.Context, exec task.Executor, t *task.Task, log io.Writer) error {
	return EnablePersistence(ctx, exec, GPUIdsFromTask(t), log)
}

// WorkDir 返回空串：dcgmi 不需要特定工作目录。
func (DCGM) WorkDir(toolPath string) string { return "" }

// WrapStdout 原样返回 dst：dcgmi 文本输出完整保留。
func (DCGM) WrapStdout(dst io.Writer) io.Writer { return dst }

var (
	dcgmFailPattern = regexp.MustCompile(`(?m)(?:^|[\s|:,;])Fail(?:$|[\s|:,;])`)
	dcgmPassPattern = regexp.MustCompile(`(?m)(?:^|[\s|:,;])Pass(?:$|[\s|:,;])`)
)

// ParseSummary 从 dcgmi diag 文本输出中解析整体 Pass/Fail 结果。
// 只有独立出现的 Fail/Pass（表格单元格或 GPU0: Pass 形式）才算结果，优先返回 fail；
// 都未出现时返回 nil，避免把 Metadata 中的版本字符串误当结果。
func (DCGM) ParseSummary(output string) map[string]any {
	if dcgmFailPattern.MatchString(output) {
		return map[string]any{"result": "fail"}
	}
	if dcgmPassPattern.MatchString(output) {
		return map[string]any{"result": "pass"}
	}
	return nil
}
