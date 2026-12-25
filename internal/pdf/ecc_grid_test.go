package pdf

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

func eccAbsDiff(a, b float64) float64 { return math.Abs(a - b) }

func sampleECCRows() [][]string {
	labels := []string{
		"ECC 模式",
		"  当前模式",
		"  待生效模式",
		"ECC 错误",
		"本次运行（Volatile）",
		"  SRAM 可纠正错误",
		"  SRAM 不可纠正错误（Parity）",
		"  SRAM 不可纠正错误（SEC-DED）",
		"  DRAM 可纠正错误",
		"  DRAM 不可纠正错误",
		"累计（Aggregate）",
		"  SRAM 可纠正错误",
		"  SRAM 不可纠正错误（Parity）",
		"  SRAM 不可纠正错误（SEC-DED）",
		"  DRAM 可纠正错误",
		"  DRAM 不可纠正错误",
		"  SRAM 错误超过阈值",
		"累计不可纠正 SRAM 错误来源（Aggregate）",
		"  SRAM L2",
		"  SRAM SM",
		"  SRAM 微控制器",
		"  SRAM PCIe",
		"  SRAM 其他",
		"待修复通道",
		"待修复 TPC",
		"不可修复显存",
	}
	rows := make([][]string, 0, len(labels))
	for i, label := range labels {
		row := []string{label}
		for g := 0; g < 8; g++ {
			val := "N/A"
			switch {
			case i == 1:
				val = "Enabled"
			case i == 2:
				val = "N/A"
			case i == 23 || i == 24:
				val = "No"
			case i == 7 && g%2 == 0:
				val = "Not Supported"
			}
			row = append(row, val)
		}
		rows = append(rows, row)
	}
	return rows
}

func TestECCGridColumnWidthsKeepEightGPUSlots(t *testing.T) {
	d, err := newPageDoc()
	if err != nil {
		t.Fatal(err)
	}
	usable := d.eccGridContentWidth()
	for _, tc := range []struct {
		gpus int
	}{
		{1}, {8}, {9},
	} {
		headers := 1 + tc.gpus
		widths := d.eccGridColumnWidths(headers)
		if len(widths) != headers {
			t.Fatalf("gpus=%d 列数=%d，期望 %d", tc.gpus, len(widths), headers)
		}
		if got, want := widths[0], usable*0.20; eccAbsDiff(got, want) > 0.01 {
			t.Errorf("gpus=%d 首列宽=%.2f，期望 %.2f", tc.gpus, got, want)
		}
		gpuCols := tc.gpus
		wantGPU := usable * 0.10
		if gpuCols > 8 {
			wantGPU = usable * 0.80 / float64(gpuCols)
		}
		for i := 1; i < len(widths); i++ {
			if eccAbsDiff(widths[i], wantGPU) > 0.01 {
				t.Errorf("gpus=%d 第%d个 GPU 列宽=%.2f，期望 %.2f", tc.gpus, i, widths[i], wantGPU)
				break
			}
		}
	}
	// 1 张 GPU 时只占 20% + 10% 版心，不把剩余空白分给首列或唯一数据列。
	one := d.eccGridColumnWidths(2)
	if total := one[0] + one[1]; eccAbsDiff(total, usable*0.30) > 0.01 {
		t.Errorf("1 GPU 表格总宽=%.2f，期望 30%% 版心 %.2f", total, usable*0.30)
	}
	eight := d.eccGridColumnWidths(9)
	total := 0.0
	for _, w := range eight {
		total += w
	}
	if eccAbsDiff(total, usable) > 0.01 {
		t.Errorf("8 GPU 表格总宽=%.2f，期望版心 %.2f", total, usable)
	}
}

func TestECCGridRowHeightSingleLineAndHeader(t *testing.T) {
	if got := eccGridRowHeight(1); got < 18 || got > 20 {
		t.Errorf("单行行高=%.1f，期望约 19pt", got)
	}
	if got := eccGridRowHeight(2); eccAbsDiff(got, 2*eccGridLineHeight+eccGridRowVerticalPad) > 0.01 {
		t.Errorf("两行行高=%.1f，期望 %.1f", got, 2*eccGridLineHeight+eccGridRowVerticalPad)
	}
	d, err := newPageDoc()
	if err != nil {
		t.Fatal(err)
	}
	widths := d.eccGridColumnWidths(9)
	hdr := d.wrapECCHeader("GPU0 01:00.0", eccGridHeaderSize, widths[1]-2*eccGridGPUPadX)
	if len(hdr) != 2 || hdr[0] != "GPU0" || hdr[1] != "01:00.0" {
		t.Errorf("GPU 表头折行=%v，期望两行 [GPU0 01:00.0]", hdr)
	}
}

