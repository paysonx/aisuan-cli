package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"aisuan/internal/cli"
	"aisuan/internal/contract"
)

func TestSystemMenuItemsFixedOrder(t *testing.T) {
	want := []struct {
		label  string
		hasSub bool
	}{
		{"OEM 厂商信息", false},
		{"处理器 CPU", false},
		{"内存 Memory", false},
		{"GPU 显卡", true},
		{"磁盘 Disk", false},
		{"RAID 阵列", false},
		{"网络 Network", false},
		{"BMC 管理控制器", false},
		{"电源 PSU", false},
	}
	if len(systemMenuItems) != len(want) {
		t.Fatalf("系统信息菜单项数量 = %d, want %d", len(systemMenuItems), len(want))
	}
	for i, w := range want {
		if systemMenuItems[i].label != w.label || systemMenuItems[i].hasSub != w.hasSub {
			t.Fatalf("第 %d 项 = %q hasSub=%v, want %q hasSub=%v",
				i, systemMenuItems[i].label, systemMenuItems[i].hasSub, w.label, w.hasSub)
		}
	}
}

func TestSystemMenuQuitsOnQAndFooterHint(t *testing.T) {
	m := enterSystemMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	view := m.View()
	for _, want := range []string{"Esc 返回主菜单", "q 退出"} {
		if !strings.Contains(view, want) {
			t.Fatalf("系统信息菜单缺少 %q:\n%s", want, view)
		}
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if cmd == nil || cmd() != tea.Quit() {
		t.Fatal("系统信息硬件列表按 q 应退出")
	}
}

func TestGPUMenuItemsFixedOrder(t *testing.T) {
	want := []struct{ section, label string }{
		{"info", "GPU 基础信息"},
		{"nvlink", "NVLink 链路状态"},
		{"topo", "GPU 互联拓扑"},
		{"p2p", "P2P 通信矩阵"},
		{"ecc", "ECC 错误统计"},
	}
	if len(gpuMenuItems) != len(want) {
		t.Fatalf("GPU 子菜单项数量 = %d, want %d", len(gpuMenuItems), len(want))
	}
	for i, w := range want {
		if gpuMenuItems[i].section != w.section || gpuMenuItems[i].label != w.label {
			t.Fatalf("第 %d 项 = {%q %q}, want {%q %q}",
				i, gpuMenuItems[i].section, gpuMenuItems[i].label, w.section, w.label)
		}
	}
}

func TestSystemMenuRendersNineItemsAndGPUArrow(t *testing.T) {
	m := enterSystemMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	if m.screen != screenSystem || m.systemMenu == nil {
		t.Fatalf("应进入系统信息菜单: screen=%v", m.screen)
	}
	view := m.View()
	for _, want := range []string{
		"处理器 CPU", "内存 Memory", "磁盘 Disk", "网络 Network", "GPU 显卡",
		"BMC 管理控制器", "RAID 阵列", "OEM 厂商信息", "电源 PSU", "Esc 返回主菜单", "q 退出",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("系统信息菜单缺少 %q:\n%s", want, view)
		}
	}
	if !strings.Contains(view, "GPU 显卡 ▸") {
		t.Fatalf("GPU 项应带 ▸ 标记:\n%s", view)
	}
	if strings.Contains(view, "全部硬件") {
		t.Fatalf("系统信息菜单不应出现全部硬件入口:\n%s", view)
	}
}

func TestGPUMenuEscHierarchy(t *testing.T) {
	fb := &fakeBackend{}
	m := enterSystemMenu(t, appResize(t, NewApp(newTestConfig(t, fb)), 120, 40))
	for i := 0; i < 3; i++ {
		m = appKey(t, m, tea.KeyDown)
	}
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	if m.screen != screenGPU || m.gpuMenu == nil {
		t.Fatalf("Enter GPU 项应进入 GPU 子菜单: screen=%v", m.screen)
	}
	view := m.View()
	for _, want := range []string{"GPU 基础信息", "NVLink 链路状态", "GPU 互联拓扑", "P2P 通信矩阵", "ECC 错误统计"} {
		if !strings.Contains(view, want) {
			t.Fatalf("GPU 子菜单缺少 %q:\n%s", want, view)
		}
	}
	// GPU Esc → 系统信息
	m = appKey(t, m, tea.KeyEsc)
	if m.screen != screenSystem {
		t.Fatalf("GPU Esc 应回系统信息菜单: screen=%v", m.screen)
	}
	// 系统信息 Esc → 主菜单
	m = appKey(t, m, tea.KeyEsc)
	if m.screen != screenMain {
		t.Fatalf("系统信息 Esc 应回主菜单: screen=%v", m.screen)
	}
}

