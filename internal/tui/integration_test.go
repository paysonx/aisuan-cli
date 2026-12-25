package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/cli"
	"aisuan/internal/contract"
	"aisuan/internal/delivery"
	"aisuan/internal/flow"
	"aisuan/internal/stress"
)

// fullTreeBackend 返回覆盖跨分支导航所需的 fakeBackend：系统查询、历史运行/任务、
// 任务日志、测试工具启动均返回成功数据，供集成测试复用一个后端实例。
func fullTreeBackend() *fakeBackend {
	return &fakeBackend{
		queryHWResult: HardwareResult{Status: contract.ModuleOK, Text: "查询结果文本"},
		listRuns: []RunSummary{
			{Name: "001", Path: "/tmp/r/delivery/m1/001", Artifacts: nineArtifacts()},
		},
		loadRun:   RunDetail{RunSummary: RunSummary{Name: "001", Path: "/tmp/r/delivery/m1/001", Artifacts: nineArtifacts()}},
		listTasks: twoTaskSummaries(),
		loadTask: TaskSummary{
			ID: "task-bbb", Type: "stress", Status: contract.TaskCompleted,
			StartedAt:  time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
			FinishedAt: tp(time.Date(2026, 1, 2, 3, 5, 5, 0, time.UTC)),
		},
		taskLog:     "line1\nline2\nline3",
		startToolID: "task-abc",
	}
}

