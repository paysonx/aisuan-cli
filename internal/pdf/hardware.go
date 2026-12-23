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
		d.subHeading(fmt.Sprintf("%s（%s）", report.ModuleLabel(sec.Module), sec.Module))
		if strings.TrimSpace(sec.Intro) != "" {
			d.line(sec.Intro, 9.5, colMuted)
		}
		for _, tbl := range sec.Tables {
			d.hardwareTable(tbl, report.ModuleLabel(sec.Module))
		}
		if strings.TrimSpace(sec.Note) != "" {
			d.line(sec.Note, 9.5, colMuted)
		}
		d.blank(4)
	}
}

// hardwareTable 渲染一张结构化硬件表：可选小标题、原始文本块或数据表格、
// 表下汇总行。列数过多或最小列宽之和超过版心时按列纵向拆成多张子表，
// 每张续表重复第一列主键（序号/设备名），保证 A4 纵向内每列可读。
func (d *pageDoc) hardwareTable(tbl HardwareTable, moduleLabel string) {
	if d.err != nil {
		return
	}
	title := strings.TrimSpace(tbl.Title)
	renderTitle := func(t string) {
		if strings.TrimSpace(t) == "" {
			return
		}
		d.blank(2)
		d.ensure(24)
		d.line(t, 10, colAccent)
	}
	renderRaw := func() {
		if strings.TrimSpace(tbl.Raw) == "" {
			return
		}
		for _, ln := range strings.Split(strings.ReplaceAll(tbl.Raw, "\t", "  "), "\n") {
			if strings.TrimSpace(ln) == "" {
				continue
			}
			d.line(ln, 8, colBody)
		}
	}
	if len(tbl.Headers) == 0 || len(tbl.Rows) == 0 {
		renderTitle(title)
		renderRaw()
		return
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
	parts := d.hardwareParts(tbl.Headers, rows)
	base := title
	if base == "" {
		base = strings.TrimSpace(moduleLabel)
	}
	if base == "" {
		base = "硬件明细"
	}
	for pi, cols := range parts {
		partTitle := ""
		if len(parts) == 1 {
			partTitle = title
		} else {
			partTitle = fmt.Sprintf("%s（%d/%d）", base, pi+1, len(parts))
		}
		renderTitle(partTitle)
		if pi == 0 {
			renderRaw()
		} else {
			d.line(fmt.Sprintf("续表：重复主键列「%s」，与上一表按行一一对应。", tbl.Headers[cols[0]]), 8.5, colMuted)
		}
		headers := projectStrings(tbl.Headers, cols)
		partRows := projectRows(rows, cols)
		size := d.hardwarePartSize(headers, partRows)
		d.table(headers, d.hardwareWidths(headers, partRows, size), partRows, size)
	}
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

// hardwareTableMaxCols 是纵向拆表后单张子表允许的最大列数（含重复的主键列）。
// 超过或最小列宽之和超过版心时按列拆分，使 9pt 字号下每列仍有可读宽度。
const hardwareTableMaxCols = 8

const hardwareTableBaseSize = 9.0

// hardwareMinSize 是宽表单列仍超宽时的最低字号（与改造前的缩字号下限一致）。
const hardwareMinSize = 7.0

// hardwareParts 计算列拆分方案：返回每张子表包含的列下标。
// 第一列始终作为主键列在每张子表重复；其余列在不超列数上限（8 列）且
// 9pt 最小列宽之和不超过版心的前提下，尽量平均地分配到最少子表中。
func (d *pageDoc) hardwareParts(headers []string, rows [][]string) [][]int {
	n := len(headers)
	if n <= 1 {
		return [][]int{allColIndexes(n)}
	}
	total := d.pageW - 2*d.margin
	minW := d.hardwareMinWidths(headers, rows, hardwareTableBaseSize)
	m := n - 1
	for k := 1; k <= m; k++ {
		parts := distributeColumns(n, k)
		ok := true
		for _, cols := range parts {
			if len(cols) > hardwareTableMaxCols || sumWidths(cols, minW) > total {
				ok = false
				break
			}
		}
		if ok {
			return parts
		}
	}
	// 极端情况（单列本身超过版心）：主键列 + 每列一张子表，由字号回退兜底。
	return distributeColumns(n, m)
}

// distributeColumns 将下标 1..n-1 尽量均匀地分到 k 张子表中，每张子表首位均为 0（主键列）。
func distributeColumns(n, k int) [][]int {
	if k <= 0 {
		return nil
	}
	m := n - 1
	q := m / k
	r := m % k
	parts := make([][]int, 0, k)
	next := 1
	for i := 0; i < k; i++ {
		cnt := q
		if i < r {
			cnt++
		}
		if cnt == 0 {
			continue
		}
		cols := make([]int, 0, cnt+1)
		cols = append(cols, 0)
		for j := 0; j < cnt; j++ {
			cols = append(cols, next)
			next++
		}
		parts = append(parts, cols)
	}
	return parts
}

func allColIndexes(n int) []int {
	cols := make([]int, n)
	for i := range cols {
		cols[i] = i
	}
	return cols
}

func projectStrings(in []string, cols []int) []string {
	out := make([]string, len(cols))
	for i, c := range cols {
		if c >= 0 && c < len(in) {
			out[i] = in[c]
		}
	}
	return out
}

func projectRows(rows [][]string, cols []int) [][]string {
	out := make([][]string, len(rows))
	for i, row := range rows {
		out[i] = projectStrings(row, cols)
	}
	return out
}

func sumWidths(cols []int, widths []float64) float64 {
	sum := 0.0
	for _, c := range cols {
		if c >= 0 && c < len(widths) {
			sum += widths[c]
		}
	}
	return sum
}

// hardwarePartSize 为拆出的子表选字号：从 9pt 起按 0.5pt 递减，
// 直到该子表最小列宽之和不超过版心；仍不满足时返回最低字号。
func (d *pageDoc) hardwarePartSize(headers []string, rows [][]string) float64 {
	total := d.pageW - 2*d.margin
	for size := hardwareTableBaseSize; size >= hardwareMinSize; size -= 0.5 {
		minW := d.hardwareMinWidths(headers, rows, size)
		sum := 0.0
		for _, w := range minW {
			sum += w
		}
		if sum <= total {
			return size
		}
	}
	return hardwareMinSize
}

// hardwareMinWidths 返回每列在给定字号下的最小可断宽度。
func (d *pageDoc) hardwareMinWidths(headers []string, rows [][]string, size float64) []float64 {
	minW := make([]float64, len(headers))
	for i := range headers {
		minW[i], _ = d.hardwareColumnMetrics(headers, rows, i, size)
	}
	return minW
}

// hardwareColumnMetrics 计算单列在给定字号下的最小可断宽度与期望整格宽度。
func (d *pageDoc) hardwareColumnMetrics(headers []string, rows [][]string, i int, size float64) (minW, wantW float64) {
	if i < 0 || i >= len(headers) {
		return 0, 0
	}
	hdr := headers[i]
	mn := d.longestWordWidth(hdr, size)
	mx := d.measureWidth(hdr, size)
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
	minW = math.Max(mn+7, 22)
	// 表头尽量两行内排下：至少要能容下表头宽度的一半（加内边距），
	// 避免"不正常关机次数"这类长表头被挤成三四行。
	if hdrW := d.measureWidth(hdr, size); hdrW > 0 {
		if need := hdrW/2 + 7; need > minW {
			minW = need
		}
	}
	wantW = math.Max(math.Min(mx+8, 170), minW)
	return minW, wantW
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
		minW[i], wantW[i] = d.hardwareColumnMetrics(headers, rows, i, size)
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
