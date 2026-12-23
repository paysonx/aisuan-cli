package stress

import (
	"errors"
	"fmt"

	"aisuan/internal/task"
)

// StartRequest 汇总一次压测启动所需的全部参数，供 CLI 与 TUI 共用同一构造与校验逻辑。
type StartRequest struct {
	Tool        string // 压测工具名（gpuburn / nvbandwidth / dcgm / nccl-test / fieldiag）
	GPUIds      []int  // GPU 编号列表，nil 表示未指定
	TimeoutMin  int    // 超时时间（分钟），0 表示不设置
	DurationSec *int   // gpuburn 运行时长（秒），nil 表示使用默认时长
	Doubles     bool   // gpuburn 双精度开关
	TensorCores bool   // gpuburn Tensor Core 开关
	DCGMLevel   int    // dcgm 诊断级别（1-4），默认 4
}

// NewStartRequest 构造指定工具的启动请求；dcgm 诊断级别默认 4。
func NewStartRequest(tool string) StartRequest {
	return StartRequest{Tool: tool, DCGMLevel: 4}
}

// Params 校验请求并构造与 CLI 相同键名的任务参数。
// 校验：未知工具、负 GPU ID/重复 GPU ID、负超时、非正 duration_sec、dcgm 级别不在 1-4。
// fieldiag 的非空 gpu_ids 不在此拒绝，由 FieldDiag.Validate 返回既有错误。
func (r StartRequest) Params() (task.Params, error) {
	switch r.Tool {
	case "gpuburn", "nvbandwidth", "dcgm", "nccl-test", "fieldiag":
	default:
		return nil, fmt.Errorf("未知压测工具 %q", r.Tool)
	}

	ids, err := ParseGPUIDs(formatGPUIDs(r.GPUIds))
	if err != nil {
		return nil, err
	}
	if ids == nil {
		ids = []int{}
	}

	if r.TimeoutMin < 0 {
		return nil, errors.New("超时时间不能为负数")
	}

	params := task.Params{
		"gpu_ids":     ids,
		"timeout_min": r.TimeoutMin,
	}

	switch r.Tool {
	case "gpuburn":
		params["doubles"] = r.Doubles
		params["tensor_cores"] = r.TensorCores
		if r.DurationSec != nil {
			if *r.DurationSec <= 0 {
				return nil, fmt.Errorf("参数 duration_sec 必须为正整数，当前为 %d", *r.DurationSec)
			}
			params["duration_sec"] = *r.DurationSec
		}
	case "dcgm":
		if r.DCGMLevel < 1 || r.DCGMLevel > 4 {
			return nil, fmt.Errorf("参数 level 必须为 1-4 的整数，当前为 %d", r.DCGMLevel)
		}
		params["level"] = r.DCGMLevel
	}
	return params, nil
}
