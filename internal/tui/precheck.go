package tui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/contract"
)

// precheckDoneMsg 是异步环境预检完成后的结果消息。
type precheckDoneMsg struct {
	output string
	detail string
	err    error
}

// precheckPage 是 Z1 环境预检页：Enter 触发（复用 check-tools 底层检测），
// 结果可滚动查看，完成后通过 phaseCompleteMsg 落盘 MarkPhase(PhasePrecheck, done)。
type precheckPage struct {
	cfg     Config
	backend Backend
	busy    bool
	output  string
	detail  string
	done    bool
	errMsg  string
	scroll  int
}

func newPrecheckPage(cfg Config) page {
	return &precheckPage{cfg: cfg, backend: cfg.Backend}
}

func (p *precheckPage) Title() string { return "Z1 环境预检" }

func (p *precheckPage) Update(msg tea.Msg) (page, tea.Cmd) {
	switch msg := msg.(type) {
	case precheckDoneMsg:
		p.busy = false
		p.scroll = 0
		if msg.err != nil {
			p.errMsg = "预检失败: " + msg.err.Error()
			p.done = false
			return p, nil
		}
		p.errMsg = ""
		p.output = msg.output
		p.detail = msg.detail
		p.done = true
		detail := msg.detail
		if detail == "" {
			detail = "环境预检完成"
		}
		return p, func() tea.Msg {
			return phaseCompleteMsg{phase: contract.PhasePrecheck, detail: detail}
		}
	case tea.KeyMsg:
		if p.busy {
			return p, nil
		}
		switch msg.String() {
		case "enter":
			p.busy = true
			p.done = false
			p.errMsg = ""
			p.output = ""
			p.detail = ""
			p.scroll = 0
			b := p.backend
			return p, func() tea.Msg {
				out, detail, err := b.Precheck(context.Background())
				return precheckDoneMsg{output: out, detail: detail, err: err}
			}
		case "up", "k":
			if p.scroll > 0 {
				p.scroll--
			}
		case "down", "j":
			p.scroll++
		case "pgup":
			p.scroll -= 10
		case "pgdown":
			p.scroll += 10
		case "home", "g":
			p.scroll = 0
		case "end", "G":
			p.scroll = len(splitLines(p.output))
		}
	}
	return p, nil
}

func (p *precheckPage) View(width, height int) string {
	var b strings.Builder
	b.WriteString(sectionStyle.Render("Z1 环境预检") + "\n")
	b.WriteString(dimStyle.Render("按 Enter 触发环境预检（与 aisuan check-tools 相同的底层工具链检测）") + "\n\n")
	switch {
	case p.busy:
		b.WriteString(noticeStyle.Render("预检执行中…") + "\n")
	case p.errMsg != "":
		b.WriteString(errorStyle.Render(p.errMsg) + "\n")
	case p.done:
		label := p.detail
		if label == "" {
			label = "预检完成"
		}
		b.WriteString(okStyle.Render("预检完成: "+label) + "\n")
		if strings.Contains(p.detail, "缺失") {
			b.WriteString(warnStyle.Render("存在缺失工具，请先补齐后再继续交付。") + "\n")
		}
		lines := splitLines(p.output)
		bodyH := height - 8
		if bodyH < 3 {
			bodyH = 3
		}
		window, offset := scrollWindow(lines, p.scroll, bodyH)
		p.scroll = offset
		for _, ln := range window {
			b.WriteString(ln + "\n")
		}
		if ind := scrollIndicator(len(lines), offset, bodyH); ind != "" {
			b.WriteString(dimStyle.Render(ind) + "\n")
		}
	default:
		b.WriteString(dimStyle.Render("尚未执行。按 Enter 开始环境预检；Esc 返回主菜单。") + "\n")
	}
	b.WriteString("\n" + footerStyle.Render("Enter 执行/重新预检 · ↑/↓ 或 PgUp/PgDn 滚动 · Esc 返回主菜单"))
	return b.String()
}

var _ = fmt.Sprintf
