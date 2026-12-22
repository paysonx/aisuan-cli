package tui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/contract"
)

// reportDoneMsg 是 Z6 报告生成（ConfigSheet + PDF + 证据包）完成后的消息。
type reportDoneMsg struct {
	artifacts ReportArtifacts
	err       error
}

// reportPage 是 Z6 报告页：生成 ConfigSheet、PDF 报告与证据包，并展示产物路径。
// 真实报告/PDF 能力由 Track A 的 internal/report 与 internal/pdf 提供，
// 通过 Backend 注入；本页只负责触发、展示与流程落盘。
type reportPage struct {
	cfg     Config
	backend Backend

	busy      bool
	hasResult bool
	artifacts ReportArtifacts
	errMsg    string
	notice    string
}

func newReportPage(cfg Config) page {
	p := &reportPage{cfg: cfg, backend: cfg.Backend}
	if cfg.Backend != nil {
		a, exists, err := cfg.Backend.LoadReportResult(context.Background())
		switch {
		case err != nil:
			p.errMsg = "读取已生成报告失败: " + err.Error()
		case exists:
			p.artifacts = a
			p.hasResult = true
		}
	}
	return p
}

func (p *reportPage) Title() string { return "Z6 生成报告" }

func generateReportCmd(b Backend) tea.Cmd {
	return func() tea.Msg {
		a, err := b.GenerateReport(context.Background())
		return reportDoneMsg{artifacts: a, err: err}
	}
}

func validateArtifacts(a ReportArtifacts) error {
	if strings.TrimSpace(a.ConfigSheet) == "" || strings.TrimSpace(a.PDF) == "" || strings.TrimSpace(a.EvidencePackage) == "" {
		return fmt.Errorf("报告生成产物不完整（需 ConfigSheet、PDF、证据包）")
	}
	return nil
}

func (p *reportPage) handleKey(k tea.KeyMsg) (page, tea.Cmd) {
	switch k.String() {
	case "enter":
		if p.busy {
			return p, nil
		}
		p.busy = true
		p.errMsg = ""
		p.notice = ""
		return p, generateReportCmd(p.backend)
	case "r":
		if p.busy {
			return p, nil
		}
		a, exists, err := p.backend.LoadReportResult(context.Background())
		if err != nil {
			p.errMsg = "读取已生成报告失败: " + err.Error()
			return p, nil
		}
		p.errMsg = ""
		if !exists {
			p.hasResult = false
			p.artifacts = ReportArtifacts{}
			p.notice = "尚未找到已生成的报告"
			return p, nil
		}
		p.artifacts = a
		p.hasResult = true
		p.notice = "已重新加载报告产物"
		return p, nil
	}
	return p, nil
}

func (p *reportPage) Update(msg tea.Msg) (page, tea.Cmd) {
	switch m := msg.(type) {
	case tea.KeyMsg:
		return p.handleKey(m)
	case reportDoneMsg:
		p.busy = false
		if m.err != nil {
			p.errMsg = "生成报告失败: " + m.err.Error()
			return p, nil
		}
		if err := validateArtifacts(m.artifacts); err != nil {
			p.errMsg = err.Error()
			return p, nil
		}
		p.artifacts = m.artifacts
		p.hasResult = true
		p.errMsg = ""
		p.notice = "报告生成完成"
		detail := fmt.Sprintf("报告产物: ConfigSheet=%s · PDF=%s · 证据包=%s",
			m.artifacts.ConfigSheet, m.artifacts.PDF, m.artifacts.EvidencePackage)
		return p, func() tea.Msg {
			return phaseCompleteMsg{phase: contract.PhaseReport, detail: detail}
		}
	}
	return p, nil
}

func (p *reportPage) View(width, height int) string {
	var lines []string
	lines = append(lines, titleStyle.Render(p.Title()))
	lines = append(lines, "")

	if p.busy {
		lines = append(lines, noticeStyle.Render("正在生成报告（ConfigSheet + PDF + 证据包）…"))
	}
	if p.hasResult {
		lines = append(lines, okStyle.Render("报告已生成（产物路径如下）"))
		if p.artifacts.Dir != "" {
			lines = append(lines, "报告目录: "+p.artifacts.Dir)
		}
		lines = append(lines, "配置单（ConfigSheet）: "+p.artifacts.ConfigSheet)
		lines = append(lines, "PDF 报告: "+p.artifacts.PDF)
		lines = append(lines, "证据包: "+p.artifacts.EvidencePackage)
	} else if !p.busy {
		lines = append(lines, "尚未生成报告（按 Enter 生成 ConfigSheet、PDF 报告与证据包）")
	}
	if p.notice != "" {
		lines = append(lines, noticeStyle.Render(p.notice))
	}
	if p.errMsg != "" {
		lines = append(lines, errorStyle.Render(p.errMsg))
	}
	lines = append(lines, "")
	lines = append(lines, footerStyle.Render("Enter 生成报告 · r 重新加载已有产物 · Esc 返回主菜单"))
	_ = width
	_ = height
	return strings.Join(lines, "\n")
}
