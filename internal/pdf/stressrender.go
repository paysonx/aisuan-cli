package pdf

import (
	"fmt"
	"strings"

	"github.com/signintech/gopdf"
)

// renderStressToolReports 按统一模板逐个工具汇报。每个工具固定包含：
// 基本信息 → 实测结果 → 温度/功耗曲线 → NVRM Xid 检查 → 原始压测日志贴图，
// 顺序与版式不随工具变化；缺失数据只做显式说明，不推测、不补造。
func (d *pageDoc) renderStressToolReports(in ReportInput) {
	d.line("本章按压测计划顺序，对每个工具使用同一模板汇报：基本信息、实测结果、温度/功耗曲线、NVRM Xid 检查、原始压测日志贴图。所有实测值与日志均取自对应工具的实际任务记录；缺失项明确标注，不推测、不补造。", 10, colMuted)
	for i, tr := range in.StressToolReports {
		if d.err != nil {
			return
		}
		idx := tr.Index
		if idx <= 0 {
			idx = i + 1
		}
		total := tr.Total
		if total <= 0 {
			total = len(in.StressToolReports)
		}
		name := defaultText(strings.TrimSpace(tr.Name), "未命名工具")
		// 基本信息表是每个工具模板的第一屏：宁可提前换页，也不把标题与表格拆到两页。
		d.ensure(210)
		d.subHeading(fmt.Sprintf("3.%d 工具 %d/%d：%s", idx, idx, total, name))
		d.renderStressToolBasic(tr, idx, total, name)
		d.renderStressToolResult(tr)
		d.renderStressToolTemperature(tr)
		d.renderStressToolXid(tr)
		d.renderStressToolRawLog(tr)
	}
}

func (d *pageDoc) stressBlockTitle(title string) {
	// 留出后续表格首屏高度，避免区块标题孤悬页底。
	d.ensure(68)
	d.blank(2)
	d.line(title, 11, colAccent)
}

func (d *pageDoc) renderStressToolBasic(tr StressToolReport, idx, total int, name string) {
	d.stressBlockTitle("基本信息")
	duration := "默认时长"
	if tr.DurationSec > 0 {
		duration = fmt.Sprintf("%d 秒", tr.DurationSec)
	}
	params := defaultText(strings.TrimSpace(tr.Params), "默认参数")
	status := defaultText(strings.TrimSpace(tr.Status), "（未记录）")
	rows := [][]string{
		{"工具序号", fmt.Sprintf("%d/%d", idx, total)},
		{"工具名称", name},
		{"计划时长", duration},
		{"执行参数", params},
		{"执行状态", status},
	}
	d.table([]string{"项目", "内容"}, []float64{0.24, 0.76}, rows, 10)
}

func (d *pageDoc) renderStressToolResult(tr StressToolReport) {
	d.stressBlockTitle("实测结果")
	rows := make([][]string, 0, len(tr.Metrics)+1)
	for _, m := range tr.Metrics {
		rows = append(rows, []string{
			defaultText(strings.TrimSpace(m.Label), "（未记录指标）"),
			defaultText(strings.TrimSpace(m.Value), "（空）"),
		})
	}
	if len(rows) == 0 {
		rows = append(rows, []string{"实测结果", "（无可用实测摘要）"})
	}
	d.table([]string{"指标", "实测值"}, []float64{0.42, 0.58}, rows, 10)
	if note := strings.TrimSpace(tr.ResultNote); note != "" {
		d.line("结果说明："+note, 9.5, colMuted)
	}
}

