package tui

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/contract"
)

func prepKey(t *testing.T, p *stressPrepPage, k tea.KeyMsg) (*stressPrepPage, tea.Cmd) {
	t.Helper()
	out, cmd := p.Update(k)
	return out.(*stressPrepPage), cmd
}

func prepRune(t *testing.T, p *stressPrepPage, s string) (*stressPrepPage, tea.Cmd) {
	t.Helper()
	return prepKey(t, p, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
}

func TestStressPrepDefaults(t *testing.T) {
	p := newStressPrepPage(newTestConfig(t, &fakeBackend{})).(*stressPrepPage)
	if p.plan.Profile.Name != "gpu-burn-30m" || len(p.plan.Profile.Tools) != 1 {
		t.Fatalf("默认压测组合错误: %+v", p.plan.Profile)
	}
	if tool := p.plan.Profile.Tools[0]; tool.Name != "gpuburn" || tool.Duration != 1800 {
		t.Fatalf("默认工具应为 gpuburn 1800s，got %+v", tool)
	}
	if p.plan.TempGuard.MaxCelsius != 85 || p.plan.TempGuard.SampleSec != 2 {
		t.Fatalf("默认温度保护应为 85°C/2s，got %+v", p.plan.TempGuard)
	}
	view := p.View(110, 30)
	for _, want := range []string{"Z3 压测准备", "单工具 gpu-burn 1800s", "[*] 1.", "gpu-burn", "1800 秒", "温度上限 85°C", "采样周期 2 秒"} {
		if !strings.Contains(view, want) {
			t.Fatalf("默认视图缺少 %q:\n%s", want, view)
		}
	}
}

func TestStressPrepPresetSelectAndDurationAdjust(t *testing.T) {
	p := newStressPrepPage(newTestConfig(t, &fakeBackend{})).(*stressPrepPage)
	p, _ = prepRune(t, p, "2")
	if p.presetIdx != 1 || p.plan.Profile.Tools[0].Duration != 300 {
		t.Fatalf("数字键 2 应选择快速预设 300s，got idx=%d plan=%+v", p.presetIdx, p.plan.Profile)
	}
	p, _ = prepRune(t, p, "1")
	if p.plan.Profile.Tools[0].Duration != 1800 {
		t.Fatalf("数字键 1 应回到默认 1800s")
	}
	p, _ = prepKey(t, p, tea.KeyMsg{Type: tea.KeyRight})
	if p.plan.Profile.Tools[0].Duration != 1860 || p.presetIdx != -1 {
		t.Fatalf("→ 应加 60s 并标记为自定义，got dur=%d idx=%d", p.plan.Profile.Tools[0].Duration, p.presetIdx)
	}
	p, _ = prepRune(t, p, "h")
	if p.plan.Profile.Tools[0].Duration != 1800 {
		t.Fatalf("h 应减 60s，got %d", p.plan.Profile.Tools[0].Duration)
	}
	// 连续左键不应低于 60 秒。
	for i := 0; i < 40; i++ {
		p, _ = prepRune(t, p, "h")
	}
	if p.plan.Profile.Tools[0].Duration != 60 {
		t.Fatalf("时长下限应为 60s，got %d", p.plan.Profile.Tools[0].Duration)
	}
}

func TestStressPrepAddDeleteTools(t *testing.T) {
	p := newStressPrepPage(newTestConfig(t, &fakeBackend{})).(*stressPrepPage)
	p, _ = prepRune(t, p, "d")
	if !strings.Contains(p.View(110, 30), "至少保留一个压测工具") {
		t.Fatalf("删除最后一个工具应报错:\n%s", p.View(110, 30))
	}
	p, _ = prepRune(t, p, "a")
	if len(p.plan.Profile.Tools) != 2 || p.plan.Profile.Tools[1].Name != "nvbandwidth" || p.toolCursor != 1 {
		t.Fatalf("a 应添加下一个未包含工具 nvbandwidth，got %+v cursor=%d", p.plan.Profile.Tools, p.toolCursor)
	}
	p, _ = prepRune(t, p, "d")
	if len(p.plan.Profile.Tools) != 1 || p.plan.Profile.Tools[0].Name != "gpuburn" {
		t.Fatalf("d 应删除当前选中工具，got %+v", p.plan.Profile.Tools)
	}
	// 添加其余四个工具，再按 a 应提示已包含全部。
	for i := 0; i < 4; i++ {
		p, _ = prepRune(t, p, "a")
	}
	if len(p.plan.Profile.Tools) != 5 {
		t.Fatalf("应包含 5 个工具，got %d", len(p.plan.Profile.Tools))
	}
	p, _ = prepRune(t, p, "a")
	if !strings.Contains(p.View(110, 30), "已包含全部可用压测工具") {
		t.Fatalf("超过全部工具应提示:\n%s", p.View(110, 30))
	}
}

func TestStressPrepEditDurationAndGuardInputs(t *testing.T) {
	p := newStressPrepPage(newTestConfig(t, &fakeBackend{})).(*stressPrepPage)
	p, _ = prepRune(t, p, "e")
	if p.inputMode != "duration" || p.input.Value() != "1800" {
		t.Fatalf("e 应打开时长输入并预填 1800，got mode=%q val=%q", p.inputMode, p.input.Value())
	}
	if !strings.Contains(p.View(110, 30), "输入 gpu-burn 时长") {
		t.Fatalf("应显示时长输入提示:\n%s", p.View(110, 30))
	}
	// 非正整数输入应报错并保持编辑状态。
	p.input.SetValue("abc")
	p, _ = prepKey(t, p, tea.KeyMsg{Type: tea.KeyEnter})
	if p.inputMode != "duration" || !strings.Contains(p.View(110, 30), "请输入正整数") {
		t.Fatalf("非法输入应提示并保持输入状态")
	}
	p.input.SetValue("900")
	p, _ = prepKey(t, p, tea.KeyMsg{Type: tea.KeyEnter})
	if p.inputMode != "" || p.plan.Profile.Tools[0].Duration != 900 {
		t.Fatalf("Enter 应应用时长 900，got mode=%q dur=%d", p.inputMode, p.plan.Profile.Tools[0].Duration)
	}
	// 温度上限。
	p, _ = prepRune(t, p, "c")
	if p.inputMode != "max" || p.input.Value() != "85" {
		t.Fatalf("c 应打开温度上限输入并预填 85")
	}
	p.input.SetValue("90")
	p, _ = prepKey(t, p, tea.KeyMsg{Type: tea.KeyEnter})
	if p.plan.TempGuard.MaxCelsius != 90 {
		t.Fatalf("温度上限应为 90，got %d", p.plan.TempGuard.MaxCelsius)
	}
	// 采样周期。
	p, _ = prepRune(t, p, "i")
	p.input.SetValue("5")
	p, _ = prepKey(t, p, tea.KeyMsg{Type: tea.KeyEnter})
	if p.plan.TempGuard.SampleSec != 5 {
		t.Fatalf("采样周期应为 5，got %d", p.plan.TempGuard.SampleSec)
	}
	view := p.View(110, 30)
	if !strings.Contains(view, "温度上限 90°C") || !strings.Contains(view, "采样周期 5 秒") || !strings.Contains(view, "900 秒") {
		t.Fatalf("编辑后的视图未反映新值:\n%s", view)
	}
}

func TestStressPrepSaveWritesPlanAndCompletes(t *testing.T) {
	fb := &fakeBackend{savedPath: "/tmp/root/delivery/m1/run-1/stress-plan.json"}
	p := newStressPrepPage(newTestConfig(t, fb)).(*stressPrepPage)
	p, _ = prepRune(t, p, "2")
	p, _ = prepRune(t, p, "c")
	p.input.SetValue("92")
	p, _ = prepKey(t, p, tea.KeyMsg{Type: tea.KeyEnter})
	p, saveCmd := prepKey(t, p, tea.KeyMsg{Type: tea.KeyEnter})
	if !p.busy || saveCmd == nil {
		t.Fatalf("Enter 应进入保存中并返回异步命令")
	}
	if fb.saveCalls != 0 {
		t.Fatalf("保存应在命令执行时调用后端")
	}
	msg := saveCmd()
	if _, ok := msg.(stressPlanSavedMsg); !ok {
		t.Fatalf("保存命令应返回 stressPlanSavedMsg，got %T", msg)
	}
	if fb.saveCalls != 1 {
		t.Fatalf("保存后端调用次数 = %d, want 1", fb.saveCalls)
	}
	if fb.savedPlan.Profile.Tools[0].Duration != 300 || fb.savedPlan.TempGuard.MaxCelsius != 92 {
		t.Fatalf("写入的压测计划与编辑不一致: %+v", fb.savedPlan)
	}
	out, completeCmd := p.Update(msg)
	p = out.(*stressPrepPage)
	if p.busy || completeCmd == nil {
		t.Fatalf("保存成功后应结束 busy 并发出完成消息")
	}
	comp, ok := completeCmd().(phaseCompleteMsg)
	if !ok || comp.phase != contract.PhaseStressPrep || !strings.Contains(comp.detail, fb.savedPath) {
		t.Fatalf("完成消息错误: %#v", completeCmd())
	}
	if !strings.Contains(p.View(110, 30), "压测计划已写入: "+fb.savedPath) {
		t.Fatalf("视图应显示保存路径:\n%s", p.View(110, 30))
	}
}

func TestStressPrepSaveFailureAndExistingPlan(t *testing.T) {
	fb := &fakeBackend{savePlanErr: errors.New("磁盘只读")}
	p := newStressPrepPage(newTestConfig(t, fb)).(*stressPrepPage)
	p, saveCmd := prepKey(t, p, tea.KeyMsg{Type: tea.KeyEnter})
	out, completeCmd := p.Update(saveCmd())
	p = out.(*stressPrepPage)
	if completeCmd != nil {
		t.Fatalf("保存失败不应发出完成消息")
	}
	if !strings.Contains(p.View(110, 30), "保存压测计划失败: 磁盘只读") {
		t.Fatalf("应显示保存失败原因:\n%s", p.View(110, 30))
	}
	// 已存在计划时加载并显示（非预设为自定义）。
	fb2 := &fakeBackend{
		loadPlan:   StressPlan{Profile: contract.StressProfile{Name: "custom-x", Tools: []contract.StressTool{{Name: "fieldiag", Duration: 1200}}}, TempGuard: contract.TempGuard{MaxCelsius: 80, SampleSec: 3}},
		planExists: true,
	}
	p2 := newStressPrepPage(newTestConfig(t, fb2)).(*stressPrepPage)
	if p2.presetIdx != -1 || p2.plan.TempGuard.MaxCelsius != 80 || p2.plan.Profile.Tools[0].Name != "fieldiag" {
		t.Fatalf("应加载已有计划: %+v idx=%d", p2.plan, p2.presetIdx)
	}
	view := p2.View(110, 30)
	if !strings.Contains(view, "自定义计划: custom-x") || !strings.Contains(view, "温度上限 80°C") || !strings.Contains(view, "1200 秒") {
		t.Fatalf("已有计划视图不完整:\n%s", view)
	}
}

func TestStressPrepHandleEscOnlyInInputMode(t *testing.T) {
	p := newStressPrepPage(newTestConfig(t, &fakeBackend{})).(*stressPrepPage)

	// 非输入态：不消费，交由上层返回交付流程。
	if consumed, cmd := p.HandleEsc(); consumed || cmd != nil {
		t.Fatalf("非输入态 Esc 不应消费, consumed=%v cmd=%v", consumed, cmd)
	}

	// 输入态：消费并清空输入/失焦/清错误，保留已编辑计划。
	p, _ = prepRune(t, p, "l") // +60s: 1800 -> 1860
	p, _ = prepRune(t, p, "e")
	p.input.SetValue("abc")
	p, _ = prepKey(t, p, tea.KeyMsg{Type: tea.KeyEnter}) // 非法输入产生 errMsg
	if p.inputMode != "duration" || p.errMsg == "" {
		t.Fatalf("非法输入应保持输入态并提示, mode=%q err=%q", p.inputMode, p.errMsg)
	}

	consumed, cmd := p.HandleEsc()
	if !consumed || cmd != nil {
		t.Fatalf("输入态 Esc 应消费且无命令, consumed=%v cmd=%v", consumed, cmd)
	}
	if p.inputMode != "" || p.input.Focused() || p.errMsg != "" {
		t.Fatalf("Esc 应清空输入态/失焦/清错误: mode=%q focused=%v err=%q", p.inputMode, p.input.Focused(), p.errMsg)
	}
	if p.plan.Profile.Tools[0].Duration != 1860 {
		t.Fatalf("取消输入后已编辑时长应保留为 1860，got %d", p.plan.Profile.Tools[0].Duration)
	}
}
