package tui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/collector"
	"aisuan/internal/contract"
)

type collectProgressMsg struct {
	done, total int
	name        string
}

type collectDoneMsg struct {
	artifact string
	err      error
}

// collectPage 是 Z2 硬件采集页：九模块勾选（默认全选）、进度显示，
// 完成后写入 collect-1 并落盘 MarkPhase(PhaseCollect, done)。
type collectPage struct {
	cfg           Config
	backend       Backend
	modules       []string
	selected      map[string]bool
	cursor        int
	busy          bool
	progressDone  int
	progressTotal int
	currentModule string
	artifact      string
	pendingNames  []string
	errMsg        string
	progressCh    chan tea.Msg
}

func newCollectPage(cfg Config) page {
	p := &collectPage{cfg: cfg, backend: cfg.Backend, selected: map[string]bool{}}
	for _, c := range collector.All() {
		name := c.Name()
		p.modules = append(p.modules, name)
		p.selected[name] = true
	}
	return p
}

func (p *collectPage) Title() string { return "Z2 硬件采集" }

func (p *collectPage) selectedNames() []string {
	var names []string
	for _, m := range p.modules {
		if p.selected[m] {
			names = append(names, m)
		}
	}
	return names
}

func (p *collectPage) toggleAll() {
	all := len(p.selectedNames()) == len(p.modules)
	for _, m := range p.modules {
		p.selected[m] = !all
	}
}

func waitCollectProgressCmd(ch chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return msg
	}
}

func (p *collectPage) Update(msg tea.Msg) (page, tea.Cmd) {
	switch msg := msg.(type) {
	case collectProgressMsg:
		if !p.busy {
			return p, nil
		}
		p.progressDone = msg.done
		if msg.total > 0 {
			p.progressTotal = msg.total
		}
		p.currentModule = msg.name
		if p.progressCh != nil {
			return p, waitCollectProgressCmd(p.progressCh)
		}
		return p, nil
	case collectDoneMsg:
		p.busy = false
		if msg.err != nil {
			p.errMsg = "采集失败: " + msg.err.Error()
			return p, nil
		}
		p.errMsg = ""
		p.artifact = msg.artifact
		if p.progressTotal > 0 {
			p.progressDone = p.progressTotal
		}
		detail := fmt.Sprintf("采集 %d 个模块，产物目录: %s", len(p.pendingNames), msg.artifact)
		return p, func() tea.Msg {
			return phaseCompleteMsg{phase: contract.PhaseCollect, detail: detail}
		}
	case tea.KeyMsg:
		if p.busy {
			return p, nil
		}
		switch msg.String() {
		case "up", "k":
			if p.cursor > 0 {
				p.cursor--
			}
		case "down", "j":
			if p.cursor < len(p.modules)-1 {
				p.cursor++
			}
		case " ", "x":
			if p.cursor >= 0 && p.cursor < len(p.modules) {
				name := p.modules[p.cursor]
				p.selected[name] = !p.selected[name]
			}
		case "a":
			p.toggleAll()
		case "enter":
			names := p.selectedNames()
			if len(names) == 0 {
				p.errMsg = "请至少勾选一个采集模块"
				return p, nil
			}
			ch := make(chan tea.Msg, 64)
			p.progressCh = ch
			p.busy = true
			p.errMsg = ""
			p.artifact = ""
			p.progressDone = 0
			p.progressTotal = len(names)
			p.currentModule = ""
			p.pendingNames = names
			b := p.backend
			run := func() tea.Msg {
				art, err := b.Collect(context.Background(), names, func(done, total int, name string) {
					ch <- collectProgressMsg{done: done, total: total, name: name}
				})
				close(ch)
				return collectDoneMsg{artifact: art, err: err}
			}
			return p, tea.Batch(run, waitCollectProgressCmd(ch))
		}
	}
	return p, nil
}

func (p *collectPage) View(width, height int) string {
	var b strings.Builder
	b.WriteString(sectionStyle.Render("Z2 硬件采集") + "\n")
	b.WriteString(dimStyle.Render("勾选需要采集的模块（默认全选）；采集结果写入 collect-1 并落盘状态。") + "\n\n")
	for i, m := range p.modules {
		cursor := "  "
		if i == p.cursor {
			cursor = selectedStyle.Render("> ")
		}
		check := "[ ]"
		if p.selected[m] {
			check = "[x]"
		}
		row := fmt.Sprintf("%s%s %-22s (%s)", cursor, check, moduleDisplayName(m), m)
		if i == p.cursor {
			row = selectedStyle.Render(row)
		}
		b.WriteString(row + "\n")
	}
	b.WriteString("\n")
	if p.busy {
		bar := progressBar(p.progressDone, p.progressTotal, 24)
		fmt.Fprintf(&b, "%s %s %d/%d", noticeStyle.Render("采集进行中"), bar, p.progressDone, p.progressTotal)
		if p.currentModule != "" {
			fmt.Fprintf(&b, " · 当前: %s", moduleDisplayName(p.currentModule))
		}
		b.WriteString("\n")
	} else if p.progressTotal > 0 {
		bar := progressBar(p.progressDone, p.progressTotal, 24)
		fmt.Fprintf(&b, "%s %s %d/%d\n", okStyle.Render("采集进度"), bar, p.progressDone, p.progressTotal)
	}
	if p.artifact != "" {
		b.WriteString(okStyle.Render("采集产物: "+p.artifact) + "\n")
	}
	if p.errMsg != "" {
		b.WriteString(errorStyle.Render(p.errMsg) + "\n")
	}
	b.WriteString("\n" + footerStyle.Render("↑/↓ 选择模块 · 空格 勾选/取消 · a 全选/全不选 · Enter 开始采集 · Esc 返回主菜单"))
	return b.String()
}
