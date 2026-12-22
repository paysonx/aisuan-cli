package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"aisuan/internal/contract"
)

// renderTopBar 返回所有界面共用的顶部信息：机器标识、当前 run 与状态文件位置。
func renderTopBar(cfg Config, st *contract.DeliveryState) string {
	done := 0
	for _, p := range contract.Phases() {
		if phaseStatus(st, p) == contract.PhaseDone {
			done++
		}
	}
	line1 := titleStyle.Render("AISUAN 交付工具链 · TUI 六分区")
	run := strings.TrimSpace(cfg.RunID)
	if run == "" {
		run = "自动（最近一次）"
	}
	line2 := topBarStyle.Render(fmt.Sprintf("机器: %s · 当前运行: %s · 已完成 %d/%d", cfg.MachineID, run, done, len(contract.Phases())))
	line3 := pathStyle.Render(fmt.Sprintf("状态文件: %s · 运行目录: %s", statePathFor(cfg), cfg.runDir()))
	return lipgloss.JoinVertical(lipgloss.Left, line1, line2, line3)
}

// renderMenuBody 渲染六分区主菜单（纯函数，便于测试）。
func renderMenuBody(m appModel) string {
	var b strings.Builder
	b.WriteString(sectionStyle.Render("交付流程分区") + "\n")
	for i, p := range contract.Phases() {
		st := phaseStatus(m.state, p)
		cursor := "  "
		if i == m.cursor {
			cursor = selectedStyle.Render("> ")
		}
		row := fmt.Sprintf("%s%s %s %s  %s",
			cursor,
			statusBadge(st),
			phaseCode(p),
			p.Label(),
			dimStyle.Render(phaseDesc(p)),
		)
		if i == m.cursor {
			row = selectedStyle.Render(row)
		}
		b.WriteString(row + "\n")
	}
	if next, ok := flowNextPhase(m.state); ok {
		b.WriteString("\n" + noticeStyle.Render(fmt.Sprintf("下一分区: %s %s", phaseCode(next), next.Label())) + "\n")
	} else {
		b.WriteString("\n" + okStyle.Render("全部分区已完成") + "\n")
	}
	if m.loadErr != "" {
		b.WriteString(errorStyle.Render("状态文件读取失败: "+m.loadErr) + "\n")
	}
	if m.notice != "" {
		b.WriteString(warnStyle.Render(m.notice) + "\n")
	}
	b.WriteString("\n" + footerStyle.Render("↑/↓ 或 j/k 选择 · Enter 进入分区 · r 重新加载状态 · q 退出"))
	return b.String()
}