func TestSystemResultEscReturnsToSystem(t *testing.T) {
	fb := &fakeBackend{queryHWResult: HardwareResult{Status: contract.ModuleOK, Text: "cpu data"}}
	m := enterSystemMenu(t, appResize(t, NewApp(newTestConfig(t, fb)), 120, 40))
	m = appKey(t, m, tea.KeyDown)
	out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	if cmd == nil {
		t.Fatal("进入结果页应返回查询命令")
	}
	if m.screen != screenHWResult || m.hwPage == nil {
		t.Fatalf("应进入结果页: screen=%v", m.screen)
	}
	if !strings.Contains(m.View(), "系统信息 › 处理器 CPU") {
		t.Fatalf("结果标题错误:\n%s", m.View())
	}
	m = appKey(t, m, tea.KeyEsc)
	if m.screen != screenSystem {
		t.Fatalf("结果页 Esc 应回系统信息菜单: screen=%v", m.screen)
	}
}

func TestGPUResultTitleAndEscReturnsToGPU(t *testing.T) {
	fb := &fakeBackend{queryHWResult: HardwareResult{Status: contract.ModuleOK, Text: "gpu info"}}
	m := enterSystemMenu(t, appResize(t, NewApp(newTestConfig(t, fb)), 120, 40))
	for i := 0; i < 3; i++ {
		m = appKey(t, m, tea.KeyDown)
	}
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	if cmd == nil || m.screen != screenHWResult || m.hwPage == nil {
		t.Fatalf("应进入 GPU 结果页: screen=%v", m.screen)
	}
	if !strings.Contains(m.View(), "系统信息 › GPU 显卡 › GPU 基础信息") {
		t.Fatalf("GPU 结果标题错误:\n%s", m.View())
	}
	m = appKey(t, m, tea.KeyEsc)
	if m.screen != screenGPU {
		t.Fatalf("GPU 结果页 Esc 应回 GPU 子菜单: screen=%v", m.screen)
	}
}

func TestHardwareResultStatusesRender(t *testing.T) {
	cases := []struct {
		status contract.ModuleStatus
		label  string
	}{
		{contract.ModuleOK, "完成"},
		{contract.ModulePartial, "部分异常"},
		{contract.ModuleMissing, "缺失"},
		{contract.ModuleError, "失败"},
	}
	for _, c := range cases {
		c := c
		t.Run(string(c.status), func(t *testing.T) {
			fb := &fakeBackend{queryHWResult: HardwareResult{Status: c.status, Text: "模块数据文本\n第二行"}}
			p := newHardwareResultPage(fb, "cpu", "", "系统信息 › 处理器 CPU", screenSystem)
			cmd := p.startQuery()
			p2, _ := p.Update(cmd())
			p = p2
			view := p.View(100, 30)
			if !strings.Contains(view, "状态: "+c.label) {
				t.Fatalf("状态文案缺失 %q:\n%s", "状态: "+c.label, view)
			}
			if !strings.Contains(view, "模块数据文本") || !strings.Contains(view, "第二行") {
				t.Fatalf("结果文本缺失:\n%s", view)
			}
		})
	}
}

func TestHardwareResultGlobalErrorShows(t *testing.T) {
	fb := &fakeBackend{queryHWErr: errors.New("无法访问 /dev/nvidiactl")}
	p := newHardwareResultPage(fb, "gpu", "info", "系统信息 › GPU 显卡 › GPU 基础信息", screenGPU)
	cmd := p.startQuery()
	p2, _ := p.Update(cmd())
	p = p2
	view := p.View(100, 30)
	if !strings.Contains(view, "状态: 失败") {
		t.Fatalf("错误状态缺失:\n%s", view)
	}
	if !strings.Contains(view, "无法访问 /dev/nvidiactl") {
		t.Fatalf("原始错误文本缺失:\n%s", view)
	}
}

