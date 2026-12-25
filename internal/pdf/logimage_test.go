package pdf

import (
	"bytes"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeLogLineANSIAndTabs(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"csi colors", "\x1b[31mERROR\x1b[0m message", "ERROR message"},
		{"osc bel title", "\x1b]0;task title\x07payload", "payload"},
		{"osc st title", "\x1b]2;title\x1b\\payload", "payload"},
		{"two byte escape", "\x1bMkeep", "keep"},
		{"tabs and trailing", "A\tB\t  \r", "A    B"},
		{"plain cjk", "压测完成 ok", "压测完成 ok"},
	}
	for _, tc := range cases {
		if got := normalizeLogLine(tc.in); got != tc.want {
			t.Errorf("%s: normalizeLogLine(%q) = %q, want %q", tc.name, tc.in, got, tc.want)
		}
	}
}

func TestWrapLogColumnsAndDisplayWindow(t *testing.T) {
	if got := wrapLogColumns(strings.Repeat("a", 130), 120); len(got) != 2 || len(got[0]) != 120 || len(got[1]) != 10 {
		t.Errorf("ASCII 130 列折行 = %d 行/%v", len(got), len(got[0]))
	}
	if got := wrapLogColumns(strings.Repeat("中", 61), 120); len(got) != 2 || got[0] != strings.Repeat("中", 60) || got[1] != "中" {
		t.Errorf("CJK 122 列折行不符: 行数=%d, 首行=%d 字, 次行=%q", len(got), len([]rune(got[0])), got[1])
	}
	lines := make([]string, 0, 80)
	for i := 0; i < 80; i++ {
		lines = append(lines, strings.Repeat("x", 1)+strings.Repeat(" ", 0)+string(rune('0'+i%10)))
	}
	display := logDisplayLines(lines)
	if len(display) != logMaxDisplayLines {
		t.Fatalf("超长日志显示行数 = %d, want %d", len(display), logMaxDisplayLines)
	}
	if display[0].text != lines[0] || display[len(display)-1].text != lines[len(lines)-1] {
		t.Errorf("应保留开头与结尾: first=%q last=%q", display[0].text, display[len(display)-1].text)
	}
	if !display[15].omitted || !strings.Contains(display[15].text, "中间省略") {
		t.Errorf("中间省略标记不符: %+v", display[15])
	}
	if empty := logDisplayLines(nil); len(empty) != 1 || !empty[0].omitted || !strings.Contains(empty[0].text, "无日志内容") {
		t.Errorf("空日志占位不符: %+v", empty)
	}
}

func TestRenderLogImageFixedSizeAndOmissionMarker(t *testing.T) {
	lines := make([]string, 0, 60)
	for i := 0; i < 60; i++ {
		lines = append(lines, "\x1b[32mline\x1b[0m 压测 "+strings.Repeat("x", i%30))
	}
	img, err := RenderLogImage(lines, "raw-01-gpuburn.log")
	if err != nil {
		t.Fatalf("RenderLogImage error = %v", err)
	}
	rgba, ok := img.(*image.RGBA)
	if !ok {
		t.Fatalf("RenderLogImage 返回 %T, want *image.RGBA", img)
	}
	if b := rgba.Bounds(); b.Dx() != logImageWidth || b.Dy() != logImageHeight {
		t.Fatalf("贴图尺寸 = %dx%d, want %dx%d", b.Dx(), b.Dy(), logImageWidth, logImageHeight)
	}
	if got := rgba.RGBAAt(1, 1); got != logTitleBg {
		t.Errorf("标题栏背景 = %v, want %v", got, logTitleBg)
	}
	if got := rgba.RGBAAt(1, logImageHeight-1); got != logBg {
		t.Errorf("正文背景 = %v, want %v", got, logBg)
	}
	marker, textPixels := 0, 0
	for y := 0; y < logImageHeight; y++ {
		for x := 0; x < logImageWidth; x++ {
			c := rgba.RGBAAt(x, y)
			// 字体经过抗锯齿混合，按亮色/黄色系判定，而不是匹配单一原色。
			if c.R > 100 && c.G > 100 && c.B > 100 && y > logTitleBarHeight {
				textPixels++
			}
			if c.R > 180 && c.G > 140 && c.B < 120 && y > logTitleBarHeight {
				marker++
			}
		}
	}
	if textPixels < 300 {
		t.Errorf("贴图正文文字像素过少: %d", textPixels)
	}
	if marker < 50 {
		t.Errorf("超长日志贴图缺少黄色省略提示像素: %d", marker)
	}
	for _, tc := range [][]string{nil, {""}, {"a\tb"}} {
		img, err := RenderLogImage(tc, "")
		if err != nil || img == nil {
			t.Errorf("RenderLogImage(%v) = (%v,%v)，空/单行也应输出固定尺寸贴图", tc, img, err)
		}
	}
}

