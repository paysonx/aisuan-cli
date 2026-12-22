// Package pdf 负责把配置单、压测结果、对比与异常清单渲染为中文 PDF 报告。
package pdf

import _ "embed"

// fontTTF 是随源码分发的 DroidSansFallbackFull.ttf（Apache-2.0），支持中文。
//
//go:embed fonts/DroidSansFallbackFull.ttf
var fontTTF []byte

const (
	fontFamily = "droid"
	fontName   = "DroidSansFallbackFull"
)
