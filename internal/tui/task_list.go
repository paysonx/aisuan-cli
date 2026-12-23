package tui

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/contract"
)

// taskListMsg 是压测任务列表异步加载结果；page 标识页面实例（跨页丢弃），
// token 标识同一页面实例内的读取序号（刷新后旧响应丢弃）。
type taskListMsg struct {
	page  *taskListPage
	token uint64
	tasks []TaskSummary
	err   error
}

// taskListPage 是历史压测任务列表页：只读快照展示全部任务。
// 浏览为持久化快照：不查询 systemd、不将 stale running 改为 interrupted、
// 不生成证据/日志；取消只在任务日志页用户确认后触发。
type taskListPage struct {
	backend Backend
	loading bool
	tasks   []TaskSummary
	err     string
	token   uint64
	cursor  int
	offset  int
	width   int
	height  int
	notice  string
}

func newTaskListPage(backend Backend) *taskListPage {
	return &taskListPage{backend: backend}
}

func (p *taskListPage) load() tea.Cmd {
	p.token++
	token := p.token
	p.loading = true
	p.err = ""
	p.notice = ""
	return func() tea.Msg {
		tasks, err := p.backend.ListTasks(context.Background())
		return taskListMsg{page: p, token: token, tasks: tasks, err: err}
	}
}

func (p *taskListPage) Update(msg tea.Msg) (*taskListPage, tea.Cmd) {
	switch msg := msg.(type) {
	case taskListMsg:
		if msg.page != p || msg.token != p.token {
			return p, nil // 跨页或过期响应丢弃
		}
		p.loading = false
		p.notice = ""
		if msg.err != nil {
			p.err = msg.err.Error()
			p.tasks = nil
			return p, nil
		}
		p.err = ""
		p.tasks = msg.tasks
		// 刷新后 cursor 尽量保持（在范围内 clamp）。
		if len(p.tasks) == 0 {
			p.cursor = 0
		} else if p.cursor >= len(p.tasks) {
			p.cursor = len(p.tasks) - 1
		}
		return p, nil
	case tea.WindowSizeMsg:
		p.width, p.height = msg.Width, msg.Height
		return p, nil
	case tea.KeyMsg:
		switch msg.String() {
		case "r":
			if p.loading {
				p.notice = "正在加载"
				return p, nil
			}
			return p, p.load()
		case "up", "k":
			if p.cursor > 0 {
				p.cursor--
			}
			return p, nil
		case "down", "j":
			if p.cursor < len(p.tasks)-1 {
				p.cursor++
			}
			return p, nil
		case "pgup":
			p.cursor -= 10
			if p.cursor < 0 {
				p.cursor = 0
			}
			return p, nil
		case "pgdown":
			if len(p.tasks) > 0 {
				p.cursor += 10
				if p.cursor >= len(p.tasks) {
					p.cursor = len(p.tasks) - 1
				}
			}
			return p, nil
		}
	}
	return p, nil
}

// selectedTask 返回光标选中的任务（列表为空或未就绪时 ok=false）。
func (p *taskListPage) selectedTask() (TaskSummary, bool) {
	if p.cursor < 0 || p.cursor >= len(p.tasks) {
		return TaskSummary{}, false
	}
	return p.tasks[p.cursor], true
}

func (p *taskListPage) View(width, height int) string {
	p.width = width
	p.height = height
	var b strings.Builder
	b.WriteString(sectionStyle.Render("历史日志 › 压测任务") + "\n\n")

	switch {
	case p.loading:
		b.WriteString(noticeStyle.Render("状态: 加载中…") + "\n")
		if p.notice != "" {
			b.WriteString(warnStyle.Render(p.notice) + "\n")
		}
	case p.err != "":
		b.WriteString(errorStyle.Render("状态: 读取失败") + "\n")
		b.WriteString(p.err + "\n")
	case len(p.tasks) == 0:
		b.WriteString(dimStyle.Render("尚无压测任务") + "\n")
	default:
		lines := p.rowLines()
		bodyH := height - 4
		if bodyH < 3 {
			bodyH = 3
		}
		p.adjustOffset(bodyH)
		window, offset := scrollWindow(lines, p.offset, bodyH)
		p.offset = offset
		for _, ln := range window {
			b.WriteString(clipLine(ln, width) + "\n")
		}
		if ind := scrollIndicator(len(lines), offset, bodyH); ind != "" {
			b.WriteString(dimStyle.Render(ind) + "\n")
		}
	}
	b.WriteString("\n" + footerStyle.Render("↑/↓ 或 j/k 选择 · Enter 查看 · r 刷新 · Esc 返回"))
	return b.String()
}

// rowLines 渲染任务行：完整 ID、工具显示名与 Type、humanized 状态、
// 开始时间、结束时间（如有）。
func (p *taskListPage) rowLines() []string {
	var out []string
	for i, t := range p.tasks {
		marker := "  "
		if i == p.cursor {
			marker = "❯ "
		}
		row := marker + t.ID + "  " + taskTypeDisplayName(t.Type) + " (" + t.Type + ")"
		row += "  " + taskStatusLabel(t.Status)
		row += "  " + formatTimeOrDash(t.StartedAt)
		if t.FinishedAt != nil && !t.FinishedAt.IsZero() {
			row += "  " + t.FinishedAt.Format(time.RFC3339)
		}
		if i == p.cursor {
			row = selectedStyle.Render(row)
		}
		out = append(out, row)
	}
	return out
}

// taskStatusLabel 返回任务状态的界面显示名（空值用 - 占位）。
func taskStatusLabel(st contract.TaskStatus) string {
	if l := st.Label(); l != "" {
		return l
	}
	return "-"
}

// adjustOffset 保证光标所在行在可视窗口内。
func (p *taskListPage) adjustOffset(bodyH int) {
	if p.cursor < p.offset {
		p.offset = p.cursor
	}
	if p.cursor >= p.offset+bodyH {
		p.offset = p.cursor - bodyH + 1
	}
}
