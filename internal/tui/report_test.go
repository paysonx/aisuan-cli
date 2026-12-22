package tui

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/contract"
)

func sampleArtifacts() ReportArtifacts {
	return ReportArtifacts{
		Dir:             "/tmp/run/report",
		ConfigSheet:     "/tmp/run/report/config-sheet.json",
		PDF:             "/tmp/run/report/report.pdf",
		EvidencePackage: "/tmp/run/report/evidence-package.tar.gz",
	}
}

func reportUpdate(t *testing.T, p *reportPage, msg tea.Msg) (*reportPage, tea.Cmd) {
	t.Helper()
	out, cmd := p.Update(msg)
	np, ok := out.(*reportPage)
	if !ok {
		t.Fatalf("Update 返回类型错误: %T", out)
	}
	return np, cmd
}

func reportKey(t *testing.T, p *reportPage, k tea.KeyMsg) (*reportPage, tea.Cmd) {
	t.Helper()
	return reportUpdate(t, p, k)
}

func TestReportInitialViewAndGenerateSuccess(t *testing.T) {
	fb := &fakeBackend{artifacts: sampleArtifacts()}
	p := newReportPage(newTestConfig(t, fb)).(*reportPage)
	v := p.View(120, 30)
	for _, want := range []string{"Z6 生成报告", "尚未生成报告（按 Enter 生成 ConfigSheet、PDF 报告与证据包）", "Enter 生成报告", "r 重新加载已有产物"} {
		if !strings.Contains(v, want) {
			t.Fatalf("初始报告视图缺少 %q:\n%s", want, v)
		}
	}
	p, cmd := reportKey(t, p, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || !p.busy {
		t.Fatalf("Enter 应进入生成中并返回命令")
	}
	if !strings.Contains(p.View(120, 30), "正在生成报告（ConfigSheet + PDF + 证据包）…") {
		t.Fatalf("生成中提示缺失:\n%s", p.View(120, 30))
	}
	if fb.generateCalls != 0 {
		t.Fatalf("GenerateReport 应由命令异步执行")
	}
	msg := cmd()
	if _, ok := msg.(reportDoneMsg); !ok {
		t.Fatalf("生成命令应返回 reportDoneMsg，got %T", msg)
	}
	if fb.generateCalls != 1 {
		t.Fatalf("GenerateReport 调用次数 = %d, want 1", fb.generateCalls)
	}
	p, doneCmd := reportUpdate(t, p, msg)
	if p.busy || !p.hasResult {
		t.Fatalf("生成成功后状态错误: busy=%v hasResult=%v", p.busy, p.hasResult)
	}
	v = p.View(120, 30)
	for _, want := range []string{
		"报告已生成（产物路径如下）",
		"报告目录: " + fb.artifacts.Dir,
		"配置单（ConfigSheet）: " + fb.artifacts.ConfigSheet,
		"PDF 报告: " + fb.artifacts.PDF,
		"证据包: " + fb.artifacts.EvidencePackage,
		"报告生成完成",
	} {
		if !strings.Contains(v, want) {
			t.Fatalf("生成成功视图缺少 %q:\n%s", want, v)
		}
	}
	if doneCmd == nil {
		t.Fatalf("生成成功后应发出 phaseCompleteMsg")
	}
	comp, ok := doneCmd().(phaseCompleteMsg)
	if !ok || comp.phase != contract.PhaseReport {
		t.Fatalf("完成消息错误: %#v", doneCmd())
	}
	for _, want := range []string{fb.artifacts.ConfigSheet, fb.artifacts.PDF, fb.artifacts.EvidencePackage} {
		if !strings.Contains(comp.detail, want) {
			t.Fatalf("完成 detail 缺少产物路径 %q: %q", want, comp.detail)
		}
	}
}

func TestReportGenerateFailureAndIncompleteArtifacts(t *testing.T) {
	fb := &fakeBackend{generateErr: errors.New("wkhtmltopdf 不可用")}
	p := newReportPage(newTestConfig(t, fb)).(*reportPage)
	p, cmd := reportKey(t, p, tea.KeyMsg{Type: tea.KeyEnter})
	p, doneCmd := reportUpdate(t, p, cmd())
	if doneCmd != nil {
		t.Fatalf("生成失败不应发出完成消息")
	}
	if p.busy || p.hasResult || !strings.Contains(p.View(120, 30), "生成报告失败: wkhtmltopdf 不可用") {
		t.Fatalf("生成失败状态错误:\n%s", p.View(120, 30))
	}
	// 失败后可重试。
	fb.generateErr = nil
	fb.artifacts = sampleArtifacts()
	p, cmd = reportKey(t, p, tea.KeyMsg{Type: tea.KeyEnter})
	p, doneCmd = reportUpdate(t, p, cmd())
	if doneCmd == nil || !p.hasResult {
		t.Fatalf("重试生成应成功")
	}

	// 产物不完整（缺 PDF）不得标记完成。
	incomplete := sampleArtifacts()
	incomplete.PDF = ""
	fb2 := &fakeBackend{artifacts: incomplete}
	p2 := newReportPage(newTestConfig(t, fb2)).(*reportPage)
	p2, cmd = reportKey(t, p2, tea.KeyMsg{Type: tea.KeyEnter})
	p2, doneCmd = reportUpdate(t, p2, cmd())
	if doneCmd != nil || p2.hasResult || !strings.Contains(p2.View(120, 30), "报告生成产物不完整") {
		t.Fatalf("产物不完整不应标记完成:\n%s", p2.View(120, 30))
	}
	// 缺 ConfigSheet。
	incomplete2 := sampleArtifacts()
	incomplete2.ConfigSheet = ""
	fb3 := &fakeBackend{artifacts: incomplete2}
	p3 := newReportPage(newTestConfig(t, fb3)).(*reportPage)
	p3, cmd = reportKey(t, p3, tea.KeyMsg{Type: tea.KeyEnter})
	p3, doneCmd = reportUpdate(t, p3, cmd())
	if doneCmd != nil || p3.hasResult {
		t.Fatalf("缺 ConfigSheet 不应标记完成")
	}
}

func TestReportResumeAndReload(t *testing.T) {
	fb := &fakeBackend{loadArtExist: true, loadArt: sampleArtifacts()}
	p := newReportPage(newTestConfig(t, fb)).(*reportPage)
	v := p.View(120, 30)
	if !p.hasResult || !strings.Contains(v, "报告已生成（产物路径如下）") || !strings.Contains(v, "PDF 报告: "+fb.loadArt.PDF) {
		t.Fatalf("已有报告应构造时恢复:\n%s", v)
	}
	// r 重新加载到更新后的产物。
	newArt := ReportArtifacts{Dir: "/tmp/run/report2", ConfigSheet: "/tmp/run/report2/c.json", PDF: "/tmp/run/report2/r.pdf", EvidencePackage: "/tmp/run/report2/e.tar.gz"}
	fb.loadArt = newArt
	p, _ = reportKey(t, p, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	v = p.View(120, 30)
	if !strings.Contains(v, "已重新加载报告产物") || !strings.Contains(v, newArt.PDF) || strings.Contains(v, sampleArtifacts().PDF) {
		t.Fatalf("r 重新加载失败:\n%s", v)
	}
	// r 发现不存在。
	fb.loadArtExist = false
	p, _ = reportKey(t, p, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	v = p.View(120, 30)
	if p.hasResult || !strings.Contains(v, "尚未找到已生成的报告") {
		t.Fatalf("重新加载不存在报告状态错误:\n%s", v)
	}
	// r 报错。
	fb.loadArtErr = errors.New("磁盘故障")
	p, _ = reportKey(t, p, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	if !strings.Contains(p.View(120, 30), "读取已生成报告失败: 磁盘故障") {
		t.Fatalf("重新加载错误提示缺失:\n%s", p.View(120, 30))
	}

	// 构造时 LoadReportResult 报错应显示。
	p2 := newReportPage(newTestConfig(t, &fakeBackend{loadArtErr: errors.New("权限不足")})).(*reportPage)
	if !strings.Contains(p2.View(120, 30), "读取已生成报告失败: 权限不足") {
		t.Fatalf("构造时读取失败提示缺失:\n%s", p2.View(120, 30))
	}
}
