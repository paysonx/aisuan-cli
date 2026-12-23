package tui

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/contract"
)

// enterTaskList 从主菜单进入历史日志二级菜单再进入压测任务列表，返回列表模型与加载命令。
func enterTaskList(t *testing.T, cfg Config) (appModel, tea.Cmd) {
	t.Helper()
	m := appResize(t, NewApp(cfg), 120, 40)
	m = appRune(t, m, "l")
	if m.screen != screenHistory || m.historyMenu == nil {
		t.Fatalf("l 应进入历史日志菜单: screen=%v", m.screen)
	}
	m = appKey(t, m, tea.KeyDown) // cursor → 压测任务
	out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	if m.screen != screenTasks || m.taskList == nil {
		t.Fatalf("Enter 应进入压测任务列表: screen=%v", m.screen)
	}
	if cmd == nil {
		t.Fatal("进入列表应返回加载命令")
	}
	return m, cmd
}

// finishTaskList 运行加载命令并把结果投递回列表模型。
func finishTaskList(t *testing.T, m appModel, cmd tea.Cmd) appModel {
	t.Helper()
	out, _ := m.Update(cmd())
	return out.(appModel)
}

func twoTaskSummaries() []TaskSummary {
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	end := time.Date(2026, 1, 2, 3, 5, 5, 0, time.UTC)
	return []TaskSummary{
		{ID: "task-bbb", Type: "stress", Status: contract.TaskCompleted, StartedAt: start, FinishedAt: &end},
		{ID: "task-aaa", Type: "gpuburn", Status: contract.TaskRunning, StartedAt: start},
	}
}

func TestTaskListEmptyStateNoWrite(t *testing.T) {
	fb := &fakeBackend{}
	cfg := newTestConfig(t, fb)
	beforePaths := snapshotTree(t, cfg.Root)
	m, cmd := enterTaskList(t, cfg)
	m = finishTaskList(t, m, cmd)
	view := m.View()
	if !strings.Contains(view, "尚无压测任务") {
		t.Fatalf("空列表应显示空态提示:\n%s", view)
	}
	if fb.listTasksCalls != 1 {
		t.Fatalf("ListTasks 调用次数 = %d, want 1", fb.listTasksCalls)
	}
	if fb.cancelTaskCalls != 0 || fb.cancelCalls != 0 || fb.saveCalls != 0 || fb.startToolCalls != 0 {
		t.Fatalf("任务列表不应调用写型后端方法: cancelTask=%d cancel=%d save=%d startTool=%d",
			fb.cancelTaskCalls, fb.cancelCalls, fb.saveCalls, fb.startToolCalls)
	}
	afterPaths := snapshotTree(t, cfg.Root)
	if !reflect.DeepEqual(beforePaths, afterPaths) {
		t.Fatalf("空列表浏览不应改变文件树:\nbefore=%v\nafter=%v", beforePaths, afterPaths)
	}
}

func TestTaskListLoadErrorShowsRawAndRetry(t *testing.T) {
	fb := &fakeBackend{listTasksErr: errors.New("读取任务目录 /var/lib/aisuan/task 失败: permission denied")}
	m, cmd := enterTaskList(t, newTestConfig(t, fb))
	m = finishTaskList(t, m, cmd)
	view := m.View()
	if !strings.Contains(view, "读取任务目录 /var/lib/aisuan/task 失败: permission denied") {
		t.Fatalf("列表错误应显示原始文本:\n%s", view)
	}
	out, retry := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	m = out.(appModel)
	if retry == nil {
		t.Fatal("r 应返回重试命令")
	}
	m = finishTaskList(t, m, retry)
	if fb.listTasksCalls != 2 {
		t.Fatalf("r 重试后 ListTasks 调用次数 = %d, want 2", fb.listTasksCalls)
	}
}

