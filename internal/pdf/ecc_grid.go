package pdf

import (
	"math"
	"strings"
	"unicode"
)

// ECC 查询列表采用固定“1 个行标题列 + 8 个 GPU 数据列”的网格模型：
// 首列占版心 20%，每个 GPU 列占 10%（最多 8 列）；超过 8 张 GPU 时其余 8 个
// 列位等分 80% 版心。当前 GPU 少于 8 张时只渲染实际存在的列，但列宽不放大，
// 剩余列位保持留白，避免单卡机器上首列或唯一 GPU 列吃掉整行宽度。
const (
	eccGridLabelFraction = 0.20
	eccGridGPUFraction   = 0.10
	eccGridMaxGPUColumns = 8

	eccGridLabelSize  = 8.0
	eccGridHeaderSize = 7.5
	eccGridDataSize   = 7.5

	// 行高、基线在两行表头与两行字段行之间保持一致；单行数据行高约 19pt。
	eccGridLineHeight        = 12.0
	eccGridBaselineOffset    = 7.8
	eccGridRowVerticalPad    = 7.0
	eccGridLabelPadLeft      = 7.0
	eccGridLabelPadRight     = 5.0
	eccGridGPUPadX           = 3.0
	eccGridTitleTextLineFrac = 1.55
)

func (d *pageDoc) eccGridContentWidth() float64 {
	return d.pageW - 2*d.margin
}

// eccGridColumnWidths 返回每个表头列在页面上的实际宽度（pt）。
func (d *pageDoc) eccGridColumnWidths(headerCount int) []float64 {
	if headerCount <= 0 {
		return nil
	}
	usable := d.eccGridContentWidth()
	widths := make([]float64, headerCount)
	widths[0] = usable * eccGridLabelFraction
	gpuCols := headerCount - 1
	if gpuCols <= 0 {
		return widths
	}
	gpuFrac := eccGridGPUFraction
	if gpuCols > eccGridMaxGPUColumns {
		gpuFrac = (1 - eccGridLabelFraction) / float64(gpuCols)
	}
	for i := 1; i < headerCount; i++ {
		widths[i] = usable * gpuFrac
	}
	return widths
}

func eccGridRowHeight(maxLines int) float64 {
	if maxLines < 1 {
		maxLines = 1
	}
	return float64(maxLines)*eccGridLineHeight + eccGridRowVerticalPad
}

func eccGridCenteredTextX(x, colW, textW, pad float64) float64 {
	if textW+2*pad > colW {
		return x + pad
	}
	return x + (colW-textW)/2
}

func eccASCIIAlnum(r rune) bool {
	return r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r))
}

// eccCanBreakLabel 判断行标题在两个字符之间断行是否可读：不在拉丁/数字词
// 内部断开，也不让右括号、逗号等标点落在新行开头。
func eccCanBreakLabel(prev, next rune) bool {
	if eccASCIIAlnum(prev) && eccASCIIAlnum(next) {
		return false
	}
	if eccASCIIAlnum(prev) && (next == '_' || next == '-' || next == '.') {
		return false
	}
	switch next {
	case '）', ')', '】', ']', '，', ',', '。', '；', ';', '：', ':', '、', '%':
		return false
	}
	switch prev {
	case '（', '(', '【', '[', '“', '「':
		return false
	}
	return true
}

// eccLabelCompoundTerms 是不应在行标题折行时被拆开的复合词；这些词内部的
// 字符间隙不参与折行候选，词首/词尾仍是语义边界。
var eccLabelCompoundTerms = []string{
	"不可纠正错误", "可纠正错误", "错误来源", "错误", "不可修复显存", "待修复通道",
	"当前模式", "待生效模式", "本次运行", "微控制器", "超过阈值",
}

// eccLabelSemanticTerms 是行标题中常见的语义词；在其词首或词尾断行可让
// 两行分别保持完整的中文短语（如 “SRAM 错误” / “超过阈值”）。
var eccLabelSemanticTerms = []string{
	"不可纠正错误", "可纠正错误", "不可修复显存", "待修复通道",
	"当前模式", "待生效模式", "本次运行", "微控制器", "超过阈值",
	"不可纠正", "可纠正", "错误", "显存", "来源", "通道", "阈值", "累计", "待修复",
}

func eccHasRunesAt(runes []rune, start int, term string) bool {
	tr := []rune(term)
	if start < 0 || start+len(tr) > len(runes) {
		return false
	}
	for k := range tr {
		if runes[start+k] != tr[k] {
			return false
		}
	}
	return true
}

