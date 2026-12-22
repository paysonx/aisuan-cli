package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/contract"
)

// Z4 压测页消息。

type stressStartedMsg struct {
	taskID string
	err    error
}

type stressTickMsg struct{}

type stressPollMsg struct {
	status    contract.TaskStatus
	statusErr error
	telemetry Telemetry
	sampleErr error
	progress  PlanProgress
	progErr   error
}

type stressCanceledMsg struct {
	err error
}

// stressPage 是 Z4 压测页：展示 stress-plan、启动任务、跟踪状态与温度/功耗采样，
// 采样超过 TempGuard 上限时请求停止压测任务。真实压测由 Track A 实现通过 Backend
// 注入；本页不直接执行压测命令，也不自动生成结论。
type stressPage struct {
	cfg     Config
	backend Backend

	plan       StressPlan
	planExists bool
	planErr    string

	busy   bool
	taskID string
	status contract.TaskStatus

	planTotal      int
	planCurrent    int
	planRunning    bool
	planDone       bool
	planLastTask   string
	planLastStatus contract.TaskStatus
	planErrMsg     string

	hasTelemetry bool
	telemetry    Telemetry
	sampleDetail string

	overTemp bool

	notice string
	errMsg string
}

func newStressPage(cfg Config) page {
	p := &stressPage{cfg: cfg, backend: cfg.Backend, status: contract.TaskPending}
	if cfg.Backend != nil {
		plan, exists, err := cfg.Backend.LoadStressPlan(context.Background())
		switch {
		case err != nil:
			p.planErr = "读取 stress-plan.json 失败: " + err.Error()
		case !exists:
			p.planErr = "尚未生成 stress-plan.json，请先到 Z3 压测准备保存计划"
		default:
			p.plan = plan
			p.planExists = true
		}
	}
	return p
}

func (p *stressPage) Title() string { return "Z4 压测" }

func (p *stressPage) tickInterval() time.Duration {
	if p.cfg.TickInterval > 0 {
		return p.cfg.TickInterval
	}
	return time.Second
}

func (p *stressPage) tickCmd() tea.Cmd {
	interval := p.tickInterval()
	return tea.Tick(interval, func(time.Time) tea.Msg { return stressTickMsg{} })
}

func isTerminalStatus(s contract.TaskStatus) bool {
	switch s {
	case contract.TaskCompleted, contract.TaskFailed, contract.TaskCanceled,
		contract.TaskTimeout, contract.TaskInterrupted:
		return true
	}
	return false
}

func pollStressCmd(b Backend, taskID string) tea.Cmd {
	return func() tea.Msg {
		ctx := context.Background()
		st, stErr := b.StressStatus(ctx, taskID)
		tel, sampleErr := b.SampleStress(ctx, taskID)
		prog, progErr := b.StressPlanProgress(ctx)
		return stressPollMsg{status: st, statusErr: stErr, telemetry: tel, sampleErr: sampleErr, progress: prog, progErr: progErr}
	}
}

func startStressCmd(b Backend, plan StressPlan) tea.Cmd {
	return func() tea.Msg {
		id, err := b.StartStress(context.Background(), plan)
		return stressStartedMsg{taskID: id, err: err}
	}
}

func cancelStressCmd(b Backend, taskID string) tea.Cmd {
	return func() tea.Msg {
		return stressCanceledMsg{err: b.CancelStress(context.Background(), taskID)}
	}
}

func (p *stressPage) Update(msg tea.Msg) (page, tea.Cmd) {
	switch m := msg.(type) {
	case tea.KeyMsg:
		return p.handleKey(m)
	case stressStartedMsg:
		p.busy = false
		if m.err != nil {
			p.errMsg = "启动压测失败: " + m.err.Error()
			return p, nil
		}
		p.errMsg = ""
		p.taskID = m.taskID
		p.status = contract.TaskRunning
		p.planTotal = len(p.plan.Profile.Tools)
		p.planCurrent = 0
		p.planRunning = true
		p.planDone = false
		p.planLastTask = ""
		p.planErrMsg = ""
		p.overTemp = false
		p.hasTelemetry = false
		p.sampleDetail = ""
		p.notice = "压测任务已启动: " + m.taskID
		return p, p.tickCmd()
	case stressTickMsg:
		if p.taskID == "" || p.busy || isTerminalStatus(p.status) {
			return p, nil
		}
		return p, pollStressCmd(p.backend, p.taskID)
	case stressPollMsg:
		return p.handlePoll(m)
	case stressCanceledMsg:
		if m.err != nil {
			p.errMsg = "停止压测任务失败: " + m.err.Error()
			// 允许下一次采样重试超限保护。
			p.overTemp = false
			return p, nil
		}
		p.errMsg = ""
		p.overTemp = true
		p.notice = "超限停测：已请求停止压测任务"
		return p, nil
	}
	return p, nil
}

