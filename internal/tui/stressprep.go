package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/contract"
)

type stressPlanSavedMsg struct {
	path string
	err  error
}

// stressPreset 是 Z3 可选的压测组合预设。默认项严格使用契约默认压测组合
// （单工具 gpu-burn 1800s）与默认温度保护（85°C/2s）。
type stressPreset struct {
	Name    string
	Profile contract.StressProfile
}

func stressPresets() []stressPreset {
	return []stressPreset{
		{Name: "单工具 gpu-burn 1800s（默认）", Profile: contract.DefaultStressProfile()},
		{Name: "快速验证 gpu-burn 300s", Profile: contract.StressProfile{Name: "gpu-burn-5m", Tools: []contract.StressTool{{Name: "gpuburn", Duration: 300}}}},
		{Name: "显存带宽诊断 nvbandwidth 600s", Profile: contract.StressProfile{Name: "nvbandwidth-10m", Tools: []contract.StressTool{{Name: "nvbandwidth", Duration: 600}}}},
		{Name: "GPU 诊断 dcgm 600s", Profile: contract.StressProfile{Name: "dcgm-10m", Tools: []contract.StressTool{{Name: "dcgm", Duration: 600}}}},
	}
}

func cloneProfile(in contract.StressProfile) contract.StressProfile {
	cp := in
	cp.Tools = make([]contract.StressTool, len(in.Tools))
	for i, t := range in.Tools {
		ct := t
		if t.Args != nil {
			ct.Args = append([]string(nil), t.Args...)
		}
		cp.Tools[i] = ct
	}
	return cp
}

// stressPrepPage 是 Z3 压测准备页：预设选择（默认单工具 gpu-burn 1800s）、
// 增删工具/编辑时长、编辑 TempGuard，保存写 stress-plan.json 并落盘 PhaseStressPrep done。
type stressPrepPage struct {
	cfg        Config
	backend    Backend
	plan       StressPlan
	presetIdx  int
	toolCursor int
	busy       bool
	errMsg     string
	notice     string
	savedPath  string
	inputMode  string // "" | "duration" | "max" | "sample"
	input      textinput.Model
}

func newStressPrepPage(cfg Config) page {
	p := &stressPrepPage{
		cfg:       cfg,
		backend:   cfg.Backend,
		plan:      StressPlan{Profile: contract.DefaultStressProfile(), TempGuard: contract.DefaultTempGuard()},
		presetIdx: 0,
	}
	ti := textinput.New()
	ti.CharLimit = 8
	ti.Width = 12
	p.input = ti
	if cfg.Backend != nil {
		plan, exists, err := cfg.Backend.LoadStressPlan(context.Background())
		if err != nil {
			p.errMsg = "读取已有压测计划失败: " + err.Error()
		} else if exists {
			p.plan = cloneStressPlan(plan)
			if p.plan.Profile.Name == "" {
				p.plan.Profile.Name = "custom"
			}
			p.detectPreset()
		}
	}
	return p
}

// detectPreset 在已有计划与某预设 profile 完全一致时定位到该预设，否则视为自定义。
func (p *stressPrepPage) detectPreset() {
	p.presetIdx = -1
	for i, pr := range stressPresets() {
		if pr.Profile.Name != p.plan.Profile.Name || len(pr.Profile.Tools) != len(p.plan.Profile.Tools) {
			continue
		}
		same := true
		for j := range pr.Profile.Tools {
			a, b := pr.Profile.Tools[j], p.plan.Profile.Tools[j]
			if a.Name != b.Name || a.Duration != b.Duration || len(a.Args) != len(b.Args) {
				same = false
				break
			}
			for k := range a.Args {
				if a.Args[k] != b.Args[k] {
					same = false
					break
				}
			}
		}
		if same {
			p.presetIdx = i
			return
		}
	}
}

func (p *stressPrepPage) Title() string { return "Z3 压测准备" }

func (p *stressPrepPage) beginInput(mode, initial string) {
	p.inputMode = mode
	p.errMsg = ""
	p.input.SetValue(initial)
	p.input.CursorEnd()
	p.input.Focus()
}

// finishInput 解析并应用当前输入框内容；非法输入保留编辑状态并提示。
func (p *stressPrepPage) finishInput() {
	raw := strings.TrimSpace(p.input.Value())
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		p.errMsg = "请输入正整数"
		return
	}
	switch p.inputMode {
	case "duration":
		if p.toolCursor < 0 || p.toolCursor >= len(p.plan.Profile.Tools) {
			p.errMsg = "当前没有可编辑的工具"
			return
		}
		p.plan.Profile.Tools[p.toolCursor].Duration = n
		p.presetIdx = -1
		p.notice = fmt.Sprintf("已设置 %s 时长为 %d 秒", stressToolDisplayName(p.plan.Profile.Tools[p.toolCursor].Name), n)
	case "max":
		p.plan.TempGuard.MaxCelsius = n
		p.notice = fmt.Sprintf("已设置温度上限为 %d°C", n)
	case "sample":
		p.plan.TempGuard.SampleSec = n
		p.notice = fmt.Sprintf("已设置采样周期为 %d 秒", n)
	default:
		p.errMsg = "未知输入项"
		return
	}
	p.inputMode = ""
	p.input.Blur()
	p.errMsg = ""
}