// TestIntegrationFullTreeNavigationAndEscLayers 覆盖五个主入口 → 各自二级页 →
// 结果/详情页 → Esc 逐层返回主菜单的完整跨分支导航（含 GPU 分段子菜单）。
func TestIntegrationFullTreeNavigationAndEscLayers(t *testing.T) {
	fb := fullTreeBackend()
	cfg := newTestConfig(t, fb)

	newDriver := func(t *testing.T) *appDriver {
		t.Helper()
		d := &appDriver{t: t, m: NewApp(cfg)}
		d.step(tea.WindowSizeMsg{Width: 120, Height: 40})
		d.m = openMainMenu(t, d.m)
		return d
	}

	t.Run("交付流程", func(t *testing.T) {
		d := newDriver(t)
		d.key("d")
		if d.m.screen != screenFlow || d.m.flowMenu == nil {
			t.Fatalf("d 应进入交付流程菜单: screen=%v", d.m.screen)
		}
		for _, p := range contract.Phases() {
			mustContain(t, d.m.View(), p.Label())
		}
		d.key("enter")
		if d.m.screen != screenPage || d.m.page == nil {
			t.Fatalf("Enter 应进入分区页: screen=%v", d.m.screen)
		}
		d.key("esc")
		if d.m.screen != screenFlow {
			t.Fatalf("分区页 Esc 应回交付流程菜单: screen=%v", d.m.screen)
		}
		d.key("esc")
		if d.m.screen != screenMain {
			t.Fatalf("交付流程菜单 Esc 应回主菜单: screen=%v", d.m.screen)
		}
	})

	t.Run("测试工具", func(t *testing.T) {
		d := newDriver(t)
		d.key("t")
		if d.m.screen != screenTools || d.m.toolsMenu == nil {
			t.Fatalf("t 应进入测试工具菜单: screen=%v", d.m.screen)
		}
		d.key("enter")
		if d.m.screen != screenToolForm || d.m.toolForm == nil || d.m.toolForm.tool != "gpuburn" {
			t.Fatalf("Enter 应进入 gpuburn 表单: screen=%v", d.m.screen)
		}
		d.key("esc")
		if d.m.screen != screenTools || d.m.toolForm != nil {
			t.Fatalf("表单 Esc 应回工具菜单: screen=%v", d.m.screen)
		}
		d.key("esc")
		if d.m.screen != screenMain {
			t.Fatalf("工具菜单 Esc 应回主菜单: screen=%v", d.m.screen)
		}
	})

	t.Run("系统信息含GPU分段", func(t *testing.T) {
		d := newDriver(t)
		d.key("s")
		if d.m.screen != screenSystem || d.m.systemMenu == nil {
			t.Fatalf("s 应进入系统信息菜单: screen=%v", d.m.screen)
		}
		d.key("down")
		d.key("enter")
		if d.m.screen != screenHWResult || d.m.hwPage == nil {
			t.Fatalf("Enter 应进入 CPU 结果页: screen=%v", d.m.screen)
		}
		mustContain(t, d.m.View(), "查询结果文本")
		d.key("esc")
		if d.m.screen != screenSystem {
			t.Fatalf("结果页 Esc 应回系统菜单: screen=%v", d.m.screen)
		}
		for i := 0; i < 2; i++ {
			d.key("down")
		}
		d.key("enter")
		if d.m.screen != screenGPU || d.m.gpuMenu == nil {
			t.Fatalf("GPU 项 Enter 应进入子菜单: screen=%v", d.m.screen)
		}
		d.key("enter")
		if d.m.screen != screenHWResult || d.m.hwPage == nil {
			t.Fatalf("GPU 子项 Enter 应进入结果页: screen=%v", d.m.screen)
		}
		mustContain(t, d.m.View(), "系统信息 › GPU 显卡 › GPU 基础信息")
		d.key("esc")
		if d.m.screen != screenGPU {
			t.Fatalf("GPU 结果页 Esc 应回子菜单: screen=%v", d.m.screen)
		}
		d.key("esc")
		if d.m.screen != screenSystem {
			t.Fatalf("子菜单 Esc 应回系统菜单: screen=%v", d.m.screen)
		}
		d.key("esc")
		if d.m.screen != screenMain {
			t.Fatalf("系统菜单 Esc 应回主菜单: screen=%v", d.m.screen)
		}
	})

	t.Run("历史日志逐层", func(t *testing.T) {
		d := newDriver(t)
		d.key("l")
		if d.m.screen != screenHistory || d.m.historyMenu == nil {
			t.Fatalf("l 应进入历史日志菜单: screen=%v", d.m.screen)
		}
		d.key("enter")
		if d.m.screen != screenRuns || d.m.runsPage == nil {
			t.Fatalf("Enter 应进入历史运行列表: screen=%v", d.m.screen)
		}
		d.key("enter")
		if d.m.screen != screenRunDetail || d.m.runDetailPage == nil {
			t.Fatalf("Enter 应进入运行详情: screen=%v", d.m.screen)
		}
		mustContain(t, d.m.View(), "历史日志 › 历史运行 › 001")
		d.key("esc")
		if d.m.screen != screenRuns {
			t.Fatalf("详情 Esc 应回运行列表: screen=%v", d.m.screen)
		}
		d.key("esc")
		if d.m.screen != screenHistory {
			t.Fatalf("运行列表 Esc 应回历史菜单: screen=%v", d.m.screen)
		}
		d.key("down")
		d.key("enter")
		if d.m.screen != screenTasks || d.m.taskList == nil {
			t.Fatalf("压测任务应进入任务列表: screen=%v", d.m.screen)
		}
		d.key("enter")
		if d.m.screen != screenTaskLog || d.m.taskLog == nil {
			t.Fatalf("Enter 应进入任务日志: screen=%v", d.m.screen)
		}
		mustContain(t, d.m.View(), "历史日志 › 压测任务 › task-bbb")
		d.key("esc")
		if d.m.screen != screenTasks {
			t.Fatalf("任务日志 Esc 应回任务列表: screen=%v", d.m.screen)
		}
		d.key("esc")
		if d.m.screen != screenHistory {
			t.Fatalf("任务列表 Esc 应回历史菜单: screen=%v", d.m.screen)
		}
		d.key("esc")
		if d.m.screen != screenMain {
			t.Fatalf("历史菜单 Esc 应回主菜单: screen=%v", d.m.screen)
		}
	})
}

