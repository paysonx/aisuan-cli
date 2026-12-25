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

func openMainMenu(t *testing.T, m appModel) appModel {
	t.Helper()
	if m.screen == screenSystem {
		m = appKey(t, m, tea.KeyEsc)
	}
	if m.screen != screenMain {
		t.Fatalf("应处于主菜单: screen=%v", m.screen)
	}
	return m
}

func enterSystemMenu(t *testing.T, m appModel) appModel {
	t.Helper()
	if m.screen == screenMain {
		m = appRune(t, m, "s")
	}
	if m.screen != screenSystem || m.systemMenu == nil {
		t.Fatalf("应处于系统信息菜单: screen=%v", m.screen)
	}
	return m
}

func TestMainMenuShowsFiveEntriesAndPrompt(t *testing.T) {
	m := openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	view := m.View()
	for _, want := range []string{
		"交付流程", "测试工具", "系统信息", "历史日志", "退出",
		"[?] 请选择:", "[d]", "[t]", "[s]", "[l]", "[q]",
		"机器: m1", "当前运行: run-7", "delivery-m1.json", "已完成 0/6",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("主菜单缺少 %q:\n%s", want, view)
		}
	}
	// 主菜单不再直接列出六分区。
	for _, zone := range []string{"环境预检", "硬件采集", "压测准备", "压测执行", "复核确认", "生成报告"} {
		if strings.Contains(view, zone) {
			t.Fatalf("主菜单不应直接列出分区 %q:\n%s", zone, view)
		}
	}
}

func TestMainMenuInitialCursor(t *testing.T) {
	m := openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	if m.cursor != 0 {
		t.Fatalf("主菜单初始光标应在第 0 项系统信息，got %d", m.cursor)
	}
}

func TestMainMenuLetterKeysRoute(t *testing.T) {
	m := openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	m = appRune(t, m, "d")
	if m.screen != screenFlow || m.flowMenu == nil {
		t.Fatalf("d 应进入交付流程菜单: screen=%v", m.screen)
	}

	m = openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	m = appRune(t, m, "t")
	if m.screen != screenTools || m.toolsMenu == nil {
		t.Fatalf("t 应进入测试工具: screen=%v", m.screen)
	}

	m = openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	m = appRune(t, m, "s")
	if m.screen != screenSystem {
		t.Fatalf("s 应进入系统信息: screen=%v", m.screen)
	}

	m = openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	m = appRune(t, m, "l")
	if m.screen != screenHistory {
		t.Fatalf("l 应进入历史日志: screen=%v", m.screen)
	}

	m = openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if cmd == nil {
		t.Fatal("q 应退出")
	}
	if msg := cmd(); msg != tea.Quit() {
		t.Fatalf("q 命令应产生 QuitMsg，got %T", msg)
	}
}

