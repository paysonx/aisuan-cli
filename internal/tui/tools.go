package tui

import (
	"fmt"
	"strings"
)

// toolMenuItem 是测试工具二级菜单的一个条目。
type toolMenuItem struct {
	name  string // 类型名（与 stress adapter / CLI 参数一致）
	label string // 界面显示名
}

// toolMenuItems 定义五个测试工具（固定顺序）。
var toolMenuItems = []toolMenuItem{
	{name: "gpuburn", label: toolMenuLabel("gpuburn")},
	{name: "nvbandwidth", label: toolMenuLabel("nvbandwidth")},
	{name: "dcgm", label: toolMenuLabel("dcgm")},
	{name: "nccl-test", label: toolMenuLabel("nccl-test")},
	{name: "fieldiag", label: toolMenuLabel("fieldiag")},
}

// toolMenuLabel 将压测工具类型名映射为测试工具菜单的显示名。
func toolMenuLabel(name string) string {
	switch name {
	case "gpuburn":
		return "GPU Burn 压力测试"
	case "nvbandwidth":
		return "NVBandwidth 带宽测试"
	case "dcgm":
		return "DCGM 诊断"
	case "nccl-test":
		return "NCCL 性能测试"
	case "fieldiag":
		return "FieldDiag 现场诊断"
	default:
		return name
	}
}

// toolMenuModel 是测试工具二级菜单模型。
type toolMenuModel struct {
	cursor int
}

// renderToolsMenuBody 渲染测试工具二级菜单。
func renderToolsMenuBody(m appModel) string {
	var b strings.Builder
	b.WriteString(sectionStyle.Render("测试工具") + "\n")
	b.WriteString(promptStyle.Render("[?] 请选择工具: (↑/↓ 选择，Enter 进入参数，Esc 返回)") + "\n\n")
	for i, item := range toolMenuItems {
		cursor := "  "
		if i == m.toolsMenu.cursor {
			cursor = selectedStyle.Render("❯ ")
		}
		row := fmt.Sprintf("%s%-24s %s", cursor, item.label, dimStyle.Render(item.name))
		if i == m.toolsMenu.cursor {
			row = selectedStyle.Render(row)
		}
		b.WriteString(row + "\n")
	}
	if m.notice != "" {
		b.WriteString(warnStyle.Render(m.notice) + "\n")
	}
	b.WriteString("\n" + footerStyle.Render("↑/↓ 或 j/k 选择 · Enter 进入 · Esc 返回主菜单"))
	return b.String()
}
