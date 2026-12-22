package tui

import (
	"fmt"
	"strings"

	"aisuan/internal/contract"
)

// splitLines 将文本按行切分并去掉末尾空行，保证滚动窗口计算简单。
func splitLines(s string) []string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// scrollWindow 返回 lines 在 [offset, offset+height) 内的可见行，自动夹取边界。
func scrollWindow(lines []string, offset, height int) (window []string, clamped int) {
	if height < 1 {
		height = 1
	}
	maxOffset := len(lines) - height
	if maxOffset < 0 {
		maxOffset = 0
	}
	if offset > maxOffset {
		offset = maxOffset
	}
	if offset < 0 {
		offset = 0
	}
	end := offset + height
	if end > len(lines) {
		end = len(lines)
	}
	if offset >= len(lines) {
		return nil, offset
	}
	return lines[offset:end], offset
}

// scrollIndicator 返回滚动位置提示（x/y 表示当前首行/总行数）。
func scrollIndicator(total, offset, height int) string {
	if total <= height {
		return ""
	}
	return fmt.Sprintf("（第 %d–%d 行 / 共 %d 行，↑/↓ 或 PgUp/PgDn 滚动）", offset+1, min(total, offset+height), total)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// stressToolDisplayName 将压测工具类型名映射为界面显示名（与底层 adapter.Type() 对应）。
func stressToolDisplayName(name string) string {
	switch name {
	case "gpuburn":
		return "gpu-burn"
	case "nvbandwidth":
		return "nvbandwidth"
	case "dcgm":
		return "dcgm"
	case "nccl-test":
		return "nccl-test"
	case "fieldiag":
		return "fieldiag"
	default:
		return name
	}
}

// stressToolTypes 返回可添加的压测工具类型（固定顺序，与 stress.Registry 一致）。
func stressToolTypes() []string {
	return []string{"gpuburn", "nvbandwidth", "dcgm", "nccl-test", "fieldiag"}
}

// cloneStressPlan 深拷贝压测计划，避免预设与编辑中的切片共享底层数组。
func cloneStressPlan(plan StressPlan) StressPlan {
	cp := StressPlan{TempGuard: plan.TempGuard}
	cp.Profile.Name = plan.Profile.Name
	cp.Profile.Tools = make([]contract.StressTool, len(plan.Profile.Tools))
	for i, t := range plan.Profile.Tools {
		ct := t
		if t.Args != nil {
			ct.Args = append([]string(nil), t.Args...)
		}
		cp.Profile.Tools[i] = ct
	}
	return cp
}

// moduleDisplayName 返回九个采集模块的中文展示名。
func moduleDisplayName(name string) string {
	switch name {
	case "cpu":
		return "处理器 CPU"
	case "memory":
		return "内存 Memory"
	case "disk":
		return "磁盘 Disk"
	case "network":
		return "网络 Network"
	case "gpu":
		return "GPU 显卡"
	case "bmc":
		return "BMC 管理控制器"
	case "raid":
		return "RAID 阵列"
	case "oem":
		return "OEM 厂商信息"
	case "psu":
		return "电源 PSU"
	default:
		return name
	}
}

// progressBar 渲染纯文本进度条。
func progressBar(done, total, width int) string {
	if total <= 0 || width <= 0 {
		return ""
	}
	filled := done * width / total
	if filled > width {
		filled = width
	}
	if filled < 0 {
		filled = 0
	}
	return "[" + strings.Repeat("#", filled) + strings.Repeat("-", width-filled) + "]"
}
