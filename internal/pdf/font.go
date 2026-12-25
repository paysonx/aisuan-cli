// Package pdf 负责把配置单、压测结果、对比与异常清单渲染为中文 PDF 报告。
package pdf

import (
	_ "embed"

	"golang.org/x/image/font/sfnt"
)

// fontTTF 是随源码分发的 DroidSansFallbackFull.ttf（Apache-2.0）。
// 注意：该字体为 CJK 子集，不包含拉丁字母/数字/标点，因此 ASCII 文本
// 必须改用 latinFontTTF（DejaVu Sans，Bitstream Vera 许可）渲染，
// 否则数字、型号、任务 ID 等内容会静默丢失（真机验收发现的缺陷）。
//
//go:embed fonts/DroidSansFallbackFull.ttf
var fontTTF []byte

// latinFontTTF 是随源码分发的 DejaVuSans.ttf（Bitstream Vera 许可，
// 见 fonts/DejaVu-LICENSE.txt），用于 ASCII/数字等拉丁文本。
//
//go:embed fonts/DejaVuSans.ttf
var latinFontTTF []byte

// latinMonoFontTTF 是随源码分发的 DejaVuSansMono.ttf（Bitstream Vera 许可），
// 用于 ECC 查询列表的等宽数字展示（tabular-nums），保证各 GPU 列数值基线/字宽一致。
//
//go:embed fonts/DejaVuSansMono.ttf
var latinMonoFontTTF []byte

const (
	fontFamily    = "droid"
	fontName      = "DroidSansFallbackFull"
	latinFamily   = "dejavu"
	latinFontName = "DejaVuSans"
	// latinScale 拉丁字体相对 CJK 字号的放大系数，使混排高度视觉一致。
	latinScale = 1.05

	latinMonoFamily   = "dejavu-mono"
	latinMonoFontName = "DejaVuSansMono"
)

var (
	cjkSFNT   *sfnt.Font
	latinSFNT *sfnt.Font
)

func init() {
	// 字体字节内嵌在二进制中，若解析失败则拆 run 回退到按码点范围判断。
	cjkSFNT, _ = sfnt.Parse(fontTTF)
	latinSFNT, _ = sfnt.Parse(latinFontTTF)
}

// isLatinRune 判断某个字符应使用拉丁字体（DejaVu Sans）还是 CJK 回退字体。
// ASCII 一律走拉丁字体；其余字符先看 CJK 字体是否真的有该字形，缺字时再看
// 拉丁字体能否渲染（如 →、℃、°、·、“”、× 等符号只在 DejaVu 中），避免
// 这些符号在 PDF 中静默丢失。
func isLatinRune(r rune) bool {
	if r < 0x80 {
		return true
	}
	var buf sfnt.Buffer
	if cjkSFNT != nil {
		if idx, err := cjkSFNT.GlyphIndex(&buf, r); err == nil && idx != 0 {
			return false
		}
	}
	if latinSFNT != nil {
		if idx, err := latinSFNT.GlyphIndex(&buf, r); err == nil && idx != 0 {
			return true
		}
	}
	return r < 0x2e80
}
