package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/contract"
)

// taskLogMsg 是 LoadTask+ReadTaskLog 异步读取完成的消息；page 标识页面实例（跨页丢弃），
// token 标识同一页面实例内的读取序号（重新读取/取消丢弃旧响应）。
type taskLogMsg struct {
	page       *taskLogPage
	token      uint64
	summary    TaskSummary
	summaryErr error
	log        string
	logErr     error
}

// taskLogTickMsg 是运行中任务按 TickInterval 触发的轮询消息；tickSeq 标识 tick 序号，
// 离开页面/终态/取消后旧 tick 丢弃。
type taskLogTickMsg struct {
	page    *taskLogPage
	tickSeq uint64
}

// taskCancelMsg 是 CancelTask 异步执行完成的消息。
type taskCancelMsg struct {
	page  *taskLogPage
	token uint64
	err   error
}

// taskLogPage 是共用任务日志页：只读加载任务摘要与日志，滚动/轮询/取消确认。
// 取消（Backend.CancelTask）是本页唯一允许的任务写操作，且仅在用户 y 确认后触发。
type taskLogPage struct {
	backend Backend
	taskID  string
	tool    string
	label   string
	title   string
	origin  screen // Esc 返回来源页面
	notice  string // 启动成功提示（任务 ID 与历史日志入口）

	loading    bool
	loaded     bool // 已收到过读取结果（后续轮询/刷新不再闪 loading）
	summary    *TaskSummary
	summaryErr string
	log        string
	logErr     string
	cancelErr  string

	follow bool
	offset int
	width  int
	height int

	token   uint64
	tickSeq uint64

	interval   time.Duration
	confirming bool
	cancelBusy bool
}

// newTaskLogPage 构造任务日志页（未发起读取；调用方需自行 load）。
func newTaskLogPage(backend Backend, taskID string, origin screen, interval time.Duration) *taskLogPage {
	return &taskLogPage{
		backend:  backend,
		taskID:   taskID,
		origin:   origin,
		interval: interval,
		follow:   true,
	}
}

// taskLogTitle 计算任务日志页标题。
func taskLogTitle(origin screen, label, taskID string) string {
	if origin == screenTasks {
		return "历史日志 › 压测任务 › " + taskID
	}
	return "测试工具 › " + label + " · 任务 " + taskID
}

// load 递增 token 并发起一次异步读取（LoadTask + ReadTaskLog）；首次读取显示 loading，
// 后续轮询/刷新保持旧内容直到新结果到达，避免闪烁。
func (p *taskLogPage) load() tea.Cmd {
	p.token++
	token := p.token
	if !p.loaded {
		p.loading = true
	}
	return func() tea.Msg {
		summary, serr := p.backend.LoadTask(context.Background(), p.taskID)
		log, lerr := p.backend.ReadTaskLog(context.Background(), p.taskID)
		return taskLogMsg{page: p, token: token, summary: summary, summaryErr: serr, log: log, logErr: lerr}
	}
}

// Update 处理窗口、读取/轮询/取消结果与按键。
func (p *taskLogPage) Update(msg tea.Msg) (*taskLogPage, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width, p.height = msg.Width, msg.Height
		return p, nil
	case taskLogMsg:
		return p.handleLoadResult(msg)
	case taskLogTickMsg:
		return p.handleTick(msg)
	case taskCancelMsg:
		return p.handleCancelResult(msg)
	case tea.KeyMsg:
		return p.handleKey(msg)
	}
	return p, nil
}

func (p *taskLogPage) handleLoadResult(msg taskLogMsg) (*taskLogPage, tea.Cmd) {
	if msg.page != p || msg.token != p.token {
		return p, nil // 跨页或过期响应丢弃
	}
	p.loading = false
	p.loaded = true
	if msg.summaryErr != nil {
		p.summaryErr = msg.summaryErr.Error()
		// 保留上次成功摘要：瞬时读取失败不应中断运行中任务的轮询
	} else {
		p.summaryErr = ""
		s := msg.summary
		p.summary = &s
	}
	if msg.logErr != nil {
		p.logErr = msg.logErr.Error()
		p.log = ""
	} else {
		p.logErr = ""
		p.log = msg.log
	}
	return p, p.maybeScheduleTick()
}

// maybeScheduleTick 运行中任务调度下一次轮询；终态/摘要缺失时不再调度。
func (p *taskLogPage) maybeScheduleTick() tea.Cmd {
	if p.summary == nil || !isActiveTaskStatus(p.summary.Status) {
		return nil
	}
	p.tickSeq++
	seq := p.tickSeq
	return tea.Tick(p.interval, func(time.Time) tea.Msg {
		return taskLogTickMsg{page: p, tickSeq: seq}
	})
}

