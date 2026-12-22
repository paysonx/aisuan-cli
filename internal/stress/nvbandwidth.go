package stress

import (
	"context"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"

	"aisuan/internal/task"
)

// NVBandwidth 是 nvbandwidth 带宽压测工具的适配器。
type NVBandwidth struct{}

// Type 返回任务类型名。
func (NVBandwidth) Type() string { return "nvbandwidth" }

// Description 返回工具说明，用于任务日志头与帮助文本。
func (NVBandwidth) Description() string { return "GPU 带宽测试（nvbandwidth，H2D/D2H/D2D）" }

// RequiredTools 返回 nvbandwidth 所需的工具名。
func (NVBandwidth) RequiredTools() []string { return []string{"nvidia-smi", "nvbandwidth"} }

// Validate 校验 nvbandwidth 参数：无位置参数，只放行公共层写入的 gpu_ids 与 timeout_min。
func (NVBandwidth) Validate(params task.Params) error {
	for key := range params {
		switch key {
		case "gpu_ids", "timeout_min":
		default:
			return fmt.Errorf("未知参数 %q", key)
		}
	}
	return nil
}

// Build 构造 nvbandwidth 固定命令：三方向 22 个用例按方向前缀筛选，
// 不传 --format/-t/-b/-i/--force-le-variant 等其它参数，保持工具默认文本输出。
func (NVBandwidth) Build(ctx context.Context, in task.BuildInput) (task.BuildResult, error) {
	tool := in.Tools["nvbandwidth"]
	command := []string{
		tool,
		"-p", "host_to_device_memcpy",
		"-p", "host_to_device_bidirectional_memcpy",
		"-p", "device_to_host_memcpy",
		"-p", "device_to_host_bidirectional_memcpy",
		"-p", "device_to_device_memcpy",
		"-p", "device_to_device_bidirectional_memcpy",
	}
	return task.BuildResult{Command: command, Tool: tool}, nil
}

// Env 为任务进程设置 CUDA_VISIBLE_DEVICES。
func (NVBandwidth) Env(t *task.Task) []string { return CUDAVisibleDevicesEnv(t) }

// PreRun 在工具启动前开启并验证 GPU 持久模式。
func (NVBandwidth) PreRun(ctx context.Context, exec task.Executor, t *task.Task, log io.Writer) error {
	return EnablePersistence(ctx, exec, GPUIdsFromTask(t), log)
}

// WorkDir 返回空串：nvbandwidth 不需要特定工作目录。
func (NVBandwidth) WorkDir(toolPath string) string { return "" }

// WrapStdout 原样返回 dst：nvbandwidth 文本输出完整保留。
func (NVBandwidth) WrapStdout(dst io.Writer) io.Writer { return dst }

var (
	nvbRunningPattern = regexp.MustCompile(`^Running\s+([^\s]+)\.\s*$`)
	nvbWaivedPattern  = regexp.MustCompile(`^Waived\s+([^\s:]+):\s*(.*)$`)
)

// nvbCell 是矩阵中的一个数值单元格。
type nvbCell struct {
	row   int
	col   int
	value float64
}

// nvbGroup 按用例名前缀返回方向分组；不认识的用例返回空串。
func nvbGroup(name string) string {
	switch {
	case strings.HasPrefix(name, "host_to_device_memcpy_"),
		strings.HasPrefix(name, "host_to_device_bidirectional_memcpy_"):
		return "h2d"
	case strings.HasPrefix(name, "device_to_host_memcpy_"),
		strings.HasPrefix(name, "device_to_host_bidirectional_memcpy_"):
		return "d2h"
	case strings.HasPrefix(name, "device_to_device_"):
		return "d2d"
	default:
		return ""
	}
}

