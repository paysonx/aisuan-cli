package pdf

import (
	"bytes"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aisuan/internal/contract"
	"aisuan/internal/report"
)

func TestRenderTemperatureChart(t *testing.T) {
	samples := make([]TempSample, 0)
	for i := 0; i < 12; i++ {
		samples = append(samples,
			TempSample{Timestamp: "t", GPU: 0, TempC: 42 + float64(i), HasTemp: true},
			TempSample{Timestamp: "t", GPU: 1, TempC: 50 + float64(i)*1.5, HasTemp: true},
		)
	}
	img := RenderTemperatureChart(samples, 60)
	if img == nil {
		t.Fatal("RenderTemperatureChart 返回 nil")
	}
	b := img.Bounds()
	if b.Dx() != chartWidth || b.Dy() != chartHeight {
		t.Fatalf("图像尺寸 = %dx%d，期望 %dx%d", b.Dx(), b.Dy(), chartWidth, chartHeight)
	}
	nonWhite, thresholdPixels := 0, 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			if r != 0xffff || g != 0xffff || bl != 0xffff {
				nonWhite++
			}
			if r>>8 == 214 && g>>8 == 39 && bl>>8 == 40 {
				thresholdPixels++
			}
		}
	}
	if nonWhite < 1000 {
		t.Errorf("图像非白像素过少: %d", nonWhite)
	}
	if thresholdPixels < 50 {
		t.Errorf("未绘制红色阈值虚线: %d 像素", thresholdPixels)
	}
	if got := RenderTemperatureChart(nil, 85); got != nil {
		t.Errorf("空样本应返回 nil，得到 %T", got)
	}
	if got := RenderTemperatureChart([]TempSample{{GPU: 0, HasTemp: false}}, 85); got != nil {
		t.Errorf("无有效温度应返回 nil，得到 %T", got)
	}
}

