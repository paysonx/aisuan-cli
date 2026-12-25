// Package tui 提供 aisuan 的交付工具链交互式终端界面（Bubble Tea）。
//
// 启动后直接进入系统信息硬件列表（OEM 厂商信息 / CPU / 内存 / GPU / 磁盘 /
// RAID 阵列 / 网络 / BMC 管理控制器 / 电源 PSU）；列表内 Enter 进入只读结果页，
// Esc 打开五入口主菜单（系统信息 / 交付流程 / 测试工具 / 历史日志 / 退出），
// 主菜单 s/d/t/l/q 直达，列表内 q 退出。
// 交付流程二级菜单列出六个分区与状态徽标，选中进入对应分区页；每页操作完成后
// 通过 flow.MarkPhase 落盘共用状态文件，CLI 与 TUI 因此可互相恢复进度。
// 系统信息提供只读硬件查询（含 GPU 分段子菜单），测试工具提供参数表单并启动任务，
// 历史日志提供历史运行详情与压测任务日志（只读浏览，取消需显式确认）。
package tui

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/cobra"

	"aisuan/internal/cli"
	"aisuan/internal/contract"
	"aisuan/internal/delivery"
	"aisuan/internal/flow"
	"aisuan/internal/machineid"
)

// DefaultRoot 是状态与交付产物的默认根目录（与 CLI / task.Store 约定一致）。
const DefaultRoot = "/var/lib/aisuan"

// Config 汇总 TUI 运行参数；测试可注入临时根目录、机器标识、假 Backend 与时钟。
type Config struct {
	Root         string
	MachineID    string
	RunID        string
	Backend      Backend
	Now          func() time.Time
	TickInterval time.Duration
}

