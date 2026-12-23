// Package tui 提供 aisuan 的交付流程交互式终端界面（Bubble Tea，六分区）。
//
// 主菜单列出六个交付分区与状态徽标，选中进入对应分区页；每页操作完成后
// 通过 flow.MarkPhase 落盘共用状态文件，CLI 与 TUI 因此可互相恢复进度。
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
		if h, err := os.Hostname(); err == nil && h != "" {
			c.MachineID = h
		} else {
			c.MachineID = "unknown"
		}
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
	screenMenu screen = iota
	screenPage
)

// phaseCompleteMsg 由分区页在动作成功后发出，由 app 统一落盘状态。
type phaseCompleteMsg struct {
	phase  contract.Phase
	detail string
	taskID string
	review *contract.ReviewRecord
}

// appModel 是 TUI 顶层模型。
type appModel struct {
	cfg     Config
	state   *contract.DeliveryState
	loadErr string
	cursor  int
	page    page
	screen  screen
	notice  string
	width   int
	height  int
}

// NewApp 构造六分区 TUI 顶层模型并加载共享状态文件。
func NewApp(cfg Config) appModel {
	cfg = cfg.normalized()
	m := appModel{cfg: cfg, width: 100, height: 30}
	m.reloadState()
	m.cursor = 0
	if next, ok := flow.NextPhase(m.state); ok {
		for i, p := range contract.Phases() {
			if p == next {
				m.cursor = i
			}
		}
	}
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
		return m, nil
	case phaseCompleteMsg:
		return m.completePhase(msg)
	case tea.KeyMsg:
		if msg.Type == tea.KeyCtrlC {
			return m, tea.Quit
		}
		if m.screen == screenPage {
			if msg.Type == tea.KeyEsc {
				m.screen = screenMenu
				m.page = nil
				m.reloadState()
				return m, nil
			}
			p, cmd := m.page.Update(msg)
			m.page = p
			return m, cmd
		}
		return m.updateMenuKey(msg)
	}
	if m.screen == screenPage && m.page != nil {
		p, cmd := m.page.Update(msg)
		m.page = p
		return m, cmd
	}
	return m, nil
}

func (m appModel) updateMenuKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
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
		if m.cursor < len(contract.Phases())-1 {
			m.cursor++
		}
		return m, nil
	case "enter":
		return m.openCurrent()
	}
	return m, nil
}

func (m appModel) openCurrent() (tea.Model, tea.Cmd) {
	phases := contract.Phases()
	if m.cursor < 0 || m.cursor >= len(phases) {
		return m, nil
	}
	m.screen = screenPage
	m.page = newPageFor(phases[m.cursor], m.cfg)
	m.notice = ""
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
	if m.screen == screenPage && m.page != nil {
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
	return renderMenuHeader(m) + "\n" + renderMenuBody(m)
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
		Use:   "tui",
		Short: "进入交互式交付流程界面（六分区）",
		Long: "进入交互式交付流程界面（Bubble Tea）。主菜单列出六个交付分区与状态徽标，\n" +
			"顶部显示机器标识与当前运行；选中分区进入对应页面执行操作并落盘共享状态。\n" +
			"状态文件为 <root>/state/delivery-<machine>.json，与 CLI 共用。\n\n" +
			"按键：↑/↓ 或 j/k 选择，Enter 进入分区，Esc 返回主菜单，q 退出。",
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

// flowNextPhase 是菜单渲染对 flow.NextPhase 的薄封装（保持 menu.go 依赖精简）。
func flowNextPhase(st *contract.DeliveryState) (contract.Phase, bool) {
	return flow.NextPhase(st)
}

// ctx 返回 TUI 页面执行异步动作使用的上下文。
func bgContext() context.Context { return context.Background() }
