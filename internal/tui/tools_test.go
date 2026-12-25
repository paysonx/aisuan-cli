package tui

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestToolMenuShowsFiveToolsInOrder(t *testing.T) {
	m := openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	m = appRune(t, m, "t")
	if m.screen != screenTools || m.toolsMenu == nil {
		t.Fatalf("t 应进入测试工具菜单: screen=%v", m.screen)
	}
	view := m.View()
	labels := []string{
		"GPU Burn 压力测试", "NVBandwidth 带宽测试", "DCGM 诊断",
		"NCCL 性能测试", "FieldDiag 现场诊断",
	}
	last := -1
	for _, l := range labels {
		i := strings.Index(view, l)
		if i < 0 {
			t.Fatalf("测试工具菜单缺少 %q:\n%s", l, view)
		}
		if i <= last {
			t.Fatalf("测试工具顺序错误（%q 应在前一项之后）:\n%s", l, view)
		}
		last = i
	}
	for _, name := range []string{"gpuburn", "nvbandwidth", "dcgm", "nccl-test", "fieldiag"} {
		if !strings.Contains(view, name) {
			t.Fatalf("测试工具菜单缺少类型名 %q:\n%s", name, view)
		}
	}
}

func TestToolMenuEnterOpensFormAndEscReturns(t *testing.T) {
	m := openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	m = appRune(t, m, "t")
	m = appKey(t, m, tea.KeyEnter) // 第 0 项 gpuburn
	if m.screen != screenToolForm || m.toolForm == nil {
		t.Fatalf("Enter 应进入参数表单: screen=%v", m.screen)
	}
	if m.toolForm.tool != "gpuburn" {
		t.Fatalf("第 0 项应为 gpuburn，got %q", m.toolForm.tool)
	}
	m = appKey(t, m, tea.KeyEsc)
	if m.screen != screenTools || m.toolForm != nil {
		t.Fatalf("表单 Esc 应返回工具列表: screen=%v", m.screen)
	}
	m = appKey(t, m, tea.KeyEsc)
	if m.screen != screenMain {
		t.Fatalf("工具列表 Esc 应返回主菜单: screen=%v", m.screen)
	}
}

func TestToolMenuNavigateClampAndEnter(t *testing.T) {
	m := openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	m = appRune(t, m, "t")
	for i := 0; i < 20; i++ {
		m = appKey(t, m, tea.KeyDown)
	}
	if m.toolsMenu.cursor != len(toolMenuItems)-1 {
		t.Fatalf("光标应夹在最后一项，got %d", m.toolsMenu.cursor)
	}
	m = appKey(t, m, tea.KeyEnter)
	if m.toolForm == nil || m.toolForm.tool != "fieldiag" {
		t.Fatalf("最后一项 Enter 应进入 fieldiag，got %v", m.toolForm)
	}
}

func TestToolFormFieldsAndDefaults(t *testing.T) {
	cases := []struct {
		tool     string
		wantKeys []string
	}{
		{"gpuburn", []string{"gpu_ids", "duration_sec", "timeout_min", "doubles", "tensor_cores", "start"}},
		{"nvbandwidth", []string{"gpu_ids", "timeout_min", "start"}},
		{"nccl-test", []string{"gpu_ids", "timeout_min", "start"}},
		{"dcgm", []string{"gpu_ids", "level", "timeout_min", "start"}},
		{"fieldiag", []string{"timeout_min", "start"}},
	}
	for _, c := range cases {
		f := newToolFormModel(c.tool, &fakeBackend{})
		if len(f.fields) != len(c.wantKeys) {
			t.Fatalf("%s 字段数=%d，want %d", c.tool, len(f.fields), len(c.wantKeys))
		}
		for i, k := range c.wantKeys {
			if f.fields[i].key != k {
				t.Fatalf("%s 字段[%d]=%q，want %q", c.tool, i, f.fields[i].key, k)
			}
		}
		if f.timeoutMin != "0" {
			t.Fatalf("%s 超时默认应为 \"0\"，got %q", c.tool, f.timeoutMin)
		}
		if c.tool == "dcgm" && f.dcgmLevel != "4" {
			t.Fatalf("dcgm 级别默认应为 \"4\"，got %q", f.dcgmLevel)
		}
	}
}