func (c Config) normalized() Config {
	if c.Root == "" {
		c.Root = DefaultRoot
	}
	if c.MachineID == "" {
		c.MachineID = machineid.Resolve().ID
	}
	if c.RunID == "" {
		// 默认跟随最近一次交付运行目录（delivery.LatestRun），保持与 CLI 一致。
		c.RunID = ""
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.TickInterval <= 0 {
		c.TickInterval = time.Second
	}
	if c.Backend == nil {
		c.Backend = newDefaultBackend(c)
	}
	return c
}

func (c Config) statePath() string { return flow.StatePath(c.Root, c.MachineID) }

func (c Config) runDir() string {
	if id := strings.TrimSpace(c.RunID); id != "" && id != "run-1" {
		return filepath.Join(delivery.DeliveryBase(c.Root, c.MachineID), id)
	}
	if run, err := delivery.LatestRun(c.Root, c.MachineID); err == nil {
		return run
	}
	return filepath.Join(delivery.DeliveryBase(c.Root, c.MachineID), "（未创建）")
}

// 供 renderTopBar 等纯渲染函数使用的别名，避免重复拼路径。
func statePathFor(c Config) string { return c.statePath() }

// screen 标识当前顶层界面。
type screen int

const (
	screenMain screen = iota
	screenFlow
	screenSystem
	screenGPU
	screenTools
	screenToolForm
	screenTaskLog
	screenHistory
	screenRuns
	screenRunDetail
	screenTasks
	screenPage     // 六个现有交付分区页面
	screenHWResult // 只读硬件查询结果页
)

// escHandler 是可选的输入态 Esc 取消接口：页面实现后，输入编辑态第一次 Esc
// 仅取消当前编辑（consumed=true），第二次 Esc 才返回父级。
type escHandler interface {
	HandleEsc() (consumed bool, cmd tea.Cmd)
}

// phaseCompleteMsg 由分区页在动作成功后发出，由 app 统一落盘状态。
type phaseCompleteMsg struct {
	phase  contract.Phase
	detail string
	taskID string
	review *contract.ReviewRecord
}

// appModel 是 TUI 顶层模型。
type appModel struct {
	cfg           Config
	state         *contract.DeliveryState
	loadErr       string
	cursor        int // 主菜单光标（五项）
	flowMenu      *flowMenuModel
	historyMenu   *historyMenuModel
	runsPage      *runsListPage
	runDetailPage *runDetailPage
	taskList      *taskListPage
	page          page
	systemMenu    *systemMenuModel
	gpuMenu       *gpuMenuModel
	hwPage        *hardwareResultPage
	toolsMenu     *toolMenuModel
	toolForm      *toolFormModel
	taskLog       *taskLogPage
	screen        screen
	notice        string
	width         int
	height        int
}

// NewApp 构造五入口 TUI 顶层模型并加载共享状态文件。
func NewApp(cfg Config) appModel {
	cfg = cfg.normalized()
	m := appModel{cfg: cfg, width: 100, height: 30}
	m.reloadState()
	m.cursor = 0
	m.screen = screenSystem
	m.systemMenu = &systemMenuModel{cursor: 0}
	return m
}

// reloadState 从磁盘重读状态文件（CLI 或其它进程的修改也能看到）。
func (m *appModel) reloadState() {
	st, err := flow.LoadState(m.cfg.Root, m.cfg.MachineID)
	if err != nil {
		m.loadErr = err.Error()
		return
	}
	m.loadErr = ""
	m.state = st
}

func (m appModel) Init() tea.Cmd { return nil }

// Update 处理窗口、按键与分区页消息。
func (m appModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		if m.screen == screenHWResult && m.hwPage != nil {
			p, cmd := m.hwPage.Update(msg)
			m.hwPage = p
			return m, cmd
		}
		if m.screen == screenTaskLog && m.taskLog != nil {
			p, cmd := m.taskLog.Update(msg)
			m.taskLog = p
			return m, cmd
		}
		if m.screen == screenRuns && m.runsPage != nil {
			p, cmd := m.runsPage.Update(msg)
			m.runsPage = p
			return m, cmd
		}
		if m.screen == screenRunDetail && m.runDetailPage != nil {
			p, cmd := m.runDetailPage.Update(msg)
			m.runDetailPage = p
			return m, cmd
		}
		return m, nil
	case hardwareQueryMsg:
		if m.screen == screenHWResult && m.hwPage != nil && msg.page == m.hwPage {
			p, cmd := m.hwPage.Update(msg)
			m.hwPage = p
			return m, cmd
		}
		return m, nil
	case taskLogMsg:
		if m.screen == screenTaskLog && m.taskLog != nil && msg.page == m.taskLog {
			p, cmd := m.taskLog.Update(msg)
			m.taskLog = p
			return m, cmd
		}
		return m, nil
	case taskLogTickMsg:
		if m.screen == screenTaskLog && m.taskLog != nil && msg.page == m.taskLog {
			p, cmd := m.taskLog.Update(msg)
			m.taskLog = p
			return m, cmd
		}
		return m, nil
	case taskCancelMsg:
		if m.screen == screenTaskLog && m.taskLog != nil && msg.page == m.taskLog {
			p, cmd := m.taskLog.Update(msg)
			m.taskLog = p
			return m, cmd
		}
		return m, nil
	case runsListMsg:
		if m.screen == screenRuns && m.runsPage != nil && msg.page == m.runsPage {
			p, cmd := m.runsPage.Update(msg)
			m.runsPage = p
			return m, cmd
		}
		return m, nil
	case runDetailMsg:
		if m.screen == screenRunDetail && m.runDetailPage != nil && msg.page == m.runDetailPage {
			p, cmd := m.runDetailPage.Update(msg)
			m.runDetailPage = p
			return m, cmd
		}
		return m, nil
	case taskListMsg:
		if m.screen == screenTasks && m.taskList != nil && msg.page == m.taskList {
			p, cmd := m.taskList.Update(msg)
			m.taskList = p
			return m, cmd
		}
		return m, nil
	case toolStartMsg:
		return m.handleToolStart(msg)
	case phaseCompleteMsg:
		return m.completePhase(msg)
	case tea.KeyMsg:
		if msg.Type == tea.KeyCtrlC {
			return m, tea.Quit
		}
		return m.routeKey(msg)
	}
	if m.screen == screenPage && m.page != nil {
		p, cmd := m.page.Update(msg)
		m.page = p
		return m, cmd
	}
	return m, nil
}

