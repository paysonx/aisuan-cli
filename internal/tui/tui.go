// Package tui 提供 aisuan 的交互式终端界面（Bubble Tea）。
//
// 这是演示性质的骨架：底层动作统一复用 internal/collector / internal/cli 的
// 同一套采集与渲染函数；CLI 尚未落地的压测 / 任务 / 复核 / 报告页面先显示
// 占位说明。当前内置四种布局骨架，用数字键 1/2/3/4 切换对比：
//  1 三栏（导航→列表→详情）  2 标签页（tabs）  3 分步向导（stepper）
//  4 标签页菜单 + 全屏详情（Enter 进入全屏，Esc 返回）
package tui

import (
	"context"
	"fmt"
	"os"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	"aisuan/internal/checktools"
	"aisuan/internal/cli"
	"aisuan/internal/collector"
	"aisuan/internal/contract"
)

// item 是导航列表与子列表共用的条目。
type item struct {
	id    string
	title string
	desc  string
}

func (i item) Title() string       { return i.title }
func (i item) Description() string { return i.desc }
func (i item) FilterValue() string { return i.title }

type focus int

const (
	focusNav focus = iota
	focusSub
	focusContent
)

const navWidth = 30

// Run 启动 TUI，返回进程退出码。
func Run() int {
	p := tea.NewProgram(newApp(), tea.WithAltScreen(), tea.WithMouseCellMotion())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "TUI 启动失败:", err)
		return contract.ExitError
	}
	return contract.ExitOK
}

// Command 返回 `aisuan tui` 子命令（由入口挂载到根命令）。
func Command() *cobra.Command {
	return &cobra.Command{
		Use:   "tui",
		Short: "进入交互式终端界面",
		RunE: func(cmd *cobra.Command, args []string) error {
			if code := Run(); code != contract.ExitOK {
				return cli.NewExitError(code, "")
			}
			return nil
		},
	}
}

// ---- 顶层 app：三种布局切换 ----

type layout int

const (
	layoutTree layout = iota
	layoutTabs
	layoutSteps
	layoutFull
)

func (l layout) name() string {
	switch l {
	case layoutTree:
		return "三栏"
	case layoutTabs:
		return "标签页"
	case layoutFull:
		return "全屏详情"
	default:
		return "分步向导"
	}
}

// app 持有四种布局，用 1/2/3/4 切换，各自保留独立状态。
type app struct {
	layout layout
	tree   session
	tabs   topModel
	steps  topModel
	full   fullModel
	width  int
	height int
}

func newApp() app {
	return app{
		layout: layoutTree,
		tree:   newSession(),
		tabs:   newTop(topTabs, navItemDefs()),
		steps:  newTop(topSteps, stepItemDefs()),
		full:   newFull(navItemDefs()),
		width:  120,
		height: 32,
	}
}

func (a app) Init() tea.Cmd { return nil }

func (a app) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = msg.Width, msg.Height
		a.tree.resize(msg.Width, msg.Height)
		a.tabs.resize(msg.Width, msg.Height)
		a.steps.resize(msg.Width, msg.Height)
		a.full.resize(msg.Width, msg.Height)
		return a, nil

	case tea.KeyMsg:
		if msg.Type == tea.KeyCtrlC {
			return a, tea.Quit
		}
		switch msg.String() {
		case "1":
			a.layout = layoutTree
			return a, nil
		case "2":
			a.layout = layoutTabs
			return a, nil
		case "3":
			a.layout = layoutSteps
			return a, nil
		case "4":
			a.layout = layoutFull
			return a, nil
		}
		return a.dispatch(msg)
	}
	return a, nil
}