func TestHardwareResultRequeryLoadingIgnored(t *testing.T) {
	fb := &fakeBackend{queryHWResult: HardwareResult{Status: contract.ModuleOK, Text: "ok"}}
	p := newHardwareResultPage(fb, "cpu", "", "系统信息 › 处理器 CPU", screenSystem)
	cmd := p.startQuery()
	if fb.queryHWCalls != 0 {
		t.Fatalf("startQuery 不应立即调用后端, calls=%d", fb.queryHWCalls)
	}
	// 加载中按 r：忽略并提示，不触发新查询
	p2, cmd2 := p.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	p = p2
	if cmd2 != nil {
		t.Fatal("加载中 r 不应触发新查询")
	}
	if !strings.Contains(p.View(80, 30), "正在查询") {
		t.Fatalf("加载中 r 应提示正在查询:\n%s", p.View(80, 30))
	}
	// 完成第一次查询
	p2, _ = p.Update(cmd())
	p = p2
	if fb.queryHWCalls != 1 {
		t.Fatalf("查询次数=%d want 1", fb.queryHWCalls)
	}
	// 完成后 r 触发新查询
	p2, cmd3 := p.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	p = p2
	if cmd3 == nil {
		t.Fatal("完成后 r 应触发新查询")
	}
	p2, _ = p.Update(cmd3())
	p = p2
	if fb.queryHWCalls != 2 {
		t.Fatalf("重新查询后次数=%d want 2", fb.queryHWCalls)
	}
}

func TestHardwareResultStaleTokenDiscarded(t *testing.T) {
	fb := &fakeBackend{queryHWResult: HardwareResult{Status: contract.ModuleOK, Text: "新结果"}}
	p := newHardwareResultPage(fb, "cpu", "", "系统信息 › 处理器 CPU", screenSystem)
	cmd1 := p.startQuery() // token=1
	cmd2 := p.startQuery() // token=2（模拟旧请求仍在途时重新发起）
	// 旧 token=1 响应到达：丢弃
	p2, _ := p.Update(cmd1())
	p = p2
	if !p.loading || p.result != nil {
		t.Fatalf("旧 token 响应应被丢弃: loading=%v result=%v", p.loading, p.result)
	}
	// 新 token=2 响应到达：应用
	p2, _ = p.Update(cmd2())
	p = p2
	if p.loading || p.result == nil || p.result.Text != "新结果" {
		t.Fatalf("新 token 响应应被应用: loading=%v result=%v", p.loading, p.result)
	}
}

func TestHardwareResultLeaveDropsLateResponse(t *testing.T) {
	fb := &fakeBackend{queryHWResult: HardwareResult{Status: contract.ModuleOK, Text: "迟到结果"}}
	m := enterSystemMenu(t, appResize(t, NewApp(newTestConfig(t, fb)), 120, 40))
	out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	if m.screen != screenHWResult {
		t.Fatalf("应进入结果页: screen=%v", m.screen)
	}
	// 未运行 cmd 即离开（Esc 回系统菜单）
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = out.(appModel)
	if m.screen != screenSystem || m.hwPage != nil {
		t.Fatalf("Esc 应回系统菜单并清空结果页: screen=%v hwPage=%v", m.screen, m.hwPage)
	}
	// 迟到响应到达：不改变当前屏幕
	out, _ = m.Update(cmd())
	m = out.(appModel)
	if m.screen != screenSystem || m.hwPage != nil {
		t.Fatalf("迟到响应不应改变当前屏幕: screen=%v hwPage=%v", m.screen, m.hwPage)
	}
}