// routeKey 按当前 screen 把按键路由到对应界面。
func (m appModel) routeKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch m.screen {
	case screenMain:
		return m.updateMainMenu(msg)
	case screenFlow:
		return m.updateFlowMenu(msg)
	case screenPage:
		return m.updatePage(msg)
	case screenSystem:
		return m.updateSystemMenu(msg)
	case screenGPU:
		return m.updateGPUMenu(msg)
	case screenHWResult:
		return m.updateHWResult(msg)
	case screenTools:
		return m.updateToolsMenu(msg)
	case screenToolForm:
		return m.updateToolForm(msg)
	case screenTaskLog:
		return m.updateTaskLog(msg)
	case screenHistory:
		return m.updateHistoryMenu(msg)
	case screenRuns:
		return m.updateRuns(msg)
	case screenRunDetail:
		return m.updateRunDetail(msg)
	case screenTasks:
		return m.updateTaskList(msg)
	}
	return m, nil
}

func (m appModel) updateMainMenu(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q":
		return m, tea.Quit
	case "r":
		m.reloadState()
		return m, nil
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}
		return m, nil
	case "down", "j":
		if m.cursor < len(mainMenuItems)-1 {
			m.cursor++
		}
		return m, nil
	case "s":
		m.cursor = 0
		return m.openSystemMenu()
	case "d":
		m.cursor = 1
		return m.openFlow()
	case "t":
		m.cursor = 2
		return m.openToolsMenu()
	case "l":
		m.cursor = 3
		return m.openHistoryMenu()
	case "enter":
		return m.openMainCurrent()
	}
	return m, nil
}

// openMainCurrent 按主菜单光标打开对应入口。
func (m appModel) openMainCurrent() (tea.Model, tea.Cmd) {
	switch m.cursor {
	case 0:
		return m.openSystemMenu()
	case 1:
		return m.openFlow()
	case 2:
		return m.openToolsMenu()
	case 3:
		return m.openHistoryMenu()
	case 4:
		return m, tea.Quit
	}
	return m, nil
}

func (m appModel) openFlow() (tea.Model, tea.Cmd) {
	m.screen = screenFlow
	m.flowMenu = newFlowMenuModel(m.state)
	m.notice = ""
	return m, nil
}

// openHistoryMenu 打开历史日志二级菜单。
func (m appModel) openHistoryMenu() (tea.Model, tea.Cmd) {
	m.screen = screenHistory
	m.historyMenu = &historyMenuModel{}
	m.runsPage = nil
	m.runDetailPage = nil
	m.taskList = nil
	m.flowMenu = nil
	m.notice = ""
	return m, nil
}

// openRuns 进入历史运行列表并返回首次加载命令（保留 historyMenu 以便 Esc 返回）。
func (m appModel) openRuns() (tea.Model, tea.Cmd) {
	m.screen = screenRuns
	p := newRunsListPage(m.cfg.Backend)
	m.runsPage = p
	m.notice = ""
	return m, p.load()
}

// openRunDetail 进入历史运行详情并返回首次加载命令（保留 runsPage 以便 Esc 返回）。
func (m appModel) openRunDetail() (tea.Model, tea.Cmd) {
	if m.runsPage == nil {
		return m, nil
	}
	name := m.runsPage.selectedRun()
	if name == "" {
		m.notice = "列表为空，无可查看的运行"
		return m, nil
	}
	m.screen = screenRunDetail
	p := newRunDetailPage(m.cfg.Backend, name)
	m.runDetailPage = p
	m.notice = ""
	return m, p.load()
}

// openTaskList 进入压测任务列表并返回首次加载命令（保留 historyMenu 以便 Esc 返回）。
func (m appModel) openTaskList() (tea.Model, tea.Cmd) {
	m.screen = screenTasks
	p := newTaskListPage(m.cfg.Backend)
	m.taskList = p
	m.notice = ""
	return m, p.load()
}

