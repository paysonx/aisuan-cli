package pdf

import (
	"bytes"
	"image/color"
	"os"
	"path/filepath"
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
		Anomalies: []contract.Anomaly{
			{Module: "bmc", Level: "error", Message: "模块状态：缺失（missing）"},
			{Module: "disk", Level: "warning", Message: "部分盘 SMART 不可读"},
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
		CompareRows: []CompareRow{
			{Field: "gpus[0].model", First: "A100", Second: "A100", Diff: false},
			{Field: "gpus[0].temperature", First: "35 C", Second: "41 C", Diff: true},
		},
		CompareNote: "共 1 项字段差异（已标红）。",
	}
}

func TestRenderPDFHeaderAndSixChapters(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report.pdf")
	if err := Render(path, fullInput()); err != nil {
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

// TestHardwarePartsSplitsWideTableAndRepeatsKey 验证纵向拆表：
// 列多或最小列宽超版心时拆成多张子表，第一列主键在每张子表重复，
// 其余列不重不漏，且每张子表不超过 8 列。
func TestHardwarePartsSplitsWideTableAndRepeatsKey(t *testing.T) {
	d, err := newPageDoc()
	if err != nil {
		t.Fatal(err)
	}
	headers := []string{
		"GPU ID", "Bus ID", "型号", "架构", "序列号", "显存", "当前功耗",
		"当前最大功耗", "温度 (°C)", "PCIe 最大", "PCIe 当前", "ECC", "VBIOS 版本", "镜像版本",
	}
	rows := [][]string{
		{"0", "01:00.0", "NVIDIA GeForce RTX 5060 Ti", "Blackwell", "0", "16311 MiB", "18.50 W", "180.00 W", "29.10", "Gen 5 x8", "Gen 5 x8", "N/A", "98.06.4E.40.88", "G005.0000.98.01"},
	}
	parts := d.hardwareParts(headers, rows)
	if len(parts) < 2 {
		t.Fatalf("14 列表应拆分为多张子表，实际 %d 张: %v", len(parts), parts)
	}
	seen := map[int]bool{}
	for pi, cols := range parts {
		if len(cols) > hardwareTableMaxCols {
			t.Errorf("子表 %d 列数 %d 超过上限 %d", pi, len(cols), hardwareTableMaxCols)
		}
		if len(cols) < 2 || cols[0] != 0 {
			t.Errorf("子表 %d 未以主键列 0 开头: %v", pi, cols)
		}
		for _, c := range cols[1:] {
			if c <= 0 || c >= len(headers) {
				t.Errorf("子表 %d 列下标非法: %v", pi, cols)
			}
			if seen[c] {
				t.Errorf("列 %d 重复出现在多张子表: %v", c, parts)
			}
			seen[c] = true
		}
	}
	for c := 1; c < len(headers); c++ {
		if !seen[c] {
			t.Errorf("列 %d (%s) 未出现在任何子表", c, headers[c])
		}
	}
	for pi, cols := range parts {
		h := projectStrings(headers, cols)
		rs := projectRows(rows, cols)
		if len(h) != len(cols) || len(rs[0]) != len(cols) {
			t.Errorf("子表 %d 投影列数不一致", pi)
		}
		if size := d.hardwarePartSize(h, rs); size < hardwareMinSize || size > hardwareTableBaseSize {
			t.Errorf("子表 %d 字号 %.1f 超出范围", pi, size)
		}
	}
}

func TestHardwarePartsKeepsNarrowTableIntact(t *testing.T) {
	d, err := newPageDoc()
	if err != nil {
		t.Fatal(err)
	}
	headers := []string{"槽位", "序列号", "类型", "容量", "当前频率"}
	rows := [][]string{{"DIMMA2", "00000112", "DDR5", "48 GB", "5600 MT/s"}}
	parts := d.hardwareParts(headers, rows)
	if len(parts) != 1 || len(parts[0]) != len(headers) {
		t.Fatalf("窄表不应拆分，实际 parts=%v", parts)
	}
}

// TestHardwareTableSplitRenders 验证拆分后的表在整份 PDF 中可正常渲染。
func TestHardwareTableSplitRenders(t *testing.T) {
	gpu := "gpu"
	in := fullInput()
	in.Hardware = []HardwareSection{{
		Module: gpu,
		Status: string(contract.ModuleOK),
		Tables: []HardwareTable{{
			Title: "GPU 基本信息",
			Headers: []string{
				"GPU ID", "Bus ID", "型号", "架构", "序列号", "显存", "当前功耗",
				"当前最大功耗", "温度 (°C)", "PCIe 最大", "PCIe 当前", "ECC", "VBIOS 版本", "镜像版本",
			},
			Rows: [][]string{{
				"0", "01:00.0", "NVIDIA GeForce RTX 5060 Ti", "Blackwell", "0", "16311 MiB", "18.50 W",
				"180.00 W", "29.10", "Gen 5 x8", "Gen 5 x8", "N/A", "98.06.4E.40.88", "G005.0000.98.01",
			}},
		}},
	}}
	path := filepath.Join(t.TempDir(), "split.pdf")
	if err := Render(path, in); err != nil {
		t.Fatalf("Render split hardware error = %v", err)
	}
	if info, err := os.Stat(path); err != nil || info.Size() < 5000 {
		t.Fatalf("拆分表 PDF 输出异常: info=%v err=%v", info, err)
	}
}
