package pdf

import (
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// logMonoTTF 是随源码分发的 DejaVuSansMono.ttf（与 DejaVuSans 同一许可证，
// 见 fonts/DejaVu-LICENSE.txt），用于把原始压测日志栅格化为报告贴图。
//
//go:embed fonts/DejaVuSansMono.ttf
var logMonoTTF []byte

const (
	logImageWidth      = 880
	logImageHeight     = 540
	logTitleBarHeight  = 30
	logTextLeft        = 14
	logTextTop         = 42
	logFontSize        = 11.0
	logTitleFontSize   = 10.0
	logLineHeight      = 15
	logMaxColumns      = 120
	logMaxDisplayLines = 32
	logMaxInputLines   = 4000
)

var (
	logBg       = color.RGBA{R: 15, G: 23, B: 32, A: 255}
	logTitleBg  = color.RGBA{R: 30, G: 41, B: 53, A: 255}
	logText     = color.RGBA{R: 220, G: 228, B: 236, A: 255}
	logMuted    = color.RGBA{R: 120, G: 136, B: 152, A: 255}
	logMarker   = color.RGBA{R: 250, G: 204, B: 21, A: 255}
	logBorder   = color.RGBA{R: 55, G: 70, B: 85, A: 255}
	logDotRed   = color.RGBA{R: 255, G: 95, B: 86, A: 255}
	logDotAmber = color.RGBA{R: 255, G: 189, B: 46, A: 255}
	logDotGreen = color.RGBA{R: 39, G: 201, B: 63, A: 255}
)

type logFontSet struct {
	mono *opentype.Font
	cjk  *opentype.Font
}

var (
	logFontsOnce sync.Once
	logFontsVal  logFontSet
	logFontsErr  error
)

func loadLogFonts() (logFontSet, error) {
	logFontsOnce.Do(func() {
		mono, err := opentype.Parse(logMonoTTF)
		if err != nil {
			logFontsErr = fmt.Errorf("解析日志等宽字体失败: %w", err)
			return
		}
		cjk, err := opentype.Parse(fontTTF)
		if err != nil {
			logFontsErr = fmt.Errorf("解析日志 CJK 回退字体失败: %w", err)
			return
		}
		logFontsVal = logFontSet{mono: mono, cjk: cjk}
	})
	return logFontsVal, logFontsErr
}

func newLogFace(f *opentype.Font, size float64) (font.Face, error) {
	return opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
}

// RenderLogImage 把日志文本行渲染为固定尺寸（880x540）的终端风格贴图。
// 过长日志只保留开头与结尾，中间以醒目提示行省略；该模式仅用于 gpuburn。
// 空行、超长行与制表符都会被规范化，保证日志贴图版式一致。
func RenderLogImage(lines []string, fileTag string) (image.Image, error) {
	return renderLogPage(logDisplayLines(lines), logImageTitle(fileTag, 0, 0))
}

// RenderLogImages 按原始日志完整渲染贴图列表：
// omitMiddle=true 走 gpuburn 的省略中间日志模式（单图）；
// omitMiddle=false 不省略、不截断日志，按每页 logMaxDisplayLines 行分页为多张贴图，
// 由调用方逐页渲染，确保开头、中间与结尾都完整出现在报告中。
func RenderLogImages(lines []string, fileTag string, omitMiddle bool) ([]image.Image, error) {
	if omitMiddle {
		img, err := RenderLogImage(lines, fileTag)
		if err != nil {
			return nil, err
		}
		return []image.Image{img}, nil
	}
	display := logDisplayLinesFull(lines)
	pages := (len(display) + logMaxDisplayLines - 1) / logMaxDisplayLines
	if pages == 0 {
		pages = 1
	}
	images := make([]image.Image, 0, pages)
	for page := 0; page < pages; page++ {
		start := page * logMaxDisplayLines
		end := start + logMaxDisplayLines
		if end > len(display) {
			end = len(display)
		}
		img, err := renderLogPage(display[start:end], logImageTitle(fileTag, page+1, pages))
		if err != nil {
			return nil, err
		}
		images = append(images, img)
	}
	return images, nil
}

func logImageTitle(fileTag string, page, total int) string {
	title := "RAW LOG"
	if tag := strings.TrimSpace(fileTag); tag != "" {
		title += " | " + tag
	}
	if total > 1 {
		title += fmt.Sprintf(" | PAGE %d/%d", page, total)
	}
	return title
}

func renderLogPage(display []logDisplayLine, title string) (image.Image, error) {
	fonts, err := loadLogFonts()
	if err != nil {
		return nil, err
	}
	monoFace, err := newLogFace(fonts.mono, logFontSize)
	if err != nil {
		return nil, fmt.Errorf("创建日志等宽字体失败: %w", err)
	}
	defer monoFace.Close()
	cjkFace, err := newLogFace(fonts.cjk, logFontSize)
	if err != nil {
		return nil, fmt.Errorf("创建日志 CJK 字体失败: %w", err)
	}
	defer cjkFace.Close()
	titleFace, err := newLogFace(fonts.mono, logTitleFontSize)
	if err != nil {
		return nil, fmt.Errorf("创建日志标题字体失败: %w", err)
	}
	defer titleFace.Close()

	img := image.NewRGBA(image.Rect(0, 0, logImageWidth, logImageHeight))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: logBg}, image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(0, 0, logImageWidth, logTitleBarHeight), &image.Uniform{C: logTitleBg}, image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(0, logTitleBarHeight-1, logImageWidth, logTitleBarHeight), &image.Uniform{C: logBorder}, image.Point{}, draw.Src)

	for i, c := range []color.RGBA{logDotRed, logDotAmber, logDotGreen} {
		fillCircle(img, 16+i*16, 15, 5, c)
	}
	drawLogText(img, monoFace, cjkFace, 68, 20, title, logMuted)

	baseline := logTextTop + 11
	for i, ln := range display {
		col := logText
		if ln.omitted {
			col = logMarker
		}
		drawLogText(img, monoFace, cjkFace, logTextLeft, baseline+i*logLineHeight, ln.text, col)
	}
	return img, nil
}

