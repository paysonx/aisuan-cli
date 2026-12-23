package tui

import (
	"testing"

	"github.com/charmbracelet/lipgloss"
)

// TestGreenKhakiPalette 锁定“绿色为主、暖卡其辅助”的 256 色基调及 logo 色阶映射。
func TestGreenKhakiPalette(t *testing.T) {
	logoWant := map[uint8]string{
		logoPxNone:  "",
		logoPxEdge:  "22",  // 深绿，紧贴字面的暗缝
		logoPxOuter: "137", // 深卡其，最外投影
		logoPxMid:   "180", // 暖卡其，中间投影
		logoPxFace:  "114", // 浅绿，字面
	}
	for px, want := range logoWant {
		if got := logoColors[px]; got != want {
			t.Errorf("logoColors[%d] = %q，应为 %q", px, got, want)
		}
	}

	styleWant := map[string]struct {
		style lipgloss.Style
		code  string
	}{
		"titleStyle":      {titleStyle, "35"},
		"topBarStyle":     {topBarStyle, "252"},
		"pathStyle":       {pathStyle, "241"},
		"sectionStyle":    {sectionStyle, "114"},
		"errorStyle":      {errorStyle, "196"},
		"noticeStyle":     {noticeStyle, "180"},
		"okStyle":         {okStyle, "42"},
		"warnStyle":       {warnStyle, "180"},
		"dimStyle":        {dimStyle, "241"},
		"selectedStyle":   {selectedStyle, "35"},
		"badgePending":    {badgePending, "244"},
		"badgeInProgress": {badgeInProgress, "180"},
		"badgeDone":       {badgeDone, "42"},
		"badgeSkipped":    {badgeSkipped, "180"},
		"diffMarkStyle":   {diffMarkStyle, "180"},
		"footerStyle":     {footerStyle, "241"},
	}
	for name, tc := range styleWant {
		c, ok := tc.style.GetForeground().(lipgloss.Color)
		if !ok {
			t.Errorf("%s 前景色不是 lipgloss.Color（得到 %T）", name, tc.style.GetForeground())
			continue
		}
		if got := string(c); got != tc.code {
			t.Errorf("%s 前景色 = %q，应为 %q", name, got, tc.code)
		}
	}
}
