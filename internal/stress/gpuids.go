package stress

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"aisuan/internal/task"
)

// maxGPUIndex 是任务参数中允许的 GPU 编号上限，避免浮点转 int 溢出。
const maxGPUIndex = 1 << 30

// ParseGPUIDs 解析逗号分隔的 GPU ID 列表，例如 "0,1"。
// 空串返回 nil；空段、非数字、负数与重复 ID 均报错。
func ParseGPUIDs(s string) ([]int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	segments := strings.Split(s, ",")
	ids := make([]int, 0, len(segments))
	seen := make(map[int]struct{}, len(segments))
	for _, raw := range segments {
		seg := strings.TrimSpace(raw)
		if seg == "" {
			return nil, fmt.Errorf("非法 GPU ID 列表 %q：存在空段", s)
		}
		if strings.HasPrefix(seg, "-") {
			return nil, fmt.Errorf("非法 GPU ID %q：不能为负数", seg)
		}
		for _, r := range seg {
			if r < '0' || r > '9' {
				return nil, fmt.Errorf("非法 GPU ID %q：必须是非负整数", seg)
			}
		}
		id, err := strconv.Atoi(seg)
		if err != nil {
			return nil, fmt.Errorf("非法 GPU ID %q：%w", seg, err)
		}
		if _, dup := seen[id]; dup {
			return nil, fmt.Errorf("非法 GPU ID 列表 %q：GPU ID %d 重复", s, id)
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids, nil
}

// GPUIdsFromTask 从任务参数 gpu_ids 中提取 GPU ID 列表。
// 兼容内存中的 []int 与 JSON 反序列化得到的 []any（float64），非法值忽略。
func GPUIdsFromTask(t *task.Task) []int {
	if t == nil || t.Params == nil {
		return nil
	}
	raw, ok := t.Params["gpu_ids"]
	if !ok || raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case []int:
		ids := make([]int, 0, len(v))
		for _, id := range v {
			if id >= 0 {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			return nil
		}
		return ids
	case []any:
		ids := make([]int, 0, len(v))
		for _, item := range v {
			switch n := item.(type) {
			case float64:
				if !math.IsNaN(n) && !math.IsInf(n, 0) && n == math.Trunc(n) && n >= 0 && n <= maxGPUIndex {
					ids = append(ids, int(n))
				}
			case int:
				if n >= 0 {
					ids = append(ids, n)
				}
			}
		}
		if len(ids) == 0 {
			return nil
		}
		return ids
	default:
		return nil
	}
}

// CUDAVisibleDevicesEnv 根据任务参数生成 CUDA_VISIBLE_DEVICES 环境变量。
// 未指定 gpu_ids 时返回 nil。
func CUDAVisibleDevicesEnv(t *task.Task) []string {
	ids := GPUIdsFromTask(t)
	if len(ids) == 0 {
		return nil
	}
	return []string{"CUDA_VISIBLE_DEVICES=" + formatGPUIDs(ids)}
}

// formatGPUIDs 将 GPU ID 列表格式化为逗号分隔字符串。
func formatGPUIDs(ids []int) string {
	if len(ids) == 0 {
		return ""
	}
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.Itoa(id)
	}
	return strings.Join(parts, ",")
}

// toolCommand 构造命令：binary [ -i <ids> ] <rest...>。
func toolCommand(binary string, gpuIDs []int, rest ...string) []string {
	command := []string{binary}
	if len(gpuIDs) > 0 {
		command = append(command, "-i", formatGPUIDs(gpuIDs))
	}
	return append(command, rest...)
}