func (p *stressPage) handlePoll(m stressPollMsg) (page, tea.Cmd) {
	if p.taskID == "" {
		return p, nil
	}
	if m.statusErr != nil {
		p.errMsg = "查询压测任务状态失败: " + m.statusErr.Error()
		return p, nil
	}
	p.errMsg = ""
	if m.sampleErr != nil {
		p.hasTelemetry = false
		p.telemetry = Telemetry{}
		p.sampleDetail = m.sampleErr.Error()
	} else {
		p.telemetry = m.telemetry
		p.hasTelemetry = true
		p.sampleDetail = m.telemetry.Detail
	}
	if m.status != "" {
		p.status = m.status
	}
	if m.progErr == nil && m.progress.Total > 0 {
		p.planTotal = m.progress.Total
		p.planCurrent = m.progress.Current
		p.planRunning = m.progress.Running
		if strings.TrimSpace(m.progress.LastTaskID) != "" {
			p.planLastTask = m.progress.LastTaskID
		}
		if m.progress.LastStatus != "" {
			p.planLastStatus = m.progress.LastStatus
		}
		if m.progress.LastErr != "" {
			p.planErrMsg = m.progress.LastErr
		}
	}

	var cmds []tea.Cmd

	// 超限保护：只对有效采样生效；温度严格高于上限时请求停测。
	if p.planExists && p.hasTelemetry && p.telemetry.Valid && !p.overTemp &&
		p.telemetry.TempC > float64(p.plan.TempGuard.MaxCelsius) &&
		!isTerminalStatus(p.status) {
		p.overTemp = true
		p.notice = fmt.Sprintf("超限停测：温度 %.1f°C 超过上限 %d°C，正在停止压测任务",
			p.telemetry.TempC, p.plan.TempGuard.MaxCelsius)
		cmds = append(cmds, cancelStressCmd(p.backend, p.taskID))
	}

	// 多工具计划：首个任务结束后继续轮询，直到后台管线执行完全部工具。
	// 单工具计划：保持原有行为，任务完成即发分区完成消息。
	// 分区完成消息只在计划正常完成时发出；取消/失败不标记 Z4 完成。
	multi := p.planTotal > 1
	if isTerminalStatus(p.status) {
		if multi && p.planRunning {
			cmds = append(cmds, p.tickCmd())
			return p, tea.Batch(cmds...)
		}
		completed := p.status == contract.TaskCompleted
		if multi {
			completed = p.planLastStatus == contract.TaskCompleted
		}
		if completed && !p.planDone {
			p.planDone = true
			taskID := p.taskID
			if p.planTotal > 1 && strings.TrimSpace(p.planLastTask) != "" {
				taskID = p.planLastTask
			}
			detail := "压测任务完成: " + taskID
			if p.planErrMsg != "" {
				detail += "（管线告警: " + p.planErrMsg + "）"
			}
			cmds = append(cmds, func() tea.Msg {
				return phaseCompleteMsg{phase: contract.PhaseStress, detail: detail, taskID: taskID}
			})
		}
		if len(cmds) == 0 {
			return p, nil
		}
		return p, tea.Batch(cmds...)
	}

	cmds = append(cmds, p.tickCmd())
	return p, tea.Batch(cmds...)
}

func (p *stressPage) handleKey(k tea.KeyMsg) (page, tea.Cmd) {
	switch k.String() {
	case "enter":
		if p.busy || p.taskID != "" {
			return p, nil
		}
		if !p.planExists {
			p.errMsg = "无法启动压测：尚未生成 stress-plan.json"
			return p, nil
		}
		p.busy = true
		p.errMsg = ""
		p.notice = ""
		p.status = contract.TaskPending
		return p, startStressCmd(p.backend, p.plan)
	case "r":
		if p.busy || p.taskID != "" {
			return p, nil
		}
		plan, exists, err := p.backend.LoadStressPlan(context.Background())
		switch {
		case err != nil:
			p.planErr = "读取 stress-plan.json 失败: " + err.Error()
		case !exists:
			p.planExists = false
			p.planErr = "尚未生成 stress-plan.json，请先到 Z3 压测准备保存计划"
		default:
			p.plan = plan
			p.planExists = true
			p.planErr = ""
			p.notice = "已重新加载 stress-plan.json"
		}
		return p, nil
	case "c":
		if p.busy || p.taskID == "" || isTerminalStatus(p.status) {
			return p, nil
		}
		p.errMsg = ""
		p.notice = "正在停止压测任务…"
		return p, cancelStressCmd(p.backend, p.taskID)
	}
	return p, nil
}

