package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/contract"
)

func defaultPlan() StressPlan {
	return StressPlan{
		Profile:   contract.DefaultStressProfile(),
		TempGuard: contract.DefaultTempGuard(),
	}
}

func stressUpdate(t *testing.T, p *stressPage, msg tea.Msg) (*stressPage, tea.Cmd) {
	t.Helper()
	out, cmd := p.Update(msg)
	np, ok := out.(*stressPage)
	if !ok {
		t.Fatalf("Update 返回类型错误: %T", out)
	}
	return np, cmd
}

func stressKey(t *testing.T, p *stressPage, k tea.KeyMsg) (*stressPage, tea.Cmd) {
	t.Helper()
	return stressUpdate(t, p, k)
}

func batchCmds(cmd tea.Cmd) []tea.Cmd {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if bm, ok := msg.(tea.BatchMsg); ok {
		return []tea.Cmd(bm)
	}
	return []tea.Cmd{func() tea.Msg { return msg }}
}

func runCmds(cmds []tea.Cmd) []tea.Msg {
	var out []tea.Msg
	for _, c := range cmds {
		if c != nil {
			out = append(out, c())
		}
	}
	return out
}

func findMsg[T any](msgs []tea.Msg) (T, bool) {
	var zero T
	for _, m := range msgs {
		if v, ok := m.(T); ok {
			return v, true
		}
	}
	return zero, false
}

// startStressForTest 启动压测并返回启动后的页面（不执行 tick 命令）。
func startStressForTest(t *testing.T, fb *fakeBackend, plan StressPlan) *stressPage {
	t.Helper()
	fb.planExists = true
	fb.loadPlan = plan
	if fb.startTaskID == "" {
		fb.startTaskID = "task-42"
	}
	p := newStressPage(newTestConfig(t, fb)).(*stressPage)
	p.cfg.TickInterval = time.Millisecond
	var cmd tea.Cmd
	p, cmd = stressKey(t, p, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatalf("Enter 应返回启动任务命令")
	}
	p, _ = stressUpdate(t, p, cmd())
	return p
}

func pollOnce(t *testing.T, p *stressPage) (*stressPage, []tea.Cmd) {
	t.Helper()
	var cmd tea.Cmd
	p, cmd = stressUpdate(t, p, stressTickMsg{})
	if cmd == nil {
		t.Fatalf("运行中收到 tick 应返回轮询命令")
	}
	cmds := batchCmds(cmd)
	var poll tea.Cmd
	for _, c := range cmds {
		if msg := c(); msg != nil {
			if _, ok := msg.(stressPollMsg); ok {
				p, _ = stressUpdate(t, p, msg)
				poll = c
				break
			}
		}
	}
	if poll == nil {
		t.Fatalf("未找到轮询命令")
	}
	// 返回下一次更新产生的命令。
	_, next := stressUpdate(t, p, stressTickMsg{})
	if next == nil {
		return p, nil
	}
	return p, batchCmds(next)
}

func TestStressPageNoPlanAndLoadPlanView(t *testing.T) {
	p := newStressPage(newTestConfig(t, &fakeBackend{})).(*stressPage)
	v := p.View(110, 30)
	for _, want := range []string{"Z4 压测", "尚未生成 stress-plan.json，请先到 Z3 压测准备保存计划", "任务状态: 尚未启动", "Enter 启动压测任务"} {
		if !strings.Contains(v, want) {
			t.Fatalf("无计划视图缺少 %q:\n%s", want, v)
		}
	}

	fb := &fakeBackend{planExists: true, loadPlan: defaultPlan()}
	p2 := newStressPage(newTestConfig(t, fb)).(*stressPage)
	v2 := p2.View(110, 30)
	for _, want := range []string{"压测计划: gpu-burn-30m", "gpu-burn 1800 秒", "温度保护: 上限 85°C · 采样周期 2 秒"} {
		if !strings.Contains(v2, want) {
			t.Fatalf("计划视图缺少 %q:\n%s", want, v2)
		}
	}
}