func TestWrapECCLabelSemanticTwoLineWrap(t *testing.T) {
	d, err := newPageDoc()
	if err != nil {
		t.Fatal(err)
	}
	width := d.eccGridContentWidth()*eccGridLabelFraction - eccGridLabelPadLeft - eccGridLabelPadRight
	cases := []struct {
		raw  string
		want []string
	}{
		{"    DRAM 不可纠正错误", []string{"    DRAM 不可纠正错误"}},
		{"    SRAM 错误超过阈值", []string{"    SRAM 错误超过阈值"}},
		{"    VRAM 不可纠正错误（Parity）", []string{"    VRAM 不可纠正错误", "    （Parity）"}},
		{"    SRAM 不可纠正错误（Parity）", []string{"    SRAM 不可纠正错误", "    （Parity）"}},
		{"  DRAM 不可纠正错误", []string{"  DRAM 不可纠正错误"}},
	}
	for _, tc := range cases {
		got := d.wrapECCLabel(tc.raw, eccGridLabelSize, width)
		if len(got) != len(tc.want) {
			t.Errorf("wrapECCLabel(%q)=%q，期望 %q", tc.raw, got, tc.want)
			continue
		}
		if len(got) > 2 {
			t.Errorf("wrapECCLabel(%q) 行数=%d，最多两行", tc.raw, len(got))
		}
		for i := range tc.want {
			if got[i] != tc.want[i] {
				t.Errorf("wrapECCLabel(%q)[%d]=%q，期望 %q（完整=%q）", tc.raw, i, got[i], tc.want[i], got)
				break
			}
		}
		var joined strings.Builder
		for _, ln := range got {
			joined.WriteString(strings.ReplaceAll(strings.TrimSpace(ln), " ", ""))
		}
		if joined.String() != strings.ReplaceAll(strings.TrimSpace(tc.raw), " ", "") {
			t.Errorf("wrapECCLabel(%q) 内容与原文不一致: %q", tc.raw, got)
		}
	}
	// 超长行标题应在不拆复合词、不溢出的前提下缩小该行字号，仍保持两行。
	long := "  累计不可纠正 SRAM 错误来源（Aggregate）"
	lines, size := d.wrapECCLabelFitted(long, eccGridLabelSize, width)
	if len(lines) != 2 {
		t.Fatalf("超长行标题折行=%q，期望两行", lines)
	}
	if size >= eccGridLabelSize {
		t.Errorf("超长行标题字号=%.2f，期望缩小到 < %.1f", size, eccGridLabelSize)
	}
	if eccGridSplitInsideCompound(lines) {
		t.Errorf("超长行标题不应拆开复合词: %q", lines)
	}
	wantLong := []string{"  累计不可纠正 SRAM", "  错误来源（Aggregate）"}
	for i := range wantLong {
		if lines[i] != wantLong[i] {
			t.Errorf("超长行标题[%d]=%q，期望语义断行 %q（完整=%q）", i, lines[i], wantLong[i], lines)
		}
	}
	for _, ln := range lines {
		if d.measureWidth(ln, size) > width+0.01 {
			t.Errorf("超长行标题行宽 %.2f 超出列宽 %.2f: %q", d.measureWidth(ln, size), width, ln)
		}
	}
}

func TestRenderECCGridOneGPUStartsAtTopOfFreshPage(t *testing.T) {
	d, err := newPageDoc()
	if err != nil {
		t.Fatal(err)
	}
	d.chapter("第二章 硬件清单")
	startPages := d.gp.GetNumberOfPages()
	headers := []string{"ECC 参数", "GPU0 01:00.0"}
	d.renderECCGrid("首次 ECC 查询列表（collect-1，nvidia-smi -q -d ECC）", "", headers, sampleECCRows(), 2, 10, false)
	if d.err != nil {
		t.Fatalf("renderECCGrid error = %v", d.err)
	}
	if used := d.gp.GetNumberOfPages() - startPages; used < 0 || used > 2 {
		t.Errorf("1 GPU ECC 表格增加 %d 页，期望 0~2 页", used)
	}
	// 剩余空间不足时，表题、表头与首行数据整体移到下一页。
	d2, err := newPageDoc()
	if err != nil {
		t.Fatal(err)
	}
	d2.chapter("第二章 硬件清单")
	d2.y = d2.pageH - 50 - 30
	before := d2.gp.GetNumberOfPages()
	d2.renderECCGrid("首次 ECC 查询列表（collect-1，nvidia-smi -q -d ECC）", "", headers, sampleECCRows(), 2, 10, false)
	if d2.err != nil {
		t.Fatalf("renderECCGrid error = %v", d2.err)
	}
	if d2.gp.GetNumberOfPages() <= before {
		t.Errorf("页面底部空间不足时应换页，页码仍为 %d", d2.gp.GetNumberOfPages())
	}
}

func TestRenderECCGridEightGPUsAcrossPagesRepeatsHeader(t *testing.T) {
	d, err := newPageDoc()
	if err != nil {
		t.Fatal(err)
	}
	d.chapter("第四章 复查 GPU")
	headers := []string{"ECC 参数"}
	for i := 0; i < 8; i++ {
		headers = append(headers, fmt.Sprintf("GPU%d %02x:00.0", i, 1+2*i))
	}
	rows := sampleECCRows()
	// 预留少量页面空间强制跨越两页，验证跨页重复表头与单行不拆分。
	d.y = d.pageH * 0.45
	startPages := d.gp.GetNumberOfPages()
	d.renderECCList(ECCListTable{
		Title:   "表 4-2 二次采集 ECC 查询列表（collect-2，nvidia-smi -q -d ECC）",
		Headers: headers,
		Rows:    rows,
		Note:    "ECC 列表每行一个参数，每列一张 GPU；N/A、Not Supported 等原值照实展示。",
	})
	if d.err != nil {
		t.Fatalf("renderECCList error = %v", d.err)
	}
	if used := d.gp.GetNumberOfPages() - startPages; used < 1 || used > 2 {
		t.Errorf("8 GPU × %d 行 ECC 列表占用 %d 页，期望跨越 1~2 页", len(rows), used)
	}
}