// eccBreakInsideCompound 返回在 i 处断行是否会拆开已知中文复合词。
func eccBreakInsideCompound(runes []rune, i int) bool {
	for _, term := range eccLabelCompoundTerms {
		tr := []rune(term)
		if len(tr) < 2 {
			continue
		}
		for start := 0; start+len(tr) <= len(runes); start++ {
			if eccHasRunesAt(runes, start, term) && i > start && i < start+len(tr) {
				return true
			}
		}
	}
	return false
}

// eccSemanticBoundary 返回在 i 处断行是否位于一个语义词的词首或词尾。
func eccSemanticBoundary(runes []rune, i int) bool {
	for _, term := range eccLabelSemanticTerms {
		tr := []rune(term)
		if len(tr) == 0 {
			continue
		}
		if i+len(tr) <= len(runes) && eccHasRunesAt(runes, i, term) {
			return true
		}
		if i-len(tr) >= 0 && eccHasRunesAt(runes, i-len(tr), term) {
			return true
		}
	}
	return false
}

// wrapECCLabel 把行标题排成最多两行的平衡文本，保留原有缩进层级，优先在
// 中文语义词边界、空白和连字符/中文与拉丁词交界处断行。
func (d *pageDoc) wrapECCLabel(raw string, size, width float64) []string {
	raw = strings.ReplaceAll(raw, "\t", "  ")
	raw = strings.TrimRight(raw, " ")
	leading := 0
	for leading < len(raw) && raw[leading] == ' ' {
		leading++
	}
	indent := raw[:leading]
	body := strings.TrimSpace(raw[leading:])
	if body == "" {
		if indent != "" {
			return []string{indent}
		}
		return []string{"-"}
	}
	indentW := d.measureWidth(indent, size)
	avail := width - indentW
	if avail < 12 {
		indent = ""
		indentW = 0
		avail = width
	}
	if d.measureWidth(body, size) <= avail+0.01 {
		return []string{indent + body}
	}
	runes := []rune(body)
	if len(runes) < 2 {
		return []string{indent + body}
	}
	bestIdx := -1
	bestScore := math.MaxFloat64
	for i := 1; i < len(runes); i++ {
		if !eccCanBreakLabel(runes[i-1], runes[i]) {
			continue
		}
		if eccBreakInsideCompound(runes, i) {
			continue
		}
		l1 := strings.TrimSpace(string(runes[:i]))
		l2 := strings.TrimSpace(string(runes[i:]))
		if l1 == "" || l2 == "" {
			continue
		}
		w1 := d.measureWidth(l1, size)
		w2 := d.measureWidth(l2, size)
		if w1+indentW > width+0.01 || w2+indentW > width+0.01 {
			continue
		}
		score := math.Max(w1, w2)
		// 空白是天然语义边界：“DRAM 不可纠正错误”优先折成 “DRAM” /
		// “不可纠正错误”，而不是把中文词拆成 “不” / “可纠正错误”。
		bonus := 0.0
		if runes[i-1] == ' ' || runes[i] == ' ' {
			bonus = math.Max(bonus, width*0.24)
		}
		// 在左括号前断行，让括号短语整体落在下一行（如 “（Parity）”）。
		switch runes[i] {
		case '（', '(', '【', '[':
			bonus = math.Max(bonus, width*0.22)
		}
		if eccSemanticBoundary(runes, i) {
			bonus = math.Max(bonus, width*0.18)
		}
		// “中文前缀-L1缓存…”：优先在连字符后断行，让 L1 与后续中文留在同一行。
		if runes[i-1] == '-' && (i < 2 || !eccASCIIAlnum(runes[i-2])) && eccASCIIAlnum(runes[i]) {
			bonus = math.Max(bonus, width*0.18)
		} else if eccASCIIAlnum(runes[i-1]) && isCJKWordRune(runes[i]) {
			// “Volatile-DRAM / 可纠正错误”：英文缩写后接中文是自然语义边界。
			bonus = math.Max(bonus, width*0.08)
		}
		score -= bonus
		if score < bestScore-1e-9 {
			bestIdx = i
			bestScore = score
		}
	}
	if bestIdx > 0 {
		return []string{
			indent + strings.TrimSpace(string(runes[:bestIdx])),
			indent + strings.TrimSpace(string(runes[bestIdx:])),
		}
	}
	// 极端窄列兜底：仍保持两行，优先不拆复合词，实在放不下再允许拆词。
	bestIdx = -1
	bestMax := math.MaxFloat64
	for _, allowCompound := range []bool{false, true} {
		for i := 1; i < len(runes); i++ {
			if !eccCanBreakLabel(runes[i-1], runes[i]) {
				continue
			}
			if !allowCompound && eccBreakInsideCompound(runes, i) {
				continue
			}
			l1 := strings.TrimSpace(string(runes[:i]))
			l2 := strings.TrimSpace(string(runes[i:]))
			if l1 == "" || l2 == "" {
				continue
			}
			w1 := d.measureWidth(l1, size)
			w2 := d.measureWidth(l2, size)
			if w1+indentW > width+0.01 || w2+indentW > width+0.01 {
				continue
			}
			mw := math.Max(w1, w2)
			if mw < bestMax {
				bestMax = mw
				bestIdx = i
			}
		}
		if bestIdx > 0 {
			break
		}
	}
	if bestIdx <= 0 || bestIdx >= len(runes) {
		return []string{indent + body}
	}
	return []string{
		indent + strings.TrimSpace(string(runes[:bestIdx])),
		indent + strings.TrimSpace(string(runes[bestIdx:])),
	}
}

