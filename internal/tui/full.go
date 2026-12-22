package tui

import (
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// fullModel 是「标签页菜单 + 全屏详情」布局（布局4）：
// 浏览态是一块干净的应用外壳（顶部 tab 条 + 中间菜单面板）；Enter 进入后整屏
// 显示日志 / 报告（详情层），Esc 返回菜单。子项不再用窄窄的 bubbles 列表，
// 而是渲染成一张铺满宽度的菜单面板，避免「列表 + 大片空白」的并排丑感。
type fullModel struct {
	items        []item
	active       int
	subActive    int // 当前子项索引（无子项时为 0）
	content      viewport.Model
	detail       bool // false=浏览菜单, true=全屏详情
	contentTitle string
	width        int
	height       int
}

func newFull(items []item) fullModel {
	m := fullModel{
		items:     items,
		active:    0,
		subActive: 0,
		content:   viewport.New(80, 20),
		width:     120,
		height:    32,
	}
	m.syncSub()
	return m
}

func (m fullModel) Init() tea.Cmd { return nil }

func (m fullModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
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

func (m fullModel) updateKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.detail {
		switch msg.String() {
		case "esc":
			m.detail = false
			return m, nil
		case "q":
			return m, tea.Quit
		}
		var cmd tea.Cmd
		m.content, cmd = m.content.Update(msg)
		return m, cmd
	}

	switch msg.String() {
	case "q":
		return m, tea.Quit
	case "left", "h", "p":
		m.active--
		m.clampActive()
		m.syncSub()
		return m, nil
	case "right", "l", "n":
		m.active++
		m.clampActive()
		m.syncSub()
		return m, nil
	case "up", "k":
		m.moveSub(-1)
		return m, nil
	case "down", "j":
		m.moveSub(1)
		return m, nil
	case "enter":
		return m.enterDetail()
	}
	return m, nil
}

func (m *fullModel) moveSub(delta int) {
	n := len(m.subs())
	if n == 0 {
		return
	}
	m.subActive += delta
	if m.subActive < 0 {
		m.subActive = 0
	}
	if m.subActive >= n {
		m.subActive = n - 1
	}
}

func (m fullModel) subs() []item {
	return subItemDefs(m.items[m.active].id)
}

func (m fullModel) hasSub() bool {
	return len(m.subs()) > 0
}

func (m fullModel) enterDetail() (tea.Model, tea.Cmd) {
	id := m.items[m.active].id
	if m.hasSub() {
		sel := m.subs()[m.subActive]
		switch id {
		case "hardware":
			m.showHardware(sel.id)
		case "gpu":
			m.showGPU(sel.id)
		case "tools":
			m.showTools()
		}
	} else {
		m.contentTitle = m.items[m.active].title
		if id == "review" {
			m.content.SetContent(reviewContent())
		} else {
			m.content.SetContent(placeholder(id))
		}
		m.content.GotoTop()
	}
	m.detail = true
	return m, nil
}

func (m *fullModel) showHardware(name string) {
	t, c := hardwareContent(name)
	m.contentTitle = t
	m.content.SetContent(c)
	m.content.GotoTop()
}

func (m *fullModel) showGPU(section string) {
	t, c := gpuContent(section)
	m.contentTitle = t
	m.content.SetContent(c)
	m.content.GotoTop()
}

func (m *fullModel) showTools() {
	t, c := toolsContent()
	m.contentTitle = t
	m.content.SetContent(c)
	m.content.GotoTop()
}

func (m *fullModel) clampActive() {
	if m.active < 0 {
		m.active = 0
	}
	if m.active >= len(m.items) {
		m.active = len(m.items) - 1
	}
}

func (m *fullModel) syncSub() {
	m.subActive = 0
}

func (m *fullModel) resize(w, h int) {
	m.width, m.height = w, h
	m.content.Width = w - 4
	m.content.Height = h - 6
}

// ---- 视图 ----

func (m fullModel) View() string {
	if m.detail {
		return m.detailView()
	}
	return m.browseView()
}

func (m fullModel) browseView() string {
	header := fullHeaderStyle.Render("AISUAN 服务器交付验收")
	tabBar := m.renderTabBar()
	body := m.renderMenu()
	footer := fullHintStyle.Render("←/→ 切换标签   ↑/↓ 选择   Enter 进入全屏   q 退出")
	return lipgloss.JoinVertical(lipgloss.Left, header, tabBar, body, footer)
}

func (m fullModel) detailView() string {
	header := fullHeaderStyle.Render("AISUAN 服务器交付验收 · " + m.contentTitle)
	body := menuPanelStyle.Width(m.width - 2).Height(m.height - 4).Render(m.content.View())
	footer := fullHintStyle.Render("Esc 返回菜单   ↑/↓ 滚动   q 退出")
	return lipgloss.JoinVertical(lipgloss.Left, header, body, footer)
}

func (m fullModel) renderTabBar() string {
	parts := make([]string, 0, len(m.items))
	for i, it := range m.items {
		s := tabInactiveStyle
		if i == m.active {
			s = tabActiveStyle
		}
		parts = append(parts, s.Render(it.title))
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, parts...)
}

func (m fullModel) renderMenu() string {
	lines := make([]string, 0, 8)
	lines = append(lines, menuTitleStyle.Render(m.items[m.active].title))
	if st := subTitle(m.items[m.active].id); st != "" {
		lines = append(lines, menuSubtitleStyle.Render(st))
	}
	lines = append(lines, "")

	if m.hasSub() {
		for i, it := range m.subs() {
			lines = append(lines, m.renderMenuItem(i, it))
		}
	} else {
		it := m.items[m.active]
		lines = append(lines, menuDescStyle.Render(it.desc))
		lines = append(lines, "")
		lines = append(lines, fullHintStyle.Render("按 Enter 进入查看"))
	}

	inner := lipgloss.JoinVertical(lipgloss.Left, lines...)
	return menuPanelStyle.Width(m.width - 2).Height(m.height - 5).Render(inner)
}

func (m fullModel) renderMenuItem(i int, it item) string {
	if i == m.subActive {
		title := selCursorStyle.Render("▸") + " " + selTitleStyle.Render(it.title)
		return lipgloss.JoinVertical(lipgloss.Left, title, menuDescStyle.Render(it.desc))
	}
	title := menuItemStyle.Render("  " + it.title)
	return lipgloss.JoinVertical(lipgloss.Left, title, menuDescStyle.Render(it.desc))
}

// reviewContent 是「人工复核」页的演示占位，展示真实产品形态下的录入界面与结论集合。
// 落地后此页会回写 contract.ReviewStatus 并调用 internal/report 的同一套状态函数。
func reviewContent() string {
	return `人工复核

交付工程师对照配置单、诊断记录、压测结果和客户要求，手动给出最终验收结论。

可录入的结论（四选一）：

  待复核      尚未给出结论，等待工程师处理
  人工通过    判定整机合格，可交付（终态）
  人工不通过  判定不合格，需复测后重新复核（生成新记录）
  暂缓交付    暂时搁置，可恢复为待复核

原则：软件只提供数据和异常提示，不自动判定整机合格。
压测「已完成」只说明任务跑完了，不等于机器合格。

（本页为演示占位，review 子命令落地后在此录入并回写状态。）`
}

// ---- 布局4 专属样式 ----

var (
	fullHeaderStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("205")).Padding(0, 1)
	fullHintStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Padding(0, 1)
	tabInactiveStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("244")).Padding(0, 1).MarginRight(1)
	tabActiveStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("15")).
				Border(lipgloss.NormalBorder(), false, false, true, false).
				BorderForeground(lipgloss.Color("205")).Padding(0, 1).MarginRight(1)
	menuPanelStyle    = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("62")).Padding(1)
	menuTitleStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("105")).Padding(0, 1)
	menuSubtitleStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Padding(0, 1)
	menuDescStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("240")).Padding(0, 1, 0, 4)
	menuItemStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("245")).Padding(0, 1)
	selCursorStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("205")).PaddingLeft(1)
	selTitleStyle     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("15")).Background(lipgloss.Color("235"))
)