func TestRenderLogImagesFullPaginationAndGpuburnOmission(t *testing.T) {
	lines := make([]string, 0, 80)
	for i := 0; i < 80; i++ {
		lines = append(lines, fmt.Sprintf("line-%03d 原始压测日志", i))
	}

	// 非 gpuburn 工具：完整渲染、逐页输出，不出现任何省略/截断。
	fullDisplay := logDisplayLinesFull(lines)
	if len(fullDisplay) != len(lines) {
		t.Fatalf("完整日志显示行数 = %d，期望 %d（不得截断）", len(fullDisplay), len(lines))
	}
	for i, ln := range fullDisplay {
		if ln.omitted || strings.Contains(ln.text, "中间省略") {
			t.Fatalf("完整日志不应出现省略标记: display[%d]=%+v", i, ln)
		}
		if ln.text != lines[i] {
			t.Fatalf("完整日志第 %d 行内容被改动: %q != %q", i, ln.text, lines[i])
		}
	}
	fullImages, err := RenderLogImages(lines, "raw-02-nvbandwidth.log", false)
	if err != nil {
		t.Fatalf("RenderLogImages(完整) error = %v", err)
	}
	wantPages := (len(fullDisplay) + logMaxDisplayLines - 1) / logMaxDisplayLines
	if len(fullImages) != wantPages || len(fullImages) < 2 {
		t.Fatalf("完整日志贴图页数 = %d，期望 %d（80 行应分多页）", len(fullImages), wantPages)
	}
	for i, img := range fullImages {
		b := img.Bounds()
		if b.Dx() != logImageWidth || b.Dy() != logImageHeight {
			t.Errorf("第 %d 页贴图尺寸 = %dx%d，期望 %dx%d", i+1, b.Dx(), b.Dy(), logImageWidth, logImageHeight)
		}
	}

	// gpuburn：保留首尾 + 中间省略，仅输出单张贴图。
	gpuburnImages, err := RenderLogImages(lines, "raw-01-gpuburn.log", true)
	if err != nil {
		t.Fatalf("RenderLogImages(gpuburn) error = %v", err)
	}
	if len(gpuburnImages) != 1 {
		t.Fatalf("gpuburn 省略模式贴图数 = %d，期望 1", len(gpuburnImages))
	}
	gpuburnDisplay := logDisplayLines(lines)
	if len(gpuburnDisplay) != logMaxDisplayLines {
		t.Fatalf("gpuburn 显示行数 = %d，期望 %d", len(gpuburnDisplay), logMaxDisplayLines)
	}
	if !gpuburnDisplay[15].omitted || !strings.Contains(gpuburnDisplay[15].text, "中间省略") {
		t.Errorf("gpuburn 应保留中间省略标记: %+v", gpuburnDisplay[15])
	}

	// 完整日志模式不受旧版 4000 行输入上限截断。
	long := make([]string, logMaxInputLines+25)
	for i := range long {
		long[i] = fmt.Sprintf("long-line-%05d", i)
	}
	longDisplay := logDisplayLinesFull(long)
	if len(longDisplay) != len(long) {
		t.Fatalf("超长日志显示行数 = %d，期望 %d（不得截断）", len(longDisplay), len(long))
	}
	if longDisplay[0].text != long[0] || longDisplay[len(long)-1].text != long[len(long)-1] {
		t.Errorf("超长日志首尾行未完整保留")
	}
	for i, ln := range longDisplay {
		if ln.omitted || strings.Contains(ln.text, "省略") {
			t.Fatalf("超长日志不应出现省略: display[%d]=%+v", i, ln)
		}
	}
}

