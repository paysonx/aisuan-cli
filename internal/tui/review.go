package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/contract"
)

// secondCollectDoneMsg 是 GPU 二次采集（含前后报告读取与对比）完成后的消息。
type secondCollectDoneMsg struct {
	artifact string
	before   *contract.Report
	after    *contract.Report
	err      error
}

// diffKind 标注前后对比行的类别。
type diffKind int

const (
	diffSame diffKind = iota
	diffChanged
	diffAdded
	diffRemoved
)

// diffRow 是前后对比视图中的一行：同一字段在前次与二次采集中的值。
type diffRow struct {
	Key    string
	Before string
	After  string
	Kind   diffKind
}

// Mark 返回差异标注文本；未变化的行不带标注。
func (r diffRow) Mark() string {
	switch r.Kind {
	case diffChanged:
		return "[差异]"
	case diffAdded:
		return "[新增]"
	case diffRemoved:
		return "[仅前次]"
	default:
		return ""
	}
}

// Display 返回对比行的可读文本。
func (r diffRow) Display() string {
	switch r.Kind {
	case diffChanged:
		return fmt.Sprintf("[差异] %s: 前=%s → 后=%s", r.Key, r.Before, r.After)
	case diffAdded:
		return fmt.Sprintf("[新增] %s: 后=%s", r.Key, r.After)
	case diffRemoved:
		return fmt.Sprintf("[仅前次] %s: 前=%s", r.Key, r.Before)
	default:
		return fmt.Sprintf("  %s: %s", r.Key, r.After)
	}
}

// flattenModule 把模块 Data 的叶子 Measurement 展平为 路径→可读值；键排序保证顺序稳定。
func flattenModule(module string, data map[string]any) map[string]string {
	out := map[string]string{}
	var walk func(prefix string, v any)
	walk = func(prefix string, v any) {
		switch x := v.(type) {
		case contract.Measurement:
			out[prefix] = formatMeasurement(x)
		case *contract.Measurement:
			if x == nil {
				out[prefix] = "—"
			} else {
				out[prefix] = formatMeasurement(*x)
			}
		case contract.Record:
			keys := make([]string, 0, len(x))
			for k := range x {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				walk(prefix+"."+k, x[k])
			}
		case map[string]contract.Measurement:
			keys := make([]string, 0, len(x))
			for k := range x {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				walk(prefix+"."+k, x[k])
			}
		case map[string]any:
			keys := make([]string, 0, len(x))
			for k := range x {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				walk(prefix+"."+k, x[k])
			}
		case []contract.Measurement:
			for i, item := range x {
				walk(fmt.Sprintf("%s[%d]", prefix, i), item)
			}
		case []any:
			for i, item := range x {
				walk(fmt.Sprintf("%s[%d]", prefix, i), item)
			}
		default:
			out[prefix] = "—"
		}
	}
	walk(module, data)
	return out
}

func formatMeasurement(m contract.Measurement) string {
	val := "—"
	if m.Value != nil {
		val = fmt.Sprint(m.Value)
	}
	if m.Unit != "" {
		val += " " + m.Unit
	}
	if m.Status != contract.StatusOK {
		if m.Detail != "" {
			val += fmt.Sprintf(" [%s: %s]", m.Status.Label(), m.Detail)
		} else {
			val += fmt.Sprintf(" [%s]", m.Status.Label())
		}
	}
	return val
}

// reportModules 返回报告按模块名展平后的字段表。
func reportModules(r *contract.Report) map[string]map[string]string {
	out := map[string]map[string]string{}
	if r == nil {
		return out
	}
	for name, mod := range r.Modules {
		if mod == nil {
			out[name] = map[string]string{}
			continue
		}
		out[name] = flattenModule(name, mod.Data)
	}
	return out
}

