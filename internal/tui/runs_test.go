package tui

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/contract"
)

// enterRuns 从主菜单进入历史日志二级菜单再进入历史运行列表，返回列表模型与加载命令。
func enterRuns(t *testing.T, cfg Config) (appModel, tea.Cmd) {
	t.Helper()
	m := openMainMenu(t, appResize(t, NewApp(cfg), 120, 40))
	m = appRune(t, m, "l")
	if m.screen != screenHistory || m.historyMenu == nil {
		t.Fatalf("l 应进入历史日志菜单: screen=%v", m.screen)
	}
	out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	if m.screen != screenRuns || m.runsPage == nil {
		t.Fatalf("Enter 应进入历史运行列表: screen=%v", m.screen)
	}
	if cmd == nil {
		t.Fatal("进入列表应返回加载命令")
	}
	return m, cmd
}

// finishRuns 运行加载命令并把结果投递回列表模型。
func finishRuns(t *testing.T, m appModel, cmd tea.Cmd) appModel {
	t.Helper()
	out, _ := m.Update(cmd())
	return out.(appModel)
}

// enterRunDetail 在已就绪的列表上按 Enter 进入详情，返回详情模型与加载命令。
func enterRunDetail(t *testing.T, m appModel) (appModel, tea.Cmd) {
	t.Helper()
	out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	if m.screen != screenRunDetail || m.runDetailPage == nil {
		t.Fatalf("Enter 应进入运行详情: screen=%v", m.screen)
	}
	if cmd == nil {
		t.Fatal("进入详情应返回加载命令")
	}
	return m, cmd
}

func nineArtifacts() []ArtifactInfo {
	return []ArtifactInfo{
		{Name: "collect-1/report.json", Exists: true},
		{Name: "stress-plan.json", Exists: true},
		{Name: "stress", Exists: true, IsDir: true, Files: 2},
		{Name: "collect-2/report.json", Exists: false},
		{Name: "report.pdf", Exists: false},
		{Name: "config-sheet.json", Exists: true},
		{Name: "evidence-package.json", Exists: true},
		{Name: "evidence-package.tar.gz", Exists: false},
		{Name: "raw", Exists: true, IsDir: true, Files: 0},
	}
}

func TestHistoryMenuShowsItemsAndEsc(t *testing.T) {
	m := openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	m = appRune(t, m, "l")
	view := m.View()
	for _, want := range []string{"历史日志", "历史运行", "压测任务", "返回"} {
		if !strings.Contains(view, want) {
			t.Fatalf("历史日志菜单缺少 %q:\n%s", want, view)
		}
	}
	// Esc 返回主菜单
	m = appKey(t, m, tea.KeyEsc)
	if m.screen != screenMain || m.historyMenu != nil {
		t.Fatalf("历史日志菜单 Esc 应返回主菜单: screen=%v", m.screen)
	}
}

func TestHistoryMenuEnterRoutes(t *testing.T) {
	// 历史运行 → runs 列表
	m := openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	m = appRune(t, m, "l")
	out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	if m.screen != screenRuns || cmd == nil {
		t.Fatalf("历史运行应进入列表: screen=%v", m.screen)
	}

	// 压测任务 → tasks 占位
	m = openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	m = appRune(t, m, "l")
	m = appKey(t, m, tea.KeyDown) // cursor → 压测任务
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	if m.screen != screenTasks || m.taskList == nil {
		t.Fatalf("压测任务应进入任务列表占位: screen=%v", m.screen)
	}
	if !strings.Contains(m.View(), "历史日志 › 压测任务") {
		t.Fatalf("任务列表应显示标题:\n%s", m.View())
	}

	// 返回 → 主菜单
	m = openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	m = appRune(t, m, "l")
	m = appKey(t, m, tea.KeyDown)
	m = appKey(t, m, tea.KeyDown) // cursor → 返回
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	if m.screen != screenMain {
		t.Fatalf("返回应回主菜单: screen=%v", m.screen)
	}
}