func TestValidateToolFormDefaults(t *testing.T) {
	f := newToolFormModel("gpuburn", &fakeBackend{})
	req, err := validateToolForm(f)
	if err != nil {
		t.Fatalf("gpuburn 空表单应合法: %v", err)
	}
	if !reflect.DeepEqual(req.GPUIds, []int{}) {
		t.Fatalf("空 GPU 应解析为 []int{}，got %v", req.GPUIds)
	}
	if req.DurationSec != nil {
		t.Fatalf("时长为空应 DurationSec=nil，got %v", *req.DurationSec)
	}
	if req.TimeoutMin != 0 {
		t.Fatalf("超时默认应为 0，got %d", req.TimeoutMin)
	}
	if req.Doubles || req.TensorCores {
		t.Fatal("开关默认应为关")
	}

	d := newToolFormModel("dcgm", &fakeBackend{})
	req, err = validateToolForm(d)
	if err != nil {
		t.Fatalf("dcgm 默认表单应合法: %v", err)
	}
	if req.DCGMLevel != 4 {
		t.Fatalf("dcgm 级别默认应为 4，got %d", req.DCGMLevel)
	}

	fi := newToolFormModel("fieldiag", &fakeBackend{})
	fi.gpuIDs = "0,1" // 应被忽略
	req, err = validateToolForm(fi)
	if err != nil {
		t.Fatalf("fieldiag 应合法: %v", err)
	}
	if len(req.GPUIds) != 0 {
		t.Fatalf("fieldiag 不应发送 GPU IDs，got %v", req.GPUIds)
	}
}

func TestValidateToolFormValid(t *testing.T) {
	f := newToolFormModel("gpuburn", &fakeBackend{})
	f.gpuIDs = "0,1"
	f.durationSec = "60"
	f.timeoutMin = "30"
	f.doubles = true
	f.tensorCores = true
	req, err := validateToolForm(f)
	if err != nil {
		t.Fatalf("合法 gpuburn 应通过: %v", err)
	}
	if !reflect.DeepEqual(req.GPUIds, []int{0, 1}) {
		t.Fatalf("GPUIds=%v，want [0 1]", req.GPUIds)
	}
	if req.TimeoutMin != 30 {
		t.Fatalf("TimeoutMin=%d，want 30", req.TimeoutMin)
	}
	if req.DurationSec == nil || *req.DurationSec != 60 {
		t.Fatalf("DurationSec=%v，want 60", req.DurationSec)
	}
	if !req.Doubles || !req.TensorCores {
		t.Fatal("doubles/tensor_cores 应为 true")
	}
	if req.DCGMLevel != 0 {
		t.Fatalf("gpuburn 不应设置 DCGMLevel，got %d", req.DCGMLevel)
	}
}

func TestValidateToolFormErrors(t *testing.T) {
	cases := []struct {
		name      string
		tool      string
		mutate    func(m *toolFormModel)
		wantField string
		wantSub   string
	}{
		{"gpu empty segment", "gpuburn", func(m *toolFormModel) { m.gpuIDs = "0,,1" }, "gpu_ids", "存在空段"},
		{"gpu negative", "gpuburn", func(m *toolFormModel) { m.gpuIDs = "-1" }, "gpu_ids", "不能为负数"},
		{"gpu duplicate", "gpuburn", func(m *toolFormModel) { m.gpuIDs = "0,0" }, "gpu_ids", "重复"},
		{"gpu non-numeric", "gpuburn", func(m *toolFormModel) { m.gpuIDs = "a" }, "gpu_ids", "必须是非负整数"},
		{"duration zero", "gpuburn", func(m *toolFormModel) { m.durationSec = "0" }, "duration_sec", "时长必须为正整数（秒）"},
		{"duration non-numeric", "gpuburn", func(m *toolFormModel) { m.durationSec = "abc" }, "duration_sec", "时长必须为正整数（秒）"},
		{"duration negative", "gpuburn", func(m *toolFormModel) { m.durationSec = "-5" }, "duration_sec", "时长必须为正整数（秒）"},
		{"timeout negative", "gpuburn", func(m *toolFormModel) { m.timeoutMin = "-1" }, "timeout_min", "超时时间不能为负数"},
		{"dcgm level zero", "dcgm", func(m *toolFormModel) { m.dcgmLevel = "0" }, "level", "诊断级别必须为 1-4 的整数"},
		{"dcgm level five", "dcgm", func(m *toolFormModel) { m.dcgmLevel = "5" }, "level", "诊断级别必须为 1-4 的整数"},
		{"dcgm level non-numeric", "dcgm", func(m *toolFormModel) { m.dcgmLevel = "abc" }, "level", "诊断级别必须为 1-4 的整数"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newToolFormModel(c.tool, &fakeBackend{})
			c.mutate(f)
			_, err := validateToolForm(f)
			if err == nil {
				t.Fatalf("期望校验失败")
			}
			if !strings.Contains(err.Error(), c.wantSub) {
				t.Fatalf("错误 %q 未包含 %q", err.Error(), c.wantSub)
			}
			if got := fieldOf(err); got != c.wantField {
				t.Fatalf("错误字段=%q，want %q", got, c.wantField)
			}
		})
	}
}