func fullInput() ReportInput {
	device := contract.DeviceInfo{Identity: "SN-REPORT-001", Hostname: "gpu-node-01", OS: "Linux 6.8", CollectedAt: "2026-12-22T10:00:00Z"}
	statuses := map[string]contract.ModuleStatus{}
	for _, m := range report.ModuleOrder {
		statuses[m] = contract.ModuleOK
	}
	statuses["disk"] = contract.ModulePartial
	statuses["bmc"] = contract.ModuleMissing
	statuses["memory"] = contract.ModuleError
	sheet := &contract.ConfigSheet{
		SchemaVersion: "1.0",
		Device:        device,
		GeneratedAt:   "2026-12-22T12:00:00Z",
		Items: []contract.SheetItem{
			{Module: "cpu", Field: "CPU 型号", Value: "Xeon 8592+", Source: "lscpu", Status: contract.StatusOK},
			{Module: "gpu", Field: "GPU 型号[0]", Value: "NVIDIA H100 80GB", Source: "nvidia-smi", Status: contract.StatusOK},
			{Module: "gpu", Field: "GPU 序列号[0]", Value: "GPU-SN-1", Source: "nvidia-smi", Status: contract.StatusOK},
		},
	}
	samples := []TempSample{
		{Timestamp: "2026-12-22T10:05:00Z", GPU: 0, TempC: 45, HasTemp: true},
		{Timestamp: "2026-12-22T10:06:00Z", GPU: 0, TempC: 62, HasTemp: true},
		{Timestamp: "2026-12-22T10:07:00Z", GPU: 0, TempC: 81, HasTemp: true},
	}
	return ReportInput{
		Device:         device,
		ModuleStatuses: statuses,
		Sheet:          sheet,
		// 新版异常口径：只有模块 error 才是异常；missing/partial 不计入。
		Anomalies: []contract.Anomaly{
			{Module: "memory", Level: "error", Message: "模块状态：失败（error）"},
		},
		Unverified:       report.DefaultUnverified(),
		Verdict:          "通过",
		Reviewer:         "张三",
		ReviewReason:     "复测后温度正常",
		ReviewedAt:       "2026-12-22T12:00:00Z",
		GeneratedAt:      "2026-12-22T12:00:00Z",
		StressTools:      []StressToolInfo{{Name: "gpuburn", DurationSec: 1800, Params: "gpu_ids=[0], timeout_min=30"}},
		StressTaskID:     "task-report-1",
		StressTaskDetail: "压测完成并采集温度/Xid",
		TempSamples:      samples,
		TempThreshold:    85,
		XidLines:         []string{"NVRM: Xid (PCI:0000:01:00): 79, GPU has fallen off the bus"},
		XidSummary:       "捕获 NVRM Xid 记录 1 条。",
		LogSummaries:     []string{"温度采样 3 条（stress/temp-task-report-1.csv）", "压测工具 gpuburn，时长 1800 秒"},
		AfterSnapshot: HardwareSnapshot{
			Title:   "表 4-1 复查 GPU 硬件快照（二次采集 collect-2）",
			Headers: []string{"GPU 编号", "型号", "温度（°C）"},
			Rows:    [][]string{{"0", "NVIDIA H100 80GB", "41"}},
			Note:    "压测后 GPU 实测摘要。",
		},
		SecondECC: ECCListTable{
			Title:   "表 4-2 二次采集 ECC 查询列表（collect-2，nvidia-smi -q -d ECC）",
			Headers: []string{"ECC 参数", "GPU0 01:00.0"},
			Rows: [][]string{
				{"ECC 模式", ""},
				{"  当前模式", "Enabled"},
				{"  待生效模式", "N/A"},
				{"    DRAM 可纠正错误", "2"},
				{"  累计（Aggregate）", ""},
			},
			Note: "表格每行是一个 ECC 参数（保留分组与缩进层级），每列是一张 GPU；N/A 等设备原值照实展示。",
		},
		XidQueryRecords: []XidQueryRecord{
			{
				Index: 1, Tool: "gpuburn", TaskID: "task-report-1", Status: "成功（success）",
				Source: "stress/xid-gpuburn-1.txt", Summary: "未发现 NVRM Xid 记录。",
				RawLines: []string{"# 压测后 NVRM Xid 查询", "NVRM Xid 查询结果：未发现记录"},
			},
			{
				Index: 2, Tool: "dcgm", Status: "未记录", Source: "-",
				Summary: "未创建压测任务，未执行 NVRM Xid 查询。",
			},
		},
	}
}

func TestRenderPDFHeaderAndFiveChapters(t *testing.T) {
	in := fullInput()
	doc, err := buildReportDoc(in)
	if err != nil {
		t.Fatalf("buildReportDoc error = %v", err)
	}
	wantChapters := []string{
		"第一章 封面",
		"第二章 硬件清单",
		"第三章 压测结果",
		"第四章 复查 GPU",
		"第五章 异常清单",
	}
	if len(doc.chapters) != len(wantChapters) {
		t.Fatalf("章节目录 = %v，期望五章 %v", doc.chapters, wantChapters)
	}
	for i, want := range wantChapters {
		if doc.chapters[i] != want {
			t.Errorf("章节[%d] = %q，期望 %q", i, doc.chapters[i], want)
		}
	}
	for _, ch := range doc.chapters {
		if strings.Contains(ch, "第六章") || strings.Contains(ch, "附注") || strings.Contains(ch, "未验证") {
			t.Errorf("PDF 不应再出现旧的第六章/附注: %q", ch)
		}
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "report.pdf")
	if err := Render(path, in); err != nil {
		t.Fatalf("Render error = %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 PDF 失败: %v", err)
	}
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		t.Fatalf("PDF 文件头不符: %q", data[:min(8, len(data))])
	}
	if !bytes.Contains(data, []byte("%%EOF")) && !bytes.Contains(data, []byte("%%EOF\n")) {
		t.Errorf("PDF 缺少 %%EOF 结束标记")
	}
	if len(data) < 5000 {
		t.Errorf("PDF 体积过小（%d 字节），可能未嵌入字体/内容", len(data))
	}
	// 每次渲染都应新建 gopdf 实例，连续两次渲染互不影响。
	path2 := filepath.Join(dir, "report2.pdf")
	if err := Render(path2, fullInput()); err != nil {
		t.Fatalf("第二次 Render error = %v", err)
	}
	if info, err := os.Stat(path2); err != nil || info.Size() < 5000 {
		t.Errorf("第二次渲染文件异常: info=%v err=%v", info, err)
	}
}