func (a app) dispatch(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch a.layout {
	case layoutTree:
		m, cmd := a.tree.Update(msg)
		a.tree = m.(session)
		return a, cmd
	case layoutTabs:
		m, cmd := a.tabs.Update(msg)
		a.tabs = m.(topModel)
		return a, cmd
	case layoutSteps:
		m, cmd := a.steps.Update(msg)
		a.steps = m.(topModel)
		return a, cmd
	default:
		m, cmd := a.full.Update(msg)
		a.full = m.(fullModel)
		return a, cmd
	}
}

func (a app) View() string {
	layoutBar := layoutBarStyle.Render("布局：" + a.layout.name())
	var body string
	switch a.layout {
	case layoutTree:
		body = a.tree.View()
	case layoutTabs:
		body = a.tabs.View()
	case layoutSteps:
		body = a.steps.View()
	default:
		body = a.full.View()
	}
	switchHint := switchStyle.Render("按 1/2/3/4 切换布局：1 三栏 · 2 标签页 · 3 分步向导 · 4 全屏详情 · q/Ctrl-C 退出")
	return lipgloss.JoinVertical(lipgloss.Left, layoutBar, body, switchHint)
}

// ---- 命令树数据 ----

func navItemDefs() []item {
	return []item{
		{"hardware", "硬件查询", "CPU / 内存 / 磁盘 / 网卡 / GPU / BMC / RAID / OEM / 电源"},
		{"gpu", "GPU 分区", "info / nvlink / topo / p2p / ecc"},
		{"tools", "工具检查", "探测本机依赖工具是否齐全"},
		{"stress", "GPU 压测", "gpu-burn / nvbandwidth / dcgm 等（后续接入）"},
		{"task", "任务管理", "list / show / logs / cancel（后续接入）"},
		{"review", "人工复核", "录入验收结论（后续接入）"},
		{"report", "报告导出", "导出交付报告（后续接入）"},
	}
}

func navItems() []list.Item {
	defs := navItemDefs()
	items := make([]list.Item, len(defs))
	for i, d := range defs {
		items[i] = d
	}
	return items
}

func stepItemDefs() []item {
	return []item{
		{"hardware", "① 硬件采集", "九大模块 + 工具检测 + GPU 分区"},
		{"stress", "② GPU 压测", "gpu-burn / nvbandwidth / dcgm（后续接入）"},
		{"review", "③ 人工复核", "对照配置单录入验收结论（后续接入）"},
		{"report", "④ 报告导出", "交付报告 + JSON 证据（后续接入）"},
	}
}

func subItemDefs(navID string) []item {
	switch navID {
	case "hardware":
		return []item{
			{"all", "全部模块", "一次采集九大模块"},
			{"cpu", "CPU", "型号 / 插槽 / 核心 / 线程 / 频率"},
			{"memory", "内存", "容量 / 槽位 / 频率 / 厂商"},
			{"disk", "磁盘", "型号 / 容量 / 固件 / SMART"},
			{"network", "网卡", "型号 / 速率 / PCIe / ConnectX"},
			{"gpu", "GPU", "型号 / 显存 / 温度 / 功耗 / ECC"},
			{"bmc", "BMC", "固件 / 传感器 / 风扇 / 电源"},
			{"raid", "RAID", "控制器 / 逻辑盘 / 物理盘"},
			{"oem", "OEM 信息", "服务器名称 / 序列号 / 版本"},
			{"psu", "电源", "PSU 状态与读数"},
		}
	case "gpu":
		return []item{
			{"info", "info", "GPU 基础信息（query-gpu 与 -q）"},
			{"nvlink", "nvlink", "NVLink 链路状态"},
			{"topo", "topo", "整机拓扑矩阵"},
			{"p2p", "p2p", "PCIe/NVLink P2P 矩阵"},
			{"ecc", "ecc", "ECC 参数树表"},
		}
	case "tools":
		return []item{
			{"run", "执行工具检测", "运行 check-tools 并显示结果"},
		}
	}
	return nil
}

func subItems(navID string) []list.Item {
	defs := subItemDefs(navID)
	items := make([]list.Item, 0, len(defs))
	for _, d := range defs {
		items = append(items, d)
	}
	return items
}