func TestToolFormEditingEsc(t *testing.T) {
	m := openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	m = appRune(t, m, "t")
	m = appKey(t, m, tea.KeyEnter) // gpuburn，光标在 gpu_ids
	m = appKey(t, m, tea.KeyEnter) // 进入编辑
	if !m.toolForm.editing {
		t.Fatal("Enter 应进入文本编辑态")
	}
	m = appKey(t, m, tea.KeyEsc) // 第一次 Esc 仅退出编辑态
	if m.screen != screenToolForm || m.toolForm.editing {
		t.Fatalf("第一次 Esc 应仅退出编辑态: screen=%v editing=%v", m.screen, m.toolForm.editing)
	}
	m = appKey(t, m, tea.KeyEsc) // 第二次 Esc 返回工具列表
	if m.screen != screenTools || m.toolForm != nil {
		t.Fatalf("第二次 Esc 应返回工具列表: screen=%v", m.screen)
	}
}

func TestToolFormConfirmDefaultCancel(t *testing.T) {
	fb := &fakeBackend{}
	m := openMainMenu(t, appResize(t, NewApp(newTestConfig(t, fb)), 120, 40))
	m = appRune(t, m, "t")
	m = appKey(t, m, tea.KeyEnter) // gpuburn
	for i := 0; i < 5; i++ {
		m = appKey(t, m, tea.KeyDown) // 光标到"开始测试"
	}
	m = appKey(t, m, tea.KeyEnter)
	if !m.toolForm.confirming {
		t.Fatal("点击开始后应进入确认态")
	}
	// n 取消，不调用 backend
	m = appRune(t, m, "n")
	if m.toolForm.confirming {
		t.Fatal("n 应退出确认态")
	}
	if fb.startToolCalls != 0 {
		t.Fatalf("n 取消不应调用 StartTestTool，got %d", fb.startToolCalls)
	}
	// Enter 等同于取消
	m = appKey(t, m, tea.KeyEnter)
	m = appKey(t, m, tea.KeyEnter)
	if fb.startToolCalls != 0 {
		t.Fatalf("Enter 取消不应调用 StartTestTool，got %d", fb.startToolCalls)
	}
	// Esc 等同于取消，且留在表单
	m = appKey(t, m, tea.KeyEnter)
	m = appKey(t, m, tea.KeyEsc)
	if m.screen != screenToolForm {
		t.Fatalf("确认态 Esc 应留在表单: screen=%v", m.screen)
	}
	if fb.startToolCalls != 0 {
		t.Fatalf("Esc 取消不应调用 StartTestTool，got %d", fb.startToolCalls)
	}
}

func TestToolFormStartSuccess(t *testing.T) {
	fb := &fakeBackend{startToolID: "task-abc"}
	m := openMainMenu(t, appResize(t, NewApp(newTestConfig(t, fb)), 120, 40))
	m = appRune(t, m, "t")
	m = appKey(t, m, tea.KeyEnter) // gpuburn
	// 输入 GPU 编号 0,1
	m = appKey(t, m, tea.KeyEnter)
	m = appRune(t, m, "0")
	m = appRune(t, m, ",")
	m = appRune(t, m, "1")
	m = appKey(t, m, tea.KeyEnter)
	for i := 0; i < 5; i++ {
		m = appKey(t, m, tea.KeyDown)
	}
	m = appKey(t, m, tea.KeyEnter) // 校验 + 确认
	out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	m = out.(appModel)
	if cmd == nil {
		t.Fatal("y 应产生启动命令")
	}
	msg := cmd().(toolStartMsg)
	if msg.taskID != "task-abc" || msg.err != nil {
		t.Fatalf("toolStartMsg = %+v", msg)
	}
	out2, _ := m.Update(msg)
	m2 := out2.(appModel)
	if m2.screen != screenTaskLog || m2.taskLog == nil {
		t.Fatalf("成功应切换到任务日志页: screen=%v", m2.screen)
	}
	view := m2.View()
	if !strings.Contains(view, "测试工具 › GPU Burn 压力测试 · 任务 task-abc") {
		t.Fatalf("任务日志标题缺失:\n%s", view)
	}
	if !strings.Contains(view, "可在历史日志 › 压测任务再次查看") {
		t.Fatalf("缺少历史日志提示:\n%s", view)
	}
	if fb.startToolCalls != 1 {
		t.Fatalf("StartTestTool 应恰好调用 1 次，got %d", fb.startToolCalls)
	}
	if fb.startCalls != 0 {
		t.Fatalf("不应调用 StartStress，got %d", fb.startCalls)
	}
	if !reflect.DeepEqual(fb.lastToolReq.GPUIds, []int{0, 1}) {
		t.Fatalf("lastToolReq.GPUIds=%v，want [0 1]", fb.lastToolReq.GPUIds)
	}
	m2 = appKey(t, m2, tea.KeyEsc)
	if m2.screen != screenTools {
		t.Fatalf("任务日志 Esc 应返回工具列表: screen=%v", m2.screen)
	}
}

