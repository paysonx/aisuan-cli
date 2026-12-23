package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// 像素字标：沿用原图的方块字 + 右下硬投影风格，用半格字符（▀ / ▄ / █）
// 在每个终端单元内编码上下两个方形像素，并用 256 色终端色号呈现
// “绿色为主、暖卡其辅助”的基调：字面浅绿 #87D787→114、暗缝深绿 #005F00→22、
// 中间投影暖卡其 #D7AF87→180、最外投影深卡其 #AF875F→137。

// 像素色阶索引；0 表示透明（露出终端背景）。
const (
	logoPxNone  uint8 = iota
	logoPxEdge        // #005F00，紧贴字面的暗缝
	logoPxOuter       // #AF875F，最外层暗影
	logoPxMid         // #D7AF87，中间浅影
	logoPxFace        // #87D787，字面
)

// logoColors 把像素色阶映射到 256 色终端色号。
var logoColors = [...]string{
	logoPxNone:  "",
	logoPxEdge:  "22",
	logoPxOuter: "137",
	logoPxMid:   "180",
	logoPxFace:  "114",
}

// logoGlyphs 是 AISUAN 的像素字形：10 像素高、2 像素笔画、1 像素阶梯切角，
// 对应原图 31px 字高 / 6px 笔画 / 1–2px 切角，按约 1/3 比例缩放。
// 'X' 为字面像素，'.' 为透明；每个字形各行必须等宽。
var logoGlyphs = map[byte][]string{
	'A': {
		".XXXXXX.",
		"XXXXXXXX",
		"XX....XX",
		"XX....XX",
		"XX....XX",
		"XXXXXXXX",
		"XXXXXXXX",
		"XX....XX",
		"XX....XX",
		"XX....XX",
	},
	'I': {
		"XX",
		"XX",
		"XX",
		"XX",
		"XX",
		"XX",
		"XX",
		"XX",
		"XX",
		"XX",
	},
	'S': {
		".XXXXXX.",
		"XXXXXXXX",
		"XX......",
		"XX......",
		"XXXXXX..",
		".XXXXXX.",
		"......XX",
		"......XX",
		"XXXXXXXX",
		".XXXXXX.",
	},
	'U': {
		"XX....XX",
		"XX....XX",
		"XX....XX",
		"XX....XX",
		"XX....XX",
		"XX....XX",
		"XX....XX",
		"XX....XX",
		"XXXXXXXX",
		".XXXXXX.",
	},
	'N': {
		"XXXX...XX",
		"XXXX...XX",
		"XX.XX..XX",
		"XX.XX..XX",
		"XX..XX.XX",
		"XX..XX.XX",
		"XX...XXXX",
		"XX...XXXX",
		"XX....XXX",
		"XX....XXX",
	},
}

// logoWord 是品牌字标文字。
const logoWord = "AISUAN"

// logoPixelGap 是相邻字形的像素间距。
const logoPixelGap = 2

// logoShadowOffset 是硬投影（含各灰阶层）的最大右下偏移像素数。
const logoShadowOffset = 3

// logoPixels / logoCols / logoRows 是启动时组合好的调色板网格及其终端尺寸。
var (
	logoPixels [][]uint8
	logoCols   int
	logoRows   int
)

func init() {
	logoPixels = composeLogoPixels(logoWord)
	logoCols = len(logoPixels[0])
	logoRows = (len(logoPixels) + 1) / 2
}

// logoMinHeight 是展示像素字标所需的最小终端高度（保证主菜单内容不被顶掉）。
const logoMinHeight = 24

// logoFits 判断当前终端能否完整放下像素字标（两侧各留 1 列余量）。
func logoFits(width, height int) bool {
	return width >= logoCols+2 && height >= logoMinHeight
}