func TestHardwareResultCrossPageStaleDiscarded(t *testing.T) {
	fb := &fakeBackend{queryHWResult: HardwareResult{Status: contract.ModuleOK, Text: "旧结果"}}
	m := appResize(t, NewApp(newTestConfig(t, fb)), 120, 40)
	m = enterSystemMenu(t, m)
	// 系统菜单 → CPU（旧页，请求在途）：光标下移到 CPU
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = out.(appModel)
	out, cmdA := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	if m.screen != screenHWResult || m.hwPage == nil {
		t.Fatalf("应进入 CPU 结果页: screen=%v", m.screen)
	}
	// Esc 离开（不运行 cmdA）
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = out.(appModel)
	if m.screen != screenSystem {
		t.Fatalf("Esc 应回系统菜单: screen=%v", m.screen)
	}
	// 下移到 memory 并进入（新页）
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = out.(appModel)
	out, cmdB := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	if m.screen != screenHWResult || m.hwPage == nil {
		t.Fatalf("应进入 memory 结果页: screen=%v", m.screen)
	}
	if !m.hwPage.loading {
		t.Fatal("memory 页应处于 loading")
	}
	// 投递 A 的旧响应：应被丢弃，memory 页仍在 loading 且无结果
	out, _ = m.Update(cmdA())
	m = out.(appModel)
	if !m.hwPage.loading || m.hwPage.result != nil {
		t.Fatalf("旧页响应不应污染新页: loading=%v result=%v", m.hwPage.loading, m.hwPage.result)
	}
	// 投递 B 的新响应：正常结束
	out, _ = m.Update(cmdB())
	m = out.(appModel)
	if m.hwPage.loading || m.hwPage.result == nil || m.hwPage.result.Text != "旧结果" {
		t.Fatalf("新页响应应正常应用: loading=%v result=%v", m.hwPage.loading, m.hwPage.result)
	}
}

func TestHardwareResultLoadingScrollResetsOffset(t *testing.T) {
	var lines []string
	for i := 1; i <= 20; i++ {
		lines = append(lines, fmt.Sprintf("第 %02d 行", i))
	}
	fb := &fakeBackend{queryHWResult: HardwareResult{Status: contract.ModuleOK, Text: strings.Join(lines, "\n")}}
	p := newHardwareResultPage(fb, "cpu", "", "系统信息 › 处理器 CPU", screenSystem)
	cmd := p.startQuery() // loading
	// 加载中滚动下移
	for i := 0; i < 5; i++ {
		p2, _ := p.Update(tea.KeyMsg{Type: tea.KeyDown})
		p = p2
	}
	if p.offset != 5 {
		t.Fatalf("加载中下滚 offset=%d want 5", p.offset)
	}
	// 响应到达：offset 应重置为 0
	p2, _ := p.Update(cmd())
	p = p2
	if p.offset != 0 {
		t.Fatalf("响应到达后 offset=%d want 0", p.offset)
	}
	view := p.View(80, 30)
	if !strings.Contains(view, "第 01 行") {
		t.Fatalf("首个响应应从第一行展示:\n%s", view)
	}
}

func TestHardwareResultScrollAndNarrowTerminal(t *testing.T) {
	var lines []string
	for i := 1; i <= 40; i++ {
		lines = append(lines, fmt.Sprintf("第 %02d 行数据内容", i))
	}
	fb := &fakeBackend{queryHWResult: HardwareResult{Status: contract.ModuleOK, Text: strings.Join(lines, "\n")}}
	p := newHardwareResultPage(fb, "cpu", "", "系统信息 › 处理器 CPU", screenSystem)
	cmd := p.startQuery()
	p2, _ := p.Update(cmd())
	p = p2
	small := p.View(80, 12)
	if !strings.Contains(small, "第 01 行") || strings.Contains(small, "第 10 行") {
		t.Fatalf("小窗口应只显示前几行:\n%s", small)
	}
	if !strings.Contains(small, "共 40 行") {
		t.Fatalf("应显示滚动指示:\n%s", small)
	}
	// 下滚后偏移变化
	for i := 0; i < 5; i++ {
		p2, _ = p.Update(tea.KeyMsg{Type: tea.KeyDown})
		p = p2
	}
	scrolled := p.View(80, 12)
	if strings.Contains(scrolled, "第 01 行") {
		t.Fatalf("下滚后不应仍显示第一行:\n%s", scrolled)
	}
	// 窄终端不 panic
	_ = p.View(1, 3)
	_ = p.View(0, 0)
}

