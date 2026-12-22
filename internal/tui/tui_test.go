package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func resize(m tea.Model, w, h int) tea.Model {
	out, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return out
}

func key(m tea.Model, k tea.KeyType) tea.Model {
	out, _ := m.Update(tea.KeyMsg{Type: k})
	return out
}

func str(m tea.Model, s string) tea.Model {
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
	return out
}

// TestThreePane 走一遍三栏布局关键路径。
func TestThreePane(t *testing.T) {
	s := resize(newSession(), 140, 40).(session)
	if s.View() == "" {
		t.Fatal("三栏初始 View 为空")
	}

	mdl := key(s, tea.KeyEnter) // 进入 hardware 子列表
	s = mdl.(session)
	if s.right != rightList {
		t.Fatalf("进入 hardware 后应为 rightList, got %v", s.right)
	}
	s = key(s, tea.KeyEnter).(session) // 选择 all
	if s.right != rightContent {
		t.Fatalf("选择 all 后应为 rightContent, got %v", s.right)
	}
	if v := s.View(); !strings.Contains(v, "CPU") || !strings.Contains(v, "GPU") {
		t.Fatalf("三栏硬件「全部模块」缺关键字段: %.200s", v)
	}
}

// TestTabs 走一遍标签页布局关键路径。
func TestTabs(t *testing.T) {
	m := resize(newTop(topTabs, navItemDefs()), 140, 40).(topModel)
	if m.View() == "" {
		t.Fatal("tabs 初始 View 为空")
	}
	// 默认 active=0 = hardware，enter 选中 all
	m = key(m, tea.KeyEnter).(topModel)
	if !strings.Contains(m.content.View(), "CPU") {
		t.Fatalf("tabs 硬件内容缺 CPU: %.200s", m.content.View())
	}
	// 切到 gpu tab
	m = key(m, tea.KeyRight).(topModel)
	if m.items[m.active].id != "gpu" {
		t.Fatalf("右切后应为 gpu, got %s", m.items[m.active].id)
	}
	m = key(m, tea.KeyEnter).(topModel) // gpu 子列表第一项 = info
	if m.contentTitle != "GPU 分区 · info" {
		t.Fatalf("tabs gpu info 标题错误: %q", m.contentTitle)
	}
}

// TestSteps 走一遍分步向导关键路径。
func TestSteps(t *testing.T) {
	m := resize(newTop(topSteps, stepItemDefs()), 140, 40).(topModel)
	if m.View() == "" {
		t.Fatal("steps 初始 View 为空")
	}
	// 步骤① = hardware，enter 选中 all
	m = key(m, tea.KeyEnter).(topModel)
	if !strings.Contains(m.content.View(), "CPU") {
		t.Fatalf("steps 硬件内容缺 CPU: %.200s", m.content.View())
	}
	// 下一步 → ② GPU 压测（占位）
	m = key(m, tea.KeyRight).(topModel)
	if m.items[m.active].id != "stress" {
		t.Fatalf("下一步后应为 stress, got %s", m.items[m.active].id)
	}
	if !strings.Contains(m.content.View(), "GPU 压测") {
		t.Fatal("steps 压测占位内容缺失")
	}
}

// TestAppSwitch 验证顶层布局切换不 panic 且保留状态。
func TestAppSwitch(t *testing.T) {
	a := resize(newApp(), 140, 40).(app)
	if a.View() == "" {
		t.Fatal("app 初始 View 为空")
	}
	a = str(a, "2").(app)
	if a.layout != layoutTabs {
		t.Fatalf("按 2 后应为 layoutTabs, got %v", a.layout)
	}
	a = str(a, "3").(app)
	if a.layout != layoutSteps {
		t.Fatalf("按 3 后应为 layoutSteps, got %v", a.layout)
	}
	a = str(a, "4").(app)
	if a.layout != layoutFull {
		t.Fatalf("按 4 后应为 layoutFull, got %v", a.layout)
	}
	a = str(a, "1").(app)
	if a.layout != layoutTree {
		t.Fatalf("按 1 后应为 layoutTree, got %v", a.layout)
	}
	if a.View() == "" {
		t.Fatal("切换后 View 为空")
	}
}

// TestFullScreen 走一遍「标签页菜单 + 全屏详情」关键路径。
func TestFullScreen(t *testing.T) {
	m := resize(newFull(navItemDefs()), 140, 40).(fullModel)
	if m.detail {
		t.Fatal("full 初始应为浏览态")
	}
	if m.View() == "" {
		t.Fatal("full 初始 View 为空")
	}

	// 默认 active=0 = hardware，Enter 进入全屏，选中 all
	m = key(m, tea.KeyEnter).(fullModel)
	if !m.detail {
		t.Fatal("Enter 后应进入全屏详情")
	}
	if !strings.Contains(m.content.View(), "CPU") {
		t.Fatalf("full 硬件内容缺 CPU: %.200s", m.content.View())
	}

	// Esc 返回菜单
	m = key(m, tea.KeyEsc).(fullModel)
	if m.detail {
		t.Fatal("Esc 后应返回浏览态")
	}

	// 右切到 gpu，Enter 进入全屏
	m = key(m, tea.KeyRight).(fullModel)
	if m.items[m.active].id != "gpu" {
		t.Fatalf("右切后应为 gpu, got %s", m.items[m.active].id)
	}
	m = key(m, tea.KeyEnter).(fullModel)
	if !m.detail || m.contentTitle != "GPU 分区 · info" {
		t.Fatalf("full gpu info 未进入全屏: detail=%v title=%q", m.detail, m.contentTitle)
	}
}