type logDisplayLine struct {
	text    string
	omitted bool
}

// logDisplayLines 规范化日志并折行，再按固定行数窗口取开头与结尾。
// 仅用于允许省略中间日志的 gpuburn。
func logDisplayLines(lines []string) []logDisplayLine {
	if len(lines) > logMaxInputLines {
		// 极端超大日志先截断输入，避免无意义地长时间处理；完整日志仍在证据包内。
		head := lines[:logMaxInputLines/2]
		tail := lines[len(lines)-logMaxInputLines/2:]
		combined := make([]string, 0, len(head)+len(tail))
		combined = append(combined, head...)
		combined = append(combined, tail...)
		lines = combined
	}
	flat := flattenLogDisplayLines(lines)
	if len(flat) == 0 {
		return []logDisplayLine{{text: "（无日志内容）", omitted: true}}
	}
	if len(flat) <= logMaxDisplayLines {
		return flat
	}
	headN := (logMaxDisplayLines - 1) / 2
	tailN := logMaxDisplayLines - 1 - headN
	display := make([]logDisplayLine, 0, logMaxDisplayLines)
	display = append(display, flat[:headN]...)
	omitted := len(flat) - headN - tailN
	display = append(display, logDisplayLine{
		text:    fmt.Sprintf("…… 中间省略 %d 行，完整原始日志归档于证据包 ……", omitted),
		omitted: true,
	})
	display = append(display, flat[len(flat)-tailN:]...)
	return display
}

// logDisplayLinesFull 规范化并折行全部日志，不省略、不截断输入。
func logDisplayLinesFull(lines []string) []logDisplayLine {
	flat := flattenLogDisplayLines(lines)
	if len(flat) == 0 {
		return []logDisplayLine{{text: "（无日志内容）", omitted: true}}
	}
	return flat
}

// flattenLogDisplayLines 规范化每行日志并按列宽折行，保留全部内容与空行。
func flattenLogDisplayLines(lines []string) []logDisplayLine {
	var flat []logDisplayLine
	for _, raw := range lines {
		line := normalizeLogLine(raw)
		if line == "" {
			flat = append(flat, logDisplayLine{text: ""})
			continue
		}
		for _, seg := range wrapLogColumns(line, logMaxColumns) {
			flat = append(flat, logDisplayLine{text: seg})
		}
	}
	return flat
}