func TestHardwareResultNoWriteCalls(t *testing.T) {
	fb := &fakeBackend{queryHWResult: HardwareResult{Status: contract.ModuleOK, Text: "数据"}}
	p := newHardwareResultPage(fb, "cpu", "", "系统信息 › 处理器 CPU", screenSystem)
	cmd := p.startQuery()
	p2, _ := p.Update(cmd())
	p = p2
	if fb.queryHWCalls != 1 {
		t.Fatalf("应只查询一次, 实际 %d", fb.queryHWCalls)
	}
	if len(fb.collectCalls) != 0 || fb.saveCalls != 0 || fb.startToolCalls != 0 ||
		fb.secondCalls != 0 || fb.generateCalls != 0 || fb.cancelCalls != 0 || fb.cancelTaskCalls != 0 {
		t.Fatalf("结果页不应调用任何写入型后端方法: collect=%d save=%d startTool=%d second=%d generate=%d cancel=%d cancelTask=%d",
			len(fb.collectCalls), fb.saveCalls, fb.startToolCalls, fb.secondCalls, fb.generateCalls, fb.cancelCalls, fb.cancelTaskCalls)
	}
	if fb.lastQuery.Module != "cpu" || fb.lastQuery.GPUSection != "" {
		t.Fatalf("查询参数错误: %+v", fb.lastQuery)
	}
}

func TestHardwareQueryDefaultBackendNoSideEffects(t *testing.T) {
	root := t.TempDir()
	cfg := Config{Root: root, MachineID: "m1", RunID: "run-7"}
	db := newDefaultBackend(cfg).(*defaultBackend)
	db.queryHardwareFn = func(ctx context.Context, sc cli.SeamConfig, module, gpuSection string) (cli.HardwareQueryResult, error) {
		sc.Mock = true
		return cli.BackendQueryHardware(ctx, sc, module, gpuSection)
	}
	cfg.Backend = db
	m := appResize(t, NewApp(cfg), 120, 40)
	m = enterSystemMenu(t, m)
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = out.(appModel)
	out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	if m.screen != screenHWResult {
		t.Fatalf("应进入结果页: screen=%v", m.screen)
	}
	out, _ = m.Update(cmd())
	m = out.(appModel)
	view := m.View()
	if !strings.Contains(view, "状态: 完成") {
		t.Fatalf("mock 查询应显示完成:\n%s", view)
	}
	// 无副作用：state/delivery 目录均未创建
	for _, sub := range []string{"state", "delivery"} {
		if _, err := os.Stat(filepath.Join(root, sub)); !os.IsNotExist(err) {
			t.Errorf("%s 目录不应被创建", sub)
		}
	}
	if runs, _ := filepath.Glob(filepath.Join(root, "delivery", "*")); len(runs) > 0 {
		t.Errorf("不应创建 run 目录: %v", runs)
	}
}

func TestNewAppStartsOnSystemInfoList(t *testing.T) {
	m := appResize(t, NewApp(testConfig(t)), 120, 40)
	if m.screen != screenSystem || m.systemMenu == nil || m.systemMenu.cursor != 0 {
		t.Fatalf("首屏应在系统信息硬件列表且光标在 OEM: screen=%v systemMenu=%v", m.screen, m.systemMenu)
	}
	view := m.View()
	for _, want := range []string{"系统信息", "OEM 厂商信息"} {
		if !strings.Contains(view, want) {
			t.Fatalf("首屏缺少 %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "[?] 请选择:") {
		t.Fatalf("首屏不应显示主菜单提示:\n%s", view)
	}
}

func TestNewAppStartupNarrowTerminal(t *testing.T) {
	m := appResize(t, NewApp(testConfig(t)), 60, 18)
	view := m.View()
	for _, want := range []string{"系统信息", "OEM 厂商信息"} {
		if !strings.Contains(view, want) {
			t.Fatalf("窄终端首屏缺少 %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "█") || strings.Contains(view, "▀") {
		t.Fatalf("窄终端首屏不应显示像素字标:\n%s", view)
	}
}
