package tui

import (
	"fmt"
	"strings"

	"aisuan/internal/contract"
	"aisuan/internal/flow"
)

// flowMenuModel 是交付流程二级菜单模型：列出六个分区与状态、下一分区提示。
type flowMenuModel struct {
	cursor int
}

// newFlowMenuModel 构造交付流程菜单并把光标定位到 flow.NextPhase（不存在则第 0 项）。
func newFlowMenuModel(st *contract.DeliveryState) *flowMenuModel {
	m := &flowMenuModel{}
	m.seekNext(st)
	return m
}

// seekNext 将光标定位到第一个未完成分区（flow.NextPhase），全部完成或状态为空时停在第 0 项。
func (m *flowMenuModel) seekNext(st *contract.DeliveryState) {
	m.cursor = 0
	if next, ok := flow.NextPhase(st); ok {
		for i, p := range contract.Phases() {
			if p == next {
				m.cursor = i
				return
			}
		}
	}
}

// renderFlowMenuBody 渲染六分区列表与下一分区提示（纯函数，便于测试）。
func renderFlowMenuBody(m appModel) string {
	var b strings.Builder
	b.WriteString(sectionStyle.Render("交付流程分区") + "\n")
	for i, p := range contract.Phases() {
		st := phaseStatus(m.state, p)
		cursor := "  "
		if i == m.flowMenu.cursor {
			cursor = selectedStyle.Render("> ")
		}
		row := fmt.Sprintf("%s%s %s %s  %s",
			cursor,
			statusBadge(st),
			phaseCode(p),
			p.Label(),
			dimStyle.Render(phaseDesc(p)),
		)
		if i == m.flowMenu.cursor {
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
	b.WriteString("\n" + footerStyle.Render("↑/↓ 或 j/k 选择 · Enter 进入分区 · r 重新加载状态 · Esc 返回主菜单"))
	return b.String()
}
