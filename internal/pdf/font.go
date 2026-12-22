// Package pdf 负责把配置单、压测结果、对比与异常清单渲染为中文 PDF 报告。
package pdf

import _ "embed"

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

const (
	fontFamily    = "droid"
	fontName      = "DroidSansFallbackFull"
	latinFamily   = "dejavu"
	latinFontName = "DejaVuSans"
	// latinScale 拉丁字体相对 CJK 字号的放大系数，使混排高度视觉一致。
	latinScale = 1.05
)