// TestIntegrationQuitOnlyAtMainCtrlCAnywhere 覆盖退出语义：q 仅在主菜单退出，
// Ctrl+C 在任意深层页面退出。
func TestIntegrationQuitOnlyAtMainCtrlCAnywhere(t *testing.T) {
	fb := fullTreeBackend()
	cfg := newTestConfig(t, fb)

	m := openMainMenu(t, appResize(t, NewApp(cfg), 120, 40))
	out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	_ = out
	if cmd == nil || cmd() != tea.Quit() {
		t.Fatal("主菜单 q 应产生 Quit")
	}

	d := &appDriver{t: t, m: NewApp(cfg)}
	d.step(tea.WindowSizeMsg{Width: 120, Height: 40})
	d.m = openMainMenu(t, d.m)
	d.key("l")
	d.key("down")
	d.key("enter")
	d.key("enter")
	if d.m.screen != screenTaskLog {
		t.Fatalf("应位于任务日志页: screen=%v", d.m.screen)
	}
	out, cmd = d.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if cmd != nil {
		t.Fatal("任务日志页 q 不应退出")
	}
	if nm := out.(appModel); nm.screen != screenTaskLog {
		t.Fatalf("任务日志页 q 不应改变界面: screen=%v", nm.screen)
	}
	out, cmd = d.m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if cmd == nil || cmd() != tea.Quit() {
		t.Fatal("任务日志页 Ctrl+C 应退出")
	}
}

// TestIntegrationSixPhaseFlowCompletesUnderHierarchy 覆盖六分区交付流程在新层级下
// 完成 Z1 并落盘，重进 TUI 后恢复下一分区提示。
func TestIntegrationSixPhaseFlowCompletesUnderHierarchy(t *testing.T) {
	fb := &fakeBackend{
		precheckOut:    "GPU 0: NVIDIA A100 · 显存 80GB",
		precheckDetail: "环境检查通过",
	}
	cfg := newTestConfig(t, fb)
	d := &appDriver{t: t, m: NewApp(cfg)}
	d.step(tea.WindowSizeMsg{Width: 120, Height: 40})
	d.m = openMainMenu(t, d.m)

	d.key("d")
	if d.m.screen != screenFlow || d.m.flowMenu == nil {
		t.Fatalf("d 应进入交付流程菜单: screen=%v", d.m.screen)
	}
	mustContain(t, d.m.View(), "下一分区: Z1 环境预检")
	d.key("enter")
	if _, ok := d.m.page.(*precheckPage); !ok {
		t.Fatalf("应进入 Z1 预检页, got %T", d.m.page)
	}
	d.key("enter")
	st := appMustState(t, cfg)
	if st.Phases[contract.PhasePrecheck].Status != contract.PhaseDone {
		t.Fatalf("Z1 未落盘 done: %+v", st.Phases[contract.PhasePrecheck])
	}
	d.key("esc")
	if d.m.screen != screenFlow {
		t.Fatalf("分区页 Esc 应回交付流程菜单: screen=%v", d.m.screen)
	}
	mustContain(t, d.m.View(), "下一分区: Z2 硬件采集")

	fresh := NewApp(cfg)
	mustContain(t, fresh.View(), "已完成 1/6")
	fresh = appRune(t, openMainMenu(t, fresh), "d")
	mustContain(t, fresh.View(), "下一分区: Z2 硬件采集")
}