func TestRunsListEmptyStateNoWrite(t *testing.T) {
	fb := &fakeBackend{}
	m, cmd := enterRuns(t, newTestConfig(t, fb))
	m = finishRuns(t, m, cmd)
	view := m.View()
	if !strings.Contains(view, "尚无交付运行记录") {
		t.Fatalf("空列表应显示空态提示:\n%s", view)
	}
	if fb.listRunsCalls != 1 {
		t.Fatalf("ListRuns 调用次数 = %d, want 1", fb.listRunsCalls)
	}
	// 只读：浏览列表不得调用任何写入型后端方法
	if len(fb.collectCalls) != 0 || fb.saveCalls != 0 || fb.startToolCalls != 0 ||
		fb.secondCalls != 0 || fb.generateCalls != 0 || fb.cancelCalls != 0 || fb.cancelTaskCalls != 0 {
		t.Fatalf("历史列表不应调用写入型后端方法: collect=%d save=%d startTool=%d second=%d generate=%d cancel=%d cancelTask=%d",
			len(fb.collectCalls), fb.saveCalls, fb.startToolCalls, fb.secondCalls, fb.generateCalls, fb.cancelCalls, fb.cancelTaskCalls)
	}
}

func TestRunsListLoadErrorAndRetry(t *testing.T) {
	fb := &fakeBackend{listRunsErr: errors.New("读取运行目录 /var/lib/aisuan/delivery/m1 失败")}
	m, cmd := enterRuns(t, newTestConfig(t, fb))
	m = finishRuns(t, m, cmd)
	view := m.View()
	if !strings.Contains(view, "读取运行目录 /var/lib/aisuan/delivery/m1 失败") {
		t.Fatalf("列表错误应显示原始文本:\n%s", view)
	}
	// r 重试：再次调用 ListRuns
	out, retry := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	m = out.(appModel)
	if retry == nil {
		t.Fatal("r 应返回重试命令")
	}
	m = finishRuns(t, m, retry)
	if fb.listRunsCalls != 2 {
		t.Fatalf("r 重试后 ListRuns 调用次数 = %d, want 2", fb.listRunsCalls)
	}
}

func TestRunsListShowsRunsAndSummary(t *testing.T) {
	modTime := time.Date(2026, 12, 23, 10, 15, 0, 0, time.UTC)
	fb := &fakeBackend{
		listRuns: []RunSummary{
			{
				Name: "002", Path: "/tmp/r/delivery/m1/002", ModTime: &modTime,
				Artifacts: []ArtifactInfo{
					{Name: "collect-1/report.json", Exists: true},
					{Name: "stress-plan.json", Exists: true},
					{Name: "stress", Exists: true, IsDir: true, Files: 0},
					{Name: "collect-2/report.json", Exists: false},
					{Name: "report.pdf", Exists: false},
				},
			},
			{
				Name: "001", Path: "/tmp/r/delivery/m1/001",
				Artifacts: []ArtifactInfo{
					{Name: "collect-1/report.json", Exists: true},
					{Name: "stress-plan.json", Exists: true},
					{Name: "stress", Exists: true, IsDir: true, Files: 3},
					{Name: "collect-2/report.json", Exists: true},
					{Name: "report.pdf", Exists: true},
				},
			},
		},
	}
	m, cmd := enterRuns(t, newTestConfig(t, fb))
	m = finishRuns(t, m, cmd)
	view := m.View()
	for _, want := range []string{
		"002", "001",
		"采集1✓ 计划✓ 压测· 采集2✗ 报告✗", // 目录空 → ·
		"采集1✓ 计划✓ 压测✓ 采集2✓ 报告✓", // 目录非空 → ✓
		"2026-12-23 10:15",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("列表视图缺少 %q:\n%s", want, view)
		}
	}
	// 顺序按后端返回（002 在前，光标在首行）
	if strings.Index(view, "❯ 002") < 0 || strings.Index(view, "❯ 002") > strings.Index(view, "  001") {
		t.Fatalf("列表应按后端顺序展示:\n%s", view)
	}
}

func TestRunsListRefreshCallsAgain(t *testing.T) {
	fb := &fakeBackend{listRuns: []RunSummary{{Name: "001", Path: "/tmp/r/001"}}}
	m, cmd := enterRuns(t, newTestConfig(t, fb))
	m = finishRuns(t, m, cmd)
	if fb.listRunsCalls != 1 {
		t.Fatalf("首次 ListRuns 调用 = %d, want 1", fb.listRunsCalls)
	}
	out, refresh := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	m = out.(appModel)
	if refresh == nil {
		t.Fatal("r 应返回刷新命令")
	}
	m = finishRuns(t, m, refresh)
	if fb.listRunsCalls != 2 {
		t.Fatalf("刷新后 ListRuns 调用 = %d, want 2", fb.listRunsCalls)
	}
}

