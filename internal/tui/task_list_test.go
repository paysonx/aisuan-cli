package tui

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/contract"
	"aisuan/internal/task"
)

// enterTaskList 从主菜单进入历史日志二级菜单再进入压测任务列表，返回列表模型与加载命令。
func enterTaskList(t *testing.T, cfg Config) (appModel, tea.Cmd) {
	t.Helper()
	m := openMainMenu(t, appResize(t, NewApp(cfg), 120, 40))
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

// lineContaining 返回包含子串的第一行（含 ANSI 转义），无匹配返回空串。
func lineContaining(s, sub string) string {
	for _, ln := range strings.Split(s, "\n") {
		if strings.Contains(ln, sub) {
			return ln
		}
	}
	return ""
}

// readTaskFile 读取任务状态文件全文（测试失败时直接 fatal）。
func readTaskFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s: %v", path, err)
	}
	return string(b)
}

// mtimeOf 返回文件修改时间（测试失败时直接 fatal）。
func mtimeOf(t *testing.T, path string) time.Time {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	return fi.ModTime()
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
	// 运行中任务无结束时间：该行以开始时间结尾，且不含结束时间。
	runningRow := lineContaining(view, "task-aaa")
	if !strings.HasSuffix(strings.TrimSpace(runningRow), "2026-01-02T03:04:05Z") {
		t.Fatalf("运行中任务行应以开始时间结尾（无结束时间）: %q", runningRow)
	}
	if strings.Contains(runningRow, "2026-01-02T03:05:05Z") {
		t.Fatalf("运行中任务行不应出现结束时间: %q", runningRow)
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
	// 无 FinishedAt：该行以开始时间结尾，不得追加任何结束时间文本。
	row := lineContaining(view, "task-run")
	if !strings.HasSuffix(strings.TrimSpace(row), start.Format(time.RFC3339)) {
		t.Fatalf("运行中任务行应以开始时间结尾（无结束时间）: %q", row)
	}
	// 行内只允许一个时间戳（开始时间），结束时间不应出现。
	if strings.Count(row, "2026-") != 1 {
		t.Fatalf("运行中任务行应只有一个时间戳: %q", row)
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

// —— 真实 task store + default backend 的 TUI 级测试 ——

// realTaskListCfg 返回用真实默认后端（task.NewStore(root).ListReadOnly）驱动的配置。
func realTaskListCfg(root string) Config {
	return Config{Root: root, MachineID: "m1", RunID: "run-1"}
}

func TestTaskListRealBackendShowsOrderAndFields(t *testing.T) {
	root := t.TempDir()
	st := task.NewStore(root)
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	end := time.Date(2026, 1, 2, 3, 5, 5, 0, time.UTC)
	older := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	idCompleted := "task-00000000-0000-4000-8000-000000000001"
	idRunning := "task-00000000-0000-4000-8000-000000000002"
	if err := st.Save(&task.Task{ID: idCompleted, Type: "stress", Status: contract.TaskCompleted, StartedAt: start, FinishedAt: &end, Params: task.Params{}, Summary: map[string]any{}}); err != nil {
		t.Fatal(err)
	}
	if err := st.Save(&task.Task{ID: idRunning, Type: "gpuburn", Status: contract.TaskRunning, StartedAt: older, Params: task.Params{}, Summary: map[string]any{}}); err != nil {
		t.Fatal(err)
	}

	m, cmd := enterTaskList(t, realTaskListCfg(root))
	m = finishTaskList(t, m, cmd)
	view := m.View()

	// 后端排序 StartedAt 倒序：completed(start) 在前，running(older) 在后。
	if strings.Index(view, idCompleted) < 0 || strings.Index(view, idRunning) < 0 {
		t.Fatalf("列表应显示真实任务:\n%s", view)
	}
	if strings.Index(view, idCompleted) > strings.Index(view, idRunning) {
		t.Fatalf("应按 StartedAt 倒序展示:\n%s", view)
	}
	for _, want := range []string{"压测计划 (stress)", "GPU Burn 压力测试 (gpuburn)", "已完成", "运行中"} {
		if !strings.Contains(view, want) {
			t.Fatalf("列表缺少 %q:\n%s", want, view)
		}
	}
	// 已完成任务显示结束时间；运行中任务行以开始时间结尾、无结束时间。
	completedRow := lineContaining(view, idCompleted)
	if !strings.Contains(completedRow, end.Format(time.RFC3339)) {
		t.Fatalf("已完成任务应显示结束时间: %q", completedRow)
	}
	runningRow := lineContaining(view, idRunning)
	if !strings.HasSuffix(strings.TrimSpace(runningRow), older.Format(time.RFC3339)) {
		t.Fatalf("运行中任务行应以开始时间结尾（无结束时间）: %q", runningRow)
	}
}

func TestTaskListRealBackendBadJSONShowsPathAndRetry(t *testing.T) {
	root := t.TempDir()
	st := task.NewStore(root)
	id := "task-00000000-0000-4000-8000-000000000003"
	if err := st.Save(&task.Task{ID: id, Type: "stress", Status: contract.TaskCompleted, StartedAt: time.Now(), Params: task.Params{}, Summary: map[string]any{}}); err != nil {
		t.Fatal(err)
	}
	// 破坏 JSON：损坏内容 + 保留合法 task-*.json 文件名。
	if err := os.WriteFile(st.TaskPath(id), []byte("{bad json"), 0o644); err != nil {
		t.Fatal(err)
	}

	m, cmd := enterTaskList(t, realTaskListCfg(root))
	m = finishTaskList(t, m, cmd)
	wantPath := st.TaskPath(id)
	if !strings.Contains(m.View(), wantPath) {
		t.Fatalf("损坏 JSON 错误应包含文件路径 %s:\n%s", wantPath, m.View())
	}
	// r 重试仍显示含路径的错误。
	out, retry := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	m = out.(appModel)
	if retry == nil {
		t.Fatal("r 应返回重试命令")
	}
	m = finishTaskList(t, m, retry)
	if !strings.Contains(m.View(), wantPath) {
		t.Fatalf("重试后仍应显示含路径的错误:\n%s", m.View())
	}
}

func TestTaskListRealBackendRefreshDoesNotRewriteRunning(t *testing.T) {
	root := t.TempDir()
	st := task.NewStore(root)
	id := "task-00000000-0000-4000-8000-000000000004"
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := st.Save(&task.Task{ID: id, Type: "stress", Status: contract.TaskRunning, StartedAt: start, Params: task.Params{}, Summary: map[string]any{}}); err != nil {
		t.Fatal(err)
	}

	m, cmd := enterTaskList(t, realTaskListCfg(root))
	m = finishTaskList(t, m, cmd)
	if !strings.Contains(m.View(), "运行中") {
		t.Fatalf("初始应显示运行中:\n%s", m.View())
	}

	// 模拟外部进程推进 running 任务：直接改写磁盘 JSON 的 status 字段。
	path := st.TaskPath(id)
	data := readTaskFile(t, path)
	modified := strings.Replace(data, `"status": "running"`, `"status": "completed"`, 1)
	if modified == data {
		t.Fatalf("未找到 running 状态字段，无法模拟外部改写:\n%s", data)
	}
	if err := os.WriteFile(path, []byte(modified), 0o644); err != nil {
		t.Fatal(err)
	}
	beforeBytes := readTaskFile(t, path)
	beforeMtime := mtimeOf(t, path)

	out, refresh := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	m = out.(appModel)
	if refresh == nil {
		t.Fatal("r 应返回刷新命令")
	}
	m = finishTaskList(t, m, refresh)

	if !strings.Contains(m.View(), "已完成") {
		t.Fatalf("刷新应显示外部修改后的状态:\n%s", m.View())
	}
	// 刷新必须只读：running 任务状态文件字节与 mtime 均不得改变。
	if readTaskFile(t, path) != beforeBytes {
		t.Fatalf("刷新不应改写任务状态文件:\nbefore=%s\nafter=%s", beforeBytes, readTaskFile(t, path))
	}
	if afterMtime := mtimeOf(t, path); !beforeMtime.Equal(afterMtime) {
		t.Fatalf("刷新不应改变任务状态文件 mtime: before=%v after=%v", beforeMtime, afterMtime)
	}
}

// TestTaskListFallbackReloadOnEscReconstruction 覆盖 Esc 返回时 taskList 已被清空的
// 防御分支：重建列表必须返回加载命令，避免误渲染「尚无压测任务」的空态。
func TestTaskListFallbackReloadOnEscReconstruction(t *testing.T) {
	fb := &fakeBackend{listTasks: twoTaskSummaries()}
	m := appResize(t, NewApp(newTestConfig(t, fb)), 120, 40)
	m.screen = screenTaskLog
	m.taskLog = &taskLogPage{origin: screenTasks}
	m.taskList = nil

	out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = out.(appModel)
	if m.screen != screenTasks || m.taskList == nil || m.taskLog != nil {
		t.Fatalf("Esc 应回任务列表并清空日志页: screen=%v", m.screen)
	}
	if cmd == nil {
		t.Fatal("重建列表应返回加载命令（避免误渲染空态）")
	}
	m = finishTaskList(t, m, cmd)
	if !strings.Contains(m.View(), "task-bbb") {
		t.Fatalf("重建后应加载并显示任务:\n%s", m.View())
	}
}