func TestTaskListShowsFieldsAndOrder(t *testing.T) {
	fb := &fakeBackend{listTasks: twoTaskSummaries()}
	m, cmd := enterTaskList(t, newTestConfig(t, fb))
	m = finishTaskList(t, m, cmd)
	view := m.View()
	for _, want := range []string{
		"task-bbb", "task-aaa",
		"压测计划 (stress)",
		"GPU Burn 压力测试 (gpuburn)",
		"已完成", "运行中",
		"2026-01-02T03:04:05Z",
		"2026-01-02T03:05:05Z",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("列表视图缺少 %q:\n%s", want, view)
		}
	}
	// 顺序按后端返回（task-bbb 在前，光标在首行）。
	if strings.Index(view, "❯ task-bbb") < 0 || strings.Index(view, "❯ task-bbb") > strings.Index(view, "  task-aaa") {
		t.Fatalf("列表应按后端顺序展示:\n%s", view)
	}
	// 运行中任务无结束时间：不应出现多余占位或伪造时间。
	if strings.Contains(view, "task-aaa  GPU Burn 压力测试 (gpuburn)  运行中  2026-01-02T03:04:05Z  ") {
		t.Fatalf("运行中任务不应显示结束时间:\n%s", view)
	}
}

func TestTaskListRunningShowsStatusAndNoEndTime(t *testing.T) {
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	fb := &fakeBackend{
		listTasks: []TaskSummary{{ID: "task-run", Type: "dcgm", Status: contract.TaskRunning, StartedAt: start}},
	}
	m, cmd := enterTaskList(t, newTestConfig(t, fb))
	m = finishTaskList(t, m, cmd)
	view := m.View()
	if !strings.Contains(view, "运行中") || !strings.Contains(view, "DCGM 诊断 (dcgm)") {
		t.Fatalf("运行中任务应显示状态与工具名:\n%s", view)
	}
}

func TestTaskListEnterLogPageEscPreservesCursor(t *testing.T) {
	fb := &fakeBackend{listTasks: twoTaskSummaries()}
	m, cmd := enterTaskList(t, newTestConfig(t, fb))
	m = finishTaskList(t, m, cmd)
	m = appKey(t, m, tea.KeyDown)
	if m.taskList.cursor != 1 {
		t.Fatalf("下移后 cursor=%d, want 1", m.taskList.cursor)
	}
	out, loadCmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	if m.screen != screenTaskLog || m.taskLog == nil {
		t.Fatalf("Enter 应进入任务日志页: screen=%v", m.screen)
	}
	if m.taskLog.taskID != "task-aaa" || m.taskLog.origin != screenTasks {
		t.Fatalf("日志页应传正确 ID/origin: id=%q origin=%v", m.taskLog.taskID, m.taskLog.origin)
	}
	if loadCmd == nil {
		t.Fatal("进入日志页应返回加载命令")
	}
	// Esc 回列表，cursor 保留在 1。
	m = appKey(t, m, tea.KeyEsc)
	if m.screen != screenTasks || m.taskList == nil || m.taskLog != nil {
		t.Fatalf("Esc 应回任务列表并清空日志页: screen=%v", m.screen)
	}
	if m.taskList.cursor != 1 {
		t.Fatalf("返回列表后 cursor=%d, want 1", m.taskList.cursor)
	}
}

func TestTaskListEnterEmptyOrLoadingDoesNotNavigate(t *testing.T) {
	// 空列表 Enter 不进入日志页。
	fb := &fakeBackend{}
	m, cmd := enterTaskList(t, newTestConfig(t, fb))
	m = finishTaskList(t, m, cmd)
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	if m.screen != screenTasks || m.taskLog != nil {
		t.Fatalf("空列表 Enter 不应进入日志页: screen=%v", m.screen)
	}

	// loading 中 Enter 不进入日志页。
	fb2 := &fakeBackend{listTasks: twoTaskSummaries()}
	m2, _ := enterTaskList(t, newTestConfig(t, fb2))
	out, _ = m2.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m2 = out.(appModel)
	if m2.screen != screenTasks || m2.taskLog != nil {
		t.Fatalf("loading 中 Enter 不应进入日志页: screen=%v", m2.screen)
	}
}

