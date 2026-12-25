package pdf

import (
	"fmt"
	"image"
	"strings"

	"github.com/signintech/gopdf"
)

// renderStressToolReports 按统一模板逐个工具汇报。每个工具固定包含三项：
// 第一行工具名称、第二行原始命令、第三行原始压测日志贴图。日志贴图取自该工具
// 实际任务输出；缺失数据只做显式说明，不推测、不补造。
func (d *pageDoc) renderStressToolReports(in ReportInput) {
	d.line("本章按压测计划顺序，每个工具统一按同一模板展示：第一行工具名称，第二行原始命令，第三行原始压测日志贴图。日志贴图取自对应工具的实际任务输出；缺失项明确标注，不推测、不补造。", 10, colMuted)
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

		var img image.Image
		var imgH float64
		if len(tr.LogLines) > 0 {
			rendered, err := RenderLogImage(tr.LogLines, tr.LogFileTag)
			if err != nil {
				d.err = fmt.Errorf("生成工具 %s 的原始日志贴图失败: %w", name, err)
				return
			}
			img = rendered
			b := img.Bounds()
			imgH = 460 * float64(b.Dy()) / float64(b.Dx())
		}

		// 标题、原始命令与日志贴图作为同一工具的一屏整体换页，避免三项被拆散；
		// 先按实际换行行数估算高度，确保图片不会落在页底而正文被挤到下一页。
		width := d.pageW - 2*d.margin
		titleH := float64(len(d.wrapLines(title, 12.5, width))) * 12.5 * 1.55
		commandH := float64(len(d.wrapLines(commandText, 10, width))) * 10 * 1.55
		note := strings.TrimSpace(tr.LogNote)
		var noteText string
		if img != nil {
			noteText = "图：该工具原始压测日志贴图（展示开头与结尾节选）。"
			if note != "" {
				noteText += note
			}
		} else {
			noteText = "日志原始贴图：" + defaultText(note, "未获取到可展示的原始日志，无法生成日志贴图。")
		}
		noteH := float64(len(d.wrapLines(noteText, 9, width))) * 9 * 1.55
		d.ensure(4 + titleH + commandH + imgH + 22 + noteH)

		d.subHeading(title)
		d.line(commandText, 10, colBody)
		if img != nil {
			if err := d.gp.ImageFrom(img, d.margin, d.y, &gopdf.Rect{W: 460, H: imgH}); err != nil {
				d.err = err
				return
			}
			d.y += imgH + 14
			d.line(noteText, 9, colMuted)
		} else {
			d.line(noteText, 10, colMuted)
		}
	}
}