// openSystemMenu 打开系统信息二级菜单。
func (m appModel) openSystemMenu() (tea.Model, tea.Cmd) {
	m.screen = screenSystem
	m.systemMenu = &systemMenuModel{}
	m.gpuMenu = nil
	m.hwPage = nil
	m.flowMenu = nil
	m.notice = ""
	return m, nil
}

// openGPUMenu 打开 GPU 子菜单（保留 systemMenu 以便 Esc 返回）。
func (m appModel) openGPUMenu() (tea.Model, tea.Cmd) {
	m.screen = screenGPU
	m.gpuMenu = &gpuMenuModel{}
	m.hwPage = nil
	m.notice = ""
	return m, nil
}

// openHWResult 进入只读硬件查询结果页并返回首次查询命令。
func (m appModel) openHWResult(module, section, title string, parent screen) (tea.Model, tea.Cmd) {
	m.screen = screenHWResult
	p := newHardwareResultPage(m.cfg.Backend, module, section, title, parent)
	m.hwPage = p
	m.notice = ""
	return m, p.startQuery()
}

// openToolsMenu 打开测试工具二级菜单。
func (m appModel) openToolsMenu() (tea.Model, tea.Cmd) {
	m.screen = screenTools
	m.toolsMenu = &toolMenuModel{}
	m.toolForm = nil
	m.taskLog = nil
	m.flowMenu = nil
	m.notice = ""
	return m, nil
}

// openToolForm 打开指定工具的参数表单（保留 toolsMenu 以便 Esc 返回）。
func (m appModel) openToolForm(tool string) (tea.Model, tea.Cmd) {
	m.screen = screenToolForm
	m.toolForm = newToolFormModel(tool, m.cfg.Backend)
	m.notice = ""
	return m, nil
}

// openTaskLog 进入任务日志页（异步读取摘要与日志，Task 9 完整实现）。
func (m appModel) openTaskLog(tool, label, taskID string, origin screen, notice string) (tea.Model, tea.Cmd) {
	m.screen = screenTaskLog
	p := newTaskLogPage(m.cfg.Backend, taskID, origin, m.cfg.TickInterval)
	p.tool = tool
	p.label = label
	p.title = taskLogTitle(origin, label, taskID)
	p.notice = notice
	m.taskLog = p
	m.toolForm = nil
	m.notice = ""
	return m, p.load()
}

func (m appModel) updateFlowMenu(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.flowMenu == nil {
		m.flowMenu = newFlowMenuModel(m.state)
	}
	switch msg.String() {
	case "esc":
		m.screen = screenMain
		m.flowMenu = nil
		m.notice = ""
		return m, nil
	case "r":
		m.reloadState()
		return m, nil
	case "up", "k":
		if m.flowMenu.cursor > 0 {
			m.flowMenu.cursor--
		}
		return m, nil
	case "down", "j":
		if m.flowMenu.cursor < len(contract.Phases())-1 {
			m.flowMenu.cursor++
		}
		return m, nil
	case "enter":
		return m.openFlowPhase()
	}
	return m, nil
}

func (m appModel) openFlowPhase() (tea.Model, tea.Cmd) {
	if m.flowMenu == nil {
		return m, nil
	}
	phases := contract.Phases()
	c := m.flowMenu.cursor
	if c < 0 || c >= len(phases) {
		return m, nil
	}
	m.screen = screenPage
	m.page = newPageFor(phases[c], m.cfg)
	m.notice = ""
	return m, nil
}

// updatePage 处理分区页按键：Esc 先交给页面可选的 escHandler（输入态取消编辑），
// 未消费时返回交付流程页并重读状态；其余按键交给分区页。
func (m appModel) updatePage(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.Type == tea.KeyEsc {
		if eh, ok := m.page.(escHandler); ok {
			if consumed, cmd := eh.HandleEsc(); consumed {
				return m, cmd
			}
		}
		m.screen = screenFlow
		m.page = nil
		m.reloadState()
		m.notice = ""
		return m, nil
	}
	p, cmd := m.page.Update(msg)
	m.page = p
	return m, cmd
}