func TestRunsListEnterDetailEscPreservesCursor(t *testing.T) {
	fb := &fakeBackend{
		listRuns: []RunSummary{
			{Name: "002", Path: "/tmp/r/002"},
			{Name: "001", Path: "/tmp/r/001"},
		},
		loadRun: RunDetail{RunSummary: RunSummary{Name: "001", Path: "/tmp/r/001", Artifacts: nineArtifacts()}},
	}
	m, cmd := enterRuns(t, newTestConfig(t, fb))
	m = finishRuns(t, m, cmd)
	// 下移到 001
	m = appKey(t, m, tea.KeyDown)
	if m.runsPage.cursor != 1 {
		t.Fatalf("下移后 cursor=%d, want 1", m.runsPage.cursor)
	}
	m, detailCmd := enterRunDetail(t, m)
	if m.runDetailPage.runName != "001" {
		t.Fatalf("详情 runName=%q, want 001", m.runDetailPage.runName)
	}
	_ = detailCmd
	// Esc 回列表，cursor 保留在 1
	m = appKey(t, m, tea.KeyEsc)
	if m.screen != screenRuns || m.runsPage == nil || m.runDetailPage != nil {
		t.Fatalf("Esc 应回列表并清空详情: screen=%v", m.screen)
	}
	if m.runsPage.cursor != 1 {
		t.Fatalf("返回列表后 cursor=%d, want 1", m.runsPage.cursor)
	}
}

func TestRunDetailShowsStateAndArtifacts(t *testing.T) {
	st := &contract.DeliveryState{
		SchemaVersion: "1",
		MachineID:     "m1",
		Phases: map[contract.Phase]contract.PhaseRecord{
			contract.PhasePrecheck: {Status: contract.PhaseDone, Detail: "工具齐全"},
			contract.PhaseStress:   {Status: contract.PhaseDone, Detail: "压测完成", TaskID: "task-123"},
		},
	}
	fb := &fakeBackend{
		listRuns: []RunSummary{{Name: "002", Path: "/tmp/r/m1/002"}},
		loadRun: RunDetail{
			RunSummary:    RunSummary{Name: "002", Path: "/tmp/r/m1/002", Artifacts: nineArtifacts()},
			DeliveryState: st,
		},
	}
	m, cmd := enterRuns(t, newTestConfig(t, fb))
	m = finishRuns(t, m, cmd)
	m, detailCmd := enterRunDetail(t, m)
	m = finishRuns(t, m, detailCmd)
	view := m.View()
	for _, want := range []string{
		"历史日志 › 历史运行 › 002",
		"路径: /tmp/r/m1/002",
		"当前交付状态（机器级）",
		"状态文件为机器级共享，不是该 run 的独立状态",
		"Z1 环境预检 [已完成] · 工具齐全",
		"Z4 压测执行 [已完成] · 压测完成 · 任务 task-123",
		"环境预检无独立文件产物",
		"collect-1/report.json  存在",
		"stress-plan.json  存在",
		"stress  目录，2 个文件",
		"collect-2/report.json  缺失",
		"report.pdf  缺失",
		"raw  空",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("详情视图缺少 %q:\n%s", want, view)
		}
	}
}

func TestRunDetailNoState(t *testing.T) {
	fb := &fakeBackend{
		listRuns: []RunSummary{{Name: "002", Path: "/tmp/r/m1/002"}},
		loadRun: RunDetail{
			RunSummary: RunSummary{Name: "002", Path: "/tmp/r/m1/002", Artifacts: nineArtifacts()},
		},
	}
	m, cmd := enterRuns(t, newTestConfig(t, fb))
	m = finishRuns(t, m, cmd)
	m, detailCmd := enterRunDetail(t, m)
	m = finishRuns(t, m, detailCmd)
	view := m.View()
	if !strings.Contains(view, "尚无状态记录（显示为待执行）") {
		t.Fatalf("状态缺失应显示提示:\n%s", view)
	}
}

func TestRunDetailStateError(t *testing.T) {
	fb := &fakeBackend{
		listRuns: []RunSummary{{Name: "002", Path: "/tmp/r/m1/002"}},
		loadRun: RunDetail{
			RunSummary: RunSummary{Name: "002", Path: "/tmp/r/m1/002", Artifacts: nineArtifacts()},
			StateErr:   errors.New("交付状态文件损坏"),
		},
	}
	m, cmd := enterRuns(t, newTestConfig(t, fb))
	m = finishRuns(t, m, cmd)
	m, detailCmd := enterRunDetail(t, m)
	m = finishRuns(t, m, detailCmd)
	view := m.View()
	if !strings.Contains(view, "交付状态文件损坏") {
		t.Fatalf("状态读取错误应显示原始文本:\n%s", view)
	}
}