// compareReports 仅对比二次采集报告中出现的模块（GPU），逐字段列出前/后值并标注差异。
func compareReports(before, after *contract.Report) []diffRow {
	bm := reportModules(before)
	am := reportModules(after)
	modNames := make([]string, 0, len(am))
	for name := range am {
		modNames = append(modNames, name)
	}
	sort.Strings(modNames)

	var rows []diffRow
	for _, mod := range modNames {
		beforeFields := bm[mod]
		afterFields := am[mod]
		keys := map[string]struct{}{}
		for k := range beforeFields {
			keys[k] = struct{}{}
		}
		for k := range afterFields {
			keys[k] = struct{}{}
		}
		sorted := make([]string, 0, len(keys))
		for k := range keys {
			sorted = append(sorted, k)
		}
		sort.Strings(sorted)
		for _, k := range sorted {
			bv, bok := beforeFields[k]
			av, aok := afterFields[k]
			row := diffRow{Key: k, Before: bv, After: av}
			switch {
			case !bok && aok:
				row.Kind = diffAdded
			case bok && !aok:
				row.Kind = diffRemoved
			case bv != av:
				row.Kind = diffChanged
			default:
				row.Kind = diffSame
			}
			rows = append(rows, row)
		}
	}
	return rows
}

func secondCollectCmd(b Backend) tea.Cmd {
	return func() tea.Msg {
		ctx := context.Background()
		art, err := b.SecondCollect(ctx)
		if err != nil {
			return secondCollectDoneMsg{err: err}
		}
		before, err := b.LoadCollectReport(ctx, "collect-1")
		if err != nil {
			return secondCollectDoneMsg{artifact: art, err: fmt.Errorf("二次采集已写入 %s，但读取 collect-1 报告失败: %w", art, err)}
		}
		after, err := b.LoadCollectReport(ctx, "collect-2")
		if err != nil {
			return secondCollectDoneMsg{artifact: art, err: fmt.Errorf("二次采集已写入 %s，但读取 collect-2 报告失败: %w", art, err)}
		}
		return secondCollectDoneMsg{artifact: art, before: before, after: after}
	}
}

// reviewPage 是 Z5 复核页：GPU 二次采集、前后对比、人工三选一结论与经办人/理由录入。
// 页面永不自动生成结论，必须由人工选择结论并填写经办人后提交。
type reviewPage struct {
	cfg     Config
	backend Backend

	busy       bool
	secondDone bool
	secondArt  string
	compareErr string
	before     *contract.Report
	after      *contract.Report
	rows       []diffRow
	scroll     int

	verdict   contract.Verdict
	reviewer  string
	reason    string
	inputMode string // "reviewer" | "reason" | ""
	input     textinput.Model
	errMsg    string
	notice    string
}

func (p *reviewPage) now() time.Time {
	if p.cfg.Now != nil {
		return p.cfg.Now()
	}
	return time.Now()
}

func newReviewPage(cfg Config) page {
	in := textinput.New()
	in.Prompt = ""
	in.CharLimit = 128
	in.Width = 56
	p := &reviewPage{cfg: cfg, backend: cfg.Backend, input: in}
	// 恢复现场：若 collect-2 已存在（之前已做过二次采集），直接展示对比结果。
	if cfg.Backend != nil {
		ctx := context.Background()
		after, afterErr := cfg.Backend.LoadCollectReport(ctx, "collect-2")
		if afterErr == nil {
			before, beforeErr := cfg.Backend.LoadCollectReport(ctx, "collect-1")
			if beforeErr != nil {
				p.compareErr = "读取 collect-1 报告失败: " + beforeErr.Error()
				p.errMsg = p.compareErr
			} else {
				p.secondDone = true
				p.after = after
				p.before = before
				p.rows = compareReports(before, after)
			}
		}
	}
	return p
}

func (p *reviewPage) Title() string { return "Z5 复核确认" }

func (p *reviewPage) openInput(mode, initial string) {
	p.inputMode = mode
	p.input.SetValue(initial)
	p.input.CursorEnd()
	p.input.Focus()
}