func TestSymbolRunesUseLatinFallbackFont(t *testing.T) {
	for _, r := range []rune{'→', '℃', '°', '·', '×', '“', '”'} {
		if !isLatinRune(r) {
			t.Errorf("符号 %q 应回退到 DejaVu 拉丁字体", r)
		}
	}
	if isLatinRune('中') || isLatinRune('文') || isLatinRune('（') {
		t.Errorf("中文及全角标点应使用 CJK 字体")
	}
	runs := splitRuns("压测前→压测后")
	if len(runs) != 3 || runs[0].text != "压测前" || runs[0].latin ||
		runs[1].text != "→" || !runs[1].latin ||
		runs[2].text != "压测后" || runs[2].latin {
		t.Errorf("splitRuns 未把箭头交给拉丁字体: %+v", runs)
	}
}

func TestRenderPDFEmbedsBothFonts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.pdf")
	if err := Render(path, fullInput()); err != nil {
		t.Fatalf("Render error = %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// 回归防护：DroidSansFallbackFull 为 CJK 子集、不含拉丁字形，
	// 若缺少 DejaVu 字体则数字/型号/任务 ID 会静默丢失。
	// gopdf 以 AddTTFFontByReader 的 family 名作为内嵌字体 BaseFont 名称。
	for _, name := range []string{"/BaseFont /droid", "/BaseFont /dejavu"} {
		if !bytes.Contains(data, []byte(name)) {
			t.Errorf("PDF 未嵌入字体 %s（ASCII 文本将丢失）", name)
		}
	}
}

func TestSplitRuns(t *testing.T) {
	got := splitRuns("GPU 压测 90 秒")
	want := []textRun{
		{text: "GPU ", latin: true},
		{text: "压测", latin: false},
		{text: " 90 ", latin: true},
		{text: "秒", latin: false},
	}
	if len(got) != len(want) {
		t.Fatalf("切分数量不符: %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("run[%d] = %+v，期望 %+v", i, got[i], want[i])
		}
	}
}

func TestRenderMinimalAndEmptyInput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "minimal.pdf")
	if err := Render(path, ReportInput{}); err != nil {
		t.Fatalf("Render(empty) error = %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取最小 PDF 失败: %v", err)
	}
	if !bytes.HasPrefix(data, []byte("%PDF-")) || !bytes.Contains(data, []byte("%%EOF")) {
		t.Errorf("最小 PDF 结构不完整: len=%d", len(data))
	}
	if err := Render("", ReportInput{}); err == nil {
		t.Error("空路径应报错")
	}
	// 图像绘制使用 RGBA，确认 chart 返回纯 Go image 且阈值线为红色。
	img := RenderTemperatureChart([]TempSample{{GPU: 0, TempC: 70, HasTemp: true}, {GPU: 0, TempC: 90, HasTemp: true}}, 80)
	if img == nil {
		t.Fatal("chart nil")
	}
	foundWhite, foundOther := false, false
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			if r == 0xffff && g == 0xffff && b == 0xffff {
				foundWhite = true
			} else {
				foundOther = true
			}
		}
	}
	if !foundWhite || !foundOther {
		t.Errorf("chart 应同时含背景与曲线像素: white=%v other=%v", foundWhite, foundOther)
	}
	var _ color.Color = img.At(0, 0)
}

