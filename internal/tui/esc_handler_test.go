package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/contract"
)

// TestAppStressPrepEscCancelsInputThenReturnsFlow 覆盖 Review Focus #5（Z3）：
// 压测准备页在输入态第一次 Esc 仅取消当前输入并保留页面已编辑状态，
// 第二次 Esc 才返回交付流程菜单；非法输入产生的校验错误也应随 Esc 一并清除。
func TestAppStressPrepEscCancelsInputThenReturnsFlow(t *testing.T) {
	fb := &fakeBackend{}
	cfg := newTestConfig(t, fb)
	d := &appDriver{t: t, m: NewApp(cfg)}
	d.step(tea.WindowSizeMsg{Width: 120, Height: 40})
	d.m = openMainMenu(t, d.m)

	d.key("d")     // 交付流程菜单
	d.key("down")  // Z2
	d.key("down")  // Z3
	d.key("enter") // 进入 Z3
	if _, ok := d.m.page.(*stressPrepPage); !ok {
		t.Fatalf("应进入 Z3 压测准备页, got %T", d.m.page)
	}

	// 页面内已提交编辑：l 给当前工具 +60s（1800→1860）。
	d.key("l")
	pp := d.m.page.(*stressPrepPage)
	if pp.plan.Profile.Tools[0].Duration != 1860 {
		t.Fatalf("l 后时长应为 1860，got %d", pp.plan.Profile.Tools[0].Duration)
	}

	// 进入时长输入态，并置入非法值产生校验错误。
	d.key("e")
	pp = d.m.page.(*stressPrepPage)
	if pp.inputMode != "duration" {
		t.Fatalf("e 应进入时长输入态, mode=%q", pp.inputMode)
	}
	pp.input.SetValue("abc")
	d.key("enter")
	pp = d.m.page.(*stressPrepPage)
	if pp.inputMode != "duration" || pp.errMsg == "" {
		t.Fatalf("非法输入应保持输入态并提示, mode=%q err=%q", pp.inputMode, pp.errMsg)
	}

	// 第一次 Esc：仅取消输入，清除校验错误，保留页面与已编辑时长。
	d.key("esc")
	if d.m.screen != screenPage {
		t.Fatalf("第一次 Esc 不应离开 Z3: screen=%v", d.m.screen)
	}
	pp = d.m.page.(*stressPrepPage)
	if pp.inputMode != "" {
		t.Fatalf("第一次 Esc 应清空输入态, mode=%q", pp.inputMode)
	}
	if pp.input.Focused() {
		t.Fatalf("第一次 Esc 应使输入框失焦")
	}
	if pp.errMsg != "" {
		t.Fatalf("第一次 Esc 应清除输入校验错误, err=%q", pp.errMsg)
	}
	if pp.plan.Profile.Tools[0].Duration != 1860 {
		t.Fatalf("取消输入后已编辑时长应保留为 1860，got %d", pp.plan.Profile.Tools[0].Duration)
	}

	// 第二次 Esc：返回交付流程菜单。
	d.key("esc")
	if d.m.screen != screenFlow || d.m.page != nil {
		t.Fatalf("第二次 Esc 应返回交付流程: screen=%v page=%v", d.m.screen, d.m.page)
	}
}

// TestAppReviewEscCancelsReasonInputThenReturnsFlow 覆盖 Review Focus #5（Z5）：
// 复核页理由输入态第一次 Esc 仅取消输入并保留已选结论，第二次 Esc 返回交付流程菜单。
func TestAppReviewEscCancelsReasonInputThenReturnsFlow(t *testing.T) {
	fb := &fakeBackend{}
	cfg := newTestConfig(t, fb)
	d := &appDriver{t: t, m: NewApp(cfg)}
	d.step(tea.WindowSizeMsg{Width: 120, Height: 40})
	d.m = openMainMenu(t, d.m)

	d.key("d") // 交付流程菜单
	for i := 0; i < 4; i++ {
		d.key("down") // Z2 Z3 Z4 Z5
	}
	d.key("enter") // 进入 Z5
	if _, ok := d.m.page.(*reviewPage); !ok {
		t.Fatalf("应进入 Z5 复核页, got %T", d.m.page)
	}

	// 页面内已提交状态：选择结论通过。
	d.key("1")
	rp := d.m.page.(*reviewPage)
	if rp.verdict != contract.VerdictPass {
		t.Fatalf("1 应选择通过, verdict=%q", rp.verdict)
	}

	// 进入理由输入态。
	d.key("m")
	rp = d.m.page.(*reviewPage)
	if rp.inputMode != "reason" {
		t.Fatalf("m 应进入理由输入态, mode=%q", rp.inputMode)
	}

	// 第一次 Esc：仅取消输入，保留结论。
	d.key("esc")
	if d.m.screen != screenPage {
		t.Fatalf("第一次 Esc 不应离开 Z5: screen=%v", d.m.screen)
	}
	rp = d.m.page.(*reviewPage)
	if rp.inputMode != "" {
		t.Fatalf("第一次 Esc 应清空输入态, mode=%q", rp.inputMode)
	}
	if rp.input.Focused() {
		t.Fatalf("第一次 Esc 应使输入框失焦")
	}
	if rp.verdict != contract.VerdictPass {
		t.Fatalf("取消输入后结论应保留为通过, verdict=%q", rp.verdict)
	}

	// 第二次 Esc：返回交付流程菜单。
	d.key("esc")
	if d.m.screen != screenFlow || d.m.page != nil {
		t.Fatalf("第二次 Esc 应返回交付流程: screen=%v page=%v", d.m.screen, d.m.page)
	}
}