func (p *reviewPage) confirmInput() {
	val := strings.TrimSpace(p.input.Value())
	switch p.inputMode {
	case "reviewer":
		if val == "" {
			p.errMsg = "经办人不能为空"
			return
		}
		p.reviewer = val
		p.notice = "经办人已填写: " + val
	case "reason":
		p.reason = val
		p.notice = "复核理由已填写"
	}
	p.errMsg = ""
	p.inputMode = ""
	p.input.Blur()
}

func (p *reviewPage) submit() (page, tea.Cmd) {
	if p.busy {
		return p, nil
	}
	if !p.secondDone {
		p.errMsg = "请先完成 GPU 二次采集（按 g）"
		return p, nil
	}
	if !p.verdict.Valid() {
		p.errMsg = "请先选择复核结论（1 通过 / 2 不通过 / 3 暂缓）"
		return p, nil
	}
	reviewer := strings.TrimSpace(p.reviewer)
	if reviewer == "" {
		p.errMsg = "经办人不能为空，请按 e 输入经办人"
		return p, nil
	}
	p.errMsg = ""
	review := contract.ReviewRecord{
		Verdict:    p.verdict,
		Reviewer:   reviewer,
		Reason:     strings.TrimSpace(p.reason),
		ReviewedAt: p.now().Format(time.RFC3339),
	}
	detail := fmt.Sprintf("人工复核结论: %s · 经办人: %s", review.Verdict.Label(), reviewer)
	if review.Reason != "" {
		detail += " · 理由: " + review.Reason
	}
	return p, func() tea.Msg {
		return phaseCompleteMsg{phase: contract.PhaseReview, detail: detail, review: &review}
	}
}

func (p *reviewPage) handleKey(k tea.KeyMsg) (page, tea.Cmd) {
	if p.inputMode != "" {
		if k.Type == tea.KeyEnter {
			p.confirmInput()
			return p, nil
		}
		var cmd tea.Cmd
		p.input, cmd = p.input.Update(k)
		return p, cmd
	}

	switch k.String() {
	case "g":
		if p.busy {
			return p, nil
		}
		p.busy = true
		p.errMsg = ""
		p.notice = ""
		return p, secondCollectCmd(p.backend)
	case "1":
		p.verdict = contract.VerdictPass
		p.notice = "已选择结论: 通过（待提交）"
		p.errMsg = ""
	case "2":
		p.verdict = contract.VerdictFail
		p.notice = "已选择结论: 不通过（待提交）"
		p.errMsg = ""
	case "3":
		p.verdict = contract.VerdictHold
		p.notice = "已选择结论: 暂缓（待提交）"
		p.errMsg = ""
	case "e":
		p.openInput("reviewer", p.reviewer)
		p.errMsg = ""
	case "m":
		p.openInput("reason", p.reason)
		p.errMsg = ""
	case "enter":
		return p.submit()
	case "up", "k":
		if p.scroll > 0 {
			p.scroll--
		}
	case "down", "j":
		if p.scroll < len(p.rows)-1 {
			p.scroll++
		}
	case "pgup":
		p.scroll -= 5
		if p.scroll < 0 {
			p.scroll = 0
		}
	case "pgdown":
		p.scroll += 5
		if p.scroll > len(p.rows)-1 {
			p.scroll = len(p.rows) - 1
		}
	case "home":
		p.scroll = 0
	case "end":
		if len(p.rows) > 0 {
			p.scroll = len(p.rows) - 1
		}
	}
	p.clampScroll()
	return p, nil
}

func (p *reviewPage) clampScroll() {
	if len(p.rows) == 0 {
		p.scroll = 0
		return
	}
	if p.scroll < 0 {
		p.scroll = 0
	}
	if p.scroll >= len(p.rows) {
		p.scroll = len(p.rows) - 1
	}
}

func (p *reviewPage) Update(msg tea.Msg) (page, tea.Cmd) {
	switch m := msg.(type) {
	case tea.KeyMsg:
		return p.handleKey(m)
	case secondCollectDoneMsg:
		p.busy = false
		if m.err != nil {
			p.errMsg = "二次采集失败: " + m.err.Error()
			if m.artifact != "" {
				p.secondArt = m.artifact
			}
			return p, nil
		}
		p.secondDone = true
		p.secondArt = m.artifact
		p.before = m.before
		p.after = m.after
		p.compareErr = ""
		p.rows = compareReports(m.before, m.after)
		p.scroll = 0
		p.errMsg = ""
		p.notice = "二次采集完成，已写入 " + m.artifact
		return p, nil
	}
	return p, nil
}

