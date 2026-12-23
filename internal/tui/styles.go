package tui

import (
	"github.com/charmbracelet/lipgloss"

	"aisuan/internal/contract"
)

// 底色基调：绿色为主、暖卡其辅助（全部为 256 色终端色号）。
//
//	主绿 35 #00AF5F（标题/选中）、浅绿 114 #87D787（分区标题、logo 字面）
//	暖卡其 180 #D7AF87（提示/警告/已跳过/进行中/差异标记）
//	成功绿 42、错误红 196 保留；正文灰阶 252/244/241 不变。
var (
	titleStyle      = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("35"))
	topBarStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	pathStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	sectionStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("114"))
	errorStyle      = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("196"))
	noticeStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("180"))
	okStyle         = lipgloss.NewStyle().Foreground(lipgloss.Color("42"))
	warnStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("180"))
	dimStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	selectedStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("35"))
	badgePending    = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	badgeInProgress = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("180"))
	badgeDone       = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("42"))
	badgeSkipped    = lipgloss.NewStyle().Foreground(lipgloss.Color("180"))
	diffMarkStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("180"))
	footerStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	promptStyle     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("180"))
)

// phaseCode 返回分区编号 Z1–Z6。
func phaseCode(p contract.Phase) string {
	for i, ph := range contract.Phases() {
		if ph == p {
			return "Z" + string(rune('1'+i))
		}
	}
	return "Z?"
}

// statusLabel 返回分区状态中文名。
func statusLabel(st contract.PhaseStatus) string {
	switch st {
	case contract.PhasePending:
		return "待开始"
	case contract.PhaseInProgress:
		return "进行中"
	case contract.PhaseDone:
		return "已完成"
	case contract.PhaseSkipped:
		return "已跳过"
	default:
		if st == "" {
			return "待开始"
		}
		return string(st)
	}
}

// statusBadge 返回形如「[已完成]」的着色状态徽标。
func statusBadge(st contract.PhaseStatus) string {
	text := "[" + statusLabel(st) + "]"
	switch st {
	case contract.PhaseDone:
		return badgeDone.Render(text)
	case contract.PhaseInProgress:
		return badgeInProgress.Render(text)
	case contract.PhaseSkipped:
		return badgeSkipped.Render(text)
	default:
		return badgePending.Render(text)
	}
}

// phaseDesc 返回分区的一句话说明。
func phaseDesc(p contract.Phase) string {
	switch p {
	case contract.PhasePrecheck:
		return "检查交付所需工具是否齐全"
	case contract.PhaseCollect:
		return "九模块硬件采集，写入 collect-1"
	case contract.PhaseStressPrep:
		return "选择压测组合与温度保护参数，写入 stress-plan.json"
	case contract.PhaseStress:
		return "启动 systemd 压测任务，跟踪温度/功耗"
	case contract.PhaseReview:
		return "GPU 二次采集、前后对比与人工复核"
	case contract.PhaseReport:
		return "生成配置单、PDF 报告与证据包"
	default:
		return ""
	}
}

// phaseStatus 返回状态中的分区状态，缺失时视为 pending。
func phaseStatus(st *contract.DeliveryState, p contract.Phase) contract.PhaseStatus {
	if st == nil {
		return contract.PhasePending
	}
	rec, ok := st.Phases[p]
	if !ok || rec.Status == "" {
		return contract.PhasePending
	}
	return rec.Status
}