// HandleEsc 实现 escHandler：输入态 Esc 仅取消当前输入（保留已编辑的计划状态），
// 否则返回未消费以让 updatePage 返回交付流程菜单。
func (p *stressPrepPage) HandleEsc() (bool, tea.Cmd) {
	if p.inputMode == "" {
		return false, nil
	}
	p.inputMode = ""
	p.input.Blur()
	p.errMsg = ""
	return true, nil
}

func (p *stressPrepPage) validatePlan() error {
	if len(p.plan.Profile.Tools) == 0 {
		return fmt.Errorf("至少保留一个压测工具")
	}
	for _, t := range p.plan.Profile.Tools {
		if t.Duration <= 0 {
			return fmt.Errorf("工具 %s 的时长必须为正整数秒", stressToolDisplayName(t.Name))
		}
	}
	if p.plan.TempGuard.MaxCelsius <= 0 {
		return fmt.Errorf("温度上限必须为正整数（°C）")
	}
	if p.plan.TempGuard.SampleSec <= 0 {
		return fmt.Errorf("采样周期必须为正整数（秒）")
	}
	return nil
}

func (p *stressPrepPage) Update(msg tea.Msg) (page, tea.Cmd) {
	switch msg := msg.(type) {
	case stressPlanSavedMsg:
		p.busy = false
		if msg.err != nil {
			p.errMsg = "保存压测计划失败: " + msg.err.Error()
			return p, nil
		}
		p.errMsg = ""
		p.savedPath = msg.path
		p.notice = "压测计划已写入: " + msg.path
		path := msg.path
		return p, func() tea.Msg {
			return phaseCompleteMsg{phase: contract.PhaseStressPrep, detail: "已写入 stress-plan.json: " + path}
		}
	case tea.KeyMsg:
		if p.busy {
			return p, nil
		}
		if p.inputMode != "" {
			if msg.Type == tea.KeyEnter {
				p.finishInput()
				return p, nil
			}
			var cmd tea.Cmd
			p.input, cmd = p.input.Update(msg)
			return p, cmd
		}
		switch key := msg.String(); key {
		case "up", "k":
			if p.toolCursor > 0 {
				p.toolCursor--
			}
		case "down", "j":
			if p.toolCursor < len(p.plan.Profile.Tools)-1 {
				p.toolCursor++
			}
		case "1", "2", "3", "4":
			idx := int(key[0] - '1')
			presets := stressPresets()
			if idx < len(presets) {
				p.plan.Profile = cloneProfile(presets[idx].Profile)
				p.presetIdx = idx
				p.toolCursor = 0
				p.notice = "已选择预设: " + presets[idx].Name
				p.errMsg = ""
			}
		case "left", "h":
			if len(p.plan.Profile.Tools) > 0 {
				t := &p.plan.Profile.Tools[p.toolCursor]
				if t.Duration > 60 {
					t.Duration -= 60
				}
				p.presetIdx = -1
				p.notice = fmt.Sprintf("%s 时长: %d 秒", stressToolDisplayName(t.Name), t.Duration)
			}
		case "right", "l":
			if len(p.plan.Profile.Tools) > 0 {
				t := &p.plan.Profile.Tools[p.toolCursor]
				t.Duration += 60
				p.presetIdx = -1
				p.notice = fmt.Sprintf("%s 时长: %d 秒", stressToolDisplayName(t.Name), t.Duration)
			}
		case "a":
			existing := map[string]bool{}
			for _, t := range p.plan.Profile.Tools {
				existing[t.Name] = true
			}
			added := ""
			for _, typ := range stressToolTypes() {
				if !existing[typ] {
					p.plan.Profile.Tools = append(p.plan.Profile.Tools, contract.StressTool{Name: typ, Duration: 300})
					p.toolCursor = len(p.plan.Profile.Tools) - 1
					added = typ
					break
				}
			}
			if added == "" {
				p.errMsg = "已包含全部可用压测工具"
			} else {
				p.presetIdx = -1
				p.errMsg = ""
				p.notice = fmt.Sprintf("已添加工具: %s（默认 300 秒，可用 ←/→ 或 e 修改时长）", stressToolDisplayName(added))
			}
		case "d":
			if len(p.plan.Profile.Tools) <= 1 {
				p.errMsg = "至少保留一个压测工具"
			} else {
				removed := p.plan.Profile.Tools[p.toolCursor].Name
				p.plan.Profile.Tools = append(p.plan.Profile.Tools[:p.toolCursor], p.plan.Profile.Tools[p.toolCursor+1:]...)
				if p.toolCursor >= len(p.plan.Profile.Tools) {
					p.toolCursor = len(p.plan.Profile.Tools) - 1
				}
				p.presetIdx = -1
				p.errMsg = ""
				p.notice = "已删除工具: " + stressToolDisplayName(removed)
			}
		case "e":
			if len(p.plan.Profile.Tools) > 0 {
				p.beginInput("duration", strconv.Itoa(p.plan.Profile.Tools[p.toolCursor].Duration))
			}
		case "c":
			p.beginInput("max", strconv.Itoa(p.plan.TempGuard.MaxCelsius))
		case "i":
			p.beginInput("sample", strconv.Itoa(p.plan.TempGuard.SampleSec))
		case "enter":
			if err := p.validatePlan(); err != nil {
				p.errMsg = err.Error()
				return p, nil
			}
			p.busy = true
			p.errMsg = ""
			p.notice = ""
			plan := cloneStressPlan(p.plan)
			b := p.backend
			return p, func() tea.Msg {
				path, err := b.SaveStressPlan(context.Background(), plan)
				return stressPlanSavedMsg{path: path, err: err}
			}
		}
	}
	return p, nil
}

