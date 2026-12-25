package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/contract"
	"aisuan/internal/flow"
)

func enterFlowMenu(t *testing.T, cfg Config) appModel {
	t.Helper()
	m := openMainMenu(t, appResize(t, NewApp(cfg), 120, 40))
	m = appRune(t, m, "d")
	if m.screen != screenFlow || m.flowMenu == nil {
		t.Fatalf("应进入交付流程菜单: screen=%v", m.screen)
	}
	return m
}

func TestFlowMenuShowsSixPhasesAndNextHint(t *testing.T) {
	m := enterFlowMenu(t, testConfig(t))
	view := m.View()
	for _, want := range []string{
		"Z1", "环境预检", "Z2", "硬件采集", "Z3", "压测准备",
		"Z4", "压测执行", "Z5", "复核确认", "Z6", "生成报告",
		"待开始", "下一分区: Z1 环境预检", "机器: m1",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("交付流程菜单缺少 %q:\n%s", want, view)
		}
	}
}

func TestFlowMenuInitialCursorAtNextPhase(t *testing.T) {
	cfg := testConfig(t)
	st, err := flow.LoadState(cfg.Root, cfg.MachineID)
	if err != nil {
		t.Fatal(err)
	}
	flow.MarkPhase(st, contract.PhasePrecheck, contract.PhaseDone, "完成")
	flow.MarkPhase(st, contract.PhaseCollect, contract.PhaseInProgress, "采集中")
	if err := flow.SaveState(cfg.Root, st); err != nil {
		t.Fatal(err)
	}
	m := enterFlowMenu(t, cfg)
	if m.flowMenu.cursor != 1 {
		t.Fatalf("交付流程光标应定位到下一分区 Z2（索引 1），got %d", m.flowMenu.cursor)
	}
	if !strings.Contains(m.View(), "下一分区: Z2 硬件采集") {
		t.Fatalf("应提示下一分区 Z2:\n%s", m.View())
	}
	if !strings.Contains(m.View(), "进行中") {
		t.Fatalf("应显示进行中徽标:\n%s", m.View())
	}
}

func TestFlowMenuNavigateAndEnterPhase(t *testing.T) {
	m := enterFlowMenu(t, testConfig(t))
	m = appKey(t, m, tea.KeyDown)
	if m.flowMenu.cursor != 1 {
		t.Fatalf("下移后光标=1，got %d", m.flowMenu.cursor)
	}
	m = appRune(t, m, "k")
	if m.flowMenu.cursor != 0 {
		t.Fatalf("k 上移后光标=0，got %d", m.flowMenu.cursor)
	}
	m = appRune(t, m, "j")
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	if m.screen != screenPage || m.page == nil {
		t.Fatalf("Enter 后应进入分区页: screen=%v page=%v", m.screen, m.page)
	}
	if !strings.Contains(m.page.Title(), "Z2") || !strings.Contains(m.page.Title(), "硬件采集") {
		t.Fatalf("打开 Z2 页面标题错误: %q", m.page.Title())
	}
	view := m.View()
	if !strings.Contains(view, "机器: m1") || !strings.Contains(view, "当前运行: run-7") {
		t.Fatalf("分区页顶部仍应显示机器标识与当前 run:\n%s", view)
	}
}

func TestEscHierarchyFlowToMain(t *testing.T) {
	cfg := testConfig(t)
	m := enterFlowMenu(t, cfg)
	m = appRune(t, m, "j") // 光标 → Z2
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	if m.screen != screenPage {
		t.Fatalf("应进入分区页: screen=%v", m.screen)
	}

	// 分区页 Esc → 交付流程页。
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = out.(appModel)
	if m.screen != screenFlow || m.page != nil {
		t.Fatalf("分区页 Esc 应返回交付流程页: screen=%v", m.screen)
	}

	// 交付流程页 Esc → 主菜单。
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = out.(appModel)
	if m.screen != screenMain {
		t.Fatalf("交付流程页 Esc 应返回主菜单: screen=%v", m.screen)
	}

	// 主菜单 Esc 无动作。
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = out.(appModel)
	if m.screen != screenMain {
		t.Fatalf("主菜单 Esc 不应改变界面: screen=%v", m.screen)
	}
}

func TestFlowMenuReloadFromPage(t *testing.T) {
	cfg := testConfig(t)
	m := enterFlowMenu(t, cfg)
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	if m.screen != screenPage {
		t.Fatalf("应进入 Z1 分区页: screen=%v", m.screen)
	}
	// 模拟页面完成 Z1 后发出 phaseCompleteMsg。
	out, _ = m.Update(phaseCompleteMsg{phase: contract.PhasePrecheck, detail: "完成"})
	m = out.(appModel)
	// Esc 返回交付流程并重读状态。
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = out.(appModel)
	if m.screen != screenFlow {
		t.Fatalf("应返回交付流程页: screen=%v", m.screen)
	}
	view := m.View()
	if !strings.Contains(view, "下一分区: Z2 硬件采集") {
		t.Fatalf("重读后应提示下一分区 Z2:\n%s", view)
	}
	if !strings.Contains(view, "已完成 1/6") {
		t.Fatalf("重读后应显示已完成 1/6:\n%s", view)
	}
}

func TestFlowMenuReload(t *testing.T) {
	cfg := testConfig(t)
	m := enterFlowMenu(t, cfg)
	st, err := flow.LoadState(cfg.Root, cfg.MachineID)
	if err != nil {
		t.Fatal(err)
	}
	flow.MarkPhase(st, contract.PhasePrecheck, contract.PhaseDone, "CLI 写入")
	if err := flow.SaveState(cfg.Root, st); err != nil {
		t.Fatal(err)
	}
	m = appRune(t, m, "r")
	if !strings.Contains(m.View(), "已完成 1/6") {
		t.Fatalf("r 重新加载后应看到 CLI 写入的状态:\n%s", m.View())
	}
}

func TestFlowMenuDoesNotShowLogo(t *testing.T) {
	m := enterFlowMenu(t, testConfig(t))
	view := m.View()
	if strings.Contains(view, "█") || strings.Contains(view, "▀") {
		t.Fatalf("交付流程菜单不应显示像素字标:\n%s", view)
	}
}

func TestPlaceholderScreensRouteAndEsc(t *testing.T) {
	m := openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	m = appRune(t, m, "s")
	if m.screen != screenSystem {
		t.Fatalf("s 应进入系统信息: screen=%v", m.screen)
	}
	view := m.View()
	if !strings.Contains(view, "系统信息") || !strings.Contains(view, "Esc 返回主菜单") {
		t.Fatalf("占位页应显示标题与返回提示:\n%s", view)
	}
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = out.(appModel)
	if m.screen != screenMain {
		t.Fatalf("占位页 Esc 应返回主菜单: screen=%v", m.screen)
	}
}