// updateRuns 处理历史运行列表按键：Esc 返回历史日志菜单，Enter 进入详情，其余交给列表页。
func (m appModel) updateRuns(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.Type == tea.KeyEsc {
		m.screen = screenHistory
		m.runsPage = nil
		m.notice = ""
		return m, nil
	}
	if msg.Type == tea.KeyEnter && m.runsPage != nil && !m.runsPage.loading && len(m.runsPage.runs) > 0 {
		return m.openRunDetail()
	}
	if m.runsPage != nil {
		p, cmd := m.runsPage.Update(msg)
		m.runsPage = p
		return m, cmd
	}
	return m, nil
}

// updateRunDetail 处理历史运行详情按键：Esc 返回历史运行列表，其余交给详情页。
func (m appModel) updateRunDetail(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.Type == tea.KeyEsc {
		m.screen = screenRuns
		m.runDetailPage = nil
		m.notice = ""
		return m, nil
	}
	if m.runDetailPage != nil {
		p, cmd := m.runDetailPage.Update(msg)
		m.runDetailPage = p
		return m, cmd
	}
	return m, nil
}

// updateTaskList 处理压测任务列表按键：Esc 返回历史日志菜单，Enter 进入任务日志页，其余交给列表页。
func (m appModel) updateTaskList(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.Type == tea.KeyEsc {
		m.screen = screenHistory
		m.taskList = nil
		m.notice = ""
		return m, nil
	}
	if msg.Type == tea.KeyEnter && m.taskList != nil && !m.taskList.loading && len(m.taskList.tasks) > 0 {
		t, ok := m.taskList.selectedTask()
		if !ok {
			return m, nil
		}
		return m.openTaskLog(t.Type, taskTypeDisplayName(t.Type), t.ID, screenTasks, "")
	}
	if m.taskList != nil {
		p, cmd := m.taskList.Update(msg)
		m.taskList = p
		return m, cmd
	}
	return m, nil
}

// updateToolsMenu 处理测试工具菜单按键。
func (m appModel) updateToolsMenu(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.toolsMenu == nil {
		m.toolsMenu = &toolMenuModel{}
	}
	switch msg.String() {
	case "esc":
		m.screen = screenMain
		m.toolsMenu = nil
		m.notice = ""
		return m, nil
	case "up", "k":
		if m.toolsMenu.cursor > 0 {
			m.toolsMenu.cursor--
		}
		return m, nil
	case "down", "j":
		if m.toolsMenu.cursor < len(toolMenuItems)-1 {
			m.toolsMenu.cursor++
		}
		return m, nil
	case "enter":
		c := m.toolsMenu.cursor
		if c < 0 || c >= len(toolMenuItems) {
			return m, nil
		}
		return m.openToolForm(toolMenuItems[c].name)
	}
	return m, nil
}

// updateToolForm 处理参数表单按键：Esc 先交给表单的 escHandler，未消费时返回工具列表。
func (m appModel) updateToolForm(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.toolForm == nil {
		m.screen = screenTools
		return m, nil
	}
	if msg.Type == tea.KeyEsc {
		if consumed, cmd := m.toolForm.HandleEsc(); consumed {
			return m, cmd
		}
		m.screen = screenTools
		m.toolForm = nil
		m.notice = ""
		return m, nil
	}
	f, cmd := m.toolForm.Update(msg)
	m.toolForm = f
	return m, cmd
}

// handleToolStart 处理 StartTestTool 异步结果：令牌匹配才生效，成功切任务日志页。
func (m appModel) handleToolStart(msg toolStartMsg) (tea.Model, tea.Cmd) {
	f := m.toolForm
	if m.screen != screenToolForm || f == nil || msg.form != f || msg.token != f.token {
		return m, nil // 离开页面或过期响应丢弃
	}
	f.submitting = false
	if msg.err != nil {
		f.startErr = msg.err.Error()
		return m, nil
	}
	notice := fmt.Sprintf("任务已启动: %s · 可在历史日志 › 压测任务再次查看", msg.taskID)
	return m.openTaskLog(f.tool, f.label, msg.taskID, screenTools, notice)
}