// ParseSummary 从 nvbandwidth 文本输出中解析 H2D/D2H/D2D 最小摘要。
// 找不到任何可识别用例时返回 nil；Waived 或无数据用例只记录状态。
func (NVBandwidth) ParseSummary(output string) map[string]any {
	lines := strings.Split(output, "\n")
	result := make(map[string]any)
	currentName := ""
	currentGroup := ""

	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" {
			continue
		}
		if m := nvbRunningPattern.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			group := nvbGroup(name)
			if group == "" {
				currentName, currentGroup = "", ""
				continue
			}
			nvbEnsureGroup(result, group)[name] = map[string]any{"status": "no_data"}
			currentName, currentGroup = name, group
			continue
		}
		if m := nvbWaivedPattern.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			group := nvbGroup(name)
			if group == "" {
				currentName, currentGroup = "", ""
				continue
			}
			nvbEnsureGroup(result, group)[name] = map[string]any{"status": "waived"}
			currentName, currentGroup = "", ""
			continue
		}
		if currentName != "" && strings.HasSuffix(trimmed, "bandwidth (GB/s)") {
			cells, next := parseNVBMatrix(lines, i+1)
			i = next - 1
			if len(cells) > 0 {
				nvbEnsureGroup(result, currentGroup)[currentName] = nvbSummarize(currentGroup, cells)
			}
			currentName, currentGroup = "", ""
		}
	}

	if len(result) == 0 {
		return nil
	}
	return result
}

func nvbEnsureGroup(result map[string]any, group string) map[string]map[string]any {
	if existing, ok := result[group].(map[string]map[string]any); ok {
		return existing
	}
	created := make(map[string]map[string]any)
	result[group] = created
	return created
}

// parseNVBMatrix 从 lines[start:] 解析文本矩阵，返回有效单元格与下一次扫描的行号。
// 首个非空行为列头（GPU 索引），随后每行首列为行号、其余为单元格；
// N/A、- 与解析失败的单元格跳过，遇到空行或非行内容结束。
func parseNVBMatrix(lines []string, start int) ([]nvbCell, int) {
	i := start
	for i < len(lines) && strings.TrimSpace(lines[i]) == "" {
		i++
	}
	if i >= len(lines) {
		return nil, i
	}
	headerFields := strings.Fields(lines[i])
	if len(headerFields) == 0 {
		return nil, i
	}
	cols := make([]int, len(headerFields))
	for j, field := range headerFields {
		col, err := strconv.Atoi(field)
		if err != nil || col < 0 {
			return nil, i
		}
		cols[j] = col
	}
	i++

	var cells []nvbCell
	for ; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "" {
			break
		}
		fields := strings.Fields(lines[i])
		if len(fields) < 2 {
			break
		}
		row, err := strconv.Atoi(fields[0])
		if err != nil || row < 0 {
			break
		}
		for j := 1; j < len(fields) && j-1 < len(cols); j++ {
			token := fields[j]
			if token == "N/A" || token == "-" {
				continue
			}
			value, err := strconv.ParseFloat(token, 64)
			if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
				continue
			}
			cells = append(cells, nvbCell{row: row, col: cols[j-1], value: value})
		}
	}
	return cells, i
}

// nvbSummarize 按方向汇总单元格：
// H2D/D2H 取 CPU 行（第 0 行）各 GPU 数值；D2D 取所有 row != col 的数值。
func nvbSummarize(group string, cells []nvbCell) map[string]any {
	selected := make([]nvbCell, 0, len(cells))
	if group == "d2d" {
		for _, c := range cells {
			if c.row != c.col {
				selected = append(selected, c)
			}
		}
	} else {
		for _, c := range cells {
			if c.row == 0 {
				selected = append(selected, c)
			}
		}
	}
	if len(selected) == 0 {
		return map[string]any{"status": "no_data"}
	}

	minCell := selected[0]
	maxCell := selected[0]
	sum := 0.0
	for _, c := range selected {
		sum += c.value
		if c.value < minCell.value {
			minCell = c
		}
		if c.value > maxCell.value {
			maxCell = c
		}
	}
	summary := map[string]any{
		"status": "ok",
		"min":    minCell.value,
		"avg":    sum / float64(len(selected)),
		"max":    maxCell.value,
	}
	if group == "d2d" {
		summary["min_pair"] = []int{minCell.row, minCell.col}
	} else {
		summary["min_gpu"] = minCell.col
	}
	return summary
}
