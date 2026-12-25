package tui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/contract"
	"aisuan/internal/flow"
)

// appDriver 将 Bubble Tea 命令同步执行并把消息回灌给 appModel，用于无 TTY 的集成测试。
// 真实运行时由 Bubble Tea 事件循环驱动命令，这里用有界命令链模拟相同行为。
type appDriver struct {
	t        *testing.T
	m        appModel
	commands int
}

const maxDriverCommands = 500

func (d *appDriver) step(msg tea.Msg) {
	d.t.Helper()
	if msg == nil {
		return
	}
	d.commands++
	if d.commands > maxDriverCommands {
		d.t.Fatalf("命令链超过上限 %d", maxDriverCommands)
	}
	out, cmd := d.m.Update(msg)
	nm, ok := out.(appModel)
	if !ok {
		d.t.Fatalf("Update 返回类型错误: %T", out)
	}
	d.m = nm
	d.run(cmd)
}

func (d *appDriver) run(cmd tea.Cmd) {
	d.t.Helper()
	if cmd == nil {
		return
	}
	d.commands++
	if d.commands > maxDriverCommands {
		d.t.Fatalf("命令链超过上限 %d", maxDriverCommands)
	}
	d.dispatch(cmd())
}

func (d *appDriver) dispatch(msg tea.Msg) {
	d.t.Helper()
	if msg == nil {
		return
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, cmd := range batch {
			d.run(cmd)
		}
		return
	}
	d.step(msg)
}