// eccGridSplitInsideCompound 判断两行折行是否拆开了复合词（如 “错/误”）。
func eccGridSplitInsideCompound(lines []string) bool {
	if len(lines) != 2 {
		return false
	}
	n1 := strings.ReplaceAll(strings.TrimSpace(lines[0]), " ", "")
	n2 := strings.ReplaceAll(strings.TrimSpace(lines[1]), " ", "")
	if n1 == "" || n2 == "" {
		return false
	}
	joined := []rune(n1 + n2)
	return eccBreakInsideCompound(joined, len([]rune(n1)))
}

// wrapECCLabelFitted 在保持两行内且不拆复合词的前提下折行；若基准字号下
// 无法排进行标题列（如超长括号字段），逐步缩小该行标题字号，而不是让文字
// 溢出到 GPU 数据列或把复合词拆碎。
func (d *pageDoc) wrapECCLabelFitted(raw string, size, width float64) ([]string, float64) {
	const minSize = 6.4
	const step = 0.1
	for s := size; s >= minSize-1e-9; s -= step {
		lines := d.wrapECCLabel(raw, s, width)
		fits := true
		for _, ln := range lines {
			if d.measureWidth(ln, s) > width+0.01 {
				fits = false
				break
			}
		}
		if fits && !eccGridSplitInsideCompound(lines) {
			return lines, s
		}
	}
	return d.wrapECCLabel(raw, minSize, width), minSize
}

// wrapECCHeader 优先让表头在空白处折成两行（如 “GPU0” / “01:00.0”），
// 保证 GPU 编号与 Bus ID 完整可读，不会挤压列宽。
func (d *pageDoc) wrapECCHeader(raw string, size, width float64) []string {
	text := strings.TrimSpace(raw)
	if text == "" {
		return []string{""}
	}
	if d.measureWidth(text, size) <= width+0.01 {
		return []string{text}
	}
	if fields := strings.Fields(text); len(fields) >= 2 {
		bestK := -1
		bestMax := math.MaxFloat64
		for k := 1; k < len(fields); k++ {
			l1 := strings.Join(fields[:k], " ")
			l2 := strings.Join(fields[k:], " ")
			w1 := d.measureWidth(l1, size)
			w2 := d.measureWidth(l2, size)
			if w1 > width+0.01 || w2 > width+0.01 {
				continue
			}
			mw := math.Max(w1, w2)
			if mw < bestMax {
				bestMax = mw
				bestK = k
			}
		}
		if bestK > 0 {
			return []string{
				strings.Join(fields[:bestK], " "),
				strings.Join(fields[bestK:], " "),
			}
		}
	}
	return d.wrapLinesBalanced(text, size, width)
}

// measureECCDataWidth 以等宽拉丁字体测量 ECC 数据单元格（tabular-nums）。
func (d *pageDoc) measureECCDataWidth(text string, size float64) float64 {
	total := 0.0
	for _, r := range splitRuns(text) {
		fam, fsize := fontFamily, size
		if r.latin {
			fam, fsize = latinMonoFamily, size*latinScale
		}
		if !d.setFont(fam, fsize) {
			return total
		}
		w, err := d.gp.MeasureTextWidth(r.text)
		if err != nil {
			d.err = err
			return total
		}
		total += w
	}
	return total
}