func (p *stressPrepPage) inputPrompt() string {
	switch p.inputMode {
	case "duration":
		if p.toolCursor >= 0 && p.toolCursor < len(p.plan.Profile.Tools) {
			return "输入 " + stressToolDisplayName(p.plan.Profile.Tools[p.toolCursor].Name) + " 时长（秒），Enter 确认: "
		}
		return "输入工具时长（秒），Enter 确认: "
	case "max":
		return "输入温度上限（°C），Enter 确认: "
	case "sample":
		return "输入采样周期（秒），Enter 确认: "
	default:
		return ""
	}
}

func (p *stressPrepPage) View(width, height int) string {
	var b strings.Builder
	b.WriteString(sectionStyle.Render("Z3 压测准备") + "\n")
	b.WriteString(dimStyle.Render("选择压测预设并编辑工具/时长/温度保护，Enter 写入 stress-plan.json 并落盘状态。") + "\n\n")
	b.WriteString(sectionStyle.Render("预设（按数字键 1–4 选择）") + "\n")
	for i, pr := range stressPresets() {
		mark := "[ ]"
		if i == p.presetIdx {
			mark = "[*]"
		}
		line := fmt.Sprintf("  %s %d. %s", mark, i+1, pr.Name)
		if i == p.presetIdx {
			b.WriteString(selectedStyle.Render(line) + "\n")
		} else {
			b.WriteString(line + "\n")
		}
	}
	if p.presetIdx == -1 {
		b.WriteString(selectedStyle.Render("  [*] 自定义计划: "+p.plan.Profile.Name) + "\n")
	}
	b.WriteString("\n" + sectionStyle.Render(fmt.Sprintf("压测工具（计划: %s）", p.plan.Profile.Name)) + "\n")
	if len(p.plan.Profile.Tools) == 0 {
		b.WriteString(warnStyle.Render("  （无工具）") + "\n")
	}
	for i, t := range p.plan.Profile.Tools {
		cursor := "  "
		if i == p.toolCursor {
			cursor = selectedStyle.Render("> ")
		}
		line := fmt.Sprintf("%s%s  %-12s %5d 秒", cursor, stressToolDisplayName(t.Name), "", t.Duration)
		if i == p.toolCursor {
			line = selectedStyle.Render(line)
		}
		b.WriteString(line + "\n")
	}
	fmt.Fprintf(&b, "\n温度保护: 温度上限 %d°C · 采样周期 %d 秒\n", p.plan.TempGuard.MaxCelsius, p.plan.TempGuard.SampleSec)
	if p.inputMode != "" {
		fmt.Fprintf(&b, "\n%s%s", noticeStyle.Render(p.inputPrompt()), p.input.View())
		b.WriteString("\n" + dimStyle.Render("Enter 确认输入 · Esc 取消当前输入"))
	}
	if p.busy {
		b.WriteString("\n" + noticeStyle.Render("正在保存 stress-plan.json…"))
	}
	if p.errMsg != "" {
		b.WriteString("\n" + errorStyle.Render(p.errMsg))
	}
	if p.notice != "" {
		b.WriteString("\n" + okStyle.Render(p.notice))
	}
	b.WriteString("\n\n" + footerStyle.Render("1–4 预设 · ↑/↓ 选工具 · ←/→ 调时长±60s · e 时长 · a 添加 · d 删除 · c 温度上限 · i 采样周期 · Enter 保存并完成 · Esc 返回"))
	return b.String()
}
