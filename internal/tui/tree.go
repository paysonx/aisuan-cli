package tui

import (
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type rightMode int

const (
	rightList rightMode = iota
	rightContent
)

// session 是「三栏」布局的 model：左导航 → 中间子列表 → 右内容。
type session struct {
	nav          list.Model
	sub          list.Model
	content      viewport.Model
	focus        focus
	right        rightMode
	contentTitle string
	width        int
	height       int
}

func newSession() session {
	nav := newList(navItems(), "AISUAN", navWidth, 20)
	sub := newList([]list.Item{}, "", 34, 20)
	content := viewport.New(80, 20)
	content.SetContent("在左侧选择功能，按 Enter 进入。")

	m := session{
		nav:     nav,
		sub:     sub,
		content: content,
		focus:   focusNav,
		right:   rightContent,
		width:   120,
		height:  32,
	}
	m.syncRight()
	return m
}

func (m session) Init() tea.Cmd { return nil }

func (m session) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.resize(msg.Width, msg.Height)
		return m, nil

	case tea.KeyMsg:
		if msg.Type == tea.KeyCtrlC {
			return m, tea.Quit
		}
		switch m.focus {
		case focusNav:
			return m.updateNav(msg)
		case focusSub:
			return m.updateSub(msg)
		case focusContent:
			return m.updateContent(msg)
		}
	}
	return m, nil
}

func (m session) updateNav(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q":
		return m, tea.Quit
	case "enter":
		return m.activateNav()
	case "right", "tab":
		if m.right == rightList {
			m.focus = focusSub
		} else {
			m.focus = focusContent
		}
		return m, nil
	}

	var cmd tea.Cmd
	m.nav, cmd = m.nav.Update(msg)
	m.syncRight()
	return m, cmd
}

func (m session) updateSub(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "left":
		m.focus = focusNav
		return m, nil
	case "enter":
		return m.activateSub()
	}

	var cmd tea.Cmd
	m.sub, cmd = m.sub.Update(msg)
	return m, cmd
}

func (m session) updateContent(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "left":
		if m.currentNavHasList() {
			m.focus = focusSub
			m.syncRight()
		} else {
			m.focus = focusNav
		}
		return m, nil
	case "tab":
		m.focus = focusNav
		return m, nil
	}

	var cmd tea.Cmd
	m.content, cmd = m.content.Update(msg)
	return m, cmd
}

func (m session) activateNav() (tea.Model, tea.Cmd) {
	switch m.currentNavID() {
	case "hardware", "gpu", "tools":
		m.focus = focusSub
		m.syncRight()
	default:
		m.contentTitle = m.currentNavItem().title
		m.content.SetContent(placeholder(m.currentNavID()))
		m.content.GotoTop()
		m.right = rightContent
		m.focus = focusContent
	}
	return m, nil
}

func (m session) activateSub() (tea.Model, tea.Cmd) {
	sel, ok := m.sub.SelectedItem().(item)
	if !ok {
		return m, nil
	}
	switch m.currentNavID() {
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

func (m *session) showHardware(name string) {
	t, c := hardwareContent(name)
	m.contentTitle = t
	m.content.SetContent(c)
	m.content.GotoTop()
	m.right = rightContent
}

func (m *session) showGPU(section string) {
	t, c := gpuContent(section)
	m.contentTitle = t
	m.content.SetContent(c)
	m.content.GotoTop()
	m.right = rightContent
}

func (m *session) showTools() {
	t, c := toolsContent()
	m.contentTitle = t
	m.content.SetContent(c)
	m.content.GotoTop()
	m.right = rightContent
}

// ---- 布局与视图 ----

func (m *session) resize(w, h int) {
	m.width, m.height = w, h
	m.nav.SetWidth(navWidth)
	m.nav.SetHeight(h - 6)
	m.sub.SetWidth(34)
	m.sub.SetHeight(h - 6)
	m.content.Width = w - navWidth - 6
	m.content.Height = h - 8
}

func (m *session) syncRight() {
	navID := m.currentNavID()
	switch navID {
	case "hardware", "gpu", "tools":
		m.sub = newList(subItems(navID), subTitle(navID), 34, m.sub.Height())
		m.right = rightList
	default:
		m.contentTitle = m.currentNavItem().title
		m.content.SetContent(placeholder(navID))
		m.content.GotoTop()
		m.right = rightContent
	}
}

func (m session) currentNavID() string {
	return m.currentNavItem().id
}

func (m session) currentNavItem() item {
	if sel, ok := m.nav.SelectedItem().(item); ok {
		return sel
	}
	return item{id: "", title: ""}
}

func (m session) currentNavHasList() bool {
	switch m.currentNavID() {
	case "hardware", "gpu", "tools":
		return true
	}
	return false
}

func (m session) View() string {
	header := headerStyle.Render("AISUAN 服务器交付验收 · 布局1：三栏（mock 数据）")
	hint := hintStyle.Render("↑/↓ 选择  Enter 进入  ←/→ 或 Tab 切换焦点  q 退出")

	navPane := paneStyle.Width(navWidth).Height(m.height - 6).Render(m.nav.View())

	var right string
	if m.right == rightList {
		right = paneStyle.Width(m.width - navWidth - 4).Height(m.height - 6).
			Render(titleBar.Render(subTitle(m.currentNavID())) + "\n" + m.sub.View())
	} else {
		right = paneStyle.Width(m.width - navWidth - 4).Height(m.height - 6).
			Render(titleBar.Render(m.contentTitle) + "\n" + m.content.View())
	}

	body := lipgloss.JoinHorizontal(lipgloss.Top, navPane, right)
	footer := footerStyle.Render(m.footerHints())
	return lipgloss.JoinVertical(lipgloss.Left, header, hint, body, footer)
}

func (m session) footerHints() string {
	switch m.focus {
	case focusNav:
		return "焦点：功能菜单"
	case focusSub:
		return "焦点：项目列表 · Esc/← 返回菜单"
	default:
		return "焦点：内容 · Esc/← 返回 · Tab 回菜单"
	}
}