func TestToolFormStartFailureKeepsForm(t *testing.T) {
	fb := &fakeBackend{startToolErr: errors.New("systemd 启动失败: permission denied")}
	m := openMainMenu(t, appResize(t, NewApp(newTestConfig(t, fb)), 120, 40))
	m = appRune(t, m, "t")
	m = appKey(t, m, tea.KeyEnter) // gpuburn
	m = appKey(t, m, tea.KeyEnter)
	m = appRune(t, m, "0")
	m = appKey(t, m, tea.KeyEnter)
	for i := 0; i < 5; i++ {
		m = appKey(t, m, tea.KeyDown)
	}
	m = appKey(t, m, tea.KeyEnter)
	out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	m = out.(appModel)
	if cmd == nil {
		t.Fatal("y 应产生启动命令")
	}
	msg := cmd().(toolStartMsg)
	out2, _ := m.Update(msg)
	m2 := out2.(appModel)
	if m2.screen != screenToolForm || m2.toolForm == nil {
		t.Fatalf("失败应留在表单: screen=%v", m2.screen)
	}
	if m2.toolForm.gpuIDs != "0" {
		t.Fatalf("失败应保留已输入值，got %q", m2.toolForm.gpuIDs)
	}
	view := m2.View()
	if !strings.Contains(view, "permission denied") {
		t.Fatalf("应显示完整错误:\n%s", view)
	}
}

func TestToolFormSubmitDisablesRepeat(t *testing.T) {
	fb := &fakeBackend{}
	m := openMainMenu(t, appResize(t, NewApp(newTestConfig(t, fb)), 120, 40))
	m = appRune(t, m, "t")
	m = appKey(t, m, tea.KeyEnter) // gpuburn
	for i := 0; i < 5; i++ {
		m = appKey(t, m, tea.KeyDown)
	}
	m = appKey(t, m, tea.KeyEnter)
	out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	m = out.(appModel)
	if cmd == nil {
		t.Fatal("y 应产生启动命令")
	}
	if !m.toolForm.submitting {
		t.Fatal("y 后应进入提交态")
	}
	// 重复 y/Enter 不产生新命令
	out2, cmd2 := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	m2 := out2.(appModel)
	if cmd2 != nil {
		t.Fatal("提交中重复 y 不应产生命令")
	}
	// 提交中 Esc 不切页
	m3 := appKey(t, m2, tea.KeyEsc)
	if m3.screen != screenToolForm {
		t.Fatalf("提交中 Esc 不应切页: screen=%v", m3.screen)
	}
	msg := cmd().(toolStartMsg)
	out3, _ := m3.Update(msg)
	m4 := out3.(appModel)
	if m4.screen != screenTaskLog {
		t.Fatalf("提交完成后应切换任务日志页: screen=%v", m4.screen)
	}
	if fb.startToolCalls != 1 {
		t.Fatalf("StartTestTool 应恰好调用 1 次，got %d", fb.startToolCalls)
	}
}

func TestToolFormStaleResponseDropped(t *testing.T) {
	fb := &fakeBackend{}
	m := openMainMenu(t, appResize(t, NewApp(newTestConfig(t, fb)), 120, 40))
	m = appRune(t, m, "t")
	m = appKey(t, m, tea.KeyEnter) // gpuburn
	for i := 0; i < 5; i++ {
		m = appKey(t, m, tea.KeyDown)
	}
	m = appKey(t, m, tea.KeyEnter)
	out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	m = out.(appModel)
	real := cmd().(toolStartMsg)

	// token 不匹配的迟到响应应被丢弃
	stale := toolStartMsg{form: real.form, token: real.token + 1, taskID: "other", err: nil}
	out2, _ := m.Update(stale)
	m2 := out2.(appModel)
	if m2.screen != screenToolForm || m2.taskLog != nil {
		t.Fatalf("token 不匹配的响应应被丢弃: screen=%v", m2.screen)
	}

	// 离开表单（表单被替换）后，旧表单响应应被丢弃，不切换页面
	m3 := m2
	m3.toolForm = newToolFormModel("dcgm", fb)
	out3, _ := m3.Update(real)
	m4 := out3.(appModel)
	if m4.screen != screenToolForm || m4.taskLog != nil {
		t.Fatalf("离开表单后的迟到响应应被丢弃: screen=%v", m4.screen)
	}
	if m4.toolForm == nil || m4.toolForm.tool != "dcgm" {
		t.Fatal("迟到响应不应替换当前表单")
	}
}
