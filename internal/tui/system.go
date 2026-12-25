package tui

import (
	"context"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"aisuan/internal/contract"
)

// systemMenuItem 是系统信息菜单的单个条目：九个硬件模块（固定顺序）。
type systemMenuItem struct {
	module string
	label  string
	hasSub bool // GPU 显卡带 ▸ 标记，进入 GPU 子菜单
}

// systemMenuItems 定义九个硬件条目（固定顺序；无"全部硬件"入口）。
var systemMenuItems = []systemMenuItem{
	{module: "oem", label: moduleDisplayName("oem")},
	{module: "cpu", label: moduleDisplayName("cpu")},
	{module: "memory", label: moduleDisplayName("memory")},
	{module: "gpu", label: moduleDisplayName("gpu"), hasSub: true},
	{module: "disk", label: moduleDisplayName("disk")},
	{module: "raid", label: moduleDisplayName("raid")},
	{module: "network", label: moduleDisplayName("network")},
	{module: "bmc", label: moduleDisplayName("bmc")},
	{module: "psu", label: moduleDisplayName("psu")},
}

// gpuMenuItem 是 GPU 子菜单的单个分段。
type gpuMenuItem struct {
	section string
	label   string
}

// gpuMenuItems 定义五个 GPU 分段（固定顺序，与 validGPUSection 对应）。
var gpuMenuItems = []gpuMenuItem{
	{section: "info", label: "GPU 基础信息"},
	{section: "nvlink", label: "NVLink 链路状态"},
	{section: "topo", label: "GPU 互联拓扑"},
	{section: "p2p", label: "P2P 通信矩阵"},
	{section: "ecc", label: "ECC 错误统计"},
}

// systemMenuModel 是系统信息二级菜单模型。
type systemMenuModel struct {
	cursor int
}

// gpuMenuModel 是 GPU 子菜单模型。
type gpuMenuModel struct {
	cursor int
}

// hardwareQueryMsg 是 QueryHardware 异步执行完成的消息；page 标识页面实例（跨页丢弃），
// token 标识同一页面实例内的查询序号（重新查询丢弃旧响应）。
type hardwareQueryMsg struct {
	page   *hardwareResultPage
	token  uint64
	result HardwareResult
	err    error
}

// hardwareResultPage 是只读硬件查询结果页：异步加载、错误与滚动，不写任何状态。
type hardwareResultPage struct {
	module  string
	section string
	title   string
	parent  screen // Esc 返回的上级界面（GPU 分段回 GPU 子菜单，其余回系统信息）

	backend Backend
	loading bool
	result  *HardwareResult
	err     error
	token   uint64
	offset  int
	width   int
	height  int
	notice  string // 加载中 r 被忽略时的一次性提示
}

// newHardwareResultPage 构造结果页（未发起查询；调用方需自行 startQuery）。
func newHardwareResultPage(backend Backend, module, section, title string, parent screen) *hardwareResultPage {
	return &hardwareResultPage{
		module:  module,
		section: section,
		title:   title,
		parent:  parent,
		backend: backend,
	}
}

// startQuery 递增 token、进入 loading 态并发起异步查询；不保留旧结果。
func (p *hardwareResultPage) startQuery() tea.Cmd {
	p.token++
	token := p.token
	p.loading = true
	p.result = nil
	p.err = nil
	p.offset = 0
	p.notice = ""
	return func() tea.Msg {
		res, err := p.backend.QueryHardware(context.Background(), HardwareQuery{Module: p.module, GPUSection: p.section})
		return hardwareQueryMsg{page: p, token: token, result: res, err: err}
	}
}

func (p *hardwareResultPage) Update(msg tea.Msg) (*hardwareResultPage, tea.Cmd) {
	switch msg := msg.(type) {
	case hardwareQueryMsg:
		if msg.page != p || msg.token != p.token {
			return p, nil // 跨页或过期响应丢弃
		}
		p.loading = false
		p.notice = ""
		p.offset = 0 // 响应到达时重置滚动偏移，避免加载期滚动残留
		if msg.err != nil {
			p.err = msg.err
			p.result = nil
			return p, nil
		}
		p.result = &msg.result
		p.err = nil
		return p, nil
	case tea.WindowSizeMsg:
		p.width, p.height = msg.Width, msg.Height
		return p, nil
	case tea.KeyMsg:
		switch msg.String() {
		case "r":
			if p.loading {
				p.notice = "正在查询"
				return p, nil
			}
			return p, p.startQuery()
		case "up", "k":
			if p.offset > 0 {
				p.offset--
			}
		case "down", "j":
			p.offset++
		case "pgup":
			p.offset -= 10
			if p.offset < 0 {
				p.offset = 0
			}
		case "pgdown":
			p.offset += 10
		}
	}
	return p, nil
}