func TestRenderHardwareTableSmoke(t *testing.T) {
	// 超长值 + CJK/ASCII 混排 + 空值，确保表格折行路径不崩、体积正常。
	in := fullInput()
	in.Sheet.Items = append(in.Sheet.Items,
		contract.SheetItem{Module: "gpu", Field: "GPU 型号[1]", Value: "NVIDIA GeForce RTX 5090 Founders Edition 32GB GDDR7 PCIe5.0 575W TGP 超长型号字符串测试", Source: "nvidia-smi", Status: contract.StatusOK},
		contract.SheetItem{Module: "cpu", Field: "CPU 标志[0]", Value: "avx512f avx512dq 超长 flag 列表 sse4_2 bmi2 smep smap 中文混排测试结束", Source: "lscpu", Status: contract.StatusOK},
		contract.SheetItem{Module: "disk", Field: "磁盘序列号[0]", Value: "", Source: "smartctl", Status: contract.StatusNoDevice},
	)
	path := filepath.Join(t.TempDir(), "hardware.pdf")
	if err := Render(path, in); err != nil {
		t.Fatalf("Render error = %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 PDF 失败: %v", err)
	}
	if !bytes.HasPrefix(data, []byte("%PDF-")) || !bytes.Contains(data, []byte("%%EOF")) {
		t.Errorf("PDF 结构不完整: len=%d", len(data))
	}
	if len(data) < 5000 {
		t.Errorf("PDF 体积过小: %d", len(data))
	}

	// 仅缺失模块 + 空配置单，不得因空表格崩溃。
	minimal := ReportInput{
		ModuleStatuses: map[string]contract.ModuleStatus{"bmc": contract.ModuleMissing},
		Sheet:          &contract.ConfigSheet{SchemaVersion: "1.0"},
		Unverified:     report.DefaultUnverified(),
	}
	path2 := filepath.Join(t.TempDir(), "missing-only.pdf")
	if err := Render(path2, minimal); err != nil {
		t.Fatalf("Render(missing-only) error = %v", err)
	}
	if info, err := os.Stat(path2); err != nil || info.Size() == 0 {
		t.Errorf("缺失模块报告异常: info=%v err=%v", info, err)
	}
}

// TestTableHeaderNotOrphanedAtPageBottom 回归：表头必须先检查剩余空间，
// 不能画在底部页边距之外的空白区。
func TestTableHeaderNotOrphanedAtPageBottom(t *testing.T) {
	d, err := newPageDoc()
	if err != nil {
		t.Fatal(err)
	}
	d.y = d.pageH - 60 // 剩余空间不足表头+首行，旧实现会把表头画到页底空白区外
	d.table([]string{"字段", "值", "状态"}, []float64{0.30, 0.50, 0.20}, [][]string{
		{"CPU 型号", "Xeon 8592+", "正常"},
	}, 9.5)
	if d.err != nil {
		t.Fatalf("table error = %v", d.err)
	}
	if d.lastHeaderY+24.7 > d.pageH-50 {
		t.Errorf("表头孤悬页底: lastHeaderY=%.1f", d.lastHeaderY)
	}
}

func TestCenteredTextX(t *testing.T) {
	if got := centeredTextX(100, 80, 20); got != 130 {
		t.Errorf("居中坐标 = %.1f，期望 130", got)
	}
	for _, tc := range []struct{ x, colW, textW float64 }{
		{100, 50, 50}, // 文本撑满列宽
		{100, 50, 80}, // 文本超宽
		{100, 50, 44}, // 加内边距后放不下
	} {
		if got := centeredTextX(tc.x, tc.colW, tc.textW); got != tc.x+3 {
			t.Errorf("超宽回退坐标 = %.1f，期望左内边距 %.1f", got, tc.x+3)
		}
	}
	if got := centeredTextX(100, 50, 30); got != 110 {
		t.Errorf("居中坐标 = %.1f，期望 110", got)
	}
}

func TestChapterAlwaysStartsAtTopOfFreshPage(t *testing.T) {
	d, err := newPageDoc()
	if err != nil {
		t.Fatal(err)
	}
	d.chapter("第一章 封面")
	d.line("封面正文", 10.5, colBody)
	if got := d.gp.GetNumberOfPages(); got != 1 {
		t.Fatalf("封面应留在第 1 页，得到 %d 页", got)
	}
	d.chapter("第二章 硬件清单")
	if got := d.gp.GetNumberOfPages(); got != 2 {
		t.Fatalf("第二章应另起新页，得到 %d 页", got)
	}
	d.line("硬件正文", 10.5, colBody)
	d.chapter("第三章 压测结果")
	if got := d.gp.GetNumberOfPages(); got != 3 {
		t.Fatalf("第三章应另起新页，得到 %d 页", got)
	}
}