func TestRunDetailRefresh(t *testing.T) {
	fb := &fakeBackend{
		listRuns: []RunSummary{{Name: "002", Path: "/tmp/r/m1/002"}},
		loadRun:  RunDetail{RunSummary: RunSummary{Name: "002", Path: "/tmp/r/m1/002", Artifacts: nineArtifacts()}},
	}
	m, cmd := enterRuns(t, newTestConfig(t, fb))
	m = finishRuns(t, m, cmd)
	m, detailCmd := enterRunDetail(t, m)
	m = finishRuns(t, m, detailCmd)
	if fb.loadRunCalls != 1 {
		t.Fatalf("首次 LoadRun 调用 = %d, want 1", fb.loadRunCalls)
	}
	out, refresh := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	m = out.(appModel)
	if refresh == nil {
		t.Fatal("r 应返回刷新命令")
	}
	m = finishRuns(t, m, refresh)
	if fb.loadRunCalls != 2 {
		t.Fatalf("刷新后 LoadRun 调用 = %d, want 2", fb.loadRunCalls)
	}
	if len(fb.loadRunNames) != 2 || fb.loadRunNames[0] != "002" || fb.loadRunNames[1] != "002" {
		t.Fatalf("LoadRun 参数错误: %v", fb.loadRunNames)
	}
}

func TestRunDetailScroll(t *testing.T) {
	fb := &fakeBackend{
		listRuns: []RunSummary{{Name: "002", Path: "/tmp/r/m1/002"}},
		loadRun:  RunDetail{RunSummary: RunSummary{Name: "002", Path: "/tmp/r/m1/002", Artifacts: nineArtifacts()}},
	}
	m, cmd := enterRuns(t, newTestConfig(t, fb))
	m = finishRuns(t, m, cmd)
	m, detailCmd := enterRunDetail(t, m)
	m = finishRuns(t, m, detailCmd)
	// 窄窗口触发滚动
	m = appResize(t, m, 120, 8)
	view := m.View()
	if !strings.Contains(view, "共 ") {
		t.Fatalf("详情应显示滚动指示:\n%s", view)
	}
	for i := 0; i < 5; i++ {
		m = appKey(t, m, tea.KeyDown)
	}
	if m.runDetailPage.offset == 0 {
		t.Fatal("下滚后 offset 应变化")
	}
}

func TestRunDetailLeaveDropsLateResponse(t *testing.T) {
	fb := &fakeBackend{
		listRuns: []RunSummary{{Name: "002", Path: "/tmp/r/m1/002"}},
		loadRun:  RunDetail{RunSummary: RunSummary{Name: "002", Path: "/tmp/r/m1/002", Artifacts: nineArtifacts()}},
	}
	m, cmd := enterRuns(t, newTestConfig(t, fb))
	m = finishRuns(t, m, cmd)
	m, detailCmd := enterRunDetail(t, m)
	// 未运行 detailCmd 即 Esc 离开回列表
	m = appKey(t, m, tea.KeyEsc)
	if m.screen != screenRuns || m.runDetailPage != nil {
		t.Fatalf("Esc 应回列表并清空详情: screen=%v", m.screen)
	}
	// 迟到响应到达：不改变屏幕，不新建详情
	out, _ := m.Update(detailCmd())
	m = out.(appModel)
	if m.screen != screenRuns || m.runDetailPage != nil {
		t.Fatalf("迟到详情响应不应改变屏幕: screen=%v", m.screen)
	}
}