func TestStressStartAndCompleteFlow(t *testing.T) {
	fb := &fakeBackend{
		startTaskID: "task-42",
		statusSeq:   []contract.TaskStatus{contract.TaskRunning, contract.TaskCompleted},
		telemetry:   Telemetry{TempC: 70.5, PowerW: 180.2, Valid: true},
	}
	fb.planExists = true
	fb.loadPlan = defaultPlan()
	p := newStressPage(newTestConfig(t, fb)).(*stressPage)
	var cmd tea.Cmd
	p, cmd = stressKey(t, p, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || !p.busy {
		t.Fatalf("Enter 应进入启动中并返回命令")
	}
	if !strings.Contains(p.View(110, 30), "正在启动压测任务…") {
		t.Fatalf("启动中应显示提示:\n%s", p.View(110, 30))
	}
	p, tick := stressUpdate(t, p, cmd())
	if p.busy || p.taskID != "task-42" || p.status != contract.TaskRunning || tick == nil {
		t.Fatalf("启动成功状态错误: busy=%v id=%q st=%q tick=%v", p.busy, p.taskID, p.status, tick != nil)
	}
	if fb.startPlan.Profile.Tools[0].Name != "gpuburn" {
		t.Fatalf("传给 StartStress 的计划错误: %+v", fb.startPlan)
	}
	if !strings.Contains(p.View(110, 30), "压测任务已启动: task-42") {
		t.Fatalf("启动成功提示缺失:\n%s", p.View(110, 30))
	}

	// tick → 轮询 → stressPollMsg。
	var pollCmd tea.Cmd
	p, pollCmd = stressUpdate(t, p, stressTickMsg{})
	msgs := runCmds(batchCmds(pollCmd))
	pollMsg, ok := findMsg[stressPollMsg](msgs)
	if !ok {
		t.Fatalf("应返回 stressPollMsg，got %#v", msgs)
	}
	if pollMsg.status != contract.TaskRunning || pollMsg.telemetry.TempC != 70.5 {
		t.Fatalf("轮询消息错误: %+v", pollMsg)
	}
	p, next := stressUpdate(t, p, pollMsg)
	if next == nil {
		t.Fatalf("运行中应继续调度下一次采样")
	}
	v := p.View(110, 30)
	for _, want := range []string{"运行中（任务 task-42）", "温度: 70.5°C  /  上限 85°C", "功耗: 180.2 W"} {
		if !strings.Contains(v, want) {
			t.Fatalf("运行视图缺少 %q:\n%s", want, v)
		}
	}

	// 第二次轮询得到 completed。
	var poll2 tea.Cmd
	p, poll2 = stressUpdate(t, p, stressTickMsg{})
	msg2, _ := findMsg[stressPollMsg](runCmds(batchCmds(poll2)))
	p, doneCmds := stressUpdate(t, p, msg2)
	if doneCmds == nil {
		t.Fatalf("完成后应发出完成消息")
	}
	comp, ok := findMsg[phaseCompleteMsg](runCmds(batchCmds(doneCmds)))
	if !ok || comp.phase != contract.PhaseStress || !strings.Contains(comp.detail, "task-42") {
		t.Fatalf("完成消息错误: %#v", comp)
	}
	if !strings.Contains(p.View(110, 30), "已完成（任务 task-42）") {
		t.Fatalf("完成视图错误:\n%s", p.View(110, 30))
	}
	// 终态后 tick 不再调度，重复完成消息不重复发出。
	p, next = stressUpdate(t, p, stressTickMsg{})
	if next != nil {
		t.Fatalf("终态后不应再调度 tick")
	}
	_, extra := stressUpdate(t, p, msg2)
	if extra != nil {
		t.Fatalf("终态重复轮询不应再发消息")
	}
}

func TestStressGuardBoundaryAtLimitNoCancel(t *testing.T) {
	fb := &fakeBackend{telemetry: Telemetry{TempC: 85, PowerW: 200, Valid: true}}
	p := startStressForTest(t, fb, defaultPlan())
	var pollCmd tea.Cmd
	p, pollCmd = stressUpdate(t, p, stressTickMsg{})
	msgs := runCmds(batchCmds(pollCmd))
	pollMsg, ok := findMsg[stressPollMsg](msgs)
	if !ok {
		t.Fatalf("缺少轮询消息")
	}
	p, next := stressUpdate(t, p, pollMsg)
	if p.overTemp || fb.cancelCalls != 0 {
		t.Fatalf("恰好等于上限不应触发停测，overTemp=%v cancelCalls=%d", p.overTemp, fb.cancelCalls)
	}
	if next == nil {
		t.Fatalf("继续运行应调度下一次 tick")
	}
}

func TestStressGuardExceedStopsTask(t *testing.T) {
	fb := &fakeBackend{
		telemetry: Telemetry{TempC: 91.2, PowerW: 220, Valid: true},
		statusSeq: []contract.TaskStatus{contract.TaskRunning, contract.TaskCanceled},
	}
	p := startStressForTest(t, fb, defaultPlan())
	var pollCmd tea.Cmd
	p, pollCmd = stressUpdate(t, p, stressTickMsg{})
	pollMsg, _ := findMsg[stressPollMsg](runCmds(batchCmds(pollCmd)))
	p, next := stressUpdate(t, p, pollMsg)
	if !p.overTemp {
		t.Fatalf("超限应标记 overTemp")
	}
	if fb.cancelCalls != 0 {
		t.Fatalf("CancelStress 应由命令异步执行")
	}
	if !strings.Contains(p.View(110, 30), "超限停测：温度 91.2°C 超过上限 85°C") {
		t.Fatalf("应显示超限停测提示:\n%s", p.View(110, 30))
	}
	cmds := batchCmds(next)
	if len(cmds) == 0 {
		t.Fatalf("超限应返回取消命令与 tick")
	}
	var cancelMsg tea.Msg
	for _, c := range cmds {
		if msg := c(); msg != nil {
			if _, ok := msg.(stressCanceledMsg); ok {
				cancelMsg = msg
			}
		}
	}
	if cancelMsg == nil {
		t.Fatalf("超限未发出取消任务命令")
	}
	if fb.cancelCalls != 1 {
		t.Fatalf("CancelStress 调用次数 = %d, want 1", fb.cancelCalls)
	}
	p, _ = stressUpdate(t, p, cancelMsg)
	v := p.View(110, 30)
	for _, want := range []string{"超限停测保护已触发", "超限停测：已请求停止压测任务"} {
		if !strings.Contains(v, want) {
			t.Fatalf("取消后视图缺少 %q:\n%s", want, v)
		}
	}
	// 再次轮询温度仍高但已触发保护，不得重复取消；状态 canceled 后停止调度。
	var poll2 tea.Cmd
	p, poll2 = stressUpdate(t, p, stressTickMsg{})
	pollMsg2, _ := findMsg[stressPollMsg](runCmds(batchCmds(poll2)))
	p, next2 := stressUpdate(t, p, pollMsg2)
	if fb.cancelCalls != 1 {
		t.Fatalf("保护已触发后不应重复取消，got %d", fb.cancelCalls)
	}
	if next2 != nil {
		t.Fatalf("任务已取消为终态，不应继续调度")
	}
	if !strings.Contains(p.View(110, 30), "已取消（任务 task-42）") {
		t.Fatalf("取消终态视图错误:\n%s", p.View(110, 30))
	}
}

func TestStressGuardCancelErrorRetriesAndSampleInvalidIgnored(t *testing.T) {
	fb := &fakeBackend{
		telemetry: Telemetry{TempC: 95, PowerW: 230, Valid: true},
		cancelErr: errors.New("systemctl 失败"),
	}
	p := startStressForTest(t, fb, defaultPlan())
	var pollCmd tea.Cmd
	p, pollCmd = stressUpdate(t, p, stressTickMsg{})
	pollMsg, _ := findMsg[stressPollMsg](runCmds(batchCmds(pollCmd)))
	p, next := stressUpdate(t, p, pollMsg)
	var cancelMsg tea.Msg
	for _, c := range batchCmds(next) {
		if msg := c(); msg != nil {
			if _, ok := msg.(stressCanceledMsg); ok {
				cancelMsg = msg
			}
		}
	}
	if cancelMsg == nil {
		t.Fatalf("缺少取消命令")
	}
	p, _ = stressUpdate(t, p, cancelMsg)
	if !strings.Contains(p.View(110, 30), "停止压测任务失败: systemctl 失败") {
		t.Fatalf("取消失败提示缺失:\n%s", p.View(110, 30))
	}
	if p.overTemp {
		t.Fatalf("取消失败应清除 overTemp 以便下次重试")
	}
	// 下次轮询仍超限 → 再次取消。
	var poll3 tea.Cmd
	p, poll3 = stressUpdate(t, p, stressTickMsg{})
	pollMsg3, _ := findMsg[stressPollMsg](runCmds(batchCmds(poll3)))
	var retryCmds tea.Cmd
	p, retryCmds = stressUpdate(t, p, pollMsg3)
	var retryCancel tea.Msg
	for _, c := range batchCmds(retryCmds) {
		if msg := c(); msg != nil {
			if _, ok := msg.(stressCanceledMsg); ok {
				retryCancel = msg
			}
		}
	}
	if retryCancel == nil || fb.cancelCalls != 2 {
		t.Fatalf("取消失败后应重试，cancelCalls=%d", fb.cancelCalls)
	}

	// 无效采样（Valid=false）即使温度字段超限也不触发停测。
	fb2 := &fakeBackend{telemetry: Telemetry{TempC: 99, PowerW: 999, Valid: false, Detail: "nvidia-smi 不可用"}}
	p2 := startStressForTest(t, fb2, defaultPlan())
	var pollCmd2 tea.Cmd
	p2, pollCmd2 = stressUpdate(t, p2, stressTickMsg{})
	m2, _ := findMsg[stressPollMsg](runCmds(batchCmds(pollCmd2)))
	p2, _ = stressUpdate(t, p2, m2)
	if p2.overTemp || fb2.cancelCalls != 0 {
		t.Fatalf("无效采样不应触发超限停测")
	}
	if !strings.Contains(p2.View(110, 30), "温度/功耗: 暂不可用（nvidia-smi 不可用）") {
		t.Fatalf("应提示采样不可用:\n%s", p2.View(110, 30))
	}

	// 采样返回 error 同样不触发停测，并显示采样失败。
	fb3 := &fakeBackend{sampleErr: errors.New("乱码")}
	p3 := startStressForTest(t, fb3, defaultPlan())
	var pollCmd3 tea.Cmd
	p3, pollCmd3 = stressUpdate(t, p3, stressTickMsg{})
	m3, _ := findMsg[stressPollMsg](runCmds(batchCmds(pollCmd3)))
	p3, _ = stressUpdate(t, p3, m3)
	if !strings.Contains(p3.View(110, 30), "采样失败: 乱码") || p3.overTemp {
		t.Fatalf("采样错误视图错误:\n%s", p3.View(110, 30))
	}
}

func TestStressStartErrorsAndNoPlan(t *testing.T) {
	// 无计划按 Enter。
	p := newStressPage(newTestConfig(t, &fakeBackend{})).(*stressPage)
	p, cmd := stressKey(t, p, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil || !strings.Contains(p.View(110, 30), "无法启动压测：尚未生成 stress-plan.json") {
		t.Fatalf("无计划不应允许启动:\n%s", p.View(110, 30))
	}
	// 启动失败可重试。
	fb := &fakeBackend{planExists: true, loadPlan: defaultPlan(), startErr: errors.New("systemd 未运行")}
	p2 := newStressPage(newTestConfig(t, fb)).(*stressPage)
	p2, cmd = stressKey(t, p2, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatalf("Enter 应返回启动命令")
	}
	p2, _ = stressUpdate(t, p2, cmd())
	v := p2.View(110, 30)
	if p2.taskID != "" || p2.busy || !strings.Contains(v, "启动压测失败: systemd 未运行") {
		t.Fatalf("启动失败状态错误:\n%s", v)
	}
	// 修复后再次 Enter 可成功。
	fb.startErr = nil
	p2, cmd = stressKey(t, p2, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatalf("重试应返回启动命令")
	}
	p2, _ = stressUpdate(t, p2, cmd())
	if p2.taskID == "" {
		t.Fatalf("重试启动应成功")
	}
}

func TestStressStatusErrorAndReloadPlan(t *testing.T) {
	fb := &fakeBackend{planExists: true, loadPlan: defaultPlan(), statusErr: errors.New("state 读取失败")}
	p := startStressForTest(t, fb, defaultPlan())
	var pollCmd tea.Cmd
	p, pollCmd = stressUpdate(t, p, stressTickMsg{})
	m, _ := findMsg[stressPollMsg](runCmds(batchCmds(pollCmd)))
	p, next := stressUpdate(t, p, m)
	if next != nil {
		t.Fatalf("状态查询失败应停止调度并提示")
	}
	if !strings.Contains(p.View(110, 30), "查询压测任务状态失败: state 读取失败") {
		t.Fatalf("状态查询失败提示缺失:\n%s", p.View(110, 30))
	}

	// 无计划时 r 可重新加载已生成计划。
	fb2 := &fakeBackend{}
	p2 := newStressPage(newTestConfig(t, fb2)).(*stressPage)
	fb2.planExists = true
	fb2.loadPlan = defaultPlan()
	p2, _ = stressKey(t, p2, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	v := p2.View(110, 30)
	if !strings.Contains(v, "已重新加载 stress-plan.json") || !strings.Contains(v, "gpu-burn 1800 秒") {
		t.Fatalf("r 重新加载计划失败:\n%s", v)
	}
}

func TestStressManualCancel(t *testing.T) {
	fb := &fakeBackend{}
	p := startStressForTest(t, fb, defaultPlan())
	p, cmd := stressKey(t, p, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	if cmd == nil {
		t.Fatalf("运行中按 c 应返回取消命令")
	}
	if !strings.Contains(p.View(110, 30), "正在停止压测任务…") {
		t.Fatalf("应显示停止提示:\n%s", p.View(110, 30))
	}
	p, _ = stressUpdate(t, p, cmd())
	if fb.cancelCalls != 1 || !strings.Contains(p.View(110, 30), "超限停测：已请求停止压测任务") {
		t.Fatalf("手动停止结果错误: cancelCalls=%d view=\n%s", fb.cancelCalls, p.View(110, 30))
	}
}
