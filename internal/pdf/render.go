package pdf

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"unicode"

	"github.com/signintech/gopdf"

	"aisuan/internal/contract"
	"aisuan/internal/report"
)

type rgb struct{ r, g, b uint8 }

var (
	colBody   = rgb{25, 28, 34}
	colMuted  = rgb{100, 108, 120}
	colTitle  = rgb{20, 62, 120}
	colAccent = rgb{30, 84, 150}
	colRed    = rgb{186, 32, 32}
	colOrange = rgb{190, 105, 10}
)

type pageDoc struct {
	gp           *gopdf.GoPdf
	y            float64
	pageW, pageH float64
	margin       float64
	lastHeaderY  float64
	err          error
	// chapters 按渲染顺序记录章标题，供测试验证章节数量与编号连续。
	chapters []string
}

// Render 把报告输入渲染为中文 PDF，写到 path。
// 每次调用都新建 gopdf 实例（不可并发复用实例），嵌入字体为仓库内的 DroidSansFallbackFull。
func Render(path string, in ReportInput) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("PDF 输出路径为空")
	}
	d, err := buildReportDoc(in)
	if err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("创建 PDF 文件失败: %w", err)
	}
	if _, err := d.gp.WriteTo(f); err != nil {
		f.Close()
		return fmt.Errorf("写入 PDF 失败: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("关闭 PDF 文件失败: %w", err)
	}
	return nil
}

// buildReportDoc 按固定章节顺序构建 PDF 文档：封面、硬件清单、压测结果、
// 复查 GPU、异常清单，共五章；不再生成未验证声明附注章。
func buildReportDoc(in ReportInput) (*pageDoc, error) {
	d, err := newPageDoc()
	if err != nil {
		return nil, err
	}
	d.renderCover(in)
	d.newPage()
	d.renderHardware(in)
	d.renderStress(in)
	d.renderCompare(in)
	d.renderAnomalies(in)
	if d.err != nil {
		return nil, fmt.Errorf("PDF 渲染失败: %w", d.err)
	}
	return d, nil
}

func newPageDoc() (*pageDoc, error) {
	gp := &gopdf.GoPdf{}
	size := *gopdf.PageSizeA4
	gp.Start(gopdf.Config{PageSize: size, Unit: gopdf.UnitPT})
	// 必须先注册字体，再 SetFont / 添加内容。CJK 与拉丁各一（见 font.go 说明）。
	if err := gp.AddTTFFontByReader(fontFamily, bytes.NewReader(fontTTF)); err != nil {
		return nil, fmt.Errorf("加载内嵌字体 %s 失败: %w", fontName, err)
	}
	if err := gp.AddTTFFontByReader(latinFamily, bytes.NewReader(latinFontTTF)); err != nil {
		return nil, fmt.Errorf("加载内嵌字体 %s 失败: %w", latinFontName, err)
	}
	if err := gp.AddTTFFontByReader(latinMonoFamily, bytes.NewReader(latinMonoFontTTF)); err != nil {
		return nil, fmt.Errorf("加载内嵌字体 %s 失败: %w", latinMonoFontName, err)
	}
	gp.AddPage()
	d := &pageDoc{
		gp:     gp,
		y:      56,
		pageW:  size.W,
		pageH:  size.H,
		margin: 50,
	}
	return d, nil
}

func (d *pageDoc) newPage() {
	if d.err != nil {
		return
	}
	d.gp.AddPage()
	d.y = 56
}

func (d *pageDoc) ensure(height float64) {
	if d.err != nil {
		return
	}
	if d.y+height > d.pageH-50 {
		d.newPage()
	}
}

func (d *pageDoc) setFont(family string, size float64) bool {
	if d.err != nil {
		return false
	}
	if err := d.gp.SetFont(family, "", size); err != nil {
		d.err = err
		return false
	}
	return true
}

// textRun 是一段同字体的文本片段；latin=true 时用 DejaVu Sans 渲染。
type textRun struct {
	text  string
	latin bool
}

// splitRuns 把文本按应使用的字体切分：优先 DejaVu Sans（ASCII 及仅拉丁字体
// 覆盖的符号），CJK 及仅 CJK 回退字体覆盖的字符交替分段。
// 以真实字形覆盖判断而不是简单按 ASCII 切分，避免 →/℃/“” 等符号在 CJK
// 子集字体中缺字而静默丢失。
func splitRuns(s string) []textRun {
	var runs []textRun
	var cur strings.Builder
	curLatin := false
	flush := func() {
		if cur.Len() > 0 {
			runs = append(runs, textRun{text: cur.String(), latin: curLatin})
			cur.Reset()
		}
	}
	for _, r := range s {
		latin := isLatinRune(r)
		if cur.Len() > 0 && latin != curLatin {
			flush()
		}
		if cur.Len() == 0 {
			curLatin = latin
		}
		cur.WriteRune(r)
	}
	flush()
	return runs
}