func TestTaskListRefreshClampsCursor(t *testing.T) {
	fb := &fakeBackend{
		listTasks: []TaskSummary{
			{ID: "t1", Type: "stress", Status: contract.TaskCompleted},
			{ID: "t2", Type: "stress", Status: contract.TaskCompleted},
			{ID: "t3", Type: "stress", Status: contract.TaskCompleted},
		},
	}
	m, cmd := enterTaskList(t, newTestConfig(t, fb))
	m = finishTaskList(t, m, cmd)
	m = appKey(t, m, tea.KeyDown)
	m = appKey(t, m, tea.KeyDown)
	if m.taskList.cursor != 2 {
		t.Fatalf("下移后 cursor=%d, want 2", m.taskList.cursor)
	}
	// 后台变为单任务，刷新后 cursor 夹到 0。
	fb.listTasks = []TaskSummary{{ID: "t1", Type: "stress", Status: contract.TaskCompleted}}
	out, refresh := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	m = out.(appModel)
	if refresh == nil {
		t.Fatal("r 应返回刷新命令")
	}
	m = finishTaskList(t, m, refresh)
	if m.taskList.cursor != 0 || len(m.taskList.tasks) != 1 {
		t.Fatalf("刷新后 cursor=%d len=%d, want 0/1", m.taskList.cursor, len(m.taskList.tasks))
	}
}

func TestTaskListStaleResponseDropped(t *testing.T) {
	fb := &fakeBackend{listTasks: twoTaskSummaries()}
	m, cmdA := enterTaskList(t, newTestConfig(t, fb))
	msgA := cmdA().(taskListMsg)
	out, _ := m.Update(msgA)
	m = out.(appModel)
	if m.taskList.loading || len(m.taskList.tasks) != 2 {
		t.Fatalf("首次加载应就绪: loading=%v tasks=%d", m.taskList.loading, len(m.taskList.tasks))
	}
	out, cmdB := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	m = out.(appModel)
	if !m.taskList.loading {
		t.Fatal("刷新后应重新进入 loading")
	}
	out, _ = m.Update(msgA)
	m = out.(appModel)
	if !m.taskList.loading {
		t.Fatal("过期响应不应结束 loading")
	}
	msgB := cmdB().(taskListMsg)
	out, _ = m.Update(msgB)
	m = out.(appModel)
	if m.taskList.loading {
		t.Fatal("新响应应正常结束 loading")
	}
}

func TestTaskListLeaveDropsLateResponse(t *testing.T) {
	fb := &fakeBackend{listTasks: twoTaskSummaries()}
	m, cmd := enterTaskList(t, newTestConfig(t, fb))
	// 未运行 cmd 即 Esc 离开回历史菜单。
	m = appKey(t, m, tea.KeyEsc)
	if m.screen != screenHistory || m.taskList != nil {
		t.Fatalf("Esc 应回历史菜单并清空列表: screen=%v", m.screen)
	}
	out, _ := m.Update(cmd())
	m = out.(appModel)
	if m.screen != screenHistory || m.taskList != nil {
		t.Fatalf("迟到响应不应改变屏幕: screen=%v", m.screen)
	}
}

func TestTaskListBrowseNoFileTreeChange(t *testing.T) {
	fb := &fakeBackend{listTasks: twoTaskSummaries()}
	cfg := newTestConfig(t, fb)
	beforePaths := snapshotTree(t, cfg.Root)
	beforeMtimes := snapshotMtimes(t, cfg.Root)
	m, cmd := enterTaskList(t, cfg)
	m = finishTaskList(t, m, cmd)
	// 刷新一次。
	_, refresh := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	m = finishTaskList(t, m, refresh)
	_ = m.View()
	afterPaths := snapshotTree(t, cfg.Root)
	afterMtimes := snapshotMtimes(t, cfg.Root)
	if !reflect.DeepEqual(beforePaths, afterPaths) {
		t.Fatalf("浏览任务列表不应改变文件树:\nbefore=%v\nafter=%v", beforePaths, afterPaths)
	}
	if !reflect.DeepEqual(beforeMtimes, afterMtimes) {
		t.Fatalf("浏览任务列表不应改变文件 mtime:\nbefore=%v\nafter=%v", beforeMtimes, afterMtimes)
	}
	if fb.listTasksCalls < 2 {
		t.Fatalf("应调用只读 ListTasks 至少 2 次, got %d", fb.listTasksCalls)
	}
	if fb.cancelTaskCalls != 0 {
		t.Fatalf("任务列表不应调用 CancelTask, got %d", fb.cancelTaskCalls)
	}
}

func TestTaskListLoadingState(t *testing.T) {
	fb := &fakeBackend{}
	m, _ := enterTaskList(t, newTestConfig(t, fb))
	if !m.taskList.loading {
		t.Fatal("进入列表应立即处于 loading")
	}
	if !strings.Contains(m.View(), "状态: 加载中…") {
		t.Fatalf("列表 loading 状态应可见:\n%s", m.View())
	}
}