// updateTaskLog 处理任务日志页按键：Esc 先关闭确认，否则返回来源页面；
// 取消请求进行中（cancelBusy）也允许离开，迟到结果由 token 守卫丢弃；其余按键交给任务日志页。
func (m appModel) updateTaskLog(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	p := m.taskLog
	if p == nil {
		m.screen = screenTools
		m.toolsMenu = &toolMenuModel{}
		m.notice = ""
		return m, nil
	}
	if msg.Type == tea.KeyEsc {
		if p.confirming {
			p.confirming = false
			return m, nil
		}
		origin := p.origin
		m.taskLog = nil
		m.screen = origin
		var cmd tea.Cmd
		if origin == screenTools && m.toolsMenu == nil {
			m.toolsMenu = &toolMenuModel{}
		}
		if origin == screenTasks && m.taskList == nil {
			tp := newTaskListPage(m.cfg.Backend)
			m.taskList = tp
			cmd = tp.load()
		}
		m.notice = ""
		return m, cmd
	}
	np, cmd := p.Update(msg)
	m.taskLog = np
	return m, cmd
}

// updateSystemMenu 处理系统信息菜单按键。
func (m appModel) updateSystemMenu(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.systemMenu == nil {
		m.systemMenu = &systemMenuModel{}
	}
	switch msg.String() {
	case "q":
		return m, tea.Quit
	case "esc":
		m.cursor = 0
		m.screen = screenMain
		m.systemMenu = nil
		m.notice = ""
		return m, nil
	case "up", "k":
		if m.systemMenu.cursor > 0 {
			m.systemMenu.cursor--
		}
		return m, nil
	case "down", "j":
		if m.systemMenu.cursor < len(systemMenuItems)-1 {
			m.systemMenu.cursor++
		}
		return m, nil
	case "enter":
		c := m.systemMenu.cursor
		if c < 0 || c >= len(systemMenuItems) {
			return m, nil
		}
		item := systemMenuItems[c]
		if item.hasSub {
			return m.openGPUMenu()
		}
		return m.openHWResult(item.module, "", "系统信息 › "+item.label, screenSystem)
	}
	return m, nil
}

// updateGPUMenu 处理 GPU 子菜单按键。
func (m appModel) updateGPUMenu(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.gpuMenu == nil {
		m.gpuMenu = &gpuMenuModel{}
	}
	switch msg.String() {
	case "esc":
		m.screen = screenSystem
		m.gpuMenu = nil
		m.notice = ""
		return m, nil
	case "up", "k":
		if m.gpuMenu.cursor > 0 {
			m.gpuMenu.cursor--
		}
		return m, nil
	case "down", "j":
		if m.gpuMenu.cursor < len(gpuMenuItems)-1 {
			m.gpuMenu.cursor++
		}
		return m, nil
	case "enter":
		c := m.gpuMenu.cursor
		if c < 0 || c >= len(gpuMenuItems) {
			return m, nil
		}
		item := gpuMenuItems[c]
		return m.openHWResult("gpu", item.section, "系统信息 › GPU 显卡 › "+item.label, screenGPU)
	}
	return m, nil
}

// updateHWResult 处理结果页按键；Esc 返回其父级界面（GPU 分段回 GPU 子菜单）。
func (m appModel) updateHWResult(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.Type == tea.KeyEsc {
		parent := screenSystem
		if m.hwPage != nil {
			parent = m.hwPage.parent
		}
		m.hwPage = nil
		m.screen = parent
		if parent == screenGPU && m.gpuMenu == nil {
			m.gpuMenu = &gpuMenuModel{}
		}
		if parent == screenSystem && m.systemMenu == nil {
			m.systemMenu = &systemMenuModel{}
		}
		m.notice = ""
		return m, nil
	}
	if m.hwPage != nil {
		p, cmd := m.hwPage.Update(msg)
		m.hwPage = p
		return m, cmd
	}
	return m, nil
}