func (p *taskLogPage) handleTick(msg taskLogTickMsg) (*taskLogPage, tea.Cmd) {
	if msg.page != p || msg.tickSeq != p.tickSeq {
		return p, nil // 离开页面或过期 tick 丢弃
	}
	if p.summary == nil || !isActiveTaskStatus(p.summary.Status) {
		return p, nil // 已终态，不再重读
	}
	return p, p.load()
}

func (p *taskLogPage) handleCancelResult(msg taskCancelMsg) (*taskLogPage, tea.Cmd) {
	if msg.page != p || msg.token != p.token {
		return p, nil
	}
	p.cancelBusy = false
	p.confirming = false
	if msg.err != nil {
		p.cancelErr = msg.err.Error()
		// 取消失败后仍按已知运行状态继续轮询，不中断轮询链
		return p, p.maybeScheduleTick()
	}
	p.cancelErr = ""
	// 成功后以只读重读状态，不假设终态已变。
	return p, p.load()
}

// startCancel 递增 token/tickSeq（使在途读取与 tick 失效）、进入 busy 并异步取消。
func (p *taskLogPage) startCancel() tea.Cmd {
	p.token++
	p.tickSeq++
	token := p.token
	p.cancelBusy = true
	p.confirming = false
	p.cancelErr = ""
	return func() tea.Msg {
		err := p.backend.CancelTask(context.Background(), p.taskID)
		return taskCancelMsg{page: p, token: token, err: err}
	}
}

// handleKey 处理按键：确认态优先，busy 态忽略，随后是刷新/取消/滚动。
func (p *taskLogPage) handleKey(key tea.KeyMsg) (*taskLogPage, tea.Cmd) {
	if p.confirming {
		switch key.String() {
		case "y":
			return p, p.startCancel()
		case "n", "enter":
			p.confirming = false
			return p, nil
		}
		return p, nil
	}
	if p.cancelBusy {
		return p, nil // 取消请求进行中，忽略按键防重复
	}
	switch key.String() {
	case "r":
		p.cancelErr = "" // 手动刷新清除上一次取消失败的错误
		return p, p.load()
	case "c":
		if p.summary != nil && p.summary.Status == contract.TaskRunning {
			p.confirming = true
		}
		return p, nil
	case "up", "k":
		p.follow = false
		if p.offset > 0 {
			p.offset--
		}
		return p, nil
	case "down", "j":
		p.offset++
		return p, nil
	case "pgup":
		p.follow = false
		p.offset -= 10
		if p.offset < 0 {
			p.offset = 0
		}
		return p, nil
	case "pgdown":
		p.offset += 10
		return p, nil
	}
	return p, nil
}

// View 渲染任务日志页：标题、摘要、日志滚动窗口、确认/busy/取消错误与操作提示。
func (p *taskLogPage) View(width, height int) string {
	p.width = width
	p.height = height

	header := p.headerLines()
	var b strings.Builder
	for _, ln := range header {
		b.WriteString(ln + "\n")
	}

	lines := splitLines(p.log)
	bodyH := height - len(header) - 2
	if bodyH < 1 {
		bodyH = 1
	}

	if p.follow {
		p.offset = 1 << 30
	}
	window, offset := scrollWindow(lines, p.offset, bodyH)
	p.offset = offset
	maxOff := len(lines) - bodyH
	if maxOff < 0 {
		maxOff = 0
	}
	if offset >= maxOff {
		p.follow = true
	}

	if p.logErr != "" {
		b.WriteString(errorStyle.Render(p.logErr) + "\n")
	} else if !p.loaded {
		b.WriteString(dimStyle.Render("日志加载中…") + "\n")
	} else if len(lines) == 0 {
		b.WriteString(dimStyle.Render("日志尚未生成/为空") + "\n")
	} else {
		for _, ln := range window {
			b.WriteString(clipLine(ln, width) + "\n")
		}
		if ind := scrollIndicator(len(lines), offset, bodyH); ind != "" {
			b.WriteString(dimStyle.Render(ind) + "\n")
		}
	}

	if p.confirming {
		b.WriteString("\n" + warnStyle.Render("确认取消任务 "+p.taskID+"？ y 确认 / n 返回") + "\n")
	}
	if p.cancelBusy {
		b.WriteString("\n" + noticeStyle.Render("正在取消任务…") + "\n")
	}
	if p.cancelErr != "" {
		b.WriteString("\n" + errorStyle.Render(p.cancelErr) + "\n")
	}
	b.WriteString("\n" + footerStyle.Render(p.footerText()))
	return b.String()
}

