package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

func TestClipLineKeepsANSIHeaderColumns(t *testing.T) {
	style := func(s string) string { return "\x1b[1;36m" + s + "\x1b[0m" }
	line := style("列一") + " │ " + style("列二") + " │ " + style("列三")
	width := lipgloss.Width(line) // 18 visible cells，但含 ANSI 转义后 rune 数更多

	got := clipLine(line, width)
	for _, cell := range []string{"列一", "列二", "列三"} {
		if !strings.Contains(got, cell) {
			t.Fatalf("clipLine 截断了本应完整显示的表头 %q: got=%q", cell, got)
		}
	}
	if w := lipgloss.Width(got); w > width {
		t.Fatalf("截断后显示宽度=%d 超过终端宽度 %d: %q", w, width, got)
	}
}

func TestClipLineCountsVisibleWidthForWideRunes(t *testing.T) {
	got := clipLine("中文abc", 5)
	if w := lipgloss.Width(got); w > 5 {
		t.Fatalf("截断后显示宽度=%d 超过终端宽度 5: %q", w, got)
	}
	if got != "中文a" {
		t.Fatalf("中文宽字符截断结果=%q want=%q", got, "中文a")
	}
}

func TestClipLineZeroWidth(t *testing.T) {
	if got := clipLine("abc", 0); got != "" {
		t.Fatalf("width=0 应返回空串: %q", got)
	}
	if got := clipLine("abc", -1); got != "" {
		t.Fatalf("width<0 应返回空串: %q", got)
	}
}