// runSize 返回某片段应使用的字体族与字号。
func (d *pageDoc) runSize(r textRun, size float64) (string, float64) {
	if r.latin {
		return latinFamily, size * latinScale
	}
	return fontFamily, size
}

// measureWidth 按混排字体测量文本宽度。
func (d *pageDoc) measureWidth(text string, size float64) float64 {
	var total float64
	for _, r := range splitRuns(text) {
		fam, fsize := d.runSize(r, size)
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

// wrapLines 按当前字号测量文本宽度并折行；保留原文换行。
// 折行优先在空白与 CJK 字符处断开，拉丁/数字整词不拆（如 GeForce 不断成 GeFor/ce）；
// 仅当单个词本身超过整行宽度时，才在点号/斜杠/连字符处断开，仍放不下再逐字切。
func (d *pageDoc) wrapLines(text string, size, width float64) []string {
	var out []string
	paragraphs := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for _, para := range paragraphs {
		if para == "" {
			out = append(out, "")
			continue
		}
		line := ""
		for _, tok := range wrapTokens(para) {
			if strings.TrimSpace(tok) == "" {
				if line != "" {
					line += tok
				}
				continue
			}
			if line != "" && d.measureWidth(line+tok, size) > width {
				out = append(out, strings.TrimRight(line, " "))
				line = ""
			}
			if line == "" && d.measureWidth(tok, size) > width {
				for _, piece := range splitLongToken(tok) {
					if line != "" && d.measureWidth(line+piece, size) > width {
						out = append(out, line)
						line = ""
					}
					if d.measureWidth(piece, size) <= width {
						line += piece
						continue
					}
					for _, r := range piece {
						if line != "" && d.measureWidth(line+string(r), size) > width {
							out = append(out, line)
							line = ""
						}
						line += string(r)
					}
				}
				continue
			}
			line += tok
		}
		if strings.TrimSpace(line) != "" {
			out = append(out, strings.TrimRight(line, " "))
		} else if len(out) == 0 {
			out = append(out, "")
		}
	}
	if len(out) == 0 {
		out = append(out, "")
	}
	return out
}

// wrapLinesBalanced 在保持最少行数（与 wrapLines 贪心结果一致）的前提下，
// 在行间均衡分配文本：优先让最长行尽量短、其次让各行宽度平方和尽量小，
// 避免表头出现"核心总/数""不正/常关/机次/数"这类单字孤行。
// 仅用于单段短文本（表头）；含换行或超宽不可分词时退回 wrapLines。
func (d *pageDoc) wrapLinesBalanced(text string, size, width float64) []string {
	if strings.ContainsAny(text, "\r\n") {
		return d.wrapLines(text, size, width)
	}
	toks := wrapTokens(text)
	var units []string
	var unitW []float64
	var gapS []string // gapS[t] 为 units[t] 之前（上一单元之后）的空白原文
	var gapW []float64
	var pendS strings.Builder
	pendW := 0.0
	for _, tok := range toks {
		if strings.TrimSpace(tok) == "" {
			if len(units) > 0 {
				pendS.WriteString(tok)
				pendW += d.measureWidth(tok, size)
			}
			continue
		}
		w := d.measureWidth(tok, size)
		if w > width {
			return d.wrapLines(text, size, width)
		}
		units = append(units, tok)
		unitW = append(unitW, w)
		gapS = append(gapS, pendS.String())
		gapW = append(gapW, pendW)
		pendS.Reset()
		pendW = 0
	}
	m := len(units)
	if m == 0 {
		return []string{""}
	}
	lineW := func(i, j int) float64 {
		w := unitW[i]
		for t := i + 1; t <= j; t++ {
			w += gapW[t] + unitW[t]
		}
		return w
	}
	// 贪心行数即最少行数。
	k := 1
	cur := unitW[0]
	for i := 1; i < m; i++ {
		if cur+gapW[i]+unitW[i] > width {
			k++
			cur = unitW[i]
		} else {
			cur += gapW[i] + unitW[i]
		}
	}
	if k == 1 {
		return []string{text}
	}
	const inf = math.MaxFloat64
	dpMax := make([][]float64, k+1)
	dpSq := make([][]float64, k+1)
	prev := make([][]int, k+1)
	for l := 0; l <= k; l++ {
		dpMax[l] = make([]float64, m+1)
		dpSq[l] = make([]float64, m+1)
		prev[l] = make([]int, m+1)
		for i := range dpMax[l] {
			dpMax[l][i] = inf
			dpSq[l][i] = inf
			prev[l][i] = -1
		}
	}
	dpMax[0][0] = 0
	dpSq[0][0] = 0
	for l := 1; l <= k; l++ {
		for i := l; i <= m; i++ {
			for q := l - 1; q < i; q++ {
				if dpMax[l-1][q] == inf {
					continue
				}
				lw := lineW(q, i-1)
				if lw > width+1e-6 {
					continue
				}
				nm := dpMax[l-1][q]
				if lw > nm {
					nm = lw
				}
				ns := dpSq[l-1][q] + lw*lw
				better := nm < dpMax[l][i]-1e-9 ||
					(math.Abs(nm-dpMax[l][i]) <= 1e-9 && ns < dpSq[l][i]-1e-9)
				if better {
					dpMax[l][i] = nm
					dpSq[l][i] = ns
					prev[l][i] = q
				}
			}
		}
	}
	if dpMax[k][m] == inf {
		return d.wrapLines(text, size, width)
	}
	lines := make([]string, k)
	i := m
	for l := k; l >= 1; l-- {
		q := prev[l][i]
		var b strings.Builder
		b.WriteString(units[q])
		for t := q + 1; t < i; t++ {
			b.WriteString(gapS[t])
			b.WriteString(units[t])
		}
		lines[l-1] = b.String()
		i = q
	}
	return lines
}

// wrapTokens 把一段文本切成折行不可分的基本单元：CJK 字符逐字成词（任意两字间可折行），
// 拉丁/数字串保持整词，空白作为独立间隔保留（折行时丢弃行尾空白）。
func wrapTokens(text string) []string {
	var tokens []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			tokens = append(tokens, string(cur))
			cur = cur[:0]
		}
	}
	for _, r := range text {
		switch {
		case unicode.IsSpace(r):
			flush()
			tokens = append(tokens, string(r))
		case isCJKWordRune(r):
			flush()
			tokens = append(tokens, string(r))
		default:
			cur = append(cur, r)
		}
	}
	flush()
	return tokens
}

