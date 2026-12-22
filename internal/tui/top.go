package tui

import (
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type topKind int

const (
	topTabs topKind = iota
	topSteps
)

// topModel 是「标签页（tabs）」与「分步向导（stepper）」共用的 model：
// 顶部一条导航（tab 或步骤）+ 下方「子列表 + 内容」两栏。
type topModel struct {
	kind         topKind
	items        []item
	active       int
	sub          list.Model
	content      viewport.Model
	focus        focus // focusSub 或 focusContent
	contentTitle string
	width        int
	height       int
}

func newTop(kind topKind, items []item) topModel {
	m := topModel{
		kind:    kind,
		items:   items,
		active:  0,
		sub:     newList([]list.Item{}, "", 34, 20),
		content: viewport.New(80, 20),
		focus:   focusSub,
		width:   120,
		height:  32,
	}
	m.content.SetContent("按 ↑/↓ 选择子项，Enter 查看详情。")
	m.syncRight()
	return m
}

func (m topModel) Init() tea.Cmd { return nil }

func (m topModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.resize(msg.Width, msg.Height)
		return m, nil
	case tea.KeyMsg:
		if msg.Type == tea.KeyCtrlC {
			return m, tea.Quit
		}
		return m.updateKey(msg)
	}
	return m, nil
}

func (m topModel) updateKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q":
		return m, tea.Quit
	case "left", "h", "p":
		m.active--
		m.clampActive()
		m.syncRight()
		return m, nil
	case "right", "l", "n":
		m.active++
		m.clampActive()
		m.syncRight()
		return m, nil
	case "tab":
		if m.hasSub() {
			if m.focus == focusSub {
				m.focus = focusContent
			} else {
				m.focus = focusSub
			}
		}
		return m, nil
	case "esc":
		if m.hasSub() {
			m.focus = focusSub
		}
		return m, nil
	case "enter":
		return m.activate()
	}

	if m.focus == focusSub && m.hasSub() {
		var cmd tea.Cmd
		m.sub, cmd = m.sub.Update(msg)
		return m, cmd
	}
	var cmd tea.Cmd
	m.content, cmd = m.content.Update(msg)
	return m, cmd
}

func (m topModel) activate() (tea.Model, tea.Cmd) {
	if !m.hasSub() {
		return m, nil
	}
	sel, ok := m.sub.SelectedItem().(item)
	if !ok {
		return m, nil
	}
	switch m.items[m.active].id {
	case "hardware":
		m.showHardware(sel.id)
	case "gpu":
		m.showGPU(sel.id)
	case "tools":
		m.showTools()
	}
	m.focus = focusContent
	return m, nil
}

func (m *topModel) showHardware(name string) {
	t, c := hardwareContent(name)
	m.contentTitle = t
	m.content.SetContent(c)
	m.content.GotoTop()
}

func (m *topModel) showGPU(section string) {
	t, c := gpuContent(section)
	m.contentTitle = t
	m.content.SetContent(c)
	m.content.GotoTop()
}

func (m *topModel) showTools() {
	t, c := toolsContent()
	m.contentTitle = t
	m.content.SetContent(c)
	m.content.GotoTop()
}

func (m topModel) hasSub() bool {
	switch m.items[m.active].id {
	case "hardware", "gpu", "tools":
		return true
	}
	return false
}

func (m *topModel) clampActive() {
	if m.active < 0 {
		m.active = 0
	}
	if m.active >= len(m.items) {
		m.active = len(m.items) - 1
	}
}

func (m *topModel) syncRight() {
	id := m.items[m.active].id
	m.contentTitle = m.items[m.active].title
	switch id {
	case "hardware", "gpu", "tools":
		m.sub = newList(subItems(id), subTitle(id), 34, m.sub.Height())
		m.focus = focusSub
		m.content.SetContent("按 ↑/↓ 选择子项，Enter 查看详情。")
		m.content.GotoTop()
	default:
		m.content.SetContent(placeholder(id))
		m.content.GotoTop()
		m.focus = focusContent
	}
}

func (m *topModel) resize(w, h int) {
	m.width, m.height = w, h
	m.sub.SetWidth(34)
	m.sub.SetHeight(h - 8)
	m.content.Width = w - 42
	m.content.Height = h - 8
}

// ---- 视图 ----

func (m topModel) renderTop() string {
	var parts []string
	for i, it := range m.items {
		var s lipgloss.Style
		switch m.kind {
		case topSteps:
			switch {
			case i < m.active:
				s = doneStepStyle
			case i == m.active:
				s = activeStepStyle
			default:
				s = todoStepStyle
			}
		default:
			if i == m.active {
				s = activeTabStyle
			} else {
				s = tabStyle
			}
		}
		parts = append(parts, s.Render(it.title))
		if m.kind == topSteps && i < len(m.items)-1 {
			parts = append(parts, arrowStyle.Render("─▶"))
		}
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, parts...)
}

func (m topModel) headerText() string {
	if m.kind == topSteps {
		return "AISUAN 服务器交付验收 · 布局3：分步向导（mock 数据）"
	}
	return "AISUAN 服务器交付验收 · 布局2：标签页（mock 数据）"
}

func (m topModel) hintText() string {
	if m.kind == topSteps {
		return "←/→ 或 p/n 切换步骤  ↑/↓ 选择  Enter 查看  Tab 切焦点  q 退出"
	}
	return "←/→ 切换标签  ↑/↓ 选择  Enter 查看  Tab 切焦点  q 退出"
}

func (m topModel) View() string {
	header := headerStyle.Render(m.headerText())
	hint := hintStyle.Render(m.hintText())
	top := m.renderTop()

	var body string
	if m.hasSub() {
		left := paneStyle.Width(34).Height(m.height - 8).Render(m.sub.View())
		right := paneStyle.Width(m.width - 42).Height(m.height - 8).
			Render(titleBar.Render(m.contentTitle) + "\n" + m.content.View())
		body = lipgloss.JoinHorizontal(lipgloss.Top, left, right)
	} else {
		body = paneStyle.Width(m.width - 4).Height(m.height - 8).
			Render(titleBar.Render(m.contentTitle) + "\n" + m.content.View())
	}

	footer := footerStyle.Render(m.footerHints())
	return lipgloss.JoinVertical(lipgloss.Left, header, hint, top, body, footer)
}

func (m topModel) footerHints() string {
	if m.focus == focusSub {
		return "焦点：子项目列表 · Enter 查看详情"
	}
	return "焦点：内容 · Esc 回到列表"
}
