package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func TestLogoGlyphsAreWellFormed(t *testing.T) {
	for ch, glyph := range logoGlyphs {
		if len(glyph) == 0 {
			t.Fatalf("字形 %q 为空", ch)
		}
		want := len([]rune(glyph[0]))
		for y, row := range glyph {
			if got := len([]rune(row)); got != want {
				t.Fatalf("字形 %q 第 %d 行宽 %d，应为 %d", ch, y+1, got, want)
			}
			for _, r := range row {
				if r != 'X' && r != '.' {
					t.Fatalf("字形 %q 含非法字符 %q", ch, r)
				}
			}
		}
	}
}

func TestLogoPixelsUseHardShadowLayers(t *testing.T) {
	wantW, wantH := 56, 13 // 6 个字形 + 5×2px 间距 = 53，+3px 投影 = 56；10 字高 + 3px 投影 = 13
	if gotW, gotH := len(logoPixels[0]), len(logoPixels); gotW != wantW || gotH != wantH {
		t.Fatalf("像素网格 = %dx%d，应为 %dx%d", gotW, gotH, wantW, wantH)
	}
	if logoCols != wantW || logoRows != (wantH+1)/2 {
		t.Fatalf("终端尺寸 = %dx%d，应为 %dx%d", logoCols, logoRows, wantW, (wantH+1)/2)
	}
	seen := map[uint8]bool{}
	for _, row := range logoPixels {
		for _, px := range row {
			seen[px] = true
		}
	}
	for _, px := range []uint8{logoPxNone, logoPxEdge, logoPxOuter, logoPxMid, logoPxFace} {
		if !seen[px] {
			t.Fatalf("像素网格缺少色阶 %d（需体现字面 + 暗缝 + 浅影 + 暗影）", px)
		}
	}
	// 字面位于顶点内侧；画布最右下角只能来自偏移最远的暗影层。
	if got := logoPixels[1][1]; got != logoPxFace {
		t.Fatalf("字形左上内侧像素 = %d，应为字面", got)
	}
	if got := logoPixels[len(logoPixels)-1][len(logoPixels[0])-1]; got != logoPxOuter {
		t.Fatalf("右下角像素 = %d，应为最外暗影", got)
	}
}

func TestRenderLogoRespectsViewport(t *testing.T) {
	got := renderLogo(120, 40)
	if got == "" {
		t.Fatal("宽屏下应渲染 AISUAN 像素字标")
	}
	lines := strings.Split(got, "\n")
	if len(lines) != logoRows {
		t.Fatalf("字标行数 = %d，应为 %d", len(lines), logoRows)
	}
	for i, line := range lines {
		if w := lipgloss.Width(line); w == 0 || w > logoCols {
			t.Fatalf("字标第 %d 行显示宽度 = %d，应在 1..%d 之间", i+1, w, logoCols)
		}
	}
	if got := renderLogo(120, 20); got != "" {
		t.Fatalf("过矮终端应退回单行标题，却得到 %q", got)
	}
	if got := renderLogo(40, 40); got != "" {
		t.Fatalf("过窄终端应退回单行标题，却得到 %q", got)
	}
}

func TestMenuShowsLogoOnLargeTerminal(t *testing.T) {
	m := openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	view := m.View()
	for _, want := range []string{"█", "▀", "交付工具链 · TUI", "机器: m1", "当前运行: run-7"} {
		if !strings.Contains(view, want) {
			t.Fatalf("主菜单缺少 %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "AISUAN 交付工具链") {
		t.Fatalf("已显示像素字标时不应再重复单行标题:\n%s", view)
	}
}

func TestMenuFallsBackToSingleLineTitle(t *testing.T) {
	m := openMainMenu(t, appResize(t, NewApp(testConfig(t)), 60, 18))
	view := m.View()
	if strings.Contains(view, "█") || strings.Contains(view, "▀") {
		t.Fatalf("矮终端不应显示像素字标:\n%s", view)
	}
	for _, want := range []string{"AISUAN 交付工具链 · TUI", "机器: m1", "当前运行: run-7"} {
		if !strings.Contains(view, want) {
			t.Fatalf("回退标题缺少 %q:\n%s", want, view)
		}
	}
}

func TestPageKeepsCompactTopBar(t *testing.T) {
	m := openMainMenu(t, appResize(t, NewApp(testConfig(t)), 120, 40))
	m = appRune(t, m, "d") // 先进入交付流程二级菜单
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(appModel)
	if m.screen != screenPage {
		t.Fatalf("Enter 后应进入分区页")
	}
	view := m.View()
	if strings.Contains(view, "█") || strings.Contains(view, "▀") {
		t.Fatalf("分区页不应显示像素字标，以免挤占正文高度:\n%s", view)
	}
	if !strings.Contains(view, "机器: m1") {
		t.Fatalf("分区页应保留顶部信息:\n%s", view)
	}
}
