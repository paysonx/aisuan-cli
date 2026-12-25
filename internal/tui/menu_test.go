package tui

import (
	"bytes"
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/contract"
	"aisuan/internal/flow"
)

func appResize(t *testing.T, m appModel, w, h int) appModel {
	t.Helper()
	out, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return out.(appModel)
}

func appKey(t *testing.T, m appModel, k tea.KeyType) appModel {
	t.Helper()
	out, _ := m.Update(tea.KeyMsg{Type: k})
	return out.(appModel)
}

func appRune(t *testing.T, m appModel, s string) appModel {
	t.Helper()
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
	return out.(appModel)
}

func testConfig(t *testing.T) Config {
	t.Helper()
	return Config{Root: t.TempDir(), MachineID: "m1", RunID: "run-7", Backend: &fakeBackend{}}
}

func TestMenuShowsSixPhasesAndTopBar(t *testing.T) {
	m := appResize(t, NewApp(testConfig(t)), 120, 40)
	view := m.View()
	for _, want := range []string{"Z1", "环境预检", "Z2", "硬件采集", "Z3", "压测准备", "Z4", "压测执行", "Z5", "复核确认", "Z6", "生成报告", "待开始", "机器: m1", "当前运行: run-7", "delivery-m1.json"} {
		if !strings.Contains(view, want) {
			t.Fatalf("主菜单缺少 %q:\n%s", want, view)
		}
	}
}

func TestMenuReflectsPersistedState(t *testing.T) {
	cfg := testConfig(t)
	st, err := flow.LoadState(cfg.Root, cfg.MachineID)
	if err != nil {
		t.Fatal(err)
	}
	flow.MarkPhase(st, contract.PhasePrecheck, contract.PhaseDone, "工具齐全")
	flow.MarkPhase(st, contract.PhaseCollect, contract.PhaseInProgress, "采集中")
	if err := flow.SaveState(cfg.Root, st); err != nil {
		t.Fatal(err)
	}
	m := appResize(t, NewApp(cfg), 120, 40)
	view := m.View()
	if !strings.Contains(view, "已完成 1/6") {
		t.Fatalf("应显示已完成 1/6:\n%s", view)
	}
	if !strings.Contains(view, "进行中") {
		t.Fatalf("应显示进行中徽标:\n%s", view)
	}
	// 自动定位到下一未完成分区（Z2）。
	if m.cursor != 1 {
		t.Fatalf("cursor 应定位到下一未完成分区 Z2，got %d", m.cursor)
	}
	if !strings.Contains(view, "下一分区: Z2 硬件采集") {
		t.Fatalf("应提示下一分区 Z2:\n%s", view)
	}
}

func TestMenuNavigateAndOpenPhase(t *testing.T) {
	m := appResize(t, NewApp(testConfig(t)), 120, 40)
	m = appKey(t, m, tea.KeyDown)
	if m.cursor != 1 {
		t.Fatalf("下移后 cursor=1，got %d", m.cursor)
	}
	m = appRune(t, m, "k")
	if m.cursor != 0 {
		t.Fatalf("k 上移后 cursor=0，got %d", m.cursor)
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
	// Esc 返回主菜单。
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = out.(appModel)
	if m.screen != screenMenu || m.page != nil {
		t.Fatalf("Esc 后应返回主菜单: screen=%v", m.screen)
	}
}

func TestMenuQuitKey(t *testing.T) {
	m := appResize(t, NewApp(testConfig(t)), 120, 40)
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if cmd == nil {
		t.Fatal("q 应返回退出命令")
	}
	if msg := cmd(); msg != tea.Quit() {
		t.Fatalf("q 命令应产生 QuitMsg，got %T", msg)
	}
}

func TestMenuReloadPicksUpExternalWrite(t *testing.T) {
	cfg := testConfig(t)
	m := appResize(t, NewApp(cfg), 120, 40)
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

func TestMenuIncompleteStateCursorClamp(t *testing.T) {
	m := appResize(t, NewApp(testConfig(t)), 120, 40)
	for i := 0; i < 20; i++ {
		m = appKey(t, m, tea.KeyDown)
	}
	if m.cursor != len(contract.Phases())-1 {
		t.Fatalf("cursor 应夹在最后一项，got %d", m.cursor)
	}
}

func TestRunTUINonTTYNoCrash(t *testing.T) {
	var out bytes.Buffer
	code := runTUI(Config{Root: t.TempDir(), MachineID: "m1", Backend: &fakeBackend{}}, strings.NewReader(""), &out)
	if code != contract.ExitError {
		t.Fatalf("无 TTY 应返回 ExitError，got %d", code)
	}
	if !strings.Contains(out.String(), "无 TTY") {
		t.Fatalf("无 TTY 应有中文提示，got %q", out.String())
	}
	// 真实文件但非字符设备（普通文件）同样走无 TTY 分支。
	f, err := os.CreateTemp(t.TempDir(), "stdin")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	out.Reset()
	if code := runTUI(Config{Root: t.TempDir(), MachineID: "m1", Backend: &fakeBackend{}}, f, &out); code != contract.ExitError {
		t.Fatalf("普通文件输入应视为无 TTY")
	}
}

func TestCommandHasFlags(t *testing.T) {
	cmd := Command()
	if cmd.Use != "tui" {
		t.Fatalf("Use = %q", cmd.Use)
	}
	if !cmd.Hidden {
		t.Fatalf("tui 命令应从 CLI 主帮助隐藏")
	}
	for _, flag := range []string{"machine", "run", "root"} {
		if cmd.Flags().Lookup(flag) == nil {
			t.Fatalf("缺少 flag --%s", flag)
		}
	}
}