// View 渲染结果页：标题、加载/错误/结果态、滚动窗口与操作提示。
func (p *hardwareResultPage) View(width, height int) string {
	p.width = width
	p.height = height
	var b strings.Builder
	b.WriteString(sectionStyle.Render(p.title) + "\n\n")
	switch {
	case p.loading:
		b.WriteString(noticeStyle.Render("状态: 采集中…") + "\n")
		if p.notice != "" {
			b.WriteString(warnStyle.Render(p.notice) + "\n")
		}
	case p.err != nil:
		b.WriteString(errorStyle.Render("状态: 失败") + "\n")
		b.WriteString(p.err.Error() + "\n")
	case p.result != nil:
		b.WriteString(hardwareStatusLine(p.result.Status) + "\n\n")
		lines := splitLines(p.result.Text)
		bodyH := height - 6
		if bodyH < 3 {
			bodyH = 3
		}
		window, offset := scrollWindow(lines, p.offset, bodyH)
		p.offset = offset
		for _, ln := range window {
			b.WriteString(clipLine(ln, width) + "\n")
		}
		if ind := scrollIndicator(len(lines), offset, bodyH); ind != "" {
			b.WriteString(dimStyle.Render(ind) + "\n")
		}
	}
	b.WriteString("\n" + footerStyle.Render("↑/↓ 或 PgUp/PgDn 滚动 · r 重新查询 · Esc 返回 "+p.backLabel()))
	return b.String()
}

// backLabel 返回 Esc 目标界面的简短名称。
func (p *hardwareResultPage) backLabel() string {
	if p.parent == screenGPU {
		return "GPU 子菜单"
	}
	return "系统信息"
}

// hardwareStatusLabel 将模块级状态映射为结果页展示文案（与分区状态文案独立）。
func hardwareStatusLabel(st contract.ModuleStatus) string {
	switch st {
	case contract.ModuleOK:
		return "完成"
	case contract.ModulePartial:
		return "部分异常"
	case contract.ModuleMissing:
		return "缺失"
	case contract.ModuleError:
		return "失败"
	default:
		if st == "" {
			return "未知"
		}
		return string(st)
	}
}

// hardwareStatusLine 渲染带颜色的「状态: xx」行。
func hardwareStatusLine(st contract.ModuleStatus) string {
	text := "状态: " + hardwareStatusLabel(st)
	switch st {
	case contract.ModuleOK:
		return okStyle.Render(text)
	case contract.ModuleError:
		return errorStyle.Render(text)
	default:
		return warnStyle.Render(text)
	}
}

// clipLine 按终端显示宽度截断一行：ANSI 转义序列不占显示宽度且不会被截断，
// 宽字符（中文等）按两格计算，避免长表头被提前裁掉或超宽溢出。
func clipLine(s string, width int) string {
	if width <= 0 {
		return ""
	}
	return ansi.Truncate(s, width, "")
}

// renderSystemMenuBody 渲染系统信息二级菜单。
func renderSystemMenuBody(m appModel) string {
	var b strings.Builder
	b.WriteString(sectionStyle.Render("系统信息") + "\n")
	for i, item := range systemMenuItems {
		cursor := "  "
		if i == m.systemMenu.cursor {
			cursor = selectedStyle.Render("> ")
		}
		label := item.label
		if item.hasSub {
			label += " ▸"
		}
		row := cursor + label
		if i == m.systemMenu.cursor {
			row = selectedStyle.Render(row)
		}
		b.WriteString(row + "\n")
	}
	if m.notice != "" {
		b.WriteString(warnStyle.Render(m.notice) + "\n")
	}
	b.WriteString("\n" + footerStyle.Render("↑/↓ 或 j/k 选择 · Enter 进入 · Esc 返回主菜单 · q 退出"))
	return b.String()
}

// renderGPUMenuBody 渲染 GPU 子菜单。
func renderGPUMenuBody(m appModel) string {
	var b strings.Builder
	b.WriteString(sectionStyle.Render("GPU 显卡") + "\n")
	for i, item := range gpuMenuItems {
		cursor := "  "
		if i == m.gpuMenu.cursor {
			cursor = selectedStyle.Render("> ")
		}
		row := cursor + item.label
		if i == m.gpuMenu.cursor {
			row = selectedStyle.Render(row)
		}
		b.WriteString(row + "\n")
	}
	if m.notice != "" {
		b.WriteString(warnStyle.Render(m.notice) + "\n")
	}
	b.WriteString("\n" + footerStyle.Render("↑/↓ 或 j/k 选择 · Enter 进入 · Esc 返回系统信息"))
	return b.String()
}