func TestMainMenuEnterRoutesByCursor(t *testing.T) {
	m := openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	if m.screen != screenSystem {
		t.Fatalf("Enter 第 0 项应进入系统信息: screen=%v", m.screen)
	}

	m = openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	m = appKey(t, m, tea.KeyDown)
	if m.cursor != 1 {
		t.Fatalf("光标应在交付流程项，got %d", m.cursor)
	}
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	if m.screen != screenFlow {
		t.Fatalf("Enter 第 1 项应进入交付流程: screen=%v", m.screen)
	}

	m = openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	for i := 0; i < 4; i++ {
		m = appKey(t, m, tea.KeyDown)
	}
	if m.cursor != 4 {
		t.Fatalf("光标应在退出项，got %d", m.cursor)
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || cmd() != tea.Quit() {
		t.Fatal("Enter 退出项应退出")
	}
}

func TestMainMenuNavigateClamp(t *testing.T) {
	m := openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	for i := 0; i < 20; i++ {
		m = appKey(t, m, tea.KeyDown)
	}
	if m.cursor != len(mainMenuItems)-1 {
		t.Fatalf("cursor 应夹在最后一项，got %d", m.cursor)
	}
	m = appRune(t, m, "k")
	if m.cursor != len(mainMenuItems)-2 {
		t.Fatalf("k 上移后 cursor=%d", m.cursor)
	}
}

func TestMainMenuEscNoAction(t *testing.T) {
	m := openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = out.(appModel)
	if m.screen != screenMain {
		t.Fatalf("主菜单 Esc 不应改变界面: screen=%v", m.screen)
	}
}

func TestQuitOnlyOnMainAndSystemList(t *testing.T) {
	// 主菜单 q 退出。
	m := openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if cmd == nil || cmd() != tea.Quit() {
		t.Fatal("主菜单按 q 应退出")
	}

	// 系统信息硬件列表 q 退出。
	m = enterSystemMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if cmd == nil || cmd() != tea.Quit() {
		t.Fatal("系统信息硬件列表按 q 应退出")
	}

	// 交付流程菜单中 q 不退出。
	m = openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	m = appRune(t, m, "d")
	out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	m = out.(appModel)
	if cmd != nil {
		t.Fatal("交付流程菜单中 q 不应退出")
	}
	if m.screen != screenFlow {
		t.Fatalf("交付流程菜单中 q 不应改变界面: screen=%v", m.screen)
	}

	// 硬件结果页中 q 不退出。
	m = enterSystemMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	if m.screen != screenHWResult {
		t.Fatalf("应进入硬件结果页: screen=%v", m.screen)
	}
	out, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if cmd != nil {
		t.Fatal("硬件结果页中 q 不应退出")
	}
	if out.(appModel).screen != screenHWResult {
		t.Fatalf("硬件结果页中 q 不应改变界面: screen=%v", out.(appModel).screen)
	}
}

func TestCtrlCQuitsOnAnyScreen(t *testing.T) {
	m := appResize(t, NewApp(testConfig(t)), 120, 40)
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if cmd == nil || cmd() != tea.Quit() {
		t.Fatal("Ctrl+C 应在任意界面退出")
	}
}

func TestMainMenuReloadPicksUpExternalWrite(t *testing.T) {
	cfg := testConfig(t)
	m := openMainMenu(t, appResize(t, NewApp(cfg), 120, 40))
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

func TestSystemMenuEscOpensMainMenuAtSystemInfo(t *testing.T) {
	m := enterSystemMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	m = appKey(t, m, tea.KeyDown)
	m = appKey(t, m, tea.KeyDown)
	m = appKey(t, m, tea.KeyEsc)
	if m.screen != screenMain || m.cursor != 0 || m.systemMenu != nil {
		t.Fatalf("硬件列表 Esc 后应到主菜单且光标在系统信息: screen=%v cursor=%d systemMenu=%v", m.screen, m.cursor, m.systemMenu)
	}
	view := m.View()
	last := -1
	for _, label := range []string{"系统信息", "交付流程", "测试工具", "历史日志", "退出"} {
		i := strings.Index(view, label)
		if i < 0 || i <= last {
			t.Fatalf("主菜单顺序或内容错误，%q index=%d last=%d:\n%s", label, i, last, view)
		}
		last = i
	}
	m = appRune(t, m, "s")
	if m.screen != screenSystem || m.systemMenu == nil || m.systemMenu.cursor != 0 {
		t.Fatalf("主菜单 s 应回到系统信息硬件列表且光标在 OEM: screen=%v systemMenu=%v", m.screen, m.systemMenu)
	}
}

func TestMainMenuOrderAndShortcuts(t *testing.T) {
	want := []mainMenuItem{
		{"系统信息", "s"}, {"交付流程", "d"}, {"测试工具", "t"},
		{"历史日志", "l"}, {"退出", "q"},
	}
	if len(mainMenuItems) != len(want) {
		t.Fatalf("主菜单项数=%d, want %d", len(mainMenuItems), len(want))
	}
	for i, w := range want {
		if mainMenuItems[i] != w {
			t.Fatalf("主菜单第 %d 项=%+v, want %+v", i, mainMenuItems[i], w)
		}
	}
}
