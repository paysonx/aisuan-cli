package tui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/contract"
)

func tp(t time.Time) *time.Time { return &t }
func ip(n int) *int             { return &n }

func taskLogUpdate(t *testing.T, p *taskLogPage, msg tea.Msg) (*taskLogPage, tea.Cmd) {
	t.Helper()
	return p.Update(msg)
}

// loadTaskLog 构造页面、发起首次读取并处理结果，返回已加载页面。
func loadTaskLog(t *testing.T, fb *fakeBackend, taskID string) *taskLogPage {
	t.Helper()
	p := newTaskLogPage(fb, taskID, screenTools, time.Millisecond)
	cmd := p.load()
	if cmd == nil {
		t.Fatal("load 应返回命令")
	}
	msg := cmd()
	lm, ok := msg.(taskLogMsg)
	if !ok {
		t.Fatalf("load 命令应返回 taskLogMsg，got %T", msg)
	}
	np, _ := taskLogUpdate(t, p, lm)
	return np
}

func TestTaskLogTitleFormats(t *testing.T) {
	if got := taskLogTitle(screenTools, "GPU Burn 压力测试", "task-abc"); got != "测试工具 › GPU Burn 压力测试 · 任务 task-abc" {
		t.Fatalf("工具源标题 = %q", got)
	}
	if got := taskLogTitle(screenTasks, "", "task-abc"); got != "历史日志 › 压测任务 › task-abc" {
		t.Fatalf("任务列表源标题 = %q", got)
	}
}

func TestTaskLogRenderSummaryAndParams(t *testing.T) {
	fb := &fakeBackend{
		loadTask: TaskSummary{
			ID:          "task-abc",
			Type:        "gpuburn",
			Tool:        "/opt/aisuan/tools/gpu-burn/gpu_burn",
			ToolVersion: "1.2.3",
			Status:      contract.TaskCompleted,
			StartedAt:   time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
			FinishedAt:  tp(time.Date(2026, 1, 2, 3, 5, 5, 0, time.UTC)),
			ExitCode:    ip(0),
			Params: map[string]any{
				"gpu_ids":      []int{0, 1},
				"timeout_min":  30,
				"duration_sec": 60,
				"doubles":      true,
				"tensor_cores": false,
				"level":        3,
				"custom":       "x",
			},
			LogPath:      "/var/lib/aisuan/evidence/task-abc/run.log",
			EvidencePath: "/var/lib/aisuan/evidence/task-abc",
		},
		taskLog: "line1\nline2\nline3",
	}
	p := newTaskLogPage(fb, "task-abc", screenTools, time.Second)
	p.title = "测试工具 › GPU Burn 压力测试 · 任务 task-abc"
	cmd := p.load()
	loadingView := p.View(100, 30)
	if !strings.Contains(loadingView, "加载中") {
		t.Fatalf("加载态应显示 loading:\n%s", loadingView)
	}
	if !strings.Contains(loadingView, "日志加载中…") {
		t.Fatalf("首次加载完成前日志正文应显示加载占位:\n%s", loadingView)
	}
	if strings.Contains(loadingView, "日志尚未生成/为空") {
		t.Fatalf("首次加载完成前不应显示空日志占位:\n%s", loadingView)
	}
	lm := cmd().(taskLogMsg)
	np, _ := taskLogUpdate(t, p, lm)
	view := np.View(100, 30)
	for _, want := range []string{
		"任务 ID: task-abc",
		"类型: GPU Burn 压力测试 (gpuburn)",
		"状态: 已完成",
		"开始时间: 2026-01-02T03:04:05Z",
		"结束时间: 2026-01-02T03:05:05Z",
		"退出码: 0",
		"gpu_ids=[0,1]",
		"timeout_min=30",
		"duration_sec=60",
		"doubles=true",
		"tensor_cores=false",
		"level=3",
		"custom=x",
		"工具: /opt/aisuan/tools/gpu-burn/gpu_burn",
		"版本: 1.2.3",
		"日志路径: /var/lib/aisuan/evidence/task-abc/run.log",
		"证据路径: /var/lib/aisuan/evidence/task-abc",
		"line1",
		"line3",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("视图缺少 %q:\n%s", want, view)
		}
	}
}

