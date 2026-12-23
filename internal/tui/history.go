package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// historyMenuItem 是历史日志二级菜单的一个入口。
type historyMenuItem struct {
	label  string
	target screen
}

// historyMenuItems 是历史日志二级菜单的固定顺序：历史运行 / 压测任务 / 返回。
var historyMenuItems = []historyMenuItem{
	{"历史运行", screenRuns},
	{"压测任务", screenTasks},
	{"返回", screenMain},
}

// historyMenuModel 是历史日志二级菜单模型（仅光标与渲染，无异步状态）。
type historyMenuModel struct {
	cursor int
}

// renderHistoryMenuBody 渲染历史日志二级菜单。
func renderHistoryMenuBody(m appModel) string {
	var b strings.Builder
	b.WriteString(sectionStyle.Render("历史日志") + "\n")
	for i, item := range historyMenuItems {
		cursor := "  "
		if i == m.historyMenu.cursor {
			cursor = selectedStyle.Render("> ")
		}
		row := cursor + item.label
		if i == m.historyMenu.cursor {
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

// updateHistoryMenu 处理历史日志二级菜单按键。
func (m appModel) updateHistoryMenu(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.historyMenu == nil {
		m.historyMenu = &historyMenuModel{}
	}
	switch msg.String() {
	case "esc":
		m.screen = screenMain
		m.historyMenu = nil
		m.notice = ""
		return m, nil
	case "up", "k":
		if m.historyMenu.cursor > 0 {
			m.historyMenu.cursor--
		}
		return m, nil
	case "down", "j":
		if m.historyMenu.cursor < len(historyMenuItems)-1 {
			m.historyMenu.cursor++
		}
		return m, nil
	case "enter":
		return m.openHistoryCurrent()
	}
	return m, nil
}

// openHistoryCurrent 按历史日志菜单光标打开对应入口（返回项回到主菜单）。
func (m appModel) openHistoryCurrent() (tea.Model, tea.Cmd) {
	c := m.historyMenu.cursor
	if c < 0 || c >= len(historyMenuItems) {
		return m, nil
	}
	switch historyMenuItems[c].target {
	case screenRuns:
		return m.openRuns()
	case screenTasks:
		return m.openTaskList()
	case screenMain:
		m.screen = screenMain
		m.historyMenu = nil
		m.notice = ""
		return m, nil
	}
	return m, nil
}