// TestIntegrationSystemAndToolReadOnly 用真实 defaultBackend（注入 queryHardwareFn /
// startTestToolFn seam）验证 appModel 层系统查询与测试工具启动两条路径：UI 层即不写
// flow 状态、不创建 delivery run。seam 之后的真实 Manager/CLI 落地由
// backend_default_test.go 单独覆盖，此处不重复端到端证明。
func TestIntegrationSystemAndToolReadOnly(t *testing.T) {
	t.Run("系统信息查询不写状态/run", func(t *testing.T) {
		root := t.TempDir()
		cfg := Config{Root: root, MachineID: "m1", RunID: "run-1"}
		db := newDefaultBackend(cfg).(*defaultBackend)
		queries := 0
		db.queryHardwareFn = func(ctx context.Context, c cli.SeamConfig, module, gpuSection string) (cli.HardwareQueryResult, error) {
			queries++
			return cli.HardwareQueryResult{Status: contract.ModuleOK, Text: "查询完成"}, nil
		}
		cfg.Backend = db

		m := openMainMenu(t, appResize(t, NewApp(cfg), 120, 40))
		m = appRune(t, m, "s")
		out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		m = out.(appModel)
		if m.screen != screenHWResult {
			t.Fatalf("应进入结果页: screen=%v", m.screen)
		}
		out, _ = m.Update(cmd())
		m = out.(appModel)
		if queries != 1 {
			t.Fatalf("QueryHardware 应调用 1 次, got %d", queries)
		}
		mustContain(t, m.View(), "查询完成")
		if _, err := os.Stat(flow.StatePath(root, "m1")); !os.IsNotExist(err) {
			t.Errorf("系统查询不应创建 flow 状态文件 (stat err=%v)", err)
		}
		if _, err := os.Stat(filepath.Join(root, "state")); !os.IsNotExist(err) {
			t.Errorf("系统查询不应创建 state/ 目录 (stat err=%v)", err)
		}
		if _, err := os.Stat(delivery.DeliveryBase(root, "m1")); !os.IsNotExist(err) {
			t.Errorf("系统查询不应创建 delivery/run 目录 (stat err=%v)", err)
		}
	})

	t.Run("测试工具启动不写状态/run", func(t *testing.T) {
		root := t.TempDir()
		cfg := Config{Root: root, MachineID: "m1", RunID: "run-1"}
		db := newDefaultBackend(cfg).(*defaultBackend)
		starts := 0
		db.startTestToolFn = func(ctx context.Context, c cli.SeamConfig, req stress.StartRequest) (string, error) {
			starts++
			return "task-00000000-0000-4000-8000-000000000001", nil
		}
		cfg.Backend = db

		m := openMainMenu(t, appResize(t, NewApp(cfg), 120, 40))
		m = appRune(t, m, "t")
		m = appKey(t, m, tea.KeyEnter) // gpuburn 表单（默认值合法）
		for i := 0; i < 5; i++ {
			m = appKey(t, m, tea.KeyDown) // 光标到"开始测试"
		}
		m = appKey(t, m, tea.KeyEnter) // 校验 + 确认
		out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
		m = out.(appModel)
		if cmd == nil {
			t.Fatal("y 应产生启动命令")
		}
		msg := cmd().(toolStartMsg)
		if msg.err != nil || msg.taskID == "" {
			t.Fatalf("启动应成功: %+v", msg)
		}
		if starts != 1 {
			t.Fatalf("StartTestTool 应经 seam 调用 1 次, got %d", starts)
		}
		out, _ = m.Update(msg)
		m = out.(appModel)
		if m.screen != screenTaskLog {
			t.Fatalf("成功后应切到任务日志页: screen=%v", m.screen)
		}
		if _, err := os.Stat(flow.StatePath(root, "m1")); !os.IsNotExist(err) {
			t.Errorf("工具启动不应创建 flow 状态文件 (stat err=%v)", err)
		}
		if _, err := os.Stat(filepath.Join(root, "state")); !os.IsNotExist(err) {
			t.Errorf("工具启动不应创建 state/ 目录 (stat err=%v)", err)
		}
		if _, err := os.Stat(delivery.DeliveryBase(root, "m1")); !os.IsNotExist(err) {
			t.Errorf("工具启动不应创建 delivery/run 目录 (stat err=%v)", err)
		}
	})
}