func TestRenderPDFStressToolReportsTemplate(t *testing.T) {
	in := fullInput()
	in.StressToolReports = []StressToolReport{
		{
			Index: 1, Total: 2, Name: "gpuburn", Command: "/opt/aisuan/tools/gpu-burn/gpu_burn 1800", DurationSec: 1800, Params: "参数 -i 0", Status: "完成（completed）",
			Metrics:       []StressMetric{{Label: "正常 GPU 数（ok_gpus）", Value: "8"}, {Label: "异常 GPU 数（faulty_gpus）", Value: "0"}},
			TempSamples:   []TempSample{{Timestamp: "t1", GPU: 0, TempC: 60, HasTemp: true}, {Timestamp: "t2", GPU: 0, TempC: 70, HasTemp: true}},
			TempThreshold: 85, XidSummary: "未发现 NVRM Xid 记录。",
			XidLines:   []string{"NVRM: Xid (PCI:0000:01:00): 13"},
			LogLines:   []string{"gpuburn start", "gpuburn done"},
			LogFileTag: "raw-01-gpuburn.log",
			LogNote:    "完整原始日志已归档于证据包（stress/raw-01-gpuburn.log）。",
		},
		{
			Index: 2, Total: 2, Name: "dcgm", Command: "/usr/bin/dcgmi diag -r 4", DurationSec: 300, Params: "默认参数", Status: "完成（completed）",
			Metrics:    []StressMetric{{Label: "诊断结果（result）", Value: "pass"}},
			XidSummary: "未找到该工具对应的 NVRM Xid 记录文件（可能尚未采集）。",
			LogLines:   []string{"dcgm start", "dcgm pass"},
			LogFileTag: "raw-02-dcgm.log",
			LogNote:    "完整原始日志已归档于证据包（stress/raw-02-dcgm.log）。",
		},
	}
	path := filepath.Join(t.TempDir(), "report.pdf")
	if err := Render(path, in); err != nil {
		t.Fatalf("Render(StressToolReports) error = %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.FailNow()
	}
	if !bytes.HasPrefix(data, []byte("%PDF-")) || len(data) < 8000 {
		t.Errorf("PDF 文件异常: prefix=%q size=%d", data[:min(8, len(data))], len(data))
	}
}

func TestRenderPDFStressLongLogPaginatesWithoutTruncation(t *testing.T) {
	lines := make([]string, 0, 90)
	for i := 0; i < 90; i++ {
		lines = append(lines, fmt.Sprintf("nvbandwidth line-%03d payload", i))
	}
	long := fullInput()
	long.StressToolReports = []StressToolReport{{
		Index: 1, Total: 1, Name: "nvbandwidth", Command: "nvbandwidth -t device_to_device_memcpy_read_ce", DurationSec: 60, Status: "完成（completed）",
		LogLines: lines, LogFileTag: "raw-01-nvbandwidth.log",
		LogNote: "完整原始日志已归档于证据包（stress/raw-01-nvbandwidth.log）。",
	}}
	longDoc, err := buildReportDoc(long)
	if err != nil {
		t.Fatalf("buildReportDoc(长日志) error = %v", err)
	}

	short := fullInput()
	short.StressToolReports = []StressToolReport{{
		Index: 1, Total: 1, Name: "nvbandwidth", Command: "nvbandwidth -t device_to_device_memcpy_read_ce", DurationSec: 60, Status: "完成（completed）",
		LogLines: []string{"nvbandwidth line-000", "nvbandwidth line-001", "nvbandwidth line-002"}, LogFileTag: "raw-01-nvbandwidth.log",
		LogNote: "完整原始日志已归档于证据包（stress/raw-01-nvbandwidth.log）。",
	}}
	shortDoc, err := buildReportDoc(short)
	if err != nil {
		t.Fatalf("buildReportDoc(短日志) error = %v", err)
	}
	if longDoc.gp.GetNumberOfPages() <= shortDoc.gp.GetNumberOfPages() {
		t.Fatalf("完整日志应分页展开并增加页数: longPages=%d shortPages=%d",
			longDoc.gp.GetNumberOfPages(), shortDoc.gp.GetNumberOfPages())
	}
}