func TestRenderSecondECCListEightGPUsCompact(t *testing.T) {
	d, err := newPageDoc()
	if err != nil {
		t.Fatal(err)
	}
	headers := []string{"ECC 参数"}
	for i := 0; i < 8; i++ {
		headers = append(headers, fmt.Sprintf("GPU%d %02x:00.0", i, 1+2*i))
	}
	fields := []string{
		"当前模式", "待生效模式",
		"Volatile-DRAM可纠正错误", "Volatile-DRAM不可纠正错误",
		"Volatile-SRAM可纠正错误", "Volatile-SRAM不可纠正错误",
		"Aggregate-DRAM可纠正错误", "Aggregate-DRAM不可纠正错误",
		"Aggregate-SRAM可纠正错误", "Aggregate-SRAM不可纠正错误",
		"不可纠正来源-L1", "不可纠正来源-L2", "不可纠正来源-DRAM", "不可纠正来源-SRAM",
		"不可纠正来源-L1缓存可纠正错误", "不可纠正来源-L2缓存可纠正错误",
		"不可纠正来源-SRAM可纠正错误", "不可纠正来源-SRAM不可纠正错误",
		"不可纠正来源-DRAM可纠正错误", "不可纠正来源-DRAM不可纠正错误",
		"不可纠正来源-L1缓存不可纠正错误",
	}
	rows := make([][]string, 0, len(fields))
	for r, label := range fields {
		row := []string{label}
		for g := 0; g < 8; g++ {
			val := "0"
			switch {
			case r == 1:
				val = "N/A"
			case (r == 2 || r == 7 || r == 9) && g%2 == 0:
				val = "0 → 2"
			case r >= 10:
				val = "N/A"
			}
			row = append(row, val)
		}
		rows = append(rows, row)
	}
	d.chapter("第四章 复查 GPU")
	startPages := d.gp.GetNumberOfPages()
	d.renderECCList(ECCListTable{
		Title:   "表 4-2 二次采集 ECC 查询列表（collect-2，nvidia-smi -q -d ECC）",
		Headers: headers,
		Rows:    rows,
		Note:    "表格每行是一个 ECC 参数（保留分组与缩进层级），每列是一张 GPU；N/A 等设备原值照实展示。",
	})
	if d.err != nil {
		t.Fatalf("8 GPU ECC 渲染 error = %v", d.err)
	}
	if used := d.gp.GetNumberOfPages() - startPages; used > 2 {
		t.Errorf("8 GPU × %d 行 ECC 列表占用 %d 页，期望不超过 2 页（参数行 × GPU 列紧凑表格）", len(fields), used)
	}
}

func TestRenderCompareRendersSecondCollectGPU(t *testing.T) {
	d, err := newPageDoc()
	if err != nil {
		t.Fatal(err)
	}
	in := fullInput()
	in.AfterSnapshot.Rows = append(in.AfterSnapshot.Rows, nil)
	d.renderCompare(in)
	if d.err != nil {
		t.Fatalf("renderCompare error = %v", d.err)
	}
	if len(in.AfterSnapshot.Rows) != 2 || len(in.SecondECC.Rows) == 0 {
		t.Fatalf("测试输入应包含二次采集 GPU 两行与二次 ECC 列表")
	}
	// 没有二次采集数据时不应报错，只显示中文说明。
	empty := fullInput()
	empty.AfterSnapshot = HardwareSnapshot{Title: "复查 GPU 硬件快照", Note: "尚未执行二次采集。"}
	empty.SecondECC = ECCListTable{Title: "二次采集 ECC 查询列表", Note: "尚未执行二次采集。"}
	d2, err := newPageDoc()
	if err != nil {
		t.Fatal(err)
	}
	d2.renderCompare(empty)
	if d2.err != nil {
		t.Fatalf("空数据 renderCompare error = %v", d2.err)
	}
}