// TestIntegrationTaskLogPollingStopsAtTerminal 在 appModel 层覆盖任务日志轮询：
// 运行中持续重读，切到终态后停止轮询且不调用任何写入方法。
func TestIntegrationTaskLogPollingStopsAtTerminal(t *testing.T) {
	fb := &fakeBackend{
		listTasks: []TaskSummary{{ID: "task-run", Type: "gpuburn", Status: contract.TaskRunning, StartedAt: time.Now()}},
		loadTask:  TaskSummary{ID: "task-run", Type: "gpuburn", Status: contract.TaskRunning},
		taskLog:   "a\nb",
	}
	cfg := newTestConfig(t, fb)
	cfg.TickInterval = time.Millisecond
	m := openMainMenu(t, appResize(t, NewApp(cfg), 120, 40))
	m = appRune(t, m, "l")
	m = appKey(t, m, tea.KeyDown) // 压测任务
	out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	out, _ = m.Update(cmd())
	m = out.(appModel) // 任务列表加载完成
	out, loadCmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	if m.screen != screenTaskLog || m.taskLog == nil {
		t.Fatalf("应进入任务日志: screen=%v", m.screen)
	}
	out, _ = m.Update(loadCmd())
	m = out.(appModel) // 首次读取 → running，调度 tick
	if m.taskLog.summary == nil || m.taskLog.summary.Status != contract.TaskRunning {
		t.Fatalf("应读到 running 摘要: %+v", m.taskLog.summary)
	}
	beforeLoad := fb.loadTaskCalls

	// 第一次 tick 重读（仍 running → 继续调度）。
	out, tickCmd := m.Update(taskLogTickMsg{page: m.taskLog, tickSeq: m.taskLog.tickSeq})
	m = out.(appModel)
	if tickCmd == nil {
		t.Fatal("running tick 应返回读取命令")
	}
	out, _ = m.Update(tickCmd())
	m = out.(appModel)

	// 切终态后，下一次 tick 读到 completed，之后不再重读。
	fb.loadTask.Status = contract.TaskCompleted
	out, tickCmd2 := m.Update(taskLogTickMsg{page: m.taskLog, tickSeq: m.taskLog.tickSeq})
	m = out.(appModel)
	if tickCmd2 == nil {
		t.Fatal("仍 running 时应返回命令（终态发生在 tick 之后）")
	}
	out, resultCmd := m.Update(tickCmd2())
	m = out.(appModel)
	if resultCmd != nil {
		t.Fatal("终态读取结果不应再调度轮询")
	}
	if m.taskLog.summary == nil || m.taskLog.summary.Status != contract.TaskCompleted {
		t.Fatalf("应读到终态: %+v", m.taskLog.summary)
	}
	if fb.loadTaskCalls != beforeLoad+2 {
		t.Fatalf("轮询读取次数不符: before=%d after=%d", beforeLoad, fb.loadTaskCalls)
	}
	if fb.cancelTaskCalls != 0 || fb.saveCalls != 0 || fb.startToolCalls != 0 || fb.cancelCalls != 0 {
		t.Fatalf("任务日志轮询不应调用写入方法: cancelTask=%d save=%d startTool=%d cancel=%d",
			fb.cancelTaskCalls, fb.saveCalls, fb.startToolCalls, fb.cancelCalls)
	}
}

