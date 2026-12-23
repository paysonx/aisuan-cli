package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/contract"
)

// runsListMsg 是历史运行列表异步加载结果。
type runsListMsg struct {
	page  *runsListPage
	token uint64
	runs  []RunSummary
	err   error
}

// runsListPage 是历史运行列表页：只读展示 run 目录与固定产物摘要。
type runsListPage struct {
	backend Backend
	loading bool
	runs    []RunSummary
	err     string
	token   uint64
	cursor  int
	offset  int
	width   int
	height  int
	notice  string
}

func newRunsListPage(backend Backend) *runsListPage {
	return &runsListPage{backend: backend}
}

func (p *runsListPage) load() tea.Cmd {
	p.token++
	token := p.token
	p.loading = true
	p.err = ""
	p.notice = ""
	return func() tea.Msg {
		runs, err := p.backend.ListRuns(context.Background())
		return runsListMsg{page: p, token: token, runs: runs, err: err}
	}
}

func (p *runsListPage) Update(msg tea.Msg) (*runsListPage, tea.Cmd) {
	switch msg := msg.(type) {
	case runsListMsg:
		if msg.page != p || msg.token != p.token {
			return p, nil
		}
		p.loading = false
		p.notice = ""
		if msg.err != nil {
			p.err = msg.err.Error()
			p.runs = nil
			return p, nil
		}
		p.err = ""
		p.runs = msg.runs
		if len(p.runs) == 0 {
			p.cursor = 0
		} else if p.cursor >= len(p.runs) {
			p.cursor = len(p.runs) - 1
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
			if p.cursor < len(p.runs)-1 {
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
			if len(p.runs) > 0 {
				p.cursor += 10
				if p.cursor >= len(p.runs) {
					p.cursor = len(p.runs) - 1
				}
			}
			return p, nil
		}
	}
	return p, nil
}

// selectedRun 返回光标当前选中的 run 名（列表为空时返回空串）。
func (p *runsListPage) selectedRun() string {
	if p.cursor < 0 || p.cursor >= len(p.runs) {
		return ""
	}
	return p.runs[p.cursor].Name
}

func (p *runsListPage) View(width, height int) string {
	p.width = width
	p.height = height
	var b strings.Builder
	b.WriteString(sectionStyle.Render("历史日志 › 历史运行") + "\n\n")

	switch {
	case p.loading:
		b.WriteString(noticeStyle.Render("状态: 加载中…") + "\n")
		if p.notice != "" {
			b.WriteString(warnStyle.Render(p.notice) + "\n")
		}
	case p.err != "":
		b.WriteString(errorStyle.Render("状态: 读取失败") + "\n")
		b.WriteString(p.err + "\n")
	case len(p.runs) == 0:
		b.WriteString(dimStyle.Render("尚无交付运行记录") + "\n")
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

func (p *runsListPage) rowLines() []string {
	var out []string
	for i, r := range p.runs {
		marker := "  "
		if i == p.cursor {
			marker = "❯ "
		}
		row := marker + r.Name + "  " + artifactSummary(r)
		if r.Path != "" {
			row += "  " + r.Path
		}
		if mt := formatRunModTime(r.ModTime); mt != "" {
			row += "  " + mt
		}
		if i == p.cursor {
			row = selectedStyle.Render(row)
		}
		out = append(out, row)
	}
	return out
}

// adjustOffset 保证光标所在行在可视窗口内。
func (p *runsListPage) adjustOffset(bodyH int) {
	if p.cursor < p.offset {
		p.offset = p.cursor
	}
	if p.cursor >= p.offset+bodyH {
		p.offset = p.cursor - bodyH + 1
	}
}

// runDetailMsg 是历史运行详情异步加载结果。
type runDetailMsg struct {
	page   *runDetailPage
	token  uint64
	detail RunDetail
	err    error
}

// runDetailPage 是历史运行详情页：只读展示机器级共享状态与固定产物清单。
type runDetailPage struct {
	backend Backend
	runName string
	loading bool
	detail  *RunDetail
	err     string
	token   uint64
	offset  int
	width   int
	height  int
	notice  string
}

func newRunDetailPage(backend Backend, runName string) *runDetailPage {
	return &runDetailPage{backend: backend, runName: runName}
}

func (p *runDetailPage) load() tea.Cmd {
	p.token++
	token := p.token
	p.loading = true
	p.err = ""
	p.notice = ""
	return func() tea.Msg {
		detail, err := p.backend.LoadRun(context.Background(), p.runName)
		return runDetailMsg{page: p, token: token, detail: detail, err: err}
	}
}

func (p *runDetailPage) Update(msg tea.Msg) (*runDetailPage, tea.Cmd) {
	switch msg := msg.(type) {
	case runDetailMsg:
		if msg.page != p || msg.token != p.token {
			return p, nil
		}
		p.loading = false
		p.notice = ""
		p.offset = 0
		if msg.err != nil {
			p.err = msg.err.Error()
			p.detail = nil
			return p, nil
		}
		p.err = ""
		d := msg.detail
		p.detail = &d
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
			if p.offset > 0 {
				p.offset--
			}
			return p, nil
		case "down", "j":
			p.offset++
			return p, nil
		case "pgup":
			p.offset -= 10
			if p.offset < 0 {
				p.offset = 0
			}
			return p, nil
		case "pgdown":
			p.offset += 10
			return p, nil
		}
	}
	return p, nil
}

func (p *runDetailPage) View(width, height int) string {
	p.width = width
	p.height = height
	var b strings.Builder
	b.WriteString(sectionStyle.Render("历史日志 › 历史运行 › "+p.runName) + "\n\n")

	switch {
	case p.loading:
		b.WriteString(noticeStyle.Render("状态: 加载中…") + "\n")
		if p.notice != "" {
			b.WriteString(warnStyle.Render(p.notice) + "\n")
		}
	case p.err != "":
		b.WriteString(errorStyle.Render("状态: 读取失败") + "\n")
		b.WriteString(p.err + "\n")
	case p.detail != nil:
		lines := p.detailLines()
		bodyH := height - 4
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
	b.WriteString("\n" + footerStyle.Render("↑/↓ 或 j/k · PgUp/PgDn 滚动 · r 刷新 · Esc 返回"))
	return b.String()
}

func (p *runDetailPage) detailLines() []string {
	d := p.detail
	if d == nil {
		return nil
	}
	var out []string
	out = append(out, pathStyle.Render("路径: "+d.Path), "")
	out = append(out, sectionStyle.Render("当前交付状态（机器级）"))
	out = append(out, warnStyle.Render("说明: 状态文件为机器级共享，不是该 run 的独立状态"))
	switch {
	case d.StateErr != nil:
		out = append(out, errorStyle.Render("状态读取失败"), d.StateErr.Error())
	case d.DeliveryState == nil:
		out = append(out, dimStyle.Render("尚无状态记录（显示为待执行）"))
	default:
		for _, ph := range contract.Phases() {
			out = append(out, phaseStateLine(d.DeliveryState, ph))
		}
	}
	out = append(out, "", sectionStyle.Render("产物"))
	out = append(out, dimStyle.Render("Z1 环境预检: 环境预检无独立文件产物"))
	for _, a := range d.Artifacts {
		out = append(out, artifactLine(a))
	}
	return out
}

// phaseStateLine 渲染单分区状态行（缺失分区视为待开始）。
func phaseStateLine(st *contract.DeliveryState, p contract.Phase) string {
	rec := contract.PhaseRecord{}
	if st != nil {
		rec = st.Phases[p]
	}
	line := phaseCode(p) + " " + p.Label() + " " + statusBadge(rec.Status)
	if rec.Detail != "" {
		line += " · " + rec.Detail
	}
	if rec.TaskID != "" {
		line += " · 任务 " + rec.TaskID
	}
	return line
}

// artifactLine 渲染单个产物行：存在 / 缺失 / 目录 N 个文件 / 空。
func artifactLine(a ArtifactInfo) string {
	var status string
	switch {
	case !a.Exists:
		status = "缺失"
	case a.IsDir && a.Files == 0:
		status = "空"
	case a.IsDir:
		status = fmt.Sprintf("目录，%d 个文件", a.Files)
	default:
		status = "存在"
	}
	return a.Name + "  " + status
}

// artifactSummary 渲染 run 列表的固定产物摘要（采集1/计划/压测/采集2/报告）。
func artifactSummary(run RunSummary) string {
	byName := make(map[string]ArtifactInfo, len(run.Artifacts))
	for _, a := range run.Artifacts {
		byName[a.Name] = a
	}
	parts := []string{
		"采集1" + listMark(byName["collect-1/report.json"]),
		"计划" + listMark(byName["stress-plan.json"]),
		"压测" + listMark(byName["stress"]),
		"采集2" + listMark(byName["collect-2/report.json"]),
		"报告" + listMark(byName["report.pdf"]),
	}
	return strings.Join(parts, " ")
}

// listMark 返回产物摘要标记：缺失 ✗、空目录 ·、其余（存在/非空目录）✓。
func listMark(a ArtifactInfo) string {
	if !a.Exists {
		return "✗"
	}
	if a.IsDir && a.Files == 0 {
		return "·"
	}
	return "✓"
}

// formatRunModTime 格式化 run 目录最近修改时间；无可靠时间时不输出（不伪造）。
func formatRunModTime(mt *time.Time) string {
	if mt == nil || mt.IsZero() {
		return ""
	}
	return mt.Format("2006-01-02 15:04")
}

// taskListPage 是压测任务列表占位页（Task 11 补齐枚举），仅提供标题与返回路由。
type taskListPage struct{}

func (p *taskListPage) View(width, height int) string {
	var b strings.Builder
	b.WriteString(sectionStyle.Render("历史日志 › 压测任务") + "\n\n")
	b.WriteString(dimStyle.Render("状态: 加载中…") + "\n\n")
	b.WriteString(footerStyle.Render("Esc 返回"))
	return b.String()
}