func (p *stressPage) planSummary() string {
	if !p.planExists {
		return ""
	}
	names := make([]string, 0, len(p.plan.Profile.Tools))
	for _, t := range p.plan.Profile.Tools {
		names = append(names, stressToolDisplayName(t.Name))
	}
	return fmt.Sprintf("压测计划: %s（%s）", p.plan.Profile.Name, strings.Join(names, "、"))
}

func (p *stressPage) View(width, height int) string {
	var lines []string
	lines = append(lines, titleStyle.Render(p.Title()))
	lines = append(lines, "")

	if p.planExists {
		lines = append(lines, p.planSummary())
		lines = append(lines, fmt.Sprintf("工具时长: %s", planToolsSummary(p.plan)))
		lines = append(lines, fmt.Sprintf("温度保护: 上限 %d°C · 采样周期 %d 秒", p.plan.TempGuard.MaxCelsius, p.plan.TempGuard.SampleSec))
	} else if p.planErr != "" {
		lines = append(lines, warnStyle.Render(p.planErr))
	}
	lines = append(lines, "")

	if p.taskID == "" {
		lines = append(lines, "任务状态: 尚未启动（Enter 启动压测任务，r 重新加载 stress-plan.json）")
	} else {
		lines = append(lines, fmt.Sprintf("任务状态: %s（任务 %s）", p.status.Label(), p.taskID))
		if p.planTotal > 1 {
			state := "执行中"
			if !p.planRunning {
				state = "已结束"
			}
			lines = append(lines, fmt.Sprintf("计划进度: 工具 %d/%d（%s）", p.planCurrent, p.planTotal, state))
			if p.planErrMsg != "" {
				lines = append(lines, warnStyle.Render("计划告警: "+p.planErrMsg))
			}
		}
	}

	if p.taskID != "" {
		switch {
		case p.hasTelemetry && p.telemetry.Valid:
			lines = append(lines, fmt.Sprintf("温度: %.1f°C  /  上限 %d°C", p.telemetry.TempC, p.plan.TempGuard.MaxCelsius))
			lines = append(lines, fmt.Sprintf("功耗: %.1f W", p.telemetry.PowerW))
			if p.sampleDetail != "" {
				lines = append(lines, "采样说明: "+p.sampleDetail)
			}
		case p.hasTelemetry && !p.telemetry.Valid:
			detail := p.sampleDetail
			if detail == "" {
				detail = "采样器未返回有效数据"
			}
			lines = append(lines, warnStyle.Render("温度/功耗: 暂不可用（"+detail+"）"))
		case p.sampleDetail != "":
			lines = append(lines, warnStyle.Render("采样失败: "+p.sampleDetail))
		default:
			lines = append(lines, "温度/功耗: 等待采样…")
		}
	}

	if p.overTemp {
		lines = append(lines, warnStyle.Render("超限停测保护已触发"))
	}
	if p.notice != "" {
		lines = append(lines, noticeStyle.Render(p.notice))
	}
	if p.errMsg != "" {
		lines = append(lines, errorStyle.Render(p.errMsg))
	}
	if p.busy {
		lines = append(lines, noticeStyle.Render("正在启动压测任务…"))
	}

	lines = append(lines, "")
	lines = append(lines, footerStyle.Render("Enter 启动任务 · c 停止任务 · r 重新加载计划 · Esc 返回主菜单"))
	_ = width
	_ = height
	return strings.Join(lines, "\n")
}

func planToolsSummary(plan StressPlan) string {
	parts := make([]string, 0, len(plan.Profile.Tools))
	for _, t := range plan.Profile.Tools {
		parts = append(parts, fmt.Sprintf("%s %d 秒", stressToolDisplayName(t.Name), t.Duration))
	}
	return strings.Join(parts, "、")
}
