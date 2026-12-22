package stress

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"aisuan/internal/task"
)

// NCCLTest 是 nccl-tests all_reduce_perf 性能测试工具的适配器。
type NCCLTest struct{}

// Type 返回任务类型名。
func (NCCLTest) Type() string { return "nccl-test" }

// Description 返回工具说明，用于任务日志头与帮助文本。
func (NCCLTest) Description() string { return "NCCL all_reduce 性能测试（all_reduce_perf）" }

// RequiredTools 返回 nccl-test 所需的工具名。
func (NCCLTest) RequiredTools() []string { return []string{"nvidia-smi", "all_reduce_perf"} }

// Validate 校验 nccl-test 参数：无位置参数，只放行公共层写入的 gpu_ids 与 timeout_min。
func (NCCLTest) Validate(params task.Params) error {
	for key := range params {
		switch key {
		case "gpu_ids", "timeout_min":
		default:
			return fmt.Errorf("未知参数 %q", key)
		}
	}
	return nil
}

// Build 构造 all_reduce_perf 固定命令：-b 256 -e 20G -f 2 -g <GPU 数>，
// 其余参数沿用工具默认；GPU 数优先取 gpu_ids 个数，否则用 nvidia-smi 探测可见 GPU。
func (NCCLTest) Build(ctx context.Context, in task.BuildInput) (task.BuildResult, error) {
	tool := in.Tools["all_reduce_perf"]
	gpuCount := len(in.GPUIds)
	if gpuCount == 0 {
		probed, err := probeNCCLVisibleGPUs(ctx, in)
		if err != nil {
			return task.BuildResult{}, err
		}
		gpuCount = probed
	}
	command := []string{tool, "-b", "256", "-e", "20G", "-f", "2", "-g", strconv.Itoa(gpuCount)}
	return task.BuildResult{Command: command, Tool: tool}, nil
}

// probeNCCLVisibleGPUs 通过 nvidia-smi 查询可见 GPU 索引并统计非空行数。
func probeNCCLVisibleGPUs(ctx context.Context, in task.BuildInput) (int, error) {
	if in.Executor == nil {
		return 0, errors.New("探测可见 GPU 数失败：未提供命令执行器")
	}
	nvidiaSmi := in.Tools["nvidia-smi"]
	out, exitCode, err := in.Executor.Run(ctx, []string{nvidiaSmi, "--query-gpu=index", "--format=csv,noheader"}, "", nil)
	if err != nil {
		return 0, fmt.Errorf("探测可见 GPU 数失败（nvidia-smi）: %w", err)
	}
	if exitCode != 0 {
		return 0, fmt.Errorf("探测可见 GPU 数失败：nvidia-smi 退出码 %d，输出: %s", exitCode, strings.TrimSpace(out))
	}
	lines := nonEmptyLines(out)
	if len(lines) == 0 {
		return 0, errors.New("探测可见 GPU 数失败：nvidia-smi 未返回任何 GPU")
	}
	return len(lines), nil
}

// Env 为任务进程设置 CUDA_VISIBLE_DEVICES。
func (NCCLTest) Env(t *task.Task) []string { return CUDAVisibleDevicesEnv(t) }

// PreRun 在工具启动前开启并验证 GPU 持久模式。
func (NCCLTest) PreRun(ctx context.Context, exec task.Executor, t *task.Task, log io.Writer) error {
	return EnablePersistence(ctx, exec, GPUIdsFromTask(t), log)
}

// WorkDir 返回空串：all_reduce_perf 不需要特定工作目录。
func (NCCLTest) WorkDir(toolPath string) string { return "" }

// WrapStdout 原样返回 dst：all_reduce_perf 文本输出完整保留。
func (NCCLTest) WrapStdout(dst io.Writer) io.Writer { return dst }

var (
	ncclOutOfBoundsPattern  = regexp.MustCompile(`(?m)Out\s+of\s+bounds\s+values\s*:\s*0\s+OK\b`)
	ncclAvgBandwidthPattern = regexp.MustCompile(`(?m)Avg\s+bus\s+bandwidth\s*:\s*([-+]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][-+]?\d+)?)`)
)

// ParseSummary 从 all_reduce_perf 文本输出中解析最小摘要：
// 匹配 "Out of bounds values : 0 OK" 写入 out_of_bounds_ok=true，
// 匹配 "Avg bus bandwidth : <float>" 写入 avg_bus_bandwidth；无匹配返回 nil。
func (NCCLTest) ParseSummary(output string) map[string]any {
	summary := make(map[string]any)
	if ncclOutOfBoundsPattern.MatchString(output) {
		summary["out_of_bounds_ok"] = true
	}
	if m := ncclAvgBandwidthPattern.FindStringSubmatch(output); m != nil {
		if value, err := strconv.ParseFloat(m[1], 64); err == nil {
			summary["avg_bus_bandwidth"] = value
		}
	}
	if len(summary) == 0 {
		return nil
	}
	return summary
}