func (d *pageDoc) renderStressToolTemperature(tr StressToolReport) {
	valid := make([]TempSample, 0, len(tr.TempSamples))
	minTemp, maxTemp := 0.0, 0.0
	for _, s := range tr.TempSamples {
		if !s.HasTemp {
			continue
		}
		valid = append(valid, s)
		if len(valid) == 1 || s.TempC < minTemp {
			minTemp = s.TempC
		}
		if len(valid) == 1 || s.TempC > maxTemp {
			maxTemp = s.TempC
		}
	}
	if len(valid) == 0 {
		d.stressBlockTitle("温度/功耗曲线")
		if len(tr.TempSamples) > 0 {
			d.line(fmt.Sprintf("已读取该工具 %d 条采样记录，但无有效温度值，无法绘制曲线。", len(tr.TempSamples)), 10, colMuted)
		} else {
			d.line("未找到该工具的温度/功耗采样记录（可能尚未采集或工具未产生采样）。", 10, colMuted)
		}
		return
	}
	thresholdText := "未设置"
	if tr.TempThreshold > 0 {
		thresholdText = fmt.Sprintf("%.1f°C", tr.TempThreshold)
	}
	stats := fmt.Sprintf("采样点数：%d；温度范围：%.1f°C ~ %.1f°C；保护阈值：%s", len(valid), minTemp, maxTemp, thresholdText)
	caption := "图：GPU 温度曲线（横轴为采样次序，红色虚线为保护阈值，纵轴按样本自动缩放）。"
	chart := RenderTemperatureChart(tr.TempSamples, tr.TempThreshold)
	if chart == nil {
		d.stressBlockTitle("温度/功耗曲线")
		d.line(stats, 10, colBody)
		return
	}
	b := chart.Bounds()
	h := 460 * float64(b.Dy()) / float64(b.Dx())
	// 小节标题、采样摘要、曲线与图注作为整体换页，保证同一工具的曲线版式完整。
	d.ensure(h + 110)
	if d.err != nil {
		return
	}
	d.stressBlockTitle("温度/功耗曲线")
	d.line(stats, 10, colBody)
	if err := d.gp.ImageFrom(chart, d.margin, d.y, &gopdf.Rect{W: 460, H: h}); err != nil {
		d.err = err
		return
	}
	d.y += h + 8
	d.line(caption, 9, colMuted)
}

func (d *pageDoc) renderStressToolXid(tr StressToolReport) {
	d.stressBlockTitle("NVRM Xid 检查")
	summary := strings.TrimSpace(tr.XidSummary)
	if summary != "" {
		d.line(summary, 10, colBody)
	}
	if len(tr.XidLines) == 0 {
		if summary == "" {
			d.line("未获取到该工具的 NVRM Xid 检查结果。", 10, colMuted)
		}
		return
	}
	const maxLines = 20
	limit := len(tr.XidLines)
	if limit > maxLines {
		limit = maxLines
	}
	for _, line := range tr.XidLines[:limit] {
		d.line(line, 9, colBody)
	}
	if len(tr.XidLines) > limit {
		d.line(fmt.Sprintf("（其余 %d 条原始 Xid 记录归档于证据包）", len(tr.XidLines)-limit), 9, colMuted)
	}
}

func (d *pageDoc) renderStressToolRawLog(tr StressToolReport) {
	if len(tr.LogLines) == 0 {
		d.stressBlockTitle("原始压测日志贴图")
		if note := strings.TrimSpace(tr.LogNote); note != "" {
			d.line(note, 9.5, colMuted)
		}
		d.line("未获取到可展示的原始日志，无法生成日志贴图。", 10, colMuted)
		return
	}
	img, err := RenderLogImage(tr.LogLines, tr.LogFileTag)
	if err != nil {
		d.stressBlockTitle("原始压测日志贴图")
		d.err = fmt.Errorf("生成原始日志贴图失败: %w", err)
		return
	}
	b := img.Bounds()
	h := 460 * float64(b.Dy()) / float64(b.Dx())
	// 小节标题、归档提示、贴图与图注作为整体换页，避免标题/提示与贴图分居两页。
	d.ensure(h + 100)
	if d.err != nil {
		return
	}
	d.stressBlockTitle("原始压测日志贴图")
	if note := strings.TrimSpace(tr.LogNote); note != "" {
		d.line(note, 9.5, colMuted)
	}
	if err := d.gp.ImageFrom(img, d.margin, d.y, &gopdf.Rect{W: 460, H: h}); err != nil {
		d.err = err
		return
	}
	d.y += h + 8
	d.line("图：该工具原始压测日志贴图（固定版式，展示开头与结尾节选；完整原始日志归档于证据包）。", 9, colMuted)
}
