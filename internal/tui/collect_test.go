package tui

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/contract"
)

func TestCollectDefaultsAllSelected(t *testing.T) {
	p := newCollectPage(newTestConfig(t, &fakeBackend{})).(*collectPage)
	if len(p.modules) != 9 {
		t.Fatalf("模块数 = %d, want 9", len(p.modules))
	}
	if got := len(p.selectedNames()); got != 9 {
		t.Fatalf("默认应全选 9 个模块，got %d", got)
	}
	view := p.View(100, 30)
	for _, want := range []string{"Z2 硬件采集", "[x]", "处理器 CPU", "内存 Memory", "磁盘 Disk", "网络 Network", "GPU 显卡", "BMC 管理控制器", "RAID 阵列", "OEM 厂商信息", "电源 PSU"} {
		if !strings.Contains(view, want) {
			t.Fatalf("采集页缺少 %q:\n%s", want, view)
		}
	}
}

func TestCollectToggleAndValidation(t *testing.T) {
	p := newCollectPage(newTestConfig(t, &fakeBackend{})).(*collectPage)
	out, _ := p.Update(tea.KeyMsg{Type: tea.KeySpace})
	p = out.(*collectPage)
	if p.selected["cpu"] {
		t.Fatalf("空格应取消当前模块 cpu")
	}
	if len(p.selectedNames()) != 8 {
		t.Fatalf("取消勾选后应剩 8 个，got %d", len(p.selectedNames()))
	}
	out, _ = p.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	p = out.(*collectPage)
	if len(p.selectedNames()) != 9 {
		t.Fatalf("a 应全选，got %d", len(p.selectedNames()))
	}
	out, _ = p.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	p = out.(*collectPage)
	if len(p.selectedNames()) != 0 {
		t.Fatalf("再按 a 应全不选，got %d", len(p.selectedNames()))
	}
	out, _ = p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	p = out.(*collectPage)
	if p.busy {
		t.Fatalf("未勾选模块不应开始采集")
	}
	if !strings.Contains(p.View(100, 30), "请至少勾选一个采集模块") {
		t.Fatalf("应提示至少勾选一个模块:\n%s", p.View(100, 30))
	}
}

func TestCollectProgressAndCompletion(t *testing.T) {
	fb := &fakeBackend{collectArtifact: "/tmp/root/delivery/m1/run-1/collect-1"}
	p := newCollectPage(newTestConfig(t, fb)).(*collectPage)
	// 只保留 cpu 以验证勾选传递。
	out, _ := p.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	p = out.(*collectPage)
	out, _ = p.Update(tea.KeyMsg{Type: tea.KeySpace})
	p = out.(*collectPage)
	out, cmd := p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	p = out.(*collectPage)
	if !p.busy || cmd == nil {
		t.Fatalf("Enter 应开始采集并返回异步命令")
	}
	if len(p.pendingNames) != 1 || p.pendingNames[0] != "cpu" {
		t.Fatalf("应仅采集 cpu，got %v", p.pendingNames)
	}
	// 运行中的界面显示进度。
	out, _ = p.Update(collectProgressMsg{done: 1, total: 1, name: "cpu"})
	p = out.(*collectPage)
	busyView := p.View(100, 30)
	if !strings.Contains(busyView, "采集进行中") || !strings.Contains(busyView, "1/1") || !strings.Contains(busyView, "处理器 CPU") {
		t.Fatalf("采集进度显示不完整:\n%s", busyView)
	}
	out, completeCmd := p.Update(collectDoneMsg{artifact: fb.collectArtifact})
	p = out.(*collectPage)
	if p.busy {
		t.Fatalf("采集完成后 busy=false")
	}
	doneView := p.View(100, 30)
	if !strings.Contains(doneView, fb.collectArtifact) {
		t.Fatalf("应显示采集产物路径:\n%s", doneView)
	}
	if completeCmd == nil {
		t.Fatalf("采集成功应返回完成命令")
	}
	comp, ok := completeCmd().(phaseCompleteMsg)
	if !ok || comp.phase != contract.PhaseCollect || !strings.Contains(comp.detail, "collect-1") {
		t.Fatalf("完成消息错误: %#v", completeCmd())
	}
}

func TestCollectFailureShowsError(t *testing.T) {
	p := newCollectPage(newTestConfig(t, &fakeBackend{})).(*collectPage)
	out, _ := p.Update(tea.KeyMsg{Type: tea.KeyEnter})
	p = out.(*collectPage)
	out, cmd := p.Update(collectDoneMsg{err: errors.New("采集器异常")})
	p = out.(*collectPage)
	if cmd != nil {
		t.Fatalf("采集失败不应发出完成消息")
	}
	if p.busy || !strings.Contains(p.View(100, 30), "采集失败: 采集器异常") {
		t.Fatalf("应显示采集失败原因:\n%s", p.View(100, 30))
	}
}