// composeLogoPixels 把字形排成一行并叠加字面与三层硬投影。
// 绘制顺序由远及近：最外暗影 → 浅影 → 紧贴字面的暗缝 → 字面；
// 每层是字面向右下偏移 3/2/1 像素的整块复制，不做模糊。
func composeLogoPixels(word string) [][]uint8 {
	glyphs := make([][]string, 0, len(word))
	faceW, faceH := 0, 0
	for i := 0; i < len(word); i++ {
		g, ok := logoGlyphs[word[i]]
		if !ok {
			continue
		}
		if len(glyphs) > 0 {
			faceW += logoPixelGap
		}
		glyphs = append(glyphs, g)
		faceW += len([]rune(g[0]))
		if len(g) > faceH {
			faceH = len(g)
		}
	}
	face := make([][]bool, faceH)
	for y := range face {
		face[y] = make([]bool, faceW)
	}
	x0 := 0
	for _, g := range glyphs {
		gw := len([]rune(g[0]))
		for y, row := range g {
			for x, r := range []rune(row) {
				if r == 'X' && y < faceH && x0+x < faceW {
					face[y][x0+x] = true
				}
			}
		}
		x0 += gw + logoPixelGap
	}

	width, height := faceW+logoShadowOffset, faceH+logoShadowOffset
	grid := make([][]uint8, height)
	for y := range grid {
		grid[y] = make([]uint8, width)
	}
	layers := []struct {
		dx, dy int
		color  uint8
	}{
		{3, 3, logoPxOuter},
		{2, 2, logoPxMid},
		{1, 1, logoPxEdge},
		{0, 0, logoPxFace},
	}
	for _, layer := range layers {
		for y := 0; y < faceH; y++ {
			for x := 0; x < faceW; x++ {
				if face[y][x] {
					grid[y+layer.dy][x+layer.dx] = layer.color
				}
			}
		}
	}
	return grid
}

// renderLogo 返回带硬阴影的 AISUAN 像素块字。
// 终端过窄或过矮时返回空串，由调用方退回单行标题，避免挤压分区列表。
func renderLogo(width, height int) string {
	if !logoFits(width, height) {
		return ""
	}
	lines := make([]string, 0, logoRows)
	for y := 0; y < len(logoPixels); y += 2 {
		var bottom []uint8
		if y+1 < len(logoPixels) {
			bottom = logoPixels[y+1]
		}
		lines = append(lines, renderLogoRow(logoPixels[y], bottom))
	}
	return strings.Join(lines, "\n")
}

// logoCell 表示一个终端单元：上/下半像素用半格字符与前景/背景色拼出。
type logoCell struct {
	ch     string
	fg, bg uint8
}

// renderLogoRow 把相邻两个像素行编码成一行半格字符，并按相同前后景分组着色。
func renderLogoRow(top, bottom []uint8) string {
	cells := make([]logoCell, len(top))
	visible := 0
	for i := range top {
		var b uint8
		if bottom != nil {
			b = bottom[i]
		}
		t := top[i]
		var c logoCell
		switch {
		case t == 0 && b == 0:
			c = logoCell{ch: " "}
		case t == 0:
			c = logoCell{ch: "▄", fg: b}
		case b == 0:
			c = logoCell{ch: "▀", fg: t}
		case t == b:
			c = logoCell{ch: "█", fg: t}
		default:
			c = logoCell{ch: "▀", fg: t, bg: b}
		}
		cells[i] = c
		if c.fg != 0 || c.bg != 0 {
			visible = i + 1
		}
	}
	cells = cells[:visible]

	var b strings.Builder
	for i := 0; i < len(cells); {
		j := i
		for j < len(cells) && cells[j].fg == cells[i].fg && cells[j].bg == cells[i].bg {
			j++
		}
		var seg strings.Builder
		for k := i; k < j; k++ {
			seg.WriteString(cells[k].ch)
		}
		if cells[i].fg == 0 && cells[i].bg == 0 {
			b.WriteString(seg.String())
		} else {
			b.WriteString(logoCellStyle(cells[i].fg, cells[i].bg).Render(seg.String()))
		}
		i = j
	}
	return b.String()
}

// logoCellStyle 构造半格单元的前景/背景色样式。
func logoCellStyle(fg, bg uint8) lipgloss.Style {
	style := lipgloss.NewStyle()
	if fg != 0 && int(fg) < len(logoColors) {
		style = style.Foreground(lipgloss.Color(logoColors[fg]))
	}
	if bg != 0 && int(bg) < len(logoColors) {
		style = style.Background(lipgloss.Color(logoColors[bg]))
	}
	return style
}