// writeECCDataAtX 用等宽拉丁字体写 ECC 数据单元格，数字等宽对齐；非拉丁
// 字符（如 →）仍回退到与全文一致的字形。
func (d *pageDoc) writeECCDataAtX(x, size float64, text string, col rgb) {
	d.gp.SetTextColor(col.r, col.g, col.b)
	for _, run := range splitRuns(text) {
		fam, fsize := fontFamily, size
		if run.latin {
			fam, fsize = latinMonoFamily, size*latinScale
		}
		if !d.setFont(fam, fsize) {
			return
		}
		d.gp.SetX(x)
		d.gp.SetY(d.y)
		if err := d.gp.Text(run.text); err != nil {
			d.err = err
			return
		}
		w, err := d.gp.MeasureTextWidth(run.text)
		if err != nil {
			d.err = err
			return
		}
		x += w
	}
}

// wrapECCData 按等宽数字宽度对数据值折行，保持拉丁词/数字完整（如
// “Not Supported” 在空格处、“01:00.0”保持完整）。
func (d *pageDoc) wrapECCData(raw string, size, width float64) []string {
	text := strings.TrimSpace(raw)
	if text == "" {
		text = "-"
	}
	if d.measureECCDataWidth(text, size) <= width+0.01 {
		return []string{text}
	}
	var out []string
	paragraphs := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for _, para := range paragraphs {
		line := ""
		for _, tok := range wrapTokens(para) {
			if strings.TrimSpace(tok) == "" {
				if line != "" {
					line += tok
				}
				continue
			}
			if line != "" && d.measureECCDataWidth(strings.TrimRight(line, " ")+tok, size) > width+0.01 {
				if trimmed := strings.TrimRight(line, " "); trimmed != "" {
					out = append(out, trimmed)
				}
				line = ""
			}
			if line == "" && d.measureECCDataWidth(tok, size) > width+0.01 {
				for _, r := range tok {
					if line != "" && d.measureECCDataWidth(line+string(r), size) > width+0.01 {
						out = append(out, line)
						line = ""
					}
					line += string(r)
				}
				continue
			}
			line += tok
		}
		if trimmed := strings.TrimRight(line, " "); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 {
		out = append(out, "-")
	}
	return out
}

// renderECCGrid 渲染完整的 ECC 查询列表网格（第二章首次采集、第四章二次采集共用）。
// 网格使用固定 20% + 8×10% 的列位，防止单卡时列宽被放大；行标题列左对齐且保留
// 缩进、最多两行，GPU 数据列使用等宽数字。表题、表头与首行数据保持同页，跨页时
// 自动重复表头且不拆分单行。
func (d *pageDoc) renderECCGrid(title, note string, headers []string, rawRows [][]string, preBlank, titleSize float64, showNote bool) {
	if d.err != nil || len(headers) == 0 {
		return
	}
	rows := make([][]string, len(rawRows))
	for i, row := range rawRows {
		cells := make([]string, len(headers))
		for j := range headers {
			cell := ""
			if j < len(row) {
				cell = strings.TrimRight(row[j], " ")
			}
			if j > 0 && strings.TrimSpace(cell) == "" {
				cell = "-"
			}
			cells[j] = cell
		}
		if strings.TrimSpace(cells[0]) == "" {
			cells[0] = "-"
		}
		rows[i] = cells
	}

	widths := d.eccGridColumnWidths(len(headers))
	xs := make([]float64, len(headers))
	tableW := 0.0
	x := d.margin
	for i, w := range widths {
		xs[i] = x
		x += w
		tableW += w
	}
	labelContentW := widths[0] - eccGridLabelPadLeft - eccGridLabelPadRight
	if labelContentW < 20 {
		labelContentW = 20
	}

	headerLines := make([][]string, len(headers))
	maxHeaderLines := 1
	for i, h := range headers {
		if i == 0 {
			headerLines[i] = d.wrapECCLabel(h, eccGridHeaderSize, labelContentW)
		} else {
			headerLines[i] = d.wrapECCHeader(h, eccGridHeaderSize, widths[i]-2*eccGridGPUPadX)
		}
		if len(headerLines[i]) > maxHeaderLines {
			maxHeaderLines = len(headerLines[i])
		}
	}
	headerH := eccGridRowHeight(maxHeaderLines)

	rowLines := make([][][]string, len(rows))
	rowLabelSizes := make([]float64, len(rows))
	rowLineCounts := make([]int, len(rows))
	rowHeights := make([]float64, len(rows))
	for i, row := range rows {
		cells := make([][]string, len(headers))
		cells[0], rowLabelSizes[i] = d.wrapECCLabelFitted(row[0], eccGridLabelSize, labelContentW)
		maxLines := len(cells[0])
		for j := 1; j < len(headers); j++ {
			cells[j] = d.wrapECCData(row[j], eccGridDataSize, widths[j]-2*eccGridGPUPadX)
			if len(cells[j]) > maxLines {
				maxLines = len(cells[j])
			}
		}
		rowLines[i] = cells
		rowLineCounts[i] = maxLines
		rowHeights[i] = eccGridRowHeight(maxLines)
	}

	title = strings.TrimSpace(title)
	var titleLines []string
	if title != "" {
		titleLines = d.wrapLines(title, titleSize, d.eccGridContentWidth())
	}
	titleBlockH := float64(len(titleLines)) * titleSize * eccGridTitleTextLineFrac
	titleGap := 0.0
	if len(titleLines) > 0 {
		titleGap = 2
	}
	firstRowH := 0.0
	if len(rowHeights) > 0 {
		firstRowH = rowHeights[0]
	}
	need := preBlank + titleBlockH + titleGap + headerH + firstRowH
	if d.y+need > d.pageH-50 {
		d.newPage()
	}
	d.blank(preBlank)
	for _, ln := range titleLines {
		d.line(ln, titleSize, colAccent)
	}
	if len(titleLines) > 0 {
		d.blank(titleGap)
	}

	drawHeader := func() {
		top := d.y
		d.lastHeaderY = top
		d.gp.SetFillColor(238, 241, 246)
		d.gp.RectFromUpperLeftWithStyle(d.margin, top, tableW, headerH, "F")
		d.gp.SetFillColor(255, 255, 255)
		blockH := float64(maxHeaderLines) * eccGridLineHeight
		blockTop := top + (headerH-blockH)/2
		for i, lines := range headerLines {
			if len(lines) == 0 {
				continue
			}
			lineStart := blockTop + float64(maxHeaderLines-len(lines))*eccGridLineHeight/2
			for j, ln := range lines {
				d.y = lineStart + float64(j)*eccGridLineHeight + eccGridBaselineOffset
				if i == 0 {
					d.writeAtX(d.margin+eccGridLabelPadLeft, ln, eccGridHeaderSize, colTitle)
				} else {
					tw := d.measureWidth(ln, eccGridHeaderSize)
					tx := eccGridCenteredTextX(xs[i], widths[i], tw, eccGridGPUPadX)
					d.writeAtX(tx, ln, eccGridHeaderSize, colTitle)
				}
				if d.err != nil {
					return
				}
			}
		}
		d.y = top + headerH
	}

	// 表头与首行数据同页：若剩余空间不足，已在此前主动换页。
	drawHeader()
	for i := range rows {
		rowH := rowHeights[i]
		if d.y+rowH > d.pageH-50 {
			d.newPage()
			drawHeader()
			if d.err != nil {
				return
			}
		}
		rowTop := d.y
		blockH := float64(rowLineCounts[i]) * eccGridLineHeight
		blockTop := rowTop + (rowH-blockH)/2
		for j := range headers {
			lines := rowLines[i][j]
			lineStart := blockTop + float64(rowLineCounts[i]-len(lines))*eccGridLineHeight/2
			for k, ln := range lines {
				d.y = lineStart + float64(k)*eccGridLineHeight + eccGridBaselineOffset
				if j == 0 {
					lblSize := eccGridLabelSize
					if i < len(rowLabelSizes) && rowLabelSizes[i] > 0 {
						lblSize = rowLabelSizes[i]
					}
					d.writeAtX(xs[0]+eccGridLabelPadLeft, ln, lblSize, colBody)
				} else {
					tw := d.measureECCDataWidth(ln, eccGridDataSize)
					tx := eccGridCenteredTextX(xs[j], widths[j], tw, eccGridGPUPadX)
					d.writeECCDataAtX(tx, eccGridDataSize, ln, colBody)
				}
				if d.err != nil {
					return
				}
			}
		}
		d.y = rowTop + rowH
		d.gp.SetLineWidth(0.6)
		d.gp.SetStrokeColor(226, 230, 236)
		d.gp.Line(d.margin, d.y, d.margin+tableW, d.y)
		d.gp.SetStrokeColor(0, 0, 0)
	}
	if showNote && strings.TrimSpace(note) != "" {
		d.blank(10)
		d.line(note, 9, colMuted)
	}
	// 与后续小节/下一张表之间留白，避免下一段标题紧贴表格底线。
	d.blank(8)
}
