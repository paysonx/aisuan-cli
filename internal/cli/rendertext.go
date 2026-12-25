package cli

import (
	"bytes"

	"aisuan/internal/contract"
)

// RenderReportText 返回一次完整采集报告的纯文本渲染结果。
// 供 TUI 复用同一套渲染逻辑，绕过 CLI 的终端分页。
func RenderReportText(r *contract.Report) string {
	if r == nil {
		return ""
	}
	var buf bytes.Buffer
	renderReport(&buf, r)
	return buf.String()
}

// RenderGPUSectionText 返回 GPU 模块指定分区的纯文本渲染结果。
func RenderGPUSectionText(m *contract.Module, section string) string {
	var buf bytes.Buffer
	renderGPUModuleSection(&buf, m, section)
	return buf.String()
}

// RenderModuleText 返回单个硬件模块的纯文本渲染结果（与 CLI 的 renderModule 一致）。
func RenderModuleText(name string, m *contract.Module) string {
	var buf bytes.Buffer
	renderModule(&buf, name, m)
	return buf.String()
}

// RenderToolchainText 返回工具探测结果的纯文本渲染结果。
func RenderToolchainText(tools map[string]contract.ToolInfo) string {
	var buf bytes.Buffer
	renderToolchain(&buf, tools)
	return buf.String()
}