func TestRunsBrowseNoFileTreeChange(t *testing.T) {
	fb := &fakeBackend{
		listRuns: []RunSummary{{Name: "002", Path: "/tmp/r/m1/002"}},
		loadRun:  RunDetail{RunSummary: RunSummary{Name: "002", Path: "/tmp/r/m1/002", Artifacts: nineArtifacts()}},
	}
	cfg := newTestConfig(t, fb)
	beforePaths := snapshotTree(t, cfg.Root)
	beforeMtimes := snapshotMtimes(t, cfg.Root)
	m, cmd := enterRuns(t, cfg)
	m = finishRuns(t, m, cmd)
	m, detailCmd := enterRunDetail(t, m)
	m = finishRuns(t, m, detailCmd)
	// 刷新详情一次
	_, refresh := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	m = finishRuns(t, m, refresh)
	_ = m.View()
	afterPaths := snapshotTree(t, cfg.Root)
	afterMtimes := snapshotMtimes(t, cfg.Root)
	if !reflect.DeepEqual(beforePaths, afterPaths) {
		t.Fatalf("浏览历史运行不应改变文件树:\nbefore=%v\nafter=%v", beforePaths, afterPaths)
	}
	if !reflect.DeepEqual(beforeMtimes, afterMtimes) {
		t.Fatalf("浏览历史运行不应改变文件 mtime:\nbefore=%v\nafter=%v", beforeMtimes, afterMtimes)
	}
	if fb.listRunsCalls < 1 || fb.loadRunCalls < 1 {
		t.Fatalf("应调用只读后端: listRuns=%d loadRun=%d", fb.listRunsCalls, fb.loadRunCalls)
	}
}

func TestRunsListLoadingState(t *testing.T) {
	fb := &fakeBackend{}
	m, _ := enterRuns(t, newTestConfig(t, fb))
	if !m.runsPage.loading {
		t.Fatal("进入列表应立即处于 loading")
	}
	if !strings.Contains(m.View(), "状态: 加载中…") {
		t.Fatalf("列表 loading 状态应可见:\n%s", m.View())
	}
}

func TestRunDetailLoadingState(t *testing.T) {
	fb := &fakeBackend{
		listRuns: []RunSummary{{Name: "002", Path: "/tmp/r/m1/002"}},
	}
	m, cmd := enterRuns(t, newTestConfig(t, fb))
	m = finishRuns(t, m, cmd)
	m, _ = enterRunDetail(t, m)
	if !m.runDetailPage.loading {
		t.Fatal("进入详情应立即处于 loading")
	}
	if !strings.Contains(m.View(), "状态: 加载中…") {
		t.Fatalf("详情 loading 状态应可见:\n%s", m.View())
	}
}

func TestRunsListStaleTokenDropped(t *testing.T) {
	fb := &fakeBackend{
		listRuns: []RunSummary{{Name: "002", Path: "/tmp/r/m1/002"}},
	}
	m, cmdA := enterRuns(t, newTestConfig(t, fb))
	msgA := cmdA().(runsListMsg) // token 1
	out, _ := m.Update(msgA)
	m = out.(appModel)
	if m.runsPage.loading || len(m.runsPage.runs) != 1 {
		t.Fatalf("首次加载应就绪: loading=%v runs=%d", m.runsPage.loading, len(m.runsPage.runs))
	}
	// 刷新：token 递增，重新进入 loading
	out, cmdB := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	m = out.(appModel)
	if !m.runsPage.loading {
		t.Fatal("刷新后应重新进入 loading")
	}
	// 过期响应（token 1）在刷新后到达：应被丢弃，loading 保持
	out, _ = m.Update(msgA)
	m = out.(appModel)
	if !m.runsPage.loading {
		t.Fatal("过期响应不应结束 loading")
	}
	// 新响应（token 2）正常结束 loading
	msgB := cmdB().(runsListMsg)
	out, _ = m.Update(msgB)
	m = out.(appModel)
	if m.runsPage.loading {
		t.Fatal("新响应应正常结束 loading")
	}
}

func TestRunDetailStaleTokenDropped(t *testing.T) {
	fb := &fakeBackend{
		listRuns: []RunSummary{{Name: "002", Path: "/tmp/r/m1/002"}},
		loadRun:  RunDetail{RunSummary: RunSummary{Name: "002", Path: "/tmp/r/m1/002", Artifacts: nineArtifacts()}},
	}
	m, cmd := enterRuns(t, newTestConfig(t, fb))
	m = finishRuns(t, m, cmd)
	m, cmdA := enterRunDetail(t, m)
	msgA := cmdA().(runDetailMsg) // token 1
	out, _ := m.Update(msgA)
	m = out.(appModel)
	if m.runDetailPage.loading || m.runDetailPage.detail == nil {
		t.Fatalf("首次详情加载应就绪: loading=%v", m.runDetailPage.loading)
	}
	out, cmdB := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	m = out.(appModel)
	if !m.runDetailPage.loading {
		t.Fatal("刷新后应重新进入 loading")
	}
	out, _ = m.Update(msgA)
	m = out.(appModel)
	if !m.runDetailPage.loading {
		t.Fatal("过期详情响应不应结束 loading")
	}
	msgB := cmdB().(runDetailMsg)
	out, _ = m.Update(msgB)
	m = out.(appModel)
	if m.runDetailPage.loading {
		t.Fatal("新详情响应应正常结束 loading")
	}
}