// cloneState 深拷贝交付状态，保证先落盘成功再替换内存状态。
func cloneState(st *contract.DeliveryState, cfg Config) *contract.DeliveryState {
	if st == nil {
		st = &contract.DeliveryState{
			SchemaVersion: "1",
			MachineID:     cfg.MachineID,
			Phases:        map[contract.Phase]contract.PhaseRecord{},
		}
	}
	cp := *st
	cp.Phases = make(map[contract.Phase]contract.PhaseRecord, len(st.Phases))
	for k, v := range st.Phases {
		cp.Phases[k] = v
	}
	if st.Review != nil {
		r := *st.Review
		cp.Review = &r
	}
	return &cp
}

// completePhase 将分区页的成功消息写入状态文件并更新内存状态。
func (m appModel) completePhase(msg phaseCompleteMsg) (tea.Model, tea.Cmd) {
	if m.loadErr != "" {
		m.notice = "状态文件读取失败，未写入: " + m.loadErr
		return m, nil
	}
	cp := cloneState(m.state, m.cfg)
	if msg.review != nil {
		flow.SetReview(cp, *msg.review)
	}
	flow.MarkPhase(cp, msg.phase, contract.PhaseDone, msg.detail)
	if msg.taskID != "" {
		// MarkPhase 之后再写 TaskID，避免 Track A 的状态机实现覆盖该字段。
		rec := cp.Phases[msg.phase]
		rec.TaskID = msg.taskID
		cp.Phases[msg.phase] = rec
	}
	if err := flow.SaveState(m.cfg.Root, cp); err != nil {
		m.notice = "状态保存失败: " + err.Error()
		return m, nil
	}
	m.state = cp
	m.notice = ""
	return m, nil
}

// View 渲染当前界面：所有界面顶部都显示机器标识与当前 run；
// 主菜单在空间足够时额外展示 AISUAN 块字字标。
func (m appModel) View() string {
	switch m.screen {
	case screenPage:
		if m.page != nil {
			top := renderTopBar(m.cfg, m.state)
			h := m.height - 5
			if h < 5 {
				h = 5
			}
			view := top + "\n" + m.page.View(m.width, h)
			if m.notice != "" {
				view += "\n" + warnStyle.Render(m.notice)
			}
			return view
		}
	case screenFlow:
		if m.flowMenu != nil {
			return renderTopBar(m.cfg, m.state) + "\n" + renderFlowMenuBody(m)
		}
	case screenSystem:
		if m.systemMenu != nil {
			return renderTopBar(m.cfg, m.state) + "\n" + renderSystemMenuBody(m)
		}
	case screenGPU:
		if m.gpuMenu != nil {
			return renderTopBar(m.cfg, m.state) + "\n" + renderGPUMenuBody(m)
		}
	case screenHWResult:
		if m.hwPage != nil {
			h := m.height - 5
			if h < 5 {
				h = 5
			}
			return renderTopBar(m.cfg, m.state) + "\n" + m.hwPage.View(m.width, h)
		}
	case screenTools:
		if m.toolsMenu != nil {
			return renderTopBar(m.cfg, m.state) + "\n" + renderToolsMenuBody(m)
		}
	case screenToolForm:
		if m.toolForm != nil {
			h := m.height - 5
			if h < 5 {
				h = 5
			}
			return renderTopBar(m.cfg, m.state) + "\n" + m.toolForm.View(m.width, h)
		}
	case screenTaskLog:
		if m.taskLog != nil {
			h := m.height - 5
			if h < 5 {
				h = 5
			}
			return renderTopBar(m.cfg, m.state) + "\n" + m.taskLog.View(m.width, h)
		}
	case screenHistory:
		if m.historyMenu != nil {
			return renderTopBar(m.cfg, m.state) + "\n" + renderHistoryMenuBody(m)
		}
	case screenRuns:
		if m.runsPage != nil {
			h := m.height - 5
			if h < 5 {
				h = 5
			}
			return renderTopBar(m.cfg, m.state) + "\n" + m.runsPage.View(m.width, h)
		}
	case screenRunDetail:
		if m.runDetailPage != nil {
			h := m.height - 5
			if h < 5 {
				h = 5
			}
			return renderTopBar(m.cfg, m.state) + "\n" + m.runDetailPage.View(m.width, h)
		}
	case screenTasks:
		if m.taskList != nil {
			h := m.height - 5
			if h < 5 {
				h = 5
			}
			return renderTopBar(m.cfg, m.state) + "\n" + m.taskList.View(m.width, h)
		}
	}
	return renderMenuHeader(m) + "\n" + renderMainMenuBody(m)
}