// normalizeLogLine 去除 ANSI 转义序列、展开制表符并裁掉行尾空白。
// 支持 CSI（ESC [ … 终止字节 0x40-0x7E）、OSC（ESC ] … BEL 或 ST）和
// 普通两字符转义，避免终端颜色/光标控制码混入贴图文本。
func normalizeLogLine(line string) string {
	line = strings.TrimSuffix(line, "\r")
	var b strings.Builder
	const (
		ansiNormal = iota
		ansiEsc
		ansiCSI
		ansiOSC
		ansiOSCEsc
	)
	state := ansiNormal
	for _, r := range line {
		switch state {
		case ansiEsc:
			switch r {
			case '[':
				state = ansiCSI
			case ']':
				state = ansiOSC
			default:
				state = ansiNormal
			}
			continue
		case ansiCSI:
			if r >= 0x40 && r <= 0x7e {
				state = ansiNormal
			}
			continue
		case ansiOSC:
			switch r {
			case 0x07:
				state = ansiNormal
			case 0x1b:
				state = ansiOSCEsc
			}
			continue
		case ansiOSCEsc:
			switch r {
			case '\\':
				state = ansiNormal
			case 0x1b:
				state = ansiOSCEsc
			default:
				state = ansiOSC
			}
			continue
		}
		if r == 0x1b {
			state = ansiEsc
			continue
		}
		switch r {
		case '\t':
			b.WriteString("    ")
		case '\n', '\r':
			// 单行入口里的换行不保留，避免破坏贴图行数控制。
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimRightFunc(b.String(), func(r rune) bool { return r == ' ' || r == '\t' })
}

// wrapLogColumns 按显示列宽折行：CJK 等全角字符占 2 列，其余占 1 列。
func wrapLogColumns(line string, maxCols int) []string {
	if maxCols <= 0 {
		return []string{line}
	}
	if line == "" {
		return []string{""}
	}
	out := make([]string, 0, 2)
	cols := 0
	start := 0
	for i, r := range line {
		w := runeDisplayColumns(r)
		if cols+w > maxCols && i > start {
			out = append(out, line[start:i])
			start = i
			cols = 0
		}
		cols += w
	}
	if start < len(line) {
		out = append(out, line[start:])
	}
	if len(out) == 0 {
		out = append(out, line)
	}
	return out
}

func runeDisplayColumns(r rune) int {
	if r == utf8.RuneError {
		return 1
	}
	switch {
	case r >= 0x1100 && r <= 0x115f,
		r >= 0x2e80 && r <= 0xa4cf,
		r >= 0xac00 && r <= 0xd7a3,
		r >= 0xf900 && r <= 0xfaff,
		r >= 0xfe10 && r <= 0xfe19,
		r >= 0xfe30 && r <= 0xfe6f,
		r >= 0xff00 && r <= 0xff60,
		r >= 0xffe0 && r <= 0xffe6,
		r >= 0x1f300 && r <= 0x1faff:
		return 2
	default:
		return 1
	}
}

func isCJKRune(r rune) bool {
	return r >= 0x2e80 && runeDisplayColumns(r) == 2
}

// drawLogText 混合使用等宽拉丁字体与 CJK 回退字体绘制一行文本。
// 原始工具日志主要是 ASCII，中文提示/省略行由 CJK 回退字体呈现。
func drawLogText(dst *image.RGBA, monoFace, cjkFace font.Face, x, baseline int, text string, col color.Color) {
	src := image.NewUniform(col)
	dotX := fixed.I(x)
	run := make([]rune, 0, len(text))
	runCJK := false
	flush := func() {
		if len(run) == 0 {
			return
		}
		face := monoFace
		if runCJK {
			face = cjkFace
		}
		d := font.Drawer{Dst: dst, Src: src, Face: face, Dot: fixed.Point26_6{X: dotX, Y: fixed.I(baseline)}}
		d.DrawString(string(run))
		dotX = d.Dot.X
		run = run[:0]
	}
	for _, r := range text {
		cjk := isCJKRune(r)
		if len(run) > 0 && cjk != runCJK {
			flush()
		}
		runCJK = cjk
		run = append(run, r)
	}
	flush()
}

func fillCircle(img *image.RGBA, cx, cy, radius int, c color.Color) {
	src := image.NewUniform(c)
	rr := radius * radius
	for y := cy - radius; y <= cy+radius; y++ {
		for x := cx - radius; x <= cx+radius; x++ {
			dx, dy := x-cx, y-cy
			if dx*dx+dy*dy <= rr {
				draw.Draw(img, image.Rect(x, y, x+1, y+1), src, image.Point{}, draw.Src)
			}
		}
	}
}
