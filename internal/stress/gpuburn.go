package stress

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"regexp"
	"strconv"

	"aisuan/internal/task"
)

// GPUBurn 是 gpu_burn 压测工具的适配器。
type GPUBurn struct{}

// Type 返回任务类型名。
func (GPUBurn) Type() string { return "gpuburn" }

// Description 返回工具说明，用于任务日志头与帮助文本。
func (GPUBurn) Description() string { return "GPU 浮点/显存压力测试（gpu_burn）" }

// RequiredTools 返回 gpuburn 所需的工具名。
func (GPUBurn) RequiredTools() []string { return []string{"nvidia-smi", "gpu_burn"} }

// Validate 校验 gpuburn 参数：duration_sec 为正整数，doubles/tensor_cores 为布尔值，
// gpu_ids 与 timeout_min 由公共层写入予以放行，其它未知 key 报错。
func (GPUBurn) Validate(params task.Params) error {
	for key := range params {
		switch key {
		case "duration_sec", "doubles", "tensor_cores", "gpu_ids", "timeout_min":
		default:
			return fmt.Errorf("未知参数 %q", key)
		}
	}
	if raw, ok := params["duration_sec"]; ok {
		if _, err := gpuBurnDuration(raw); err != nil {
			return err
		}
	}
	if raw, ok := params["doubles"]; ok {
		if _, ok := raw.(bool); !ok {
			return errors.New("参数 doubles 必须为布尔值")
		}
	}
	if raw, ok := params["tensor_cores"]; ok {
		if _, ok := raw.(bool); !ok {
			return errors.New("参数 tensor_cores 必须为布尔值")
		}
	}
	return nil
}

// Build 先通过 nvidia-smi 做架构预检，再构造 gpu_burn [-d] [-tc] [<秒>] 命令。
func (GPUBurn) Build(ctx context.Context, in task.BuildInput) (task.BuildResult, error) {
	nvidiaSmi := in.Tools["nvidia-smi"]
	gpuBurn := in.Tools["gpu_burn"]

	caps, err := QueryComputeCaps(ctx, in.Executor, nvidiaSmi, in.GPUIds)
	if err != nil {
		return task.BuildResult{}, fmt.Errorf("%w；支持的架构及代表型号: %s", err, SupportedModelsText())
	}
	if err := CheckArchSupported(caps); err != nil {
		return task.BuildResult{}, err
	}

	command := []string{gpuBurn}
	if raw, ok := in.Params["doubles"]; ok {
		enabled, ok := raw.(bool)
		if !ok {
			return task.BuildResult{}, errors.New("参数 doubles 必须为布尔值")
		}
		if enabled {
			command = append(command, "-d")
		}
	}
	if raw, ok := in.Params["tensor_cores"]; ok {
		enabled, ok := raw.(bool)
		if !ok {
			return task.BuildResult{}, errors.New("参数 tensor_cores 必须为布尔值")
		}
		if enabled {
			command = append(command, "-tc")
		}
	}
	if raw, ok := in.Params["duration_sec"]; ok {
		seconds, err := gpuBurnDuration(raw)
		if err != nil {
			return task.BuildResult{}, err
		}
		command = append(command, strconv.FormatInt(seconds, 10))
	}

	return task.BuildResult{Command: command, Tool: gpuBurn}, nil
}

// Env 为任务进程设置 CUDA_VISIBLE_DEVICES。
func (GPUBurn) Env(t *task.Task) []string { return CUDAVisibleDevicesEnv(t) }

// PreRun 在工具启动前开启并验证 GPU 持久模式。
func (GPUBurn) PreRun(ctx context.Context, exec task.Executor, t *task.Task, log io.Writer) error {
	return EnablePersistence(ctx, exec, GPUIdsFromTask(t), log)
}

// WorkDir 返回 gpu_burn 可执行文件所在目录（gpu_burn 需加载同目录的 compare.fatbin）。
func (GPUBurn) WorkDir(toolPath string) string { return filepath.Dir(toolPath) }

// WrapStdout 返回按 0/25/50/75/100% 采样进度流的输出包装器。
func (GPUBurn) WrapStdout(dst io.Writer) io.Writer { return newProgressWriter(dst) }

// GPU 结果行匹配，如 "GPU 0: OK" / "GPU 1: FAULTY"。
var gpuResultPattern = regexp.MustCompile(`(?m)^[ \t]*GPU[ \t]+[0-9]+:[ \t]*(OK|FAULTY)\b`)

// ParseSummary 统计日志中的 GPU OK/FAULTY 行；无匹配返回 nil。
func (GPUBurn) ParseSummary(output string) map[string]any {
	okCount, faultyCount := 0, 0
	for _, m := range gpuResultPattern.FindAllStringSubmatch(output, -1) {
		switch m[1] {
		case "OK":
			okCount++
		case "FAULTY":
			faultyCount++
		}
	}
	if okCount == 0 && faultyCount == 0 {
		return nil
	}
	return map[string]any{"ok_gpus": okCount, "faulty_gpus": faultyCount}
}

// gpuBurnDuration 解析 duration_sec：接受 int/int64/float64 整数值且须 >0。
func gpuBurnDuration(raw any) (int64, error) {
	switch v := raw.(type) {
	case int:
		if v <= 0 {
			return 0, fmt.Errorf("参数 duration_sec 必须为正整数，当前为 %d", v)
		}
		return int64(v), nil
	case int64:
		if v <= 0 {
			return 0, fmt.Errorf("参数 duration_sec 必须为正整数，当前为 %d", v)
		}
		return v, nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || v != math.Trunc(v) || v <= 0 {
			return 0, fmt.Errorf("参数 duration_sec 必须为正整数，当前为 %v", v)
		}
		if v >= float64(math.MaxInt64) {
			return 0, fmt.Errorf("参数 duration_sec 超出范围: %v", v)
		}
		return int64(v), nil
	default:
		return 0, fmt.Errorf("参数 duration_sec 必须为正整数，当前类型为 %T", raw)
	}
}
