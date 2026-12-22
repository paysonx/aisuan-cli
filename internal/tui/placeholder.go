package tui

import (
	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/contract"
)

// page 是六个分区页面的统一接口；View 只负责渲染，状态更新在 Update 中完成。
type page interface {
	Title() string
	Update(msg tea.Msg) (page, tea.Cmd)
	View(width, height int) string
}

// placeholderPage 是 B1 阶段的分区占位页，B2 会替换为真实页面。
type placeholderPage struct {
	phase contract.Phase
}

func (p placeholderPage) Title() string {
	return phaseCode(p.phase) + " " + p.phase.Label()
}

func (p placeholderPage) Update(msg tea.Msg) (page, tea.Cmd) {
	return p, nil
}

func (p placeholderPage) View(width, height int) string {
	return sectionStyle.Render(p.Title()) + "\n\n" + dimStyle.Render("分区页面待实现（B2）。按 Esc 返回主菜单。") + "\n"
}

// newPageFor 按分区构造页面（B2 各分区真实模型）。
func newPageFor(p contract.Phase, cfg Config) page {
	switch p {
	case contract.PhasePrecheck:
		return newPrecheckPage(cfg)
	case contract.PhaseCollect:
		return newCollectPage(cfg)
	case contract.PhaseStressPrep:
		return newStressPrepPage(cfg)
	case contract.PhaseStress:
		return newStressPage(cfg)
	case contract.PhaseReview:
		return newReviewPage(cfg)
	case contract.PhaseReport:
		return newReportPage(cfg)
	default:
		return placeholderPage{phase: p}
	}
}