func placeholder(navID string) string {
	switch navID {
	case "stress":
		return "GPU 压测\n\nCLI 尚未落地。落地后，这里复用同一套 internal/task 任务接口：\n菜单选择 gpu-burn / nvbandwidth / dcgm / nccl-test / fieldiag，\n设置参数后启动 systemd 后台任务，并实时跟随日志。"
	case "task":
		return "任务管理\n\nCLI 尚未落地。落地后，这里展示任务列表（ID / 类型 / 状态 / 起止时间），\n支持查看详情、实时跟随日志、取消运行中的任务。"
	case "review":
		return "人工复核\n\nCLI 尚未落地。落地后，这里让工程师对照配置单、压测结果和客户要求，\n录入通过 / 不通过 / 暂缓 的验收结论。"
	case "report":
		return "报告导出\n\nCLI 尚未落地。落地后，这里导出 Markdown 报告与 JSON 结构化证据。"
	default:
		return ""
	}
}

func subTitle(navID string) string {
	switch navID {
	case "hardware":
		return "选择查询模块"
	case "gpu":
		return "选择 GPU 分区"
	case "tools":
		return "工具检查"
	}
	return ""
}

func displayName(id string) string {
	for _, it := range subItems("hardware") {
		if it.(item).id == id {
			return it.(item).title
		}
	}
	return id
}

// ---- 内容生成（三种布局共用）----

func hardwareContent(name string) (title, content string) {
	var names []string
	if name != "all" {
		names = []string{name}
	}
	report, err := collector.CollectReport(context.Background(), contract.ModeMock, names)
	if err != nil {
		return "硬件查询", "采集失败: " + err.Error()
	}
	return "硬件查询 · " + displayName(name), cli.RenderReportText(report)
}

func gpuContent(section string) (title, content string) {
	report, err := collector.CollectReport(context.Background(), contract.ModeMock, []string{"gpu"})
	if err != nil {
		return "GPU 分区 · " + section, "采集失败: " + err.Error()
	}
	return "GPU 分区 · " + section, cli.RenderGPUSectionText(report.Modules["gpu"], section)
}

func toolsContent() (title, content string) {
	tools := checktools.Detect(collector.RequiredTools(), nil)
	return "工具检查", cli.RenderToolchainText(tools)
}

// ---- 列表与样式（三种布局共用）----

func newList(items []list.Item, title string, width, height int) list.Model {
	d := list.NewDefaultDelegate()
	d.Styles.SelectedTitle = lipgloss.NewStyle().
		Foreground(lipgloss.Color("205")).
		Border(lipgloss.NormalBorder(), false, false, false, true).
		BorderForeground(lipgloss.Color("205")).
		PaddingLeft(1)
	d.Styles.SelectedDesc = lipgloss.NewStyle().
		Foreground(lipgloss.Color("244")).
		PaddingLeft(1)

	l := list.New(items, d, width, height)
	l.SetShowHelp(false)
	l.SetShowStatusBar(false)
	l.SetFilteringEnabled(false)
	l.Title = title
	return l
}

var (
	headerStyle     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("205")).Padding(0, 1)
	hintStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Padding(0, 1)
	paneStyle       = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("62")).Padding(0, 1)
	titleBar        = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("105")).Padding(0, 1)
	footerStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Padding(0, 1)
	layoutBarStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220")).Background(lipgloss.Color("235")).Padding(0, 1)
	switchStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Padding(0, 1)
	tabStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("244")).Padding(0, 1)
	activeTabStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("15")).Background(lipgloss.Color("62")).Padding(0, 1)
	doneStepStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("42")).Padding(0, 1)
	activeStepStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("15")).Background(lipgloss.Color("205")).Padding(0, 1)
	todoStepStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("244")).Padding(0, 1)
	arrowStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Padding(0, 1)
)
