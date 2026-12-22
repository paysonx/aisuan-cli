package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/contract"
)

func newTestConfig(t *testing.T, fb *fakeBackend) Config {
	t.Helper()
	return Config{Root: t.TempDir(), MachineID: "m1", RunID: "run-1", Backend: fb}
}

func TestPrecheckTriggerRendersAndCompletes(t *testing.T) {
	fb := &fakeBackend{precheckOut: "环境预检（工具链检查）\n工具: lspci 已安装\n工具: nvidia-smi 已安装\n预检结果: 全部就绪", precheckDetail: "工具齐全"}
	p := newPrecheckPage(newTestConfig(t, fb)).(*precheckPage)
	if got := p.Title(); got != "Z1 环境预检" {
		t.Fatalf("Title() = %q", got)
	}
	if !strings.Contains(p.View(100, 30), "按 Enter 触发") {
		t.Fatalf("初始视图缺少触发提示:\n%s", p.View(100, 30))
	}
	out, cmd := p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	p = out.(*precheckPage)
	if !p.busy || cmd == nil {
		t.Fatalf("Enter 应进入 busy 并返回预检命令")
	}
	if fb.precheckCalls != 0 {
		t.Fatalf("命令应异步执行，尚未调用后端")
	}
	msg := cmd()
	if _, ok := msg.(precheckDoneMsg); !ok {
		t.Fatalf("预检命令应返回 precheckDoneMsg，got %T", msg)
	}
	if fb.precheckCalls != 1 {
		t.Fatalf("预检后端调用次数 = %d, want 1", fb.precheckCalls)
	}
	out, completeCmd := p.Update(msg)
	p = out.(*precheckPage)
	if p.busy {
		t.Fatalf("预检完成后 busy 应为 false")
	}
	view := p.View(100, 30)
	for _, want := range []string{"预检完成", "工具齐全", "工具: nvidia-smi 已安装", "全部就绪"} {
		if !strings.Contains(view, want) {
			t.Fatalf("预检结果视图缺少 %q:\n%s", want, view)
		}
	}
	if completeCmd == nil {
		t.Fatalf("预检成功应返回完成命令")
	}
	comp, ok := completeCmd().(phaseCompleteMsg)
	if !ok {
		t.Fatalf("完成命令应返回 phaseCompleteMsg")
	}
	if comp.phase != contract.PhasePrecheck || comp.detail != "工具齐全" {
		t.Fatalf("完成消息错误: %+v", comp)
	}
}

func TestPrecheckErrorShowsAndAllowsRetry(t *testing.T) {
	fb := &fakeBackend{precheckErr: errors.New("命令不可用")}
	p := newPrecheckPage(newTestConfig(t, fb)).(*precheckPage)
	out, cmd := p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	p = out.(*precheckPage)
	out, completeCmd := p.Update(cmd())
	p = out.(*precheckPage)
	if completeCmd != nil {
		t.Fatalf("预检失败不应发出完成消息")
	}
	if p.busy {
		t.Fatalf("失败后应可重试")
	}
	if !strings.Contains(p.View(100, 30), "预检失败: 命令不可用") {
		t.Fatalf("应显示失败原因:\n%s", p.View(100, 30))
	}
	if _, retry := p.Update(tea.KeyMsg{Type: tea.KeyEnter}); retry == nil {
		t.Fatalf("失败后可按 Enter 重试")
	}
}

func TestPrecheckScroll(t *testing.T) {
	var lines []string
	for i := 1; i <= 30; i++ {
		lines = append(lines, fmt.Sprintf("输出行-%02d", i))
	}
	fb := &fakeBackend{precheckOut: strings.Join(lines, "\n"), precheckDetail: "工具齐全"}
	p := newPrecheckPage(newTestConfig(t, fb)).(*precheckPage)
	out, cmd := p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	p = out.(*precheckPage)
	out, _ = p.Update(cmd())
	p = out.(*precheckPage)
	small := p.View(80, 12)
	if !strings.Contains(small, "输出行-01") || strings.Contains(small, "输出行-05") {
		t.Fatalf("小窗口应只显示前几行输出:\n%s", small)
	}
	if !strings.Contains(small, "共 30 行") {
		t.Fatalf("应显示滚动指示:\n%s", small)
	}
	for i := 0; i < 5; i++ {
		out, _ = p.Update(tea.KeyMsg{Type: tea.KeyDown})
		p = out.(*precheckPage)
	}
	scrolled := p.View(80, 12)
	if strings.Contains(scrolled, "输出行-01") || !strings.Contains(scrolled, "共 30 行") {
		t.Fatalf("下滚后窗口应移动并显示滚动指示:\n%s", scrolled)
	}
	if _, ok := small, p.scroll > 0; !ok {
		t.Fatalf("滚动偏移未更新")
	}
}