func TestRunsListEscReturnsToHistory(t *testing.T) {
	fb := &fakeBackend{}
	m, cmd := enterRuns(t, newTestConfig(t, fb))
	m = finishRuns(t, m, cmd)
	m = appKey(t, m, tea.KeyEsc)
	if m.screen != screenHistory || m.historyMenu == nil || m.runsPage != nil {
		t.Fatalf("列表 Esc 应回历史菜单: screen=%v", m.screen)
	}
}

func TestTaskPlaceholderEscReturnsToHistory(t *testing.T) {
	m := openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	m = appRune(t, m, "l")
	m = appKey(t, m, tea.KeyDown) // cursor → 压测任务
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	if m.screen != screenTasks || m.taskList == nil {
		t.Fatalf("应进入任务列表占位: screen=%v", m.screen)
	}
	m = appKey(t, m, tea.KeyEsc)
	if m.screen != screenHistory || m.taskList != nil || m.historyMenu == nil {
		t.Fatalf("任务占位 Esc 应回历史菜单: screen=%v", m.screen)
	}
}

func TestRunDetailShowsAllArtifactsAndPhases(t *testing.T) {
	st := &contract.DeliveryState{
		SchemaVersion: "1",
		MachineID:     "m1",
		Phases: map[contract.Phase]contract.PhaseRecord{
			contract.PhasePrecheck:   {Status: contract.PhaseDone, Detail: "工具齐全"},
			contract.PhaseCollect:    {Status: contract.PhaseDone, Detail: "collect-1 完成"},
			contract.PhaseStressPrep: {Status: contract.PhaseSkipped, Detail: "无 GPU 跳过"},
			contract.PhaseStress:     {Status: contract.PhaseDone, Detail: "压测完成", TaskID: "task-123"},
			contract.PhaseReview:     {Status: contract.PhaseInProgress, Detail: "复核中"},
			contract.PhaseReport:     {Status: contract.PhasePending},
		},
	}
	fb := &fakeBackend{
		listRuns: []RunSummary{{Name: "002", Path: "/tmp/r/m1/002"}},
		loadRun: RunDetail{
			RunSummary:    RunSummary{Name: "002", Path: "/tmp/r/m1/002", Artifacts: nineArtifacts()},
			DeliveryState: st,
		},
	}
	m, cmd := enterRuns(t, newTestConfig(t, fb))
	m = finishRuns(t, m, cmd)
	m, detailCmd := enterRunDetail(t, m)
	m = finishRuns(t, m, detailCmd)
	view := m.View()
	// 全部 6 个分区 Z1–Z6
	for _, want := range []string{
		"Z1 环境预检 [已完成] · 工具齐全",
		"Z2 硬件采集 [已完成] · collect-1 完成",
		"Z3 压测准备 [已跳过] · 无 GPU 跳过",
		"Z4 压测执行 [已完成] · 压测完成 · 任务 task-123",
		"Z5 复核确认 [进行中] · 复核中",
		"Z6 生成报告 [待开始]",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("详情缺少分区行 %q:\n%s", want, view)
		}
	}
	// 全部 9 个产物（含 config-sheet.json / evidence-package.json / evidence-package.tar.gz）
	for _, want := range []string{
		"collect-1/report.json  存在",
		"stress-plan.json  存在",
		"stress  目录，2 个文件",
		"collect-2/report.json  缺失",
		"report.pdf  缺失",
		"config-sheet.json  存在",
		"evidence-package.json  存在",
		"evidence-package.tar.gz  缺失",
		"raw  空",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("详情缺少产物行 %q:\n%s", want, view)
		}
	}
}

// snapshotMtimes 递归记录 root 下每个条目的相对路径与修改时间，用于断言只读。
func snapshotMtimes(t *testing.T, root string) map[string]string {
	t.Helper()
	snap := map[string]string{}
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return rerr
		}
		snap[rel] = info.ModTime().Format(time.RFC3339Nano)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return snap
}