func keyFor(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func (d *appDriver) key(s string) {
	d.t.Helper()
	d.step(keyFor(s))
}

func (d *appDriver) typeText(s string) {
	d.t.Helper()
	// textinput 支持一次输入多个字符；这样也避免测试同步等待多次光标闪烁定时器。
	d.step(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
}

func appMustState(t *testing.T, cfg Config) *contract.DeliveryState {
	t.Helper()
	st, err := flow.LoadState(cfg.Root, cfg.MachineID)
	if err != nil {
		t.Fatalf("LoadState: %v", err)
	}
	return st
}

func mustContain(t *testing.T, view, want string) {
	t.Helper()
	if !strings.Contains(view, want) {
		t.Fatalf("视图缺少 %q:\n%s", want, view)
	}
}

func mustNotContain(t *testing.T, view, want string) {
	t.Helper()
	if strings.Contains(view, want) {
		t.Fatalf("视图不应包含 %q:\n%s", want, view)
	}
}

// TestAppSixPhaseFlowPersistsAndRestores 覆盖 B3：通过 TUI 逐区完成 Z1–Z6，
// 每区都在状态文件中落盘，重进 TUI 后六区状态与复核记录仍可恢复。
func TestAppSixPhaseFlowPersistsAndRestores(t *testing.T) {
	root := t.TempDir()
	fixedNow := time.Date(2026, 12, 22, 10, 30, 0, 0, time.UTC)
	fb := &fakeBackend{
		precheckOut:     "GPU 0: NVIDIA A100 · 显存 80GB",
		precheckDetail:  "环境检查通过",
		collectArtifact: filepath.Join(root, "collect-1"),
		savedPath:       filepath.Join(root, "stress-plan.json"),
		startTaskID:     "task-int-1",
		statusSeq:       []contract.TaskStatus{contract.TaskRunning, contract.TaskCompleted},
		telemetry:       Telemetry{TempC: 70, PowerW: 250, Valid: true, Detail: "nvidia-smi"},
		secondArt:       filepath.Join(root, "collect-2"),
		secondReport:    gpuReport("A100", 66, map[string]any{"power": okMeasure(265, "W")}),
		artifacts: ReportArtifacts{
			Dir:             filepath.Join(root, "report"),
			ConfigSheet:     filepath.Join(root, "report", "config-sheet.txt"),
			PDF:             filepath.Join(root, "report", "report.pdf"),
			EvidencePackage: filepath.Join(root, "report", "evidence.tar.gz"),
		},
	}
	fb.reports = map[string]*contract.Report{
		"collect-1": gpuReport("A100", 60, map[string]any{"power": okMeasure(240, "W")}),
	}
	cfg := newTestConfig(t, fb)
	cfg.Root = root
	cfg.Now = func() time.Time { return fixedNow }
	cfg.TickInterval = time.Millisecond

	d := &appDriver{t: t, m: NewApp(cfg)}
	d.step(tea.WindowSizeMsg{Width: 120, Height: 40})
	d.m = openMainMenu(t, d.m)

	menu := d.m.View()
	mustContain(t, menu, "机器: m1")
	mustContain(t, menu, "当前运行: run-1")
	for _, e := range []string{"交付流程", "测试工具", "系统信息", "历史日志", "退出"} {
		mustContain(t, menu, e)
	}

	// 进入交付流程二级菜单，确认六分区齐全。
	d.key("d")
	flowView := d.m.View()
	for _, p := range contract.Phases() {
		mustContain(t, flowView, p.Label())
	}

	// ---- Z1 环境预检 ----
	d.key("enter")
	if _, ok := d.m.page.(*precheckPage); !ok {
		t.Fatalf("应进入 Z1 预检页，实际 %T", d.m.page)
	}
	d.key("enter")
	mustContain(t, d.m.View(), "GPU 0: NVIDIA A100")
	st := appMustState(t, cfg)
	if st.Phases[contract.PhasePrecheck].Status != contract.PhaseDone {
		t.Fatalf("Z1 未落盘 done: %+v", st.Phases[contract.PhasePrecheck])
	}
	d.key("esc")

	// ---- Z2 硬件采集 ----
	d.key("down")
	d.key("enter")
	cp, ok := d.m.page.(*collectPage)
	if !ok {
		t.Fatalf("应进入 Z2 采集页，实际 %T", d.m.page)
	}
	if got := len(cp.selectedNames()); got != 9 {
		t.Fatalf("默认应勾选 9 个模块，实际 %d", got)
	}
	d.key("enter")
	st = appMustState(t, cfg)
	if st.Phases[contract.PhaseCollect].Status != contract.PhaseDone {
		t.Fatalf("Z2 未落盘 done: %+v", st.Phases[contract.PhaseCollect])
	}
	d.key("esc")

	// ---- Z3 压测准备 ----
	d.key("down")
	d.key("enter")
	if _, ok := d.m.page.(*stressPrepPage); !ok {
		t.Fatalf("应进入 Z3 压测准备页，实际 %T", d.m.page)
	}
	d.key("enter")
	if fb.saveCalls != 1 {
		t.Fatalf("应保存一次 stress-plan.json，实际 %d", fb.saveCalls)
	}
	if len(fb.savedPlan.Profile.Tools) != 1 || fb.savedPlan.Profile.Tools[0].Duration != 1800 ||
		fb.savedPlan.Profile.Tools[0].Name != "gpuburn" ||
		fb.savedPlan.TempGuard.MaxCelsius != 85 || fb.savedPlan.TempGuard.SampleSec != 2 {
		t.Fatalf("默认压测计划不符合契约: %+v", fb.savedPlan)
	}
	st = appMustState(t, cfg)
	if st.Phases[contract.PhaseStressPrep].Status != contract.PhaseDone {
		t.Fatalf("Z3 未落盘 done: %+v", st.Phases[contract.PhaseStressPrep])
	}
	// 模拟磁盘上的 stress-plan.json 可被 Z4 读取。
	fb.loadPlan = fb.savedPlan
	fb.planExists = true
	d.key("esc")

	// ---- Z4 压测 ----
	d.key("down")
	d.key("enter")
	if _, ok := d.m.page.(*stressPage); !ok {
		t.Fatalf("应进入 Z4 压测页，实际 %T", d.m.page)
	}
	d.key("enter")
	st = appMustState(t, cfg)
	if st.Phases[contract.PhaseStress].Status != contract.PhaseDone {
		t.Fatalf("Z4 未落盘 done: %+v", st.Phases[contract.PhaseStress])
	}
	if st.Phases[contract.PhaseStress].TaskID != "task-int-1" {
		t.Fatalf("Z4 TaskID 未落盘: %+v", st.Phases[contract.PhaseStress])
	}
	if fb.startPlan.Profile.Name != fb.savedPlan.Profile.Name {
		t.Fatalf("Z4 应使用 Z3 保存的计划启动，实际 %+v", fb.startPlan)
	}
	z4View := d.m.View()
	mustContain(t, z4View, "温度: 70.0°C")
	mustContain(t, z4View, "功耗: 250.0 W")
	mustContain(t, z4View, "已完成")
	d.key("esc")

	// ---- Z5 复核 ----
	d.key("down")
	d.key("enter")
	if _, ok := d.m.page.(*reviewPage); !ok {
		t.Fatalf("应进入 Z5 复核页，实际 %T", d.m.page)
	}
	reviewView := d.m.View()
	mustNotContain(t, reviewView, "[x] 通过")
	mustNotContain(t, reviewView, "[x] 不通过")
	mustNotContain(t, reviewView, "[x] 暂缓")
	d.key("g")
	if fb.secondCalls != 1 {
		t.Fatalf("Z5 应执行二次采集，实际 %d", fb.secondCalls)
	}
	reviewView = d.m.View()
	mustContain(t, reviewView, "[差异] gpu.temp: 前=60 °C → 后=66 °C")
	mustContain(t, reviewView, "A100")
	d.key("2")
	d.key("m")
	d.typeText("温升异常")
	d.key("enter")
	d.key("enter")
	st = appMustState(t, cfg)
	if st.Phases[contract.PhaseReview].Status != contract.PhaseDone {
		t.Fatalf("Z5 未落盘 done: %+v", st.Phases[contract.PhaseReview])
	}
	if st.Review == nil || st.Review.Verdict != contract.VerdictFail || st.Review.Reviewer != "交付实施部" ||
		st.Review.Reason != "温升异常" || st.Review.ReviewedAt != fixedNow.Format(time.RFC3339) {
		t.Fatalf("复核记录落盘不符合预期: %+v", st.Review)
	}
	d.key("esc")

	// ---- Z6 报告 ----
	d.key("down")
	d.key("enter")
	if _, ok := d.m.page.(*reportPage); !ok {
		t.Fatalf("应进入 Z6 报告页，实际 %T", d.m.page)
	}
	d.key("enter")
	st = appMustState(t, cfg)
	if st.Phases[contract.PhaseReport].Status != contract.PhaseDone {
		t.Fatalf("Z6 未落盘 done: %+v", st.Phases[contract.PhaseReport])
	}
	z6View := d.m.View()
	mustContain(t, z6View, fb.artifacts.ConfigSheet)
	mustContain(t, z6View, fb.artifacts.PDF)
	mustContain(t, z6View, fb.artifacts.EvidencePackage)
	d.key("esc")

	// 交付流程菜单与重新进入 TUI 都应看到六区全部完成。
	mustContain(t, d.m.View(), "全部分区已完成")
	fresh := NewApp(cfg)
	freshView := fresh.View()
	mustContain(t, freshView, "已完成 6/6")
	fresh = appRune(t, openMainMenu(t, fresh), "d")
	mustContain(t, fresh.View(), "全部分区已完成")
	if _, err := flow.LoadState(cfg.Root, cfg.MachineID); err != nil {
		t.Fatalf("重进后读取状态失败: %v", err)
	}
	path := flow.StatePath(cfg.Root, cfg.MachineID)
	if filepath.Base(path) != "delivery-m1.json" || !strings.Contains(path, filepath.Join("state", "delivery-m1.json")) {
		t.Fatalf("状态文件路径不符合约定: %s", path)
	}
}

// TestAppLoadsCLIWrittenState 覆盖 CLI 写状态 → TUI 可见并续做；TUI 写入后再由 CLI 侧读取。
func TestAppLoadsCLIWrittenState(t *testing.T) {
	root := t.TempDir()
	// 模拟 CLI 已完成 Z1、Z2 并原子写盘。
	cliState, err := flow.LoadState(root, "m-cli")
	if err != nil {
		t.Fatalf("LoadState: %v", err)
	}
	flow.MarkPhase(cliState, contract.PhasePrecheck, contract.PhaseDone, "CLI 预检完成")
	flow.MarkPhase(cliState, contract.PhaseCollect, contract.PhaseDone, "CLI 采集完成")
	if err := flow.SaveState(root, cliState); err != nil {
		t.Fatalf("SaveState: %v", err)
	}

	fb := &fakeBackend{savedPath: filepath.Join(root, "stress-plan.json")}
	cfg := newTestConfig(t, fb)
	cfg.Root = root
	cfg.MachineID = "m-cli"
	m := openMainMenu(t, NewApp(cfg))
	if m.cursor != 0 {
		t.Fatalf("主菜单光标应在第 0 项（交付流程），实际 %d", m.cursor)
	}
	view := m.View()
	mustContain(t, view, "已完成 2/6")

	d := &appDriver{t: t, m: m}
	d.step(tea.WindowSizeMsg{Width: 120, Height: 40})
	d.key("d")
	mustContain(t, d.m.View(), "下一分区: Z3 压测准备")
	if d.m.flowMenu.cursor != 2 {
		t.Fatalf("交付流程光标应定位到下一分区 Z3（索引 2），实际 %d", d.m.flowMenu.cursor)
	}
	d.key("enter")
	if _, ok := d.m.page.(*stressPrepPage); !ok {
		t.Fatalf("Enter 应打开 Z3，实际 %T", d.m.page)
	}
	d.key("enter")
	// CLI 侧重新读取 TUI 写入的状态：前两区保留、Z3 由 TUI 完成。
	st, err := flow.LoadState(root, "m-cli")
	if err != nil {
		t.Fatalf("CLI 读取状态失败: %v", err)
	}
	for _, p := range []contract.Phase{contract.PhasePrecheck, contract.PhaseCollect, contract.PhaseStressPrep} {
		if st.Phases[p].Status != contract.PhaseDone {
			t.Fatalf("分区 %s 应为 done: %+v", p, st.Phases[p])
		}
	}
	if st.Phases[contract.PhasePrecheck].Detail != "CLI 预检完成" || st.Phases[contract.PhaseCollect].Detail != "CLI 采集完成" {
		t.Fatalf("CLI 写入的明细被覆盖: %+v", st.Phases)
	}
}
