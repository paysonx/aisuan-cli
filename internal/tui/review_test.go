package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/contract"
)

func okMeasure(v any, unit string) contract.Measurement {
	return contract.NewMeasurement(v, unit, "test", contract.StatusOK, "")
}

func gpuReport(name string, temp float64, extra map[string]any) *contract.Report {
	data := map[string]any{
		"name": okMeasure(name, ""),
		"temp": okMeasure(temp, "°C"),
	}
	for k, v := range extra {
		data[k] = v
	}
	return &contract.Report{
		SchemaVersion: "1.0",
		Mode:          contract.ModeReal,
		Modules: map[string]*contract.Module{
			"gpu": {Status: contract.ModuleOK, Data: data},
		},
	}
}

func reviewUpdate(t *testing.T, p *reviewPage, msg tea.Msg) (*reviewPage, tea.Cmd) {
	t.Helper()
	out, cmd := p.Update(msg)
	np, ok := out.(*reviewPage)
	if !ok {
		t.Fatalf("Update 返回类型错误: %T", out)
	}
	return np, cmd
}

func reviewKey(t *testing.T, p *reviewPage, k tea.KeyMsg) (*reviewPage, tea.Cmd) {
	t.Helper()
	return reviewUpdate(t, p, k)
}

func reviewRune(t *testing.T, p *reviewPage, s string) (*reviewPage, tea.Cmd) {
	t.Helper()
	return reviewKey(t, p, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
}

func reviewFixedCfg(t *testing.T, fb *fakeBackend) Config {
	t.Helper()
	cfg := newTestConfig(t, fb)
	cfg.Now = func() time.Time { return time.Date(2026, 12, 22, 10, 30, 0, 0, time.UTC) }
	return cfg
}

func reviewReadyPage(t *testing.T, fb *fakeBackend) *reviewPage {
	t.Helper()
	if fb.reports == nil {
		fb.reports = map[string]*contract.Report{}
	}
	if _, ok := fb.reports["collect-1"]; !ok {
		fb.reports["collect-1"] = gpuReport("A100", 60, nil)
	}
	if _, ok := fb.reports["collect-2"]; !ok {
		fb.reports["collect-2"] = gpuReport("A100", 65, map[string]any{
			"power": okMeasure(250, "W"),
		})
	}
	return newReviewPage(reviewFixedCfg(t, fb)).(*reviewPage)
}

func TestCompareReportsDiffMarksAndModuleScope(t *testing.T) {
	before := &contract.Report{Modules: map[string]*contract.Module{
		"gpu": {Status: contract.ModuleOK, Data: map[string]any{
			"name":    okMeasure("A100", ""),
			"temp":    okMeasure(60, "°C"),
			"removed": okMeasure("old", ""),
		}},
		"cpu": {Status: contract.ModuleOK, Data: map[string]any{"model": okMeasure("Xeon", "")}},
	}}
	after := &contract.Report{Modules: map[string]*contract.Module{
		"gpu": {Status: contract.ModuleOK, Data: map[string]any{
			"name":  okMeasure("A100", ""),
			"temp":  okMeasure(65, "°C"),
			"added": okMeasure("new", ""),
		}},
	}}
	rows := compareReports(before, after)
	byKey := map[string]diffRow{}
	for _, r := range rows {
		byKey[r.Key] = r
	}
	if len(byKey) != 4 {
		t.Fatalf("应只对比二次采集包含的 gpu 模块 4 个字段，got %+v", rows)
	}
	if r := byKey["gpu.name"]; r.Kind != diffSame || r.Mark() != "" || !strings.Contains(r.Display(), "A100") {
		t.Fatalf("相同字段应不标差异: %+v", r)
	}
	if r := byKey["gpu.temp"]; r.Kind != diffChanged || r.Mark() != "[差异]" || !strings.Contains(r.Display(), "前=60 °C → 后=65 °C") {
		t.Fatalf("变化字段应标 [差异]: %+v", r)
	}
	if r := byKey["gpu.added"]; r.Kind != diffAdded || r.Mark() != "[新增]" || !strings.Contains(r.Display(), "后=new") {
		t.Fatalf("新增字段应标 [新增]: %+v", r)
	}
	if r := byKey["gpu.removed"]; r.Kind != diffRemoved || r.Mark() != "[仅前次]" || !strings.Contains(r.Display(), "前=old") {
		t.Fatalf("缺失字段应标 [仅前次]: %+v", r)
	}
	for _, r := range rows {
		if strings.HasPrefix(r.Key, "cpu.") {
			t.Fatalf("不应比较未二次采集的 cpu 模块: %+v", r)
		}
	}
	// 不存在的 before 报告：全部视为新增。
	rowsNil := compareReports(nil, after)
	if len(rowsNil) != 3 {
		t.Fatalf("before 为空时应有 3 行新增，got %+v", rowsNil)
	}
	for _, r := range rowsNil {
		if r.Kind != diffAdded {
			t.Fatalf("before 为空应全部为新增: %+v", r)
		}
	}
}

func TestReviewInitialNoAutoVerdictAndValidation(t *testing.T) {
	p := newReviewPage(reviewFixedCfg(t, &fakeBackend{})).(*reviewPage)
	v := p.View(120, 30)
	for _, want := range []string{
		"Z5 复核确认", "二次采集: 尚未完成（按 g 采集 GPU 模块并写入 collect-2）",
		"前后对比（collect-1 → collect-2，仅对比二次采集模块）", "暂无对比数据",
		"人工复核（机器不自动生成结论，必须人工选择并填写经办人）",
		"[ ] 通过", "[ ] 不通过", "[ ] 暂缓", "当前选择: 尚未选择",
		"经办人: 未填写（按 e 输入）", "理由: 未填写（按 m 输入）",
	} {
		if !strings.Contains(v, want) {
			t.Fatalf("初始视图缺少 %q:\n%s", want, v)
		}
	}
	if p.verdict != "" {
		t.Fatalf("不得自动生成结论，got verdict=%q", p.verdict)
	}
	// 未二次采集直接 Enter 应拒绝。
	p, cmd := reviewKey(t, p, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil || !strings.Contains(p.View(120, 30), "请先完成 GPU 二次采集（按 g）") {
		t.Fatalf("未二次采集不应允许提交:\n%s", p.View(120, 30))
	}
	// 选结论未填经办人时应拒绝（需要先有二次采集）。
	fb := &fakeBackend{reports: map[string]*contract.Report{}}
	p2 := reviewReadyPage(t, fb)
	p2, _ = reviewRune(t, p2, "2")
	p2, cmd = reviewKey(t, p2, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil || !strings.Contains(p2.View(120, 30), "经办人不能为空，请按 e 输入经办人") {
		t.Fatalf("缺经办人不应允许提交:\n%s", p2.View(120, 30))
	}
}

func TestReviewSecondCollectFlowAndDiffView(t *testing.T) {
	fb := &fakeBackend{
		secondArt:    "/tmp/run/collect-2",
		secondReport: gpuReport("A100", 66, map[string]any{"power": okMeasure(260, "W")}),
		reports: map[string]*contract.Report{
			"collect-1": gpuReport("A100", 60, nil),
		},
	}
	p := newReviewPage(reviewFixedCfg(t, fb)).(*reviewPage)
	if p.secondDone {
		t.Fatalf("构造时不应误判已二次采集")
	}
	p, cmd := reviewRune(t, p, "g")
	if cmd == nil || !p.busy {
		t.Fatalf("g 应进入二次采集中并返回命令")
	}
	if !strings.Contains(p.View(120, 30), "正在执行 GPU 二次采集…") {
		t.Fatalf("应显示采集中提示:\n%s", p.View(120, 30))
	}
	msg := cmd()
	if _, ok := msg.(secondCollectDoneMsg); !ok {
		t.Fatalf("g 命令应返回 secondCollectDoneMsg，got %T", msg)
	}
	if fb.secondCalls != 1 {
		t.Fatalf("SecondCollect 调用次数 = %d, want 1", fb.secondCalls)
	}
	p, _ = reviewUpdate(t, p, msg)
	v := p.View(120, 30)
	for _, want := range []string{
		"二次采集: 已完成（collect-2，仅 GPU 模块）",
		"二次采集产物: /tmp/run/collect-2",
		"二次采集完成，已写入 /tmp/run/collect-2",
		"gpu.temp: 前=60 °C → 后=66 °C",
		"[差异] gpu.temp",
		"[新增] gpu.power",
		"gpu.name: A100",
	} {
		if !strings.Contains(v, want) {
			t.Fatalf("二次采集后视图缺少 %q:\n%s", want, v)
		}
	}
	// 二次采集不得自动生成结论。
	if p.verdict != "" || p.reviewer != "" {
		t.Fatalf("二次采集后不得自动填结论或经办人: verdict=%q reviewer=%q", p.verdict, p.reviewer)
	}
}

func TestReviewSecondCollectResumeAndErrors(t *testing.T) {
	// 已有 collect-2 时构造即恢复对比。
	p := reviewReadyPage(t, &fakeBackend{})
	if !p.secondDone || len(p.rows) == 0 {
		t.Fatalf("已有 collect-2 应恢复二次采集与对比: done=%v rows=%d", p.secondDone, len(p.rows))
	}
	if !strings.Contains(p.View(120, 30), "二次采集: 已完成") || !strings.Contains(p.View(120, 30), "[差异] gpu.temp") {
		t.Fatalf("恢复视图未展示对比:\n%s", p.View(120, 30))
	}

	// SecondCollect 失败。
	fb := &fakeBackend{secondErr: errors.New("nvidia-smi 失败")}
	p2 := newReviewPage(reviewFixedCfg(t, fb)).(*reviewPage)
	p2, cmd := reviewRune(t, p2, "g")
	p2, _ = reviewUpdate(t, p2, cmd())
	if p2.secondDone || p2.busy || !strings.Contains(p2.View(120, 30), "二次采集失败: nvidia-smi 失败") {
		t.Fatalf("二次采集失败状态错误:\n%s", p2.View(120, 30))
	}

	// 读取 collect-1 报告失败。
	fb2 := &fakeBackend{reports: map[string]*contract.Report{
		"collect-2": gpuReport("A100", 66, nil),
	}}
	p3 := newReviewPage(reviewFixedCfg(t, fb2)).(*reviewPage)
	if p3.secondDone {
		t.Fatalf("缺少 collect-1 时不应标记二次采集成功")
	}
	p3, cmd = reviewRune(t, p3, "g")
	p3, _ = reviewUpdate(t, p3, cmd())
	if p3.secondDone || !strings.Contains(p3.View(120, 30), "读取 collect-1 报告失败") {
		t.Fatalf("缺少 collect-1 应报错:\n%s", p3.View(120, 30))
	}

	// SecondCollect 成功但 collect-2 报告读取失败。
	fb3 := &fakeBackend{secondArt: "/tmp/collect-2", reports: map[string]*contract.Report{
		"collect-1": gpuReport("A100", 60, nil),
	}}
	p4 := newReviewPage(reviewFixedCfg(t, fb3)).(*reviewPage)
	p4, cmd = reviewRune(t, p4, "g")
	p4, _ = reviewUpdate(t, p4, cmd())
	v4 := p4.View(120, 30)
	if p4.secondDone || !strings.Contains(v4, "读取 collect-2 报告失败") || !strings.Contains(v4, "/tmp/collect-2") {
		t.Fatalf("collect-2 读取失败应提示并保留产物路径:\n%s", v4)
	}
}

func TestReviewVerdictInputsSubmitAndRecord(t *testing.T) {
	for _, tc := range []struct {
		key  string
		want contract.Verdict
	}{
		{"1", contract.VerdictPass},
		{"2", contract.VerdictFail},
		{"3", contract.VerdictHold},
	} {
		t.Run(string(tc.want), func(t *testing.T) {
			p := reviewReadyPage(t, &fakeBackend{})
			p, _ = reviewRune(t, p, tc.key)
			if p.verdict != tc.want {
				t.Fatalf("按 %s 后 verdict=%q, want %q", tc.key, p.verdict, tc.want)
			}
			// 选择结论后还应有经办人，不得自动提交。
			if p.reviewer != "" {
				t.Fatalf("不得自动填写经办人")
			}
			v := p.View(120, 30)
			if !strings.Contains(v, "当前选择: "+tc.want.Label()) {
				t.Fatalf("视图未显示当前选择:\n%s", v)
			}

			// 经办人输入：空值被拒绝。
			p, _ = reviewRune(t, p, "e")
			if p.inputMode != "reviewer" {
				t.Fatalf("e 应进入经办人输入")
			}
			p.input.SetValue("   ")
			p, _ = reviewKey(t, p, tea.KeyMsg{Type: tea.KeyEnter})
			if p.inputMode != "reviewer" || p.reviewer != "" || !strings.Contains(p.View(120, 30), "经办人不能为空") {
				t.Fatalf("空经办人应被拒绝并保留输入:\n%s", p.View(120, 30))
			}
			p.input.SetValue("  张三 ")
			p, _ = reviewKey(t, p, tea.KeyMsg{Type: tea.KeyEnter})
			if p.inputMode != "" || p.reviewer != "张三" {
				t.Fatalf("经办人应去空白后保存，got mode=%q reviewer=%q", p.inputMode, p.reviewer)
			}
			// 理由输入。
			p, _ = reviewRune(t, p, "m")
			if p.inputMode != "reason" {
				t.Fatalf("m 应进入理由输入")
			}
			p.input.SetValue("显卡温度偏高")
			p, _ = reviewKey(t, p, tea.KeyMsg{Type: tea.KeyEnter})
			if p.inputMode != "" || p.reason != "显卡温度偏高" {
				t.Fatalf("理由保存失败: mode=%q reason=%q", p.inputMode, p.reason)
			}
			v = p.View(120, 30)
			for _, want := range []string{"经办人: 张三", "理由: 显卡温度偏高", "当前选择: " + tc.want.Label()} {
				if !strings.Contains(v, want) {
					t.Fatalf("填写后视图缺少 %q:\n%s", want, v)
				}
			}
			// Enter 提交 → phaseCompleteMsg 携带人工结论与经办人。
			p, cmd := reviewKey(t, p, tea.KeyMsg{Type: tea.KeyEnter})
			if cmd == nil {
				t.Fatalf("满足条件后 Enter 应发出提交命令")
			}
			comp, ok := cmd().(phaseCompleteMsg)
			if !ok {
				t.Fatalf("提交命令应返回 phaseCompleteMsg")
			}
			if comp.phase != contract.PhaseReview || comp.review == nil {
				t.Fatalf("phaseCompleteMsg 错误: %+v", comp)
			}
			if comp.review.Verdict != tc.want || comp.review.Reviewer != "张三" || comp.review.Reason != "显卡温度偏高" {
				t.Fatalf("ReviewRecord 错误: %+v", comp.review)
			}
			if comp.review.ReviewedAt != "2026-12-22T10:30:00Z" {
				t.Fatalf("ReviewedAt 应使用注入时钟，got %q", comp.review.ReviewedAt)
			}
			if !strings.Contains(comp.detail, "人工复核结论: "+tc.want.Label()) || !strings.Contains(comp.detail, "经办人: 张三") || !strings.Contains(comp.detail, "理由: 显卡温度偏高") {
				t.Fatalf("detail 错误: %q", comp.detail)
			}
		})
	}
}

func TestReviewVerdictRequiredBeforeSubmit(t *testing.T) {
	p := reviewReadyPage(t, &fakeBackend{})
	p, _ = reviewRune(t, p, "e")
	p.input.SetValue("李四")
	p, _ = reviewKey(t, p, tea.KeyMsg{Type: tea.KeyEnter})
	p, cmd := reviewKey(t, p, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil || !strings.Contains(p.View(120, 30), "请先选择复核结论（1 通过 / 2 不通过 / 3 暂缓）") {
		t.Fatalf("未选择结论不应允许提交:\n%s", p.View(120, 30))
	}
}

func TestReviewCompareScroll(t *testing.T) {
	extra := map[string]any{}
	for _, k := range []string{"f1", "f2", "f3", "f4", "f5", "f6", "f7", "f8"} {
		extra[k] = okMeasure(k+"-value", "")
	}
	fb := &fakeBackend{reports: map[string]*contract.Report{
		"collect-1": gpuReport("A100", 60, nil),
		"collect-2": gpuReport("A100", 70, extra),
	}}
	p := newReviewPage(reviewFixedCfg(t, fb)).(*reviewPage)
	// 小高度只显示部分对比行，并显示滚动指示。
	v := p.View(120, 17)
	if !strings.Contains(v, "第 1–3 行 / 共 10 行") || strings.Contains(v, "gpu.f8") {
		t.Fatalf("小窗口应只显示前几行并带滚动指示:\n%s", v)
	}
	if !strings.Contains(v, "gpu.f1") {
		t.Fatalf("首屏应展示排在前面的对比行:\n%s", v)
	}
	// 向下翻页后能看到后面的字段。
	for i := 0; i < 10; i++ {
		p, _ = reviewRune(t, p, "j")
	}
	v = p.View(120, 17)
	if !strings.Contains(v, "gpu.f8") || !strings.Contains(v, "gpu.temp") || !strings.Contains(v, "[差异] gpu.temp") {
		t.Fatalf("滚动到底应看到最后字段与差异行:\n%s", v)
	}
	if p.scroll < 0 {
		t.Fatalf("scroll 不应为负")
	}
}
