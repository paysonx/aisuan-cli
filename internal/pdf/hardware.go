package pdf

import (
	"fmt"
	"math"
	"strings"

	"aisuan/internal/report"
)

// renderHardware 渲染第二章硬件清单：优先使用构建层提供的结构化表格
// （与 CLI 表格同表头、同字段），未提供时才回退到配置单字段平铺表。
func (d *pageDoc) renderHardware(in ReportInput) {
	if len(in.Hardware) == 0 {
		d.renderHardwareSheet(in)
		return
	}
	d.chapter("第二章 硬件清单")
	itemCount := 0
	if in.Sheet != nil {
		itemCount = len(in.Sheet.Items)
	}
	d.line(fmt.Sprintf("以下按九模块以表格展示实测硬件数据（来源：collect-1/report.json）；配置单 config-sheet.json 共 %d 条字段，原始明细见证据包。", itemCount), 10.5, colMuted)

	for _, sec := range in.Hardware {
		heading := fmt.Sprintf("%s（%s）", report.ModuleLabel(sec.Module), sec.Module)
		if status := strings.TrimSpace(sec.Status); status != "" {
			heading += " — " + status
		}
		d.subHeading(heading)
		if strings.TrimSpace(sec.Intro) != "" {
			d.line(sec.Intro, 9.5, colMuted)
		}
		for _, tbl := range sec.Tables {
			d.hardwareTable(tbl)
		}
		if strings.TrimSpace(sec.Note) != "" {
			d.line(sec.Note, 9.5, colMuted)
		}
		d.blank(4)
	}
}

// hardwareTable 渲染一张结构化硬件表：可选小标题、原始文本块或数据表格、
// 表下汇总行。
func (d *pageDoc) hardwareTable(tbl HardwareTable) {
	if d.err != nil {
		return
	}
	if tbl.ECCGrid {
		d.renderECCGrid(tbl.Title, "", tbl.Headers, tbl.Rows, 2, 10, false)
		return
	}
	if strings.TrimSpace(tbl.Title) != "" {
		d.blank(2)
		// 预留标题与表头/首行同页的高度，避免表题与表格分离。
		d.ensure(56)
		d.line(tbl.Title, 10, colAccent)
	}
	if strings.TrimSpace(tbl.Raw) != "" {
		for _, ln := range strings.Split(strings.ReplaceAll(tbl.Raw, "\t", "  "), "\n") {
			if strings.TrimSpace(ln) == "" {
				continue
			}
			d.line(ln, 8, colBody)
		}
	}
	if len(tbl.Headers) == 0 || len(tbl.Rows) == 0 {
		return
	}
	size := 9.0
	switch {
	case len(tbl.Headers) >= 14:
		size = 7.0
	case len(tbl.Headers) >= 12:
		size = 7.5
	case len(tbl.Headers) >= 9:
		size = 8.0
	case len(tbl.Headers) >= 7:
		size = 8.5
	}
	// 硬件表里空单元格（如拓扑矩阵缺列）用 "-" 占位，避免被通用表格渲染成“（无可信值）”。
	rows := make([][]string, len(tbl.Rows))
	for i, row := range tbl.Rows {
		cells := make([]string, len(row))
		for j, c := range row {
			if strings.TrimSpace(c) == "" {
				c = "-"
			}
			cells[j] = c
		}
		rows[i] = cells
	}
	d.table(tbl.Headers, d.hardwareWidths(tbl.Headers, rows, size), rows, size)
	if len(tbl.Footers) > 0 {
		parts := make([]string, 0, len(tbl.Footers))
		for _, f := range tbl.Footers {
			if len(f) >= 2 {
				parts = append(parts, f[0]+"： "+f[1])
			} else if len(f) == 1 {
				parts = append(parts, f[0])
			}
		}
		if len(parts) > 0 {
			d.line("汇总： "+strings.Join(parts, "； "), 9, colMuted)
		}
	}
}

// hardwareWidths 按列内容分配列宽：每列先保“最小可断宽度”（表头与各单元格中
// 不可再分的词/CJK 单字再加内边距，保证型号、序列号、版本号等短值不会从中间断开），
// 剩余宽度再按“期望宽度（整格单行放下的宽度）- 最小宽度”的缺口比例分配，
// 使长文本列（型号、网卡名）得到主要空间，短列保持紧凑。
func (d *pageDoc) hardwareWidths(headers []string, rows [][]string, size float64) []float64 {
	total := d.pageW - 2*d.margin
	n := len(headers)
	minW := make([]float64, n)
	wantW := make([]float64, n)
	for i := range headers {
		mn := d.longestWordWidth(headers[i], size)
		mx := d.measureWidth(headers[i], size)
		for _, row := range rows {
			if i >= len(row) || strings.TrimSpace(row[i]) == "" {
				continue
			}
			if w := d.longestWordWidth(row[i], size); w > mn {
				mn = w
			}
			if w := d.measureWidth(row[i], size); w > mx {
				mx = w
			}
		}
		minW[i] = math.Max(mn+7, 22)
		// 表头尽量两行内排下：至少要能容下表头宽度的一半（加内边距），
		// 避免"不正常关机次数"这类长表头被挤成三四行。
		if hdr := d.measureWidth(headers[i], size); hdr > 0 {
			if need := hdr/2 + 7; need > minW[i] {
				minW[i] = need
			}
		}
		wantW[i] = math.Max(math.Min(mx+8, 170), minW[i])
	}
	sumMin, sumGap := 0.0, 0.0
	for i := range headers {
		sumMin += minW[i]
		sumGap += wantW[i] - minW[i]
	}
	w := make([]float64, n)
	if sumMin >= total {
		// 极端宽表（列很多）：最小宽度之和已超版心时按最小宽度比例压缩；
		// 表头与单元格都会继续折行，不会横向溢出版心。
		sum := sumMin
		for i := range w {
			w[i] = minW[i] / sum
		}
		return w
	}
	remain := total - sumMin
	for i := range headers {
		extra := remain / float64(n)
		if sumGap > 0 {
			extra = remain * (wantW[i] - minW[i]) / sumGap
		}
		w[i] = minW[i] + extra
	}
	sum := 0.0
	for _, v := range w {
		sum += v
	}
	for i := range w {
		w[i] /= sum
	}
	return w
}

// longestWordWidth 返回文本中折行时不可再分片段的最大测量宽度：空白分隔的
// 拉丁/数字词按点号、斜杠、连字符、冒号等折点再切成片段（版本号如 98.06.4E.40.88
// 可读地在点号后折行），CJK 按单个字计。
func (d *pageDoc) longestWordWidth(text string, size float64) float64 {
	maxW := 0.0
	consider := func(s string) {
		if s == "" {
			return
		}
		if w := d.measureWidth(s, size); w > maxW {
			maxW = w
		}
	}
	for _, tok := range wrapTokens(text) {
		if strings.TrimSpace(tok) == "" {
			continue
		}
		if isSingleCJKToken(tok) {
			consider(tok)
			continue
		}
		// 短词（如 Bus ID "01:00.0"、数值 "238.5"）整体不拆；仅对长版本号/长料号
		// 允许在标点处折行，从而把省下的宽度让给型号等长文本列。
		if d.measureWidth(tok, size) <= size*4.5 {
			consider(tok)
			continue
		}
		for _, piece := range splitLongToken(tok) {
			consider(piece)
		}
	}
	return maxW
}

func isSingleCJKToken(tok string) bool {
	rs := []rune(tok)
	return len(rs) == 1 && isCJKWordRune(rs[0])
}