// ---- 入口与命令 ----

// Run 启动 TUI，返回进程退出码。
func Run() int {
	return runTUI(Config{}, os.Stdin, os.Stdout)
}

// isTerminal 判断输入是否来自终端；无 TTY 时不应启动 Bubble Tea 导致崩溃。
func isTerminal(in io.Reader) bool {
	f, ok := in.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

// runTUI 以注入的输入/输出运行 TUI（单测可覆盖无 TTY 路径）。
func runTUI(cfg Config, in io.Reader, out io.Writer) int {
	if !isTerminal(in) {
		fmt.Fprintln(out, "当前输入不是交互式终端（无 TTY），无法启动 TUI 界面；请改用对应 CLI 子命令（如 aisuan flow status）。")
		return contract.ExitError
	}
	p := tea.NewProgram(NewApp(cfg), tea.WithAltScreen(), tea.WithInput(in), tea.WithOutput(out))
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(out, "TUI 运行失败:", err)
		return contract.ExitError
	}
	return contract.ExitOK
}

// Command 返回 `aisuan tui` 子命令（由入口挂载到根命令）。
func Command() *cobra.Command {
	var machine, runID, root string
	cmd := &cobra.Command{
		Use:    "tui",
		Hidden: true,
		Short:  "进入交互式交付工具链界面（默认系统信息）",
		Long: "进入交互式交付工具链界面（Bubble Tea）。启动直接进入系统信息硬件列表：\n" +
			"OEM 厂商信息 / CPU / 内存 / GPU / 磁盘 / RAID 阵列 / 网络 / BMC 管理控制器 / 电源 PSU。\n" +
			"Esc 打开五入口主菜单（系统信息 / 交付流程 / 测试工具 / 历史日志 / 退出）；\n" +
			"列表内 Enter 进入、Esc 返回主菜单、q 退出，主菜单 s/d/t/l/q 直达，↑/↓ 或 j/k 选择。\n" +
			"交付流程二级菜单列出六个分区与状态徽标，顶部显示机器标识与当前运行；\n" +
			"选中分区进入对应页面执行操作并落盘共享状态。\n" +
			"状态文件为 <root>/state/delivery-<machine>.json，与 CLI 共用。",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := Config{Root: root, MachineID: machine, RunID: runID}
			if code := runTUI(cfg, os.Stdin, os.Stdout); code != contract.ExitOK {
				return cli.NewExitError(code, "")
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&machine, "machine", "", "机器标识（默认主机名，用于状态文件名 delivery-<machine>.json）")
	cmd.Flags().StringVar(&runID, "run", "", "当前交付运行目录名（如 001；默认最近一次 run）")
	cmd.Flags().StringVar(&root, "root", DefaultRoot, "状态与交付产物根目录")
	return cmd
}

// flowNextPhase 是菜单渲染对 flow.NextPhase 的薄封装（保持 flow_menu.go 依赖精简）。
func flowNextPhase(st *contract.DeliveryState) (contract.Phase, bool) {
	return flow.NextPhase(st)
}

// ctx 返回 TUI 页面执行异步动作使用的上下文。
func bgContext() context.Context { return context.Background() }