func isCJKWordRune(r rune) bool {
	if unicode.Is(unicode.Han, r) {
		return true
	}
	return (r >= 0x3000 && r <= 0x303F) || (r >= 0xFF00 && r <= 0xFFEF)
}

// splitLongToken 把超宽长词在点号/斜杠/连字符等可读位置切成多段。
func splitLongToken(tok string) []string {
	var pieces []string
	var cur []rune
	for _, r := range tok {
		cur = append(cur, r)
		switch r {
		case '.', '/', '-', '_', ',', ';', ':', ')':
			pieces = append(pieces, string(cur))
			cur = cur[:0]
		}
	}
	if len(cur) > 0 {
		pieces = append(pieces, string(cur))
	}
	return pieces
}

// centeredTextX 返回文本在列区域 [x, x+colW] 内水平居中的起始横坐标；
// 文本宽度加两侧内边距仍放不下列宽时回退左对齐（x+3），避免向左溢出相邻列。
func centeredTextX(x, colW, textW float64) float64 {
	if textW+6 > colW {
		return x + 3
	}
	return x + (colW-textW)/2
}

func (d *pageDoc) writeAtX(x float64, text string, size float64, col rgb) {
	d.gp.SetTextColor(col.r, col.g, col.b)
	for _, run := range splitRuns(text) {
		fam, fsize := d.runSize(run, size)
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

func (d *pageDoc) writeAt(text string, size float64, col rgb) {
	d.writeAtX(d.margin, text, size, col)
}

func (d *pageDoc) line(text string, size float64, col rgb) {
	for _, ln := range d.wrapLines(text, size, d.pageW-2*d.margin) {
		d.ensure(size * 1.55)
		d.writeAt(ln, size, col)
		d.y += size * 1.55
	}
}

func (d *pageDoc) blank(height float64) {
	d.y += height
}

func (d *pageDoc) rule() {
	if d.err != nil {
		return
	}
	d.ensure(12)
	d.gp.SetLineWidth(0.6)
	d.gp.SetStrokeColor(190, 198, 210)
	d.gp.Line(d.margin, d.y, d.pageW-d.margin, d.y)
	d.gp.SetStrokeColor(0, 0, 0)
	d.y += 10
}

func (d *pageDoc) chapter(title string) {
	d.chapters = append(d.chapters, title)
	// 每章自动从新页开始（若调用方已换到页首则不重复分页），
	// 让章节标题始终与后续正文同页，避免标题落在页底而正文被挤到下一页。
	if d.y > 56 {
		d.newPage()
	}
	d.gp.SetFillColor(255, 255, 255)
	d.blank(10)
	d.line(title, 18, colTitle)
	d.rule()
}

func (d *pageDoc) subHeading(title string) {
	// 标题至少与后续的数行正文/表格首屏同页，避免小标题孤悬页底。
	d.ensure(78)
	d.blank(4)
	d.line(title, 12.5, colAccent)
}

// table 渲染表格式列表：表头浅灰底 + 深色文字；单元格按列宽折行（左右各 3pt 内边距）、
// 内容在列内水平居中；行间画浅灰分隔线；行放不下时换页并重画表头。
// widths 为各列比例（自动归一化到版心宽）。
func (d *pageDoc) table(cols []string, widths []float64, rows [][]string, size float64) {
	d.tableWithRowColor(cols, widths, rows, size, nil)
}

// tableWithRowColor 与 table 相同，另可按行指定文字颜色（用于对比表的差异行标红）。
func (d *pageDoc) tableWithRowColor(cols []string, widths []float64, rows [][]string, size float64, rowColor func(row int) rgb) {
	if d.err != nil || len(cols) == 0 {
		return
	}
	total := d.pageW - 2*d.margin
	sum := 0.0
	for _, w := range widths {
		sum += w
	}
	if sum <= 0 {
		sum = 1
	}
	colW := make([]float64, len(cols))
	xs := make([]float64, len(cols))
	x := d.margin
	for i := range cols {
		colW[i] = total * widths[i] / sum
		xs[i] = x
		x += colW[i]
	}
	lineH := size * 1.55
	// 表头同样按列宽折行，避免窄列表头文字横向压到相邻列。
	headerCells := make([][]string, len(cols))
	headerLines := 1
	for i, c := range cols {
		headerCells[i] = d.wrapLinesBalanced(c, size, colW[i]-6)
		if len(headerCells[i]) > headerLines {
			headerLines = len(headerCells[i])
		}
	}
	headerH := float64(headerLines)*lineH + 10
	drawHeader := func() {
		d.lastHeaderY = d.y
		d.gp.SetFillColor(238, 241, 246)
		d.gp.RectFromUpperLeftWithStyle(d.margin, d.y, total, headerH, "F")
		d.gp.SetFillColor(255, 255, 255)
		for i, lines := range headerCells {
			blockH := float64(len(lines)) * lineH
			blockTop := d.lastHeaderY + (headerH-blockH)/2
			for j, ln := range lines {
				d.y = blockTop + float64(j)*lineH + size*0.35
				tx := centeredTextX(xs[i], colW[i], d.measureWidth(ln, size))
				d.writeAtX(tx, ln, size, colTitle)
				if d.err != nil {
					return
				}
			}
		}
		d.y = d.lastHeaderY + headerH
	}
	// 表头与首行必须先检查剩余空间，避免表头孤悬页底空白区。
	d.ensure(headerH + lineH + 10)
	drawHeader()
	for ri, row := range rows {
		cells := make([][]string, len(cols))
		maxLines := 1
		for i := range cols {
			cell := ""
			if i < len(row) {
				cell = row[i]
			}
			if strings.TrimSpace(cell) == "" {
				cell = "（无可信值）"
			}
			lines := d.wrapLines(cell, size, colW[i]-6)
			cells[i] = lines
			if len(lines) > maxLines {
				maxLines = len(lines)
			}
		}
		rowH := float64(maxLines)*lineH + 10
		if d.y+rowH > d.pageH-50 {
			d.newPage()
			drawHeader()
		}
		if d.err != nil {
			return
		}
		rowTop := d.y + 5
		cellColor := colBody
		if rowColor != nil {
			cellColor = rowColor(ri)
		}
		for i := range cols {
			// 同一行内各单元格按最大行数垂直居中：单行值不会贴在多行行的顶部。
			cellTop := rowTop + float64(maxLines-len(cells[i]))*lineH/2
			for j, ln := range cells[i] {
				d.y = cellTop + float64(j)*lineH
				tx := centeredTextX(xs[i], colW[i], d.measureWidth(ln, size))
				d.writeAtX(tx, ln, size, cellColor)
				if d.err != nil {
					return
				}
			}
		}
		d.y = rowTop + rowH - 5
		d.gp.SetLineWidth(0.6)
		d.gp.SetStrokeColor(226, 230, 236)
		d.gp.Line(d.margin, d.y, d.pageW-d.margin, d.y)
		d.gp.SetStrokeColor(0, 0, 0)
		d.y += 5
	}
}

func (d *pageDoc) bullet(text string, size float64, col rgb) {
	d.line("- "+text, size, col)
}

func (d *pageDoc) renderCover(in ReportInput) {
	d.blank(46)
	d.line("AISUAN 服务器硬件交付检测报告", 24, colTitle)
	d.line("硬件配置 · 压测结果 · 复查 GPU · 异常清单", 12, colMuted)
	d.blank(8)
	d.rule()
	d.blank(10)
	d.chapters = append(d.chapters, "第一章 封面")
	d.line("第一章 封面", 14, colAccent)
	d.blank(6)

	device := in.Device
	pick := func(s, fallback string) string {
		if strings.TrimSpace(s) == "" {
			return fallback
		}
		return s
	}
	verdict := pick(in.Verdict, "待人工复核（未记录复核结论）")
	reviewer := pick(in.Reviewer, "（未记录）")
	reason := pick(in.ReviewReason, "（未填写）")
	reviewedAt := pick(in.ReviewedAt, "（未记录）")
	generatedAt := pick(in.GeneratedAt, "（未记录）")

	d.line("机器指纹："+pick(device.Identity, "（未记录）"), 12, colBody)
	d.line("主机名："+pick(device.Hostname, "（未记录）"), 12, colBody)
	d.line("操作系统："+pick(device.OS, "（未记录）"), 12, colBody)
	d.line("采集时间："+pick(device.CollectedAt, "（未记录）"), 12, colBody)
	d.line("报告生成时间："+generatedAt, 12, colBody)
	d.blank(8)
	d.line("复核结论："+verdict, 14, colTitle)
	d.line("经办人："+reviewer, 12, colBody)
	d.line("复核理由："+reason, 12, colBody)
	d.line("复核时间："+reviewedAt, 12, colBody)
	d.blank(16)
	d.line("说明：本报告仅记录实测数据与人工复核输入；工具不会自动判定合格。", 10.5, colMuted)
	d.line("mock 模式采集数据不得进入正式报告。", 10.5, colMuted)
}

// renderHardwareSheet 是未提供结构化硬件表时的回退：按配置单字段平铺字段/值/状态。
func (d *pageDoc) renderHardwareSheet(in ReportInput) {
	d.chapter("第二章 硬件清单")
	itemCount := 0
	if in.Sheet != nil {
		itemCount = len(in.Sheet.Items)
	}
	d.line(fmt.Sprintf("以下配置单位于 config-sheet.json，共 %d 条实测字段，按模块分组；数据来源与原始明细见证据包。", itemCount), 10.5, colMuted)

	byModule := map[string][]contract.SheetItem{}
	if in.Sheet != nil {
		for _, it := range in.Sheet.Items {
			byModule[it.Module] = append(byModule[it.Module], it)
		}
	}
	order := make([]string, 0, len(report.ModuleOrder))
	order = append(order, report.ModuleOrder...)
	seen := map[string]bool{}
	for _, m := range order {
		seen[m] = true
	}
	extras := make([]string, 0)
	for m := range byModule {
		if !seen[m] {
			extras = append(extras, m)
		}
	}
	for m := range in.ModuleStatuses {
		if !seen[m] {
			extras = append(extras, m)
			seen[m] = true
		}
	}
	sort.Strings(extras)
	order = append(order, extras...)

	for _, module := range order {
		d.subHeading(fmt.Sprintf("%s（%s）", report.ModuleLabel(module), module))
		items := byModule[module]
		if len(items) == 0 {
			d.line("（未提取到配置单字段）", 9.5, colMuted)
			continue
		}
		rows := make([][]string, 0, len(items))
		for _, it := range items {
			value := it.Value
			if strings.TrimSpace(value) == "" {
				value = "（无可信值）"
			}
			rows = append(rows, []string{it.Field, value, it.Status.Label()})
		}
		d.table([]string{"字段", "值", "状态"}, []float64{0.30, 0.50, 0.20}, rows, 9.5)
	}
}

func (d *pageDoc) renderStress(in ReportInput) {
	d.chapter("第三章 压测结果")
	if len(in.StressToolReports) > 0 {
		d.renderStressToolReports(in)
		return
	}

	d.subHeading("工具、参数与时长")
	if len(in.StressTools) == 0 {
		d.line("未找到压测计划（stress-plan.json）。", 10.5, colMuted)
	} else {
		for i, tool := range in.StressTools {
			params := tool.Params
			if strings.TrimSpace(params) == "" {
				params = "默认参数"
			}
			duration := "默认时长"
			if tool.DurationSec > 0 {
				duration = fmt.Sprintf("%d 秒", tool.DurationSec)
			}
			d.bullet(fmt.Sprintf("%d/%d %s · %s · %s", i+1, len(in.StressTools), tool.Name, duration, params), 10, colBody)
		}
	}

	d.subHeading("压测任务")
	d.line("任务记录："+defaultText(in.StressTaskDetail, "（未记录）"), 10.5, colBody)

	d.subHeading("温度/功耗采样与曲线")
	validTemps := make([]TempSample, 0, len(in.TempSamples))
	minTemp, maxTemp := 0.0, 0.0
	for _, s := range in.TempSamples {
		if !s.HasTemp {
			continue
		}
		validTemps = append(validTemps, s)
		if len(validTemps) == 1 || s.TempC < minTemp {
			minTemp = s.TempC
		}
		if len(validTemps) == 1 || s.TempC > maxTemp {
			maxTemp = s.TempC
		}
	}
	if len(validTemps) == 0 {
		d.line("未找到温度/功耗采样记录（原始记录归档于证据包）。", 10.5, colMuted)
	} else {
		thresholdText := "未设置"
		if in.TempThreshold > 0 {
			thresholdText = fmt.Sprintf("%.1f°C", in.TempThreshold)
		}
		d.line(fmt.Sprintf("采样点数：%d；温度范围：%.1f°C ~ %.1f°C；保护阈值：%s", len(validTemps), minTemp, maxTemp, thresholdText), 10.5, colBody)
		if img := RenderTemperatureChart(in.TempSamples, in.TempThreshold); img != nil {
			b := img.Bounds()
			h := 460 * float64(b.Dy()) / float64(b.Dx())
			d.ensure(h + 24)
			if d.err == nil {
				if err := d.gp.ImageFrom(img, d.margin, d.y, &gopdf.Rect{W: 460, H: h}); err != nil {
					d.err = err
				} else {
					d.y += h + 8
				}
			}
			d.line("图：GPU 温度曲线（横轴为采样次序，红色虚线为保护阈值，纵轴按样本自动缩放）。", 9, colMuted)
		}
	}

	d.subHeading("日志摘要")
	if len(in.LogSummaries) == 0 {
		d.line("未找到压测日志摘要。", 10.5, colMuted)
	} else {
		for _, s := range in.LogSummaries {
			d.bullet(s, 9.5, colBody)
		}
	}

	d.subHeading("NVRM Xid")
	if strings.TrimSpace(in.XidSummary) != "" {
		d.line(in.XidSummary, 10.5, colBody)
	}
	if len(in.XidLines) == 0 {
		if strings.TrimSpace(in.XidSummary) == "" {
			d.line("未捕获到 NVRM Xid 记录。", 10.5, colMuted)
		}
	} else {
		limit := len(in.XidLines)
		const maxLines = 60
		if limit > maxLines {
			limit = maxLines
		}
		for _, line := range in.XidLines[:limit] {
			d.line(line, 9, colBody)
		}
		if len(in.XidLines) > limit {
			d.line(fmt.Sprintf("（其余 %d 条原始记录归档于证据包）", len(in.XidLines)-limit), 9, colMuted)
		}
	}
}

func (d *pageDoc) renderCompare(in ReportInput) {
	d.chapter("第四章 复查 GPU")
	d.line("以下展示二次采集（collect-2）的 GPU 硬件快照与二次采集的 ECC 查询列表，以及压测后的 NVRM Xid 查询记录；首次采集（collect-1）的 GPU 硬件与 ECC 查询列表见第二章硬件清单。", 10.5, colMuted)
	d.renderHardwareSnapshot(in.AfterSnapshot)
	d.renderECCList(in.SecondECC)
	d.renderXidQueryRecords(in.XidQueryRecords)
}

// renderECCList 渲染第四章的二次采集 ECC 查询列表（与 CLI `aisuan gpu ecc`
// 列表一致）；无数据时给出明确说明，不省略表题、不阻断报告生成。
// 有数据时使用统一的 ECC 网格布局（首列 20%，8 个 GPU 列位各 10%）。
func (d *pageDoc) renderECCList(t ECCListTable) {
	if d.err != nil {
		return
	}
	title := strings.TrimSpace(t.Title)
	if title == "" {
		title = "表 4-2 二次采集 ECC 查询列表（collect-2，nvidia-smi -q -d ECC）"
	}
	note := strings.TrimSpace(t.Note)
	if len(t.Headers) == 0 || len(t.Rows) == 0 {
		d.ensure(84)
		d.blank(6)
		d.line(title, 11.5, colAccent)
		d.blank(2)
		if note == "" {
			note = "未采集到二次采集 ECC 数据（collect-2 的 GPU ECC 字段缺失）。"
		}
		d.line(note, 10.5, colMuted)
		return
	}
	d.renderECCGrid(title, note, t.Headers, t.Rows, 6, 11.5, true)
}

// renderXidQueryRecords 逐项渲染压测后的 NVRM Xid 查询记录。每项标明工具、
// 任务 ID、状态与查询结论，并完整保留原始输出（含“未发现 NVRM Xid”的查询结果）。
func (d *pageDoc) renderXidQueryRecords(records []XidQueryRecord) {
	if d.err != nil {
		return
	}
	d.blank(6)
	d.ensure(84)
	d.line("表 4-3 压测后的 NVRM Xid 查询记录", 11.5, colAccent)
	d.blank(2)
	d.line("以下先列二次采集后对全系统的 Xid 检查结果（按压测前基线过滤历史 NVRM Xid），再列压测结束后对各任务执行的 dmesg NVRM Xid 查询记录；“检查失败”“未检查”“未找到记录”均不代表无异常，原始输出照实保留。", 10.5, colMuted)
	if len(records) == 0 {
		d.line("未找到压测后的 NVRM Xid 查询记录（stress/xid-*.txt 或 collect-2/xid-check.json）。", 10.5, colMuted)
		return
	}
	for i, r := range records {
		if d.err != nil {
			return
		}
		idx := r.Index
		if idx <= 0 {
			idx = i + 1
		}
		tool := defaultText(strings.TrimSpace(r.Tool), "未知工具")
		taskID := defaultText(strings.TrimSpace(r.TaskID), "（无任务 ID）")
		status := defaultText(strings.TrimSpace(r.Status), "未记录")
		header := fmt.Sprintf("（%d/%d）工具：%s；任务：%s；状态：%s", idx, len(records), tool, taskID, status)
		if source := strings.TrimSpace(r.Source); source != "" {
			header += "；记录文件：" + source
		}
		d.subHeading(header)
		if summary := strings.TrimSpace(r.Summary); summary != "" {
			d.line(summary, 10, colBody)
		}
		if len(r.RawLines) == 0 {
			d.line("（未获取到原始查询输出）", 9, colMuted)
		} else {
			for _, line := range r.RawLines {
				d.line(line, 9, colBody)
			}
		}
		d.blank(4)
	}
}

// snapshotWidths 为 GPU 硬件快照表分配列宽：短列按完整内容保宽，避免总线地址、
// 功耗单位、中文表头被折断；版面不足时优先压缩最长的可折行文本列（如型号/VBIOS）。
func (d *pageDoc) snapshotWidths(headers []string, rows [][]string, size float64) []float64 {
	total := d.pageW - 2*d.margin
	n := len(headers)
	if n == 0 {
		return nil
	}
	const pad = 7.0
	need := make([]float64, n)
	floor := make([]float64, n)
	sumNeed := 0.0
	for i := range headers {
		maxW := d.measureWidth(headers[i], size)
		for _, row := range rows {
			if i >= len(row) {
				continue
			}
			if w := d.measureWidth(row[i], size); w > maxW {
				maxW = w
			}
		}
		need[i] = maxW + pad
		floor[i] = math.Max(d.measureWidth(headers[i], size)+pad, 24)
		sumNeed += need[i]
	}
	widths := append([]float64(nil), need...)
	if sumNeed > total {
		excess := sumNeed - total
		for excess > 1e-9 {
			idx := -1
			maxRoom := 0.0
			for i := range widths {
				if room := widths[i] - floor[i]; room > maxRoom {
					idx, maxRoom = i, room
				}
			}
			if idx < 0 {
				break
			}
			cut := math.Min(excess, maxRoom)
			widths[idx] -= cut
			excess -= cut
		}
	}
	// 按版心宽度归一化；若极端情况下所有列均已压到表头下限，也按比例缩小防止横向溢出。
	sum := 0.0
	for _, w := range widths {
		sum += w
	}
	if sum <= 0 {
		return widths
	}
	for i := range widths {
		widths[i] /= sum
	}
	return widths
}

// comparisonWidths 为“行=字段、列=设备”的对比矩阵分配列宽：按表头（支持多行）
// 与单元格内容逐行测量，优先让首列字段名完整可读，同时让每张 GPU 的列保持紧凑，
// 8 卡服务器的 ECC 矩阵不必把字段名拆成多行而撑高行高。
func (d *pageDoc) comparisonWidths(headers []string, rows [][]string, size float64) []float64 {
	total := d.pageW - 2*d.margin
	n := len(headers)
	if n == 0 {
		return nil
	}
	const pad = 7.0
	need := make([]float64, n)
	for i := range headers {
		maxW := 0.0
		for _, ln := range strings.Split(headers[i], "\n") {
			if w := d.measureWidth(ln, size); w > maxW {
				maxW = w
			}
		}
		for _, row := range rows {
			if i >= len(row) {
				continue
			}
			for _, ln := range strings.Split(row[i], "\n") {
				if w := d.measureWidth(ln, size); w > maxW {
					maxW = w
				}
			}
		}
		need[i] = maxW + pad
	}
	sumNeed := 0.0
	for _, w := range need {
		sumNeed += w
	}
	if sumNeed <= total {
		return need
	}
	// 首列字段名尽量保留，其余列先按所需宽度；首列低于可读下限时再等比压缩其余列。
	restNeed := sumNeed - need[0]
	firstW := total - restNeed
	widths := append([]float64(nil), need...)
	if firstW >= 72 || n == 1 {
		if firstW < 24 {
			firstW = 24
		}
		widths[0] = firstW
		avail := total - firstW
		if restNeed > 0 {
			for i := 1; i < n; i++ {
				widths[i] = need[i] * avail / restNeed
			}
		}
		return widths
	}
	// 极端：GPU 列本身过多导致首列过窄，先保证首列 72pt，再压缩 GPU 列。
	widths[0] = 72
	avail := total - 72
	if restNeed > 0 {
		for i := 1; i < n; i++ {
			widths[i] = need[i] * avail / restNeed
		}
	}
	return widths
}

// tableHeight 估算表格在不再分页时的总高度，与 table 的折行与行距保持一致，
// 用于让 ECC 矩阵这类短表整体落在同一页。
func (d *pageDoc) tableHeight(cols []string, widths []float64, rows [][]string, size float64) float64 {
	if len(cols) == 0 {
		return 0
	}
	total := d.pageW - 2*d.margin
	sum := 0.0
	for _, w := range widths {
		sum += w
	}
	if sum <= 0 {
		sum = 1
	}
	colW := make([]float64, len(cols))
	for i := range cols {
		colW[i] = total * widths[i] / sum
	}
	lineH := size * 1.55
	headerLines := 1
	for i, c := range cols {
		if n := len(d.wrapLinesBalanced(c, size, colW[i]-6)); n > headerLines {
			headerLines = n
		}
	}
	h := float64(headerLines)*lineH + 10
	for _, row := range rows {
		maxLines := 1
		for i := range cols {
			cell := ""
			if i < len(row) {
				cell = row[i]
			}
			if strings.TrimSpace(cell) == "" {
				cell = "（无可信值）"
			}
			if n := len(d.wrapLines(cell, size, colW[i]-6)); n > maxLines {
				maxLines = n
			}
		}
		h += float64(maxLines)*lineH + 10 + 5
	}
	return h
}

// renderHardwareSnapshot 渲染第四章的一张独立 GPU 硬件快照表：
// 中文字段列 + 每卡一行，不使用原始字段键名、不做差异标记或标红。
func (d *pageDoc) renderHardwareSnapshot(s HardwareSnapshot) {
	if d.err != nil {
		return
	}
	d.blank(6)
	title := strings.TrimSpace(s.Title)
	if title != "" {
		// 表题、表头与首行数据至少同页，避免表题孤悬页底。
		d.ensure(84)
		d.line(title, 11.5, colAccent)
		d.blank(2)
	}
	note := strings.TrimSpace(s.Note)
	if len(s.Headers) == 0 || len(s.Rows) == 0 {
		if note == "" {
			note = "未采集到 GPU 硬件数据。"
		}
		d.line(note, 10.5, colMuted)
		return
	}
	size := 9.0
	switch {
	case len(s.Headers) >= 14:
		size = 7.0
	case len(s.Headers) >= 12:
		size = 7.5
	case len(s.Headers) >= 9:
		size = 7.5
	case len(s.Headers) >= 7:
		size = 8.5
	}
	rows := make([][]string, len(s.Rows))
	for i, row := range s.Rows {
		cells := make([]string, len(s.Headers))
		for j := range s.Headers {
			if j < len(row) && strings.TrimSpace(row[j]) != "" {
				cells[j] = row[j]
			} else {
				cells[j] = "-"
			}
		}
		rows[i] = cells
	}
	d.table(s.Headers, d.snapshotWidths(s.Headers, rows, size), rows, size)
	if note != "" {
		d.blank(2)
		d.line(note, 9, colMuted)
	}
}

func (d *pageDoc) renderAnomalies(in ReportInput) {
	d.chapter("第五章 异常清单")
	if len(in.Anomalies) == 0 {
		d.line("未归集到异常（仅模块状态 error 才判定为异常；missing、limited（检测受限）、unsupported、partial 与 warnings 不计入异常）。", 10.5, colMuted)
		return
	}
	d.line(fmt.Sprintf("共 %d 条异常（仅模块状态 error 才判定为异常；missing、limited（检测受限）、unsupported、partial 与 warnings 不计入异常）。", len(in.Anomalies)), 10.5, colMuted)
	d.blank(4)
	for _, a := range in.Anomalies {
		col := colOrange
		if a.Level == "error" {
			col = colRed
		}
		d.bullet(fmt.Sprintf("[%s] %s：%s", a.Level, a.Module, a.Message), 10, col)
	}
}

func defaultText(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}