func TestTaskLogMissingFieldsAndEmptyLog(t *testing.T) {
	fb := &fakeBackend{
		loadTask: TaskSummary{ID: "task", Type: "dcgm", Status: contract.TaskRunning},
		taskLog:  "",
	}
	p := loadTaskLog(t, fb, "task")
	view := p.View(100, 30)
	for _, want := range []string{
		"状态: 运行中",
		"开始时间: -",
		"结束时间: -",
		"退出码: -",
		"参数: -",
		"日志尚未生成/为空",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("视图缺少 %q:\n%s", want, view)
		}
	}
	for _, absent := range []string{"工具:", "版本:", "日志路径:", "证据路径:", "错误:"} {
		if strings.Contains(view, absent) {
			t.Fatalf("空字段不应显示 %q:\n%s", absent, view)
		}
	}
}

func TestTaskLogSummaryErrorShowsRawAndKeepsR(t *testing.T) {
	fb := &fakeBackend{loadTaskErr: errors.New("加载任务 task-x 失败: not found")}
	p := loadTaskLog(t, fb, "task-x")
	view := p.View(100, 30)
	if !strings.Contains(view, "读取失败") || !strings.Contains(view, "not found") {
		t.Fatalf("摘要读取失败应显示原始错误:\n%s", view)
	}
	// r 仍可手动刷新（返回新的 load 命令）
	np, cmd := taskLogUpdate(t, p, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	if cmd == nil {
		t.Fatal("读取失败后 r 应仍可刷新")
	}
	_ = np
}

func TestTaskLogReadErrorShowsRaw(t *testing.T) {
	fb := &fakeBackend{
		loadTask:   TaskSummary{ID: "task", Type: "dcgm", Status: contract.TaskRunning},
		taskLogErr: errors.New("读取任务日志 /x/run.log 失败: permission denied"),
	}
	p := loadTaskLog(t, fb, "task")
	view := p.View(100, 30)
	if !strings.Contains(view, "permission denied") {
		t.Fatalf("日志读取失败应显示原始错误:\n%s", view)
	}
}

func TestTaskLogPollingStopsAtTerminal(t *testing.T) {
	fb := &fakeBackend{
		loadTask: TaskSummary{ID: "task", Type: "gpuburn", Status: contract.TaskRunning},
		taskLog:  "a\nb",
	}
	p := loadTaskLog(t, fb, "task")
	if p.summary == nil || p.summary.Status != contract.TaskRunning {
		t.Fatal("运行中任务应已加载")
	}
	if fb.loadTaskCalls != 1 || fb.readLogCalls != 1 {
		t.Fatalf("首次读取应各调用 1 次: load=%d log=%d", fb.loadTaskCalls, fb.readLogCalls)
	}

	// 第一次 tick 触发重读，仍是 running 继续调度。
	np, cmd := taskLogUpdate(t, p, taskLogTickMsg{page: p, tickSeq: p.tickSeq})
	if cmd == nil {
		t.Fatal("running tick 应返回读取命令")
	}
	np, _ = taskLogUpdate(t, np, cmd().(taskLogMsg))
	if fb.loadTaskCalls != 2 {
		t.Fatalf("tick 应触发重读，load=%d", fb.loadTaskCalls)
	}

	// 切到终态，下一次 tick 不再产生读取。
	fb.loadTask.Status = contract.TaskCompleted
	np, cmd = taskLogUpdate(t, np, taskLogTickMsg{page: np, tickSeq: np.tickSeq})
	if cmd == nil {
		t.Fatal("仍认为 running 时应返回命令（切终态发生在 tick 之后）")
	}
	np, resultCmd := taskLogUpdate(t, np, cmd().(taskLogMsg))
	if resultCmd != nil {
		t.Fatal("终态读取结果不应再调度轮询")
	}
	if np.summary == nil || np.summary.Status != contract.TaskCompleted {
		t.Fatal("应读到终态")
	}
	// 终态后 tick 不再重读。
	_, cmd = taskLogUpdate(t, np, taskLogTickMsg{page: np, tickSeq: np.tickSeq})
	if cmd != nil {
		t.Fatal("终态后 tick 不应再重读")
	}
	if fb.loadTaskCalls != 3 {
		t.Fatalf("终态 tick 不应重读，load=%d", fb.loadTaskCalls)
	}
}

func TestTaskLogStaleTickDropped(t *testing.T) {
	fb := &fakeBackend{
		loadTask: TaskSummary{ID: "task", Type: "gpuburn", Status: contract.TaskRunning},
		taskLog:  "a",
	}
	p := loadTaskLog(t, fb, "task")
	before := fb.loadTaskCalls
	// 过期 tickSeq 应被忽略。
	_, cmd := taskLogUpdate(t, p, taskLogTickMsg{page: p, tickSeq: p.tickSeq + 100})
	if cmd != nil {
		t.Fatal("过期 tick 不应返回命令")
	}
	// 离开页面（不同 page 指针）应被忽略。
	other := newTaskLogPage(fb, "task", screenTools, time.Millisecond)
	_, cmd = taskLogUpdate(t, p, taskLogTickMsg{page: other, tickSeq: p.tickSeq})
	if cmd != nil {
		t.Fatal("其它页面 tick 不应返回命令")
	}
	if fb.loadTaskCalls != before {
		t.Fatalf("丢弃的 tick 不应重读: before=%d after=%d", before, fb.loadTaskCalls)
	}
}

func TestTaskLogScrollFollow(t *testing.T) {
	var sb strings.Builder
	for i := 0; i < 60; i++ {
		fmt.Fprintf(&sb, "line%03d\n", i)
	}
	fb := &fakeBackend{
		loadTask: TaskSummary{ID: "task", Type: "gpuburn", Status: contract.TaskRunning},
		taskLog:  sb.String(),
	}
	p := loadTaskLog(t, fb, "task")
	if !p.follow {
		t.Fatal("默认应 follow 末尾")
	}

	// 初始在底：最后一行可见，第一行滚出窗口。
	view := p.View(80, 40)
	if !p.follow {
		t.Fatal("渲染后仍应 follow")
	}
	if !strings.Contains(view, "line059") {
		t.Fatalf("初始应在底部显示末行:\n%s", view)
	}
	if strings.Contains(view, "line000") {
		t.Fatalf("长日志初始不应显示首行:\n%s", view)
	}

	// 上滚后停止 follow，新数据不改变 offset。
	np, _ := taskLogUpdate(t, p, tea.KeyMsg{Type: tea.KeyUp})
	if np.follow {
		t.Fatal("上滚应停止 follow")
	}
	np.View(80, 40)
	offBefore := np.offset
	if offBefore == 0 {
		t.Fatal("长日志上滚前 offset 不应为 0")
	}
	fb.taskLog = sb.String() + "line060\nline061\n"
	np, _ = taskLogUpdate(t, np, np.load())
	np.View(80, 40)
	if np.offset != offBefore {
		t.Fatalf("上滚后新数据不应改变 offset: %d -> %d", offBefore, np.offset)
	}
	if np.follow {
		t.Fatal("上滚后新数据不应恢复 follow")
	}

	// 滚到底恢复 follow。
	for i := 0; i < 200; i++ {
		np, _ = taskLogUpdate(t, np, tea.KeyMsg{Type: tea.KeyDown})
	}
	np.View(80, 40)
	if !np.follow {
		t.Fatal("滚到底应恢复 follow")
	}

	// PgUp/PgDn 调整视口。
	np, _ = taskLogUpdate(t, np, tea.KeyMsg{Type: tea.KeyPgUp})
	np.View(80, 40)
	upOff := np.offset
	if np.follow {
		t.Fatal("PgUp 应停止 follow")
	}
	np, _ = taskLogUpdate(t, np, tea.KeyMsg{Type: tea.KeyPgDown})
	np.View(80, 40)
	if np.offset <= upOff {
		t.Fatalf("PgDn 应增大 offset: up=%d after=%d", upOff, np.offset)
	}

	// 窗口 resize 后仍正确（follow 态重算裁剪）。
	np2 := p // 重新回到 follow=true 的初始态
	np2.follow = true
	np2.View(40, 20)
	if !np2.follow {
		t.Fatal("resize 后 follow 态应保持在底")
	}
}

func TestTaskLogCancelFlow(t *testing.T) {
	// 非 running：c 不打开确认，不调用取消。
	fb1 := &fakeBackend{loadTask: TaskSummary{ID: "task", Type: "gpuburn", Status: contract.TaskCompleted}}
	p1 := loadTaskLog(t, fb1, "task")
	np1, _ := taskLogUpdate(t, p1, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	if np1.confirming {
		t.Fatal("非 running 的 c 不应打开确认")
	}
	if fb1.cancelTaskCalls != 0 {
		t.Fatal("非 running 不应调用取消")
	}

	// running：c 显示确认；n/Enter 不调用；y 仅调用一次且 busy 防重复。
	fb2 := &fakeBackend{loadTask: TaskSummary{ID: "task", Type: "gpuburn", Status: contract.TaskRunning}, taskLog: "a"}
	p2 := loadTaskLog(t, fb2, "task")
	np2, _ := taskLogUpdate(t, p2, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	if !np2.confirming {
		t.Fatal("running 的 c 应打开确认")
	}
	if !strings.Contains(np2.View(80, 40), "确认取消任务 task？ y 确认 / n 返回") {
		t.Fatalf("应显示确认提示:\n%s", np2.View(80, 40))
	}
	np2, _ = taskLogUpdate(t, np2, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")})
	if np2.confirming {
		t.Fatal("n 应退出确认")
	}
	if fb2.cancelTaskCalls != 0 {
		t.Fatal("n 不应调用取消")
	}
	// Enter 等同 n。
	np2, _ = taskLogUpdate(t, np2, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	np2, _ = taskLogUpdate(t, np2, tea.KeyMsg{Type: tea.KeyEnter})
	if np2.confirming {
		t.Fatal("Enter 应退出确认")
	}
	if fb2.cancelTaskCalls != 0 {
		t.Fatal("Enter 不应调用取消")
	}
	// y 仅调用一次，busy 中重复 y 无效。
	np2, _ = taskLogUpdate(t, np2, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	np2, cmd := taskLogUpdate(t, np2, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	if cmd == nil {
		t.Fatal("y 应返回取消命令")
	}
	if !np2.cancelBusy {
		t.Fatal("y 后应进入 busy")
	}
	if _, cmd2 := taskLogUpdate(t, np2, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")}); cmd2 != nil {
		t.Fatal("busy 中重复 y 不应产生命令")
	}
	// 执行取消命令：恰好调用 1 次。
	cm := cmd().(taskCancelMsg)
	if fb2.cancelTaskCalls != 1 {
		t.Fatalf("CancelTask 应恰好调用 1 次，got %d", fb2.cancelTaskCalls)
	}
	// 成功 → 只读刷新（返回 load 命令）。
	beforeLoad := fb2.loadTaskCalls
	np2, refreshCmd := taskLogUpdate(t, np2, cm)
	if np2.cancelBusy || np2.confirming {
		t.Fatal("取消结果到达后应退出 busy/确认态")
	}
	if refreshCmd == nil {
		t.Fatal("取消成功应触发只读刷新")
	}
	np2, _ = taskLogUpdate(t, np2, refreshCmd().(taskLogMsg))
	if fb2.loadTaskCalls != beforeLoad+1 {
		t.Fatalf("取消成功应触发一次只读重读: before=%d after=%d", beforeLoad, fb2.loadTaskCalls)
	}
}

func TestTaskLogCancelErrorShowsRaw(t *testing.T) {
	fb := &fakeBackend{
		loadTask:      TaskSummary{ID: "task", Type: "gpuburn", Status: contract.TaskRunning},
		taskLog:       "a",
		cancelTaskErr: errors.New("取消失败: task not running"),
	}
	p := loadTaskLog(t, fb, "task")
	np, _ := taskLogUpdate(t, p, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	np, cmd := taskLogUpdate(t, np, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	cm := cmd().(taskCancelMsg)
	np, _ = taskLogUpdate(t, np, cm)
	if fb.cancelTaskCalls != 1 {
		t.Fatalf("CancelTask 应调用 1 次，got %d", fb.cancelTaskCalls)
	}
	view := np.View(80, 40)
	if !strings.Contains(view, "task not running") {
		t.Fatalf("取消错误应原样显示:\n%s", view)
	}
}

func TestTaskLogOnlyReadsAndCancel(t *testing.T) {
	fb := &fakeBackend{
		loadTask: TaskSummary{ID: "task", Type: "gpuburn", Status: contract.TaskRunning},
		taskLog:  "a\nb",
	}
	p := loadTaskLog(t, fb, "task")
	// 轮询三次。
	for i := 0; i < 3; i++ {
		np, cmd := taskLogUpdate(t, p, taskLogTickMsg{page: p, tickSeq: p.tickSeq})
		if cmd == nil {
			t.Fatal("运行中 tick 应返回命令")
		}
		p, _ = taskLogUpdate(t, np, cmd().(taskLogMsg))
	}
	// 取消一次。
	p, _ = taskLogUpdate(t, p, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	p, cmd := taskLogUpdate(t, p, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	p, _ = taskLogUpdate(t, p, cmd().(taskCancelMsg))

	if fb.loadTaskCalls == 0 || fb.readLogCalls == 0 {
		t.Fatal("应调用 LoadTask 与 ReadTaskLog")
	}
	if fb.cancelTaskCalls != 1 {
		t.Fatalf("CancelTask 应调用 1 次，got %d", fb.cancelTaskCalls)
	}
	// 无任何写/其它路径。
	for _, c := range []struct {
		name string
		n    int
	}{
		{"StartStress", fb.startCalls},
		{"SaveStressPlan", fb.saveCalls},
		{"Collect", len(fb.collectCalls)},
		{"CancelStress", fb.cancelCalls},
		{"SecondCollect", fb.secondCalls},
		{"GenerateReport", fb.generateCalls},
		{"StartTestTool", fb.startToolCalls},
		{"ListTasks", fb.listTasksCalls},
		{"ListRuns", fb.listRunsCalls},
		{"LoadRun", fb.loadRunCalls},
		{"QueryHardware", fb.queryHWCalls},
	} {
		if c.n != 0 {
			t.Fatalf("日志页不应调用 %s，got %d", c.name, c.n)
		}
	}
	// 读取与取消均使用正确任务 ID。
	for _, id := range fb.loadTaskIDs {
		if id != "task" {
			t.Fatalf("LoadTask id = %q", id)
		}
	}
	for _, id := range fb.readLogIDs {
		if id != "task" {
			t.Fatalf("ReadTaskLog id = %q", id)
		}
	}
	for _, id := range fb.cancelTaskIDs {
		if id != "task" {
			t.Fatalf("CancelTask id = %q", id)
		}
	}
}

func TestTaskLogEscOrigin(t *testing.T) {
	// 工具源返回工具列表。
	fb := &fakeBackend{loadTask: TaskSummary{ID: "task", Type: "gpuburn", Status: contract.TaskRunning}}
	m := appResize(t, NewApp(newTestConfig(t, fb)), 120, 40)
	m.screen = screenTaskLog
	m.taskLog = newTaskLogPage(fb, "task", screenTools, time.Millisecond)
	m.taskLog.title = taskLogTitle(screenTools, "GPU Burn 压力测试", "task")
	m = appKey(t, m, tea.KeyEsc)
	if m.screen != screenTools || m.taskLog != nil {
		t.Fatalf("工具源 Esc 应返回工具列表: screen=%v", m.screen)
	}

	// 任务列表源返回任务列表。
	m2 := appResize(t, NewApp(newTestConfig(t, fb)), 120, 40)
	m2.screen = screenTaskLog
	m2.taskLog = newTaskLogPage(fb, "task", screenTasks, time.Millisecond)
	m2.taskLog.title = taskLogTitle(screenTasks, "", "task")
	m2 = appKey(t, m2, tea.KeyEsc)
	if m2.screen != screenTasks || m2.taskLog != nil {
		t.Fatalf("任务列表源 Esc 应返回任务列表: screen=%v", m2.screen)
	}
}

func TestTaskLogEscClosesConfirmFirst(t *testing.T) {
	fb := &fakeBackend{loadTask: TaskSummary{ID: "task", Type: "gpuburn", Status: contract.TaskRunning}}
	m := appResize(t, NewApp(newTestConfig(t, fb)), 120, 40)
	m.screen = screenTaskLog
	p := newTaskLogPage(fb, "task", screenTools, time.Millisecond)
	p.title = taskLogTitle(screenTools, "GPU Burn 压力测试", "task")
	p.loaded = true
	p.summary = &TaskSummary{ID: "task", Type: "gpuburn", Status: contract.TaskRunning}
	p.confirming = true
	m.taskLog = p

	m = appKey(t, m, tea.KeyEsc)
	if m.screen != screenTaskLog || m.taskLog == nil || m.taskLog.confirming {
		t.Fatalf("确认态 Esc 应仅关闭确认: screen=%v confirming=%v", m.screen, m.taskLog.confirming)
	}
	m = appKey(t, m, tea.KeyEsc)
	if m.screen != screenTools || m.taskLog != nil {
		t.Fatalf("第二次 Esc 应返回工具列表: screen=%v", m.screen)
	}
	if fb.cancelTaskCalls != 0 {
		t.Fatalf("仅关闭确认/返回不应调用取消，got %d", fb.cancelTaskCalls)
	}
}

func TestTaskLogEscLeavesDuringCancelBusy(t *testing.T) {
	fb := &fakeBackend{loadTask: TaskSummary{ID: "task", Type: "gpuburn", Status: contract.TaskRunning}}
	m := appResize(t, NewApp(newTestConfig(t, fb)), 120, 40)
	m.screen = screenTaskLog
	p := newTaskLogPage(fb, "task", screenTools, time.Millisecond)
	p.title = taskLogTitle(screenTools, "GPU Burn 压力测试", "task")
	p.loaded = true
	p.summary = &TaskSummary{ID: "task", Type: "gpuburn", Status: contract.TaskRunning}
	p.cancelBusy = true
	m.taskLog = p

	// 取消请求进行中 Esc 仍应离开页面（页面实例守卫丢弃迟到取消结果）。
	m = appKey(t, m, tea.KeyEsc)
	if m.screen != screenTools || m.taskLog != nil {
		t.Fatalf("取消请求进行中 Esc 应离开页面: screen=%v taskLog=%v", m.screen, m.taskLog)
	}
	// 迟到取消结果被丢弃：不崩溃、不改状态。
	out, _ := m.Update(taskCancelMsg{page: p, token: p.token})
	m2, ok := out.(appModel)
	if !ok {
		t.Fatalf("Update 返回类型错误: %T", out)
	}
	if m2.screen != screenTools || m2.taskLog != nil {
		t.Fatalf("迟到取消结果不应改变状态: screen=%v taskLog=%v", m2.screen, m2.taskLog)
	}
}

func TestTaskLogPollingSurvivesTransientSummaryError(t *testing.T) {
	fb := &fakeBackend{
		loadTask: TaskSummary{ID: "task", Type: "gpuburn", Status: contract.TaskRunning},
		taskLog:  "a\nb",
	}
	p := loadTaskLog(t, fb, "task")
	fb.loadTaskErr = errors.New("瞬时失败: backend 超时")
	np, cmd := taskLogUpdate(t, p, taskLogTickMsg{page: p, tickSeq: p.tickSeq})
	if cmd == nil {
		t.Fatal("running 的 tick 应触发重读")
	}
	np, next := taskLogUpdate(t, np, cmd().(taskLogMsg))
	if np.summary == nil || np.summary.Status != contract.TaskRunning {
		t.Fatal("瞬时读取失败应保留上次 running 摘要")
	}
	if next == nil {
		t.Fatal("瞬时读取失败后应继续调度轮询")
	}
	view := np.View(100, 30)
	if !strings.Contains(view, "瞬时失败") || !strings.Contains(view, "运行中") {
		t.Fatalf("应显示瞬时错误并保留摘要:\n%s", view)
	}
}

func TestTaskLogCancelFailureReschedulesTick(t *testing.T) {
	fb := &fakeBackend{
		loadTask:      TaskSummary{ID: "task", Type: "gpuburn", Status: contract.TaskRunning},
		taskLog:       "a",
		cancelTaskErr: errors.New("取消失败: task not running"),
	}
	p := loadTaskLog(t, fb, "task")
	np, _ := taskLogUpdate(t, p, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	np, cmd := taskLogUpdate(t, np, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	cm := cmd().(taskCancelMsg)
	np, next := taskLogUpdate(t, np, cm)
	if fb.cancelTaskCalls != 1 {
		t.Fatalf("CancelTask 应调用 1 次，got %d", fb.cancelTaskCalls)
	}
	if !strings.Contains(np.View(100, 30), "task not running") {
		t.Fatalf("应显示取消错误:\n%s", np.View(100, 30))
	}
	if next == nil {
		t.Fatal("取消失败后应重新调度轮询（tick 继续）")
	}
}

func TestTaskLogStaleLoadAndCancelDropped(t *testing.T) {
	fb := &fakeBackend{
		loadTask: TaskSummary{ID: "task", Type: "gpuburn", Status: contract.TaskRunning},
		taskLog:  "a",
	}
	p := loadTaskLog(t, fb, "task")
	before := fb.loadTaskCalls

	// 过期 token 的 taskLogMsg 被丢弃：不触发重读、不改摘要。
	np, cmd := taskLogUpdate(t, p, taskLogMsg{page: p, token: p.token + 999, summary: TaskSummary{ID: "task", Status: contract.TaskCompleted}})
	if cmd != nil {
		t.Fatal("过期 taskLogMsg 不应返回命令")
	}
	if np.summary == nil || np.summary.Status != contract.TaskRunning {
		t.Fatal("过期 taskLogMsg 不应改变摘要")
	}

	// 过期 token 的 taskCancelMsg 被丢弃：不触发刷新。
	np, cmd = taskLogUpdate(t, np, taskCancelMsg{page: p, token: p.token + 999})
	if cmd != nil {
		t.Fatal("过期 taskCancelMsg 不应返回命令")
	}

	// 跨页 taskLogMsg 被丢弃。
	other := newTaskLogPage(fb, "task", screenTools, time.Millisecond)
	np, cmd = taskLogUpdate(t, np, taskLogMsg{page: other, token: np.token, summary: TaskSummary{ID: "task", Status: contract.TaskCompleted}})
	if cmd != nil {
		t.Fatal("跨页 taskLogMsg 不应返回命令")
	}
	if np.summary == nil || np.summary.Status != contract.TaskRunning {
		t.Fatal("跨页 taskLogMsg 不应改变摘要")
	}
	if fb.loadTaskCalls != before {
		t.Fatalf("被丢弃的消息不应触发读取: before=%d after=%d", before, fb.loadTaskCalls)
	}
}

func TestTaskLogMessageAfterLeaveDropped(t *testing.T) {
	fb := &fakeBackend{loadTask: TaskSummary{ID: "task", Type: "gpuburn", Status: contract.TaskRunning}}
	m := appResize(t, NewApp(newTestConfig(t, fb)), 120, 40)
	m.screen = screenTaskLog
	p := newTaskLogPage(fb, "task", screenTools, time.Millisecond)
	m.taskLog = p
	m = appKey(t, m, tea.KeyEsc) // 离开页面
	if m.taskLog != nil || m.screen != screenTools {
		t.Fatalf("Esc 应离开日志页: screen=%v taskLog=%v", m.screen, m.taskLog)
	}
	for name, msg := range map[string]tea.Msg{
		"taskLogMsg":     taskLogMsg{page: p, token: p.token, summary: TaskSummary{ID: "task", Status: contract.TaskCompleted}},
		"taskCancelMsg":  taskCancelMsg{page: p, token: p.token},
		"taskLogTickMsg": taskLogTickMsg{page: p, tickSeq: p.tickSeq},
	} {
		out, _ := m.Update(msg)
		m2, ok := out.(appModel)
		if !ok {
			t.Fatalf("%s Update 返回类型错误: %T", name, out)
		}
		if m2.screen != screenTools || m2.taskLog != nil {
			t.Fatalf("%s 迟到消息不应改变状态: screen=%v taskLog=%v", name, m2.screen, m2.taskLog)
		}
	}
}

func snapshotTree(t *testing.T, root string) []string {
	t.Helper()
	var paths []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return rerr
		}
		paths = append(paths, rel)
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	sort.Strings(paths)
	return paths
}

func TestTaskLogReadOnlyNoFilesystemMutation(t *testing.T) {
	fb := &fakeBackend{
		loadTask: TaskSummary{ID: "task", Type: "gpuburn", Status: contract.TaskRunning},
		taskLog:  "a\nb",
	}
	cfg := newTestConfig(t, fb)
	if err := os.WriteFile(filepath.Join(cfg.Root, "existing.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := snapshotTree(t, cfg.Root)

	p := newTaskLogPage(fb, "task", screenTools, time.Millisecond)
	cmd := p.load()
	p, _ = taskLogUpdate(t, p, cmd().(taskLogMsg))
	// 轮询两次 + 取消一次。
	for i := 0; i < 2; i++ {
		np, c := taskLogUpdate(t, p, taskLogTickMsg{page: p, tickSeq: p.tickSeq})
		if c == nil {
			t.Fatal("运行中 tick 应返回命令")
		}
		p, _ = taskLogUpdate(t, np, c().(taskLogMsg))
	}
	p, _ = taskLogUpdate(t, p, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	p, cc := taskLogUpdate(t, p, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	p, _ = taskLogUpdate(t, p, cc().(taskCancelMsg))

	after := snapshotTree(t, cfg.Root)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("日志页轮询/取消不应改动文件系统: before=%v after=%v", before, after)
	}
}