// TestIntegrationHistoryBrowseLeavesTreeUnchanged 覆盖历史日志完整分支（运行列表/详情/
// 任务列表/任务日志）浏览后文件树与 mtime 均不变。
func TestIntegrationHistoryBrowseLeavesTreeUnchanged(t *testing.T) {
	fb := fullTreeBackend()
	cfg := newTestConfig(t, fb)
	if err := os.WriteFile(filepath.Join(cfg.Root, "seed.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	beforePaths := snapshotTree(t, cfg.Root)
	beforeMtimes := snapshotMtimes(t, cfg.Root)

	d := &appDriver{t: t, m: NewApp(cfg)}
	d.step(tea.WindowSizeMsg{Width: 120, Height: 40})
	d.m = openMainMenu(t, d.m)
	d.key("l")
	d.key("enter") // 历史运行列表
	d.key("enter") // 运行详情
	d.key("esc")
	d.key("esc")
	d.key("down")  // 压测任务
	d.key("enter") // 任务列表
	d.key("enter") // 任务日志
	d.key("esc")
	d.key("esc")
	d.key("esc")

	afterPaths := snapshotTree(t, cfg.Root)
	afterMtimes := snapshotMtimes(t, cfg.Root)
	if !reflect.DeepEqual(beforePaths, afterPaths) {
		t.Fatalf("浏览历史日志不应改变文件树:\nbefore=%v\nafter=%v", beforePaths, afterPaths)
	}
	if !reflect.DeepEqual(beforeMtimes, afterMtimes) {
		t.Fatalf("浏览历史日志不应改变文件 mtime:\nbefore=%v\nafter=%v", beforeMtimes, afterMtimes)
	}
}

// TestIntegrationStaleAsyncResponseNoPollution 覆盖跨分支迟到异步响应：离开结果页进入
// 工具表单后，旧查询响应到达不得污染当前页面。
func TestIntegrationStaleAsyncResponseNoPollution(t *testing.T) {
	fb := &fakeBackend{queryHWResult: HardwareResult{Status: contract.ModuleOK, Text: "迟到查询结果"}}
	m := openMainMenu(t, appResize(t, NewApp(newTestConfig(t, fb)), 120, 40))
	m = appRune(t, m, "s")
	out, queryCmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	if m.screen != screenHWResult || m.hwPage == nil {
		t.Fatalf("应进入 CPU 结果页: screen=%v", m.screen)
	}
	m = appKey(t, m, tea.KeyEsc) // 结果页 → 系统菜单
	m = appKey(t, m, tea.KeyEsc) // 系统菜单 → 主菜单
	m = appRune(t, m, "t")
	m = appKey(t, m, tea.KeyEnter) // 工具表单
	if m.screen != screenToolForm || m.toolForm == nil || m.toolForm.tool != "gpuburn" {
		t.Fatalf("应进入工具表单: screen=%v", m.screen)
	}
	out2, _ := m.Update(queryCmd())
	m2 := out2.(appModel)
	if m2.screen != screenToolForm || m2.toolForm == nil || m2.hwPage != nil {
		t.Fatalf("迟到查询响应不应污染工具表单: screen=%v hwPage=%v", m2.screen, m2.hwPage)
	}
	if m2.toolForm.tool != "gpuburn" {
		t.Fatal("迟到响应不应改变当前表单")
	}
}

// TestIntegrationNarrowWideTerminalsNoPanic 覆盖窄/宽终端下导航与长文本裁剪
// （窄窗口只渲染可见行，不发送滚动按键），以及极端窗口尺寸（1×3、0×0）下渲染不 panic。
func TestIntegrationNarrowWideTerminalsNoPanic(t *testing.T) {
	var lines []string
	for i := 1; i <= 40; i++ {
		lines = append(lines, fmt.Sprintf("第 %02d 行数据", i))
	}
	fb := &fakeBackend{
		queryHWResult: HardwareResult{Status: contract.ModuleOK, Text: strings.Join(lines, "\n")},
		listRuns:      []RunSummary{{Name: "001", Path: "/tmp/r/m1/001", Artifacts: nineArtifacts()}},
		loadRun:       RunDetail{RunSummary: RunSummary{Name: "001", Path: "/tmp/r/m1/001", Artifacts: nineArtifacts()}},
	}
	cfg := newTestConfig(t, fb)
	d := &appDriver{t: t, m: NewApp(cfg)}

	d.step(tea.WindowSizeMsg{Width: 24, Height: 8})
	d.m = openMainMenu(t, d.m)
	d.key("s")
	d.key("enter")
	if d.m.screen != screenHWResult {
		t.Fatalf("应进入结果页: screen=%v", d.m.screen)
	}
	narrow := d.m.View()
	mustContain(t, narrow, "第 01 行数据")
	mustContain(t, narrow, "共 40 行")
	if strings.Contains(narrow, "第 20 行数据") {
		t.Fatalf("窄窗口不应显示后面行:\n%s", narrow)
	}

	d.step(tea.WindowSizeMsg{Width: 1, Height: 3})
	_ = d.m.View()
	d.step(tea.WindowSizeMsg{Width: 0, Height: 0})
	_ = d.m.View()

	d.step(tea.WindowSizeMsg{Width: 160, Height: 50})
	d.key("esc")
	d.key("esc")
	d.key("l")
	d.key("enter")
	d.key("enter")
	if d.m.screen != screenRunDetail {
		t.Fatalf("宽终端应进入运行详情: screen=%v", d.m.screen)
	}
	_ = d.m.View()
}

// TestIntegrationExplicitConfirmCancel 覆盖跨分支取消流程（brief 第 36 行）：
// 历史日志 → 压测任务 → 运行中任务日志 → c 打开确认（不触发取消）→
// n / Esc 关闭确认（不触发取消）→ c + y 恰好触发一次 CancelTask 且任务 ID 正确，
// 全程不写 flow/delivery 状态。
func TestIntegrationExplicitConfirmCancel(t *testing.T) {
	root := t.TempDir()
	fb := &fakeBackend{
		listTasks: []TaskSummary{{ID: "task-run", Type: "gpuburn", Status: contract.TaskRunning, StartedAt: time.Now()}},
		loadTask:  TaskSummary{ID: "task-run", Type: "gpuburn", Status: contract.TaskRunning},
		taskLog:   "log-line",
	}
	cfg := Config{Root: root, MachineID: "m1", RunID: "run-1", Backend: fb}

	m := openMainMenu(t, appResize(t, NewApp(cfg), 120, 40))
	// 导航：历史日志 → 压测任务 → 任务列表 → 运行中任务日志。
	m = appRune(t, m, "l")
	m = appKey(t, m, tea.KeyDown)
	out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	out, _ = m.Update(cmd()) // 任务列表加载
	m = out.(appModel)
	out, loadCmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	if m.screen != screenTaskLog || m.taskLog == nil {
		t.Fatalf("应进入任务日志: screen=%v", m.screen)
	}
	out, _ = m.Update(loadCmd()) // 首次读取 → running
	m = out.(appModel)
	if m.taskLog.summary == nil || m.taskLog.summary.Status != contract.TaskRunning {
		t.Fatalf("应读到运行中摘要: %+v", m.taskLog.summary)
	}

	// c 打开确认：取消调用仍为 0。
	m = appRune(t, m, "c")
	if !m.taskLog.confirming {
		t.Fatal("运行中任务 c 应打开确认")
	}
	mustContain(t, m.View(), "确认取消任务 task-run")
	if fb.cancelTaskCalls != 0 {
		t.Fatalf("仅打开确认不应调用取消, got %d", fb.cancelTaskCalls)
	}

	// n 关闭确认：不调用取消。
	m = appRune(t, m, "n")
	if m.taskLog.confirming {
		t.Fatal("n 应退出确认")
	}
	if fb.cancelTaskCalls != 0 {
		t.Fatalf("n 不应调用取消, got %d", fb.cancelTaskCalls)
	}

	// 再次 c + Esc：确认态 Esc 仅关闭确认，不调用取消。
	m = appRune(t, m, "c")
	if !m.taskLog.confirming {
		t.Fatal("c 应再次打开确认")
	}
	m = appKey(t, m, tea.KeyEsc)
	if m.screen != screenTaskLog || m.taskLog.confirming {
		t.Fatalf("确认态 Esc 应仅关闭确认: screen=%v confirming=%v", m.screen, m.taskLog.confirming)
	}
	if fb.cancelTaskCalls != 0 {
		t.Fatalf("确认态 Esc 不应调用取消, got %d", fb.cancelTaskCalls)
	}

	// c + y：恰好调用一次 CancelTask，任务 ID 正确。
	m = appRune(t, m, "c")
	out, cancelCmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	m = out.(appModel)
	if cancelCmd == nil {
		t.Fatal("y 应返回取消命令")
	}
	cancelMsg := cancelCmd().(taskCancelMsg)
	if fb.cancelTaskCalls != 1 {
		t.Fatalf("y 应恰好调用 1 次 CancelTask, got %d", fb.cancelTaskCalls)
	}
	if len(fb.cancelTaskIDs) != 1 || fb.cancelTaskIDs[0] != "task-run" {
		t.Fatalf("CancelTask 任务 ID = %v, 期望 [task-run]", fb.cancelTaskIDs)
	}

	// 全程不写 flow 状态、不创建 state/ 目录、不创建 delivery/run。
	if _, err := os.Stat(flow.StatePath(root, "m1")); !os.IsNotExist(err) {
		t.Errorf("取消流程不应创建 flow 状态文件 (stat err=%v)", err)
	}
	if _, err := os.Stat(filepath.Join(root, "state")); !os.IsNotExist(err) {
		t.Errorf("取消流程不应创建 state/ 目录 (stat err=%v)", err)
	}
	if _, err := os.Stat(delivery.DeliveryBase(root, "m1")); !os.IsNotExist(err) {
		t.Errorf("取消流程不应创建 delivery/run 目录 (stat err=%v)", err)
	}
	_ = cancelMsg
}
