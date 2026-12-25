package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"aisuan/internal/contract"
)

// mainMenuItem 是主菜单的一个入口。
type mainMenuItem struct {
	label string
	key   string
}

// mainMenuItems 是五入口主菜单的固定顺序。
var mainMenuItems = []mainMenuItem{
	{"系统信息", "s"},
	{"交付流程", "d"},
	{"测试工具", "t"},
	{"历史日志", "l"},
	{"退出", "q"},
}

// renderTopBarInfo 返回所有界面共用的两行运行信息（机器、当前 run、状态文件）。
func renderTopBarInfo(cfg Config, st *contract.DeliveryState) (string, string) {
	done := 0
	for _, p := range contract.Phases() {
		if phaseStatus(st, p) == contract.PhaseDone {
			done++
		}
	}
	run := strings.TrimSpace(cfg.RunID)
	if run == "" {
		run = "自动（最近一次）"
	}
	line2 := topBarStyle.Render(fmt.Sprintf("机器: %s · 当前运行: %s · 已完成 %d/%d", cfg.MachineID, run, done, len(contract.Phases())))
	line3 := pathStyle.Render(fmt.Sprintf("状态文件: %s · 运行目录: %s", statePathFor(cfg), cfg.runDir()))
	return line2, line3
}

// renderTopBar 返回所有界面共用的顶部信息：机器标识、当前 run 与状态文件位置。
func renderTopBar(cfg Config, st *contract.DeliveryState) string {
	line1 := titleStyle.Render("AISUAN 交付工具链 · TUI")
	line2, line3 := renderTopBarInfo(cfg, st)
	return lipgloss.JoinVertical(lipgloss.Left, line1, line2, line3)
}

// renderMenuHeader 返回主菜单头部：终端空间足够时展示 AISUAN 块字字标，
// 否则退回单行标题。字标只在主菜单出现，不占用次级页/分区页的正文高度。
func renderMenuHeader(m appModel) string {
	line2, line3 := renderTopBarInfo(m.cfg, m.state)
	if logo := renderLogo(m.width, m.height); logo != "" {
		subtitle := titleStyle.Render("交付工具链 · TUI")
		return lipgloss.JoinVertical(lipgloss.Left, logo, subtitle, line2, line3)
	}
	return lipgloss.JoinVertical(lipgloss.Left, titleStyle.Render("AISUAN 交付工具链 · TUI"), line2, line3)
}

// renderMainMenuBody 渲染五入口主菜单（纯函数，便于测试）。
func renderMainMenuBody(m appModel) string {
	var b strings.Builder
	b.WriteString(promptStyle.Render("[?] 请选择: (↑/↓ 或 j/k 移动，Enter 确认，字母快捷键直达)") + "\n\n")
	for i, item := range mainMenuItems {
		cursor := "  "
		if i == m.cursor {
			cursor = selectedStyle.Render("❯ ")
		}
		row := fmt.Sprintf("%s%s%s", cursor, item.label, dimStyle.Render(fmt.Sprintf("  [%s]", item.key)))
		if i == m.cursor {
			row = selectedStyle.Render(row)
		}
		b.WriteString(row + "\n")
	}
	if m.loadErr != "" {
		b.WriteString("\n" + errorStyle.Render("状态文件读取失败: "+m.loadErr) + "\n")
	}
	if m.notice != "" {
		b.WriteString(warnStyle.Render(m.notice) + "\n")
	}
	b.WriteString("\n" + footerStyle.Render("↑/↓ 或 j/k 选择 · Enter 进入 · r 刷新状态 · q 退出"))
	return b.String()
}

// placeholderScreen 是系统信息/测试工具/历史日志二级入口的占位页，
// 仅提供标题与返回/退出路由；业务内容由 Task 7–11 替换为真实模型。
type placeholderScreen struct {
	title string
}

func (p placeholderScreen) View(width, height int) string {
	return sectionStyle.Render(p.title) + "\n\n" + dimStyle.Render("该功能将在后续版本提供。按 Esc 返回主菜单。") + "\n"
}