// headerLines 返回日志窗口上方的固定行（标题、提示、摘要、日志标题）。
func (p *taskLogPage) headerLines() []string {
	var out []string
	out = append(out, sectionStyle.Render(p.title), "")
	if p.notice != "" {
		out = append(out, okStyle.Render(p.notice), "")
	}
	switch {
	case p.loading:
		out = append(out, noticeStyle.Render("状态: 加载中…"))
	case p.summaryErr != "" && p.summary == nil:
		out = append(out, errorStyle.Render("状态: 读取失败"))
		out = append(out, splitLines(p.summaryErr)...)
	default:
		out = append(out, sectionStyle.Render("摘要"))
		if p.summary != nil {
			out = append(out, p.summaryLines()...)
			if p.summaryErr != "" {
				out = append(out, errorStyle.Render("状态刷新失败: "+p.summaryErr))
			}
		} else {
			out = append(out, dimStyle.Render("(尚未加载)"))
		}
	}
	out = append(out, "", sectionStyle.Render("日志"))
	return out
}

// summaryLines 返回摘要的固定行：核心字段缺失用 - 占位，可选字段（工具/版本/路径/错误）缺失时省略。
func (p *taskLogPage) summaryLines() []string {
	s := p.summary
	var out []string
	out = append(out, "任务 ID: "+orDash(s.ID))

	typeLine := "类型: "
	if s.Type == "" {
		typeLine += "未知"
	} else {
		typeLine += taskTypeDisplayName(s.Type) + " (" + s.Type + ")"
	}
	out = append(out, typeLine)

	statusText := s.Status.Label()
	if statusText == "" {
		statusText = "-"
	}
	out = append(out, "状态: "+statusText)

	out = append(out, "开始时间: "+formatTimeOrDash(s.StartedAt))
	out = append(out, "结束时间: "+formatTimeOrDashPtr(s.FinishedAt))
	out = append(out, "退出码: "+formatExitOrDash(s.ExitCode))
	out = append(out, "参数: "+taskParamsSummary(s.Params))

	if s.Tool != "" {
		out = append(out, "工具: "+s.Tool)
	}
	if s.ToolVersion != "" {
		out = append(out, "版本: "+s.ToolVersion)
	}
	if s.LogPath != "" {
		out = append(out, "日志路径: "+s.LogPath)
	}
	if s.EvidencePath != "" {
		out = append(out, "证据路径: "+s.EvidencePath)
	}
	if s.Error != "" {
		out = append(out, "错误: "+s.Error)
	}
	return out
}

// footerText 返回操作提示（running 态额外显示 c 取消任务）。
func (p *taskLogPage) footerText() string {
	switch {
	case p.cancelBusy:
		return "正在取消任务…"
	case p.confirming:
		return "y 确认 · n/Enter/Esc 取消"
	case p.summary != nil && p.summary.Status == contract.TaskRunning:
		return "↑/↓ 或 j/k · PgUp/PgDn 滚动 · r 刷新 · c 取消任务 · Esc 返回"
	default:
		return "↑/↓ 或 j/k · PgUp/PgDn 滚动 · r 刷新 · Esc 返回"
	}
}

// isActiveTaskStatus 返回任务是否仍处于活动（非终态）状态：running 或 pending。
func isActiveTaskStatus(st contract.TaskStatus) bool {
	return st == contract.TaskRunning || st == contract.TaskPending
}

// taskTypeDisplayName 将任务类型名映射为界面显示名（压测计划与工具类型各有约定名）。
func taskTypeDisplayName(t string) string {
	if t == "stress" {
		return "压测计划"
	}
	if name := toolMenuLabel(t); name != t {
		return name
	}
	return t
}

// taskParamsSummary 用稳定排序遍历 params map 生成可读摘要；未知键按稳定格式化保留不丢。
func taskParamsSummary(params map[string]any) string {
	if len(params) == 0 {
		return "-"
	}
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+formatParamValue(params[k]))
	}
	return strings.Join(parts, " ")
}

// formatParamValue 将参数值格式化为稳定可读文本；标量用自然形式，复合类型走 JSON。
func formatParamValue(v any) string {
	switch val := v.(type) {
	case nil:
		return "<nil>"
	case string:
		return val
	case bool:
		return strconv.FormatBool(val)
	case int:
		return strconv.Itoa(val)
	case int64:
		return strconv.FormatInt(val, 10)
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64)
	case []int:
		parts := make([]string, len(val))
		for i, n := range val {
			parts[i] = strconv.Itoa(n)
		}
		return "[" + strings.Join(parts, ",") + "]"
	default:
		if b, err := json.Marshal(v); err == nil {
			return string(b)
		}
		return fmt.Sprintf("%v", v)
	}
}

// orDash 空字符串返回 - 占位。
func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// formatTimeOrDash 零值时间返回 - 占位，否则 RFC3339。
func formatTimeOrDash(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.Format(time.RFC3339)
}

// formatTimeOrDashPtr nil 或零值时间返回 - 占位。
func formatTimeOrDashPtr(t *time.Time) string {
	if t == nil || t.IsZero() {
		return "-"
	}
	return t.Format(time.RFC3339)
}

// formatExitOrDash nil 退出码返回 - 占位。
func formatExitOrDash(code *int) string {
	if code == nil {
		return "-"
	}
	return strconv.Itoa(*code)
}