func (p *reviewPage) verdictLine(selected contract.Verdict) string {
	mark := "[ ]"
	line := fmt.Sprintf("%s %s", mark, selected.Label())
	if p.verdict == selected {
		return selectedStyle.Render(fmt.Sprintf("[x] %s", selected.Label()))
	}
	return line
}

func (p *reviewPage) View(width, height int) string {
	var lines []string
	lines = append(lines, titleStyle.Render(p.Title()))
	lines = append(lines, "")

	switch {
	case p.busy:
		lines = append(lines, noticeStyle.Render("正在执行 GPU 二次采集…"))
	case p.secondDone:
		lines = append(lines, okStyle.Render("二次采集: 已完成（collect-2，仅 GPU 模块）"))
		if p.secondArt != "" {
			lines = append(lines, "二次采集产物: "+p.secondArt)
		}
	default:
		lines = append(lines, "二次采集: 尚未完成（按 g 采集 GPU 模块并写入 collect-2）")
	}
	if p.compareErr != "" {
		lines = append(lines, errorStyle.Render(p.compareErr))
	}
	lines = append(lines, "")

	lines = append(lines, sectionStyle.Render("前后对比（collect-1 → collect-2，仅对比二次采集模块）"))
	window := height - 16
	if window < 3 {
		window = 3
	}
	if len(p.rows) == 0 {
		lines = append(lines, dimStyle.Render("暂无对比数据：完成二次采集后显示各字段前后值与差异标注。"))
	} else {
		texts := make([]string, len(p.rows))
		for i, r := range p.rows {
			texts[i] = r.Display()
			if r.Kind != diffSame {
				texts[i] = diffMarkStyle.Render(texts[i])
			}
		}
		win, clamped := scrollWindow(texts, p.scroll, window)
		p.scroll = clamped
		lines = append(lines, win...)
		if len(p.rows) > window {
			lines = append(lines, dimStyle.Render(scrollIndicator(len(p.rows), p.scroll, window)))
		}
	}
	lines = append(lines, "")

	lines = append(lines, sectionStyle.Render("人工复核（机器不自动生成结论，必须人工选择并填写经办人）"))
	lines = append(lines, "结论:  "+p.verdictLine(contract.VerdictPass)+"   "+p.verdictLine(contract.VerdictFail)+"   "+p.verdictLine(contract.VerdictHold))
	if p.verdict.Valid() {
		lines = append(lines, "当前选择: "+p.verdict.Label()+"（按 Enter 提交人工复核结论）")
	} else {
		lines = append(lines, "当前选择: 尚未选择")
	}

	switch p.inputMode {
	case "reviewer":
		lines = append(lines, "经办人（必填，Enter 确认）: "+p.input.View())
	case "reason":
		lines = append(lines, "复核理由（Enter 确认）: "+p.input.View())
	default:
		reviewer := p.reviewer
		if reviewer == "" {
			reviewer = dimStyle.Render("未填写（按 e 输入）")
		}
		reason := p.reason
		if reason == "" {
			reason = dimStyle.Render("未填写（按 m 输入）")
		}
		lines = append(lines, "经办人: "+reviewer)
		lines = append(lines, "理由: "+reason)
	}
	if p.notice != "" {
		lines = append(lines, noticeStyle.Render(p.notice))
	}
	if p.errMsg != "" {
		lines = append(lines, errorStyle.Render(p.errMsg))
	}
	lines = append(lines, footerStyle.Render("g 二次采集 · 1/2/3 选择结论 · e 经办人 · m 理由 · Enter 提交 · ↑/↓ 滚动 · Esc 返回"))
	_ = width
	return strings.Join(lines, "\n")
}
