package pdf

import (
	"fmt"
	"image"
	"strings"

	"github.com/signintech/gopdf"
)

// renderStressToolReports 按统一模板逐个工具汇报。每个工具固定包含三项：
// 第一行工具名称、第二行原始命令、第三行原始压测日志贴图。除 gpuburn 允许省略
// 中间日志外，其余工具完整展示全部原始日志（长日志自动分页为多张贴图，
// 不省略开头/中间/结尾，也不截断）。贴图取自该工具实际任务输出；
// 缺失数据只做显式说明，不推测、不补造。
func (d *pageDoc) renderStressToolReports(in ReportInput) {
	d.line("本章按压测计划顺序，每个工具统一按同一模板展示：第一行工具名称，第二行原始命令，第三行原始压测日志贴图。除 gpuburn 仅展示开头与结尾并省略中间日志外，其余工具均完整展示原始日志（长日志按页完整呈现，不截断）；缺失项明确标注，不推测、不补造。", 10, colMuted)
	for i, tr := range in.StressToolReports {
		if d.err != nil {
			return
		}
		idx := tr.Index
		if idx <= 0 {
			idx = i + 1
		}
		name := defaultText(strings.TrimSpace(tr.Name), "未命名工具")
		title := fmt.Sprintf("3.%d %s", idx, name)
		commandText := "原始命令：" + defaultText(strings.TrimSpace(tr.Command), "（任务记录未包含原始命令）")

		var images []image.Image
		var imgH float64
		if len(tr.LogLines) > 0 {
			rendered, err := RenderLogImages(tr.LogLines, tr.LogFileTag, stressToolAllowsLogOmission(name))
			if err != nil {
				d.err = fmt.Errorf("生成工具 %s 的原始日志贴图失败: %w", name, err)
				return
			}
			images = rendered
			if len(images) > 0 {
				b := images[0].Bounds()
				imgH = 460 * float64(b.Dy()) / float64(b.Dx())
			}
		}

		// 标题、原始命令与日志贴图作为同一工具的一屏整体换页，避免被拆散；
		// 先按实际换行行数估算高度，确保图片不会落在页底而正文被挤到下一页。
		width := d.pageW - 2*d.margin
		titleH := float64(len(d.wrapLines(title, 12.5, width))) * 12.5 * 1.55
		commandH := float64(len(d.wrapLines(commandText, 10, width))) * 10 * 1.55
		note := strings.TrimSpace(tr.LogNote)
		if len(images) > 0 {
			noteText := stressLogNoteText(name, tr, 1, len(images))
			noteH := float64(len(d.wrapLines(noteText, 9, width))) * 9 * 1.55
			d.ensure(4 + titleH + commandH + imgH + 22 + noteH)

			d.subHeading(title)
			d.line(commandText, 10, colBody)
			for page, img := range images {
				pageNote := noteText
				if page > 0 {
					pageNote = stressLogNoteText(name, tr, page+1, len(images))
					pageNoteH := float64(len(d.wrapLines(pageNote, 9, width))) * 9 * 1.55
					d.ensure(imgH + 22 + pageNoteH)
				}
				if err := d.gp.ImageFrom(img, d.margin, d.y, &gopdf.Rect{W: 460, H: imgH}); err != nil {
					d.err = err
					return
				}
				d.y += imgH + 14
				d.line(pageNote, 9, colMuted)
			}
		} else {
			noteText := "日志原始贴图：" + defaultText(note, "未获取到可展示的原始日志，无法生成日志贴图。")
			noteH := float64(len(d.wrapLines(noteText, 9, width))) * 9 * 1.55
			d.ensure(4 + titleH + commandH + noteH)
			d.subHeading(title)
			d.line(commandText, 10, colBody)
			d.line(noteText, 10, colMuted)
		}
	}
}

// stressToolAllowsLogOmission 仅 gpuburn（含常见别名）允许省略中间日志；
// 其余可见工具均必须如实完整展示原始日志。
func stressToolAllowsLogOmission(toolName string) bool {
	s := strings.ToLower(strings.TrimSpace(toolName))
	s = strings.ReplaceAll(s, "_", "-")
	switch s {
	case "gpuburn", "gpu-burn", "gpu-burn-gpu":
		return true
	default:
		return false
	}
}

// stressLogNoteText 生成日志贴图说明：gpuburn 明示省略中间日志，
// 其他工具明示完整原始日志；多页时标明页码。
func stressLogNoteText(name string, tr StressToolReport, page, total int) string {
	var text string
	if stressToolAllowsLogOmission(name) {
		text = fmt.Sprintf("图：%s 原始压测日志贴图（因日志较长省略中间部分，展示开头与结尾节选）。", name)
	} else if total > 1 {
		text = fmt.Sprintf("图：%s 原始压测日志贴图（第 %d/%d 页，完整原始日志，未省略、未截断）。", name, page, total)
	} else {
		text = fmt.Sprintf("图：%s 原始压测日志贴图（完整原始日志，未省略、未截断）。", name)
	}
	if note := strings.TrimSpace(tr.LogNote); note != "" {
		text += note
	}
	return text
}
