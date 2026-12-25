package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aisuan/internal/contract"
	"aisuan/internal/delivery"
	"aisuan/internal/flow"
	"aisuan/internal/pdf"
)

// reportSampleReport 构造一份包含真实模式、多模块与异常状态的采集报告。
func reportSampleReport() *contract.Report {
	return &contract.Report{
		SchemaVersion: "1.0",
		Mode:          contract.ModeReal,
		Device: contract.DeviceInfo{
			Identity:    "SN-REPORT-001",
			Hostname:    "gpu-node-01",
			OS:          "Ubuntu 24.04",
			CollectedAt: "2026-12-22T10:00:00Z",
		},
		Modules: map[string]*contract.Module{
			"cpu": {
				Status: contract.ModuleOK,
				Data: map[string]any{
					"model":         contract.NewMeasurement("Xeon 8592+", "", "lscpu", contract.StatusOK, ""),
					"sockets":       contract.NewMeasurement(2, "", "lscpu", contract.StatusOK, ""),
					"total_cores":   contract.NewMeasurement(128, "", "lscpu", contract.StatusOK, ""),
					"total_threads": contract.NewMeasurement(256, "", "lscpu", contract.StatusOK, ""),
				},
			},
			"memory": {
				Status: contract.ModuleOK,
				Data: map[string]any{
					"total_capacity": contract.NewMeasurement("2048 GiB", "", "dmidecode", contract.StatusOK, ""),
					"total_modules":  contract.NewMeasurement(32, "", "dmidecode", contract.StatusOK, ""),
				},
			},
			"gpu": {
				Status: contract.ModuleOK,
				Data: map[string]any{
					"gpus": []contract.Record{
						{
							"index":       contract.NewMeasurement(0, "", "nvidia-smi", contract.StatusOK, ""),
							"model":       contract.NewMeasurement("NVIDIA H100 80GB", "", "nvidia-smi", contract.StatusOK, ""),
							"serial":      contract.NewMeasurement("GPU-SN-1", "", "nvidia-smi", contract.StatusOK, ""),
							"temperature": contract.NewMeasurement("35", "C", "nvidia-smi", contract.StatusOK, ""),
						},
					},
				},
			},
			"disk": {
				Status:   contract.ModulePartial,
				Warnings: []string{"部分盘 SMART 不可读"},
				Data: map[string]any{
					"disks": []contract.Record{
						{"name": contract.NewMeasurement("sda", "", "lsblk", contract.StatusOK, "")},
					},
				},
			},
			"bmc": {
				Status: contract.ModuleMissing,
			},
		},
	}
}

func reportWriteCollect1(t *testing.T, run string, rep *contract.Report) {
	t.Helper()
	path := filepath.Join(delivery.CollectDir(run, delivery.StageCollect1), "report.json")
	if err := delivery.WriteJSON(path, rep); err != nil {
		t.Fatalf("写 collect-1/report.json 失败: %v", err)
	}
}

func reportDir(t *testing.T, run, rel string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(run, rel), 0o755); err != nil {
		t.Fatalf("创建目录 %s 失败: %v", rel, err)
	}
}

func TestReportRejectsMockInput(t *testing.T) {
	rt := testRuntime(t)
	run, err := delivery.NewRunDir(rt.Store.Root(), "node-report-mock")
	if err != nil {
		t.Fatalf("NewRunDir error = %v", err)
	}
	rep := reportSampleReport()
	rep.Mode = contract.ModeMock
	reportWriteCollect1(t, run, rep)

	code, out := runWithRuntime(rt, "--machine-id", "node-report-mock", "report")
	if code == 0 {
		t.Fatalf("mock 输入应被拒绝，输出:\n%s", out)
	}
	for _, want := range []string{"拒绝生成正式报告", "模拟数据", "mock"} {
		if !strings.Contains(out, want) {
			t.Errorf("拒绝输出缺少 %q:\n%s", want, out)
		}
	}
	for _, absent := range []string{"report.pdf", "config-sheet.json", "evidence-package.json", delivery.EvidenceArchiveName} {
		if _, err := os.Stat(filepath.Join(run, absent)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("mock 输入不应生成 %s（stat err=%v）", absent, err)
		}
	}
	state, err := flow.LoadState(rt.Store.Root(), "node-report-mock")
	if err != nil {
		t.Fatalf("LoadState error = %v", err)
	}
	if state.Phases[contract.PhaseReport].Status == contract.PhaseDone {
		t.Errorf("mock 被拒绝时不应把 Z6 标记为 done")
	}
}

func TestReportRequiresCollection(t *testing.T) {
	rt := testRuntime(t)
	// 无运行目录
	code, out := runWithRuntime(rt, "--machine-id", "node-report-none", "report")
	if code == 0 || !strings.Contains(out, "未找到交付运行目录") || !strings.Contains(out, "aisuan collect") {
		t.Fatalf("无运行目录时应报错，code=%d 输出:\n%s", code, out)
	}
	// 有运行目录但无 collect-1 报告
	if _, err := delivery.NewRunDir(rt.Store.Root(), "node-report-none"); err != nil {
		t.Fatalf("NewRunDir error = %v", err)
	}
	code, out = runWithRuntime(rt, "--machine-id", "node-report-none", "report")
	if code == 0 || !strings.Contains(out, "未找到首次采集报告") {
		t.Fatalf("缺少 collect-1 时应报错，code=%d 输出:\n%s", code, out)
	}
}

func TestReportGeneratesArtifactsAndEvidencePackage(t *testing.T) {
	rt := testRuntime(t)
	root := rt.Store.Root()
	id := "node-report-full"
	run, err := delivery.NewRunDir(root, id)
	if err != nil {
		t.Fatalf("NewRunDir error = %v", err)
	}
	first := reportSampleReport()
	reportWriteCollect1(t, run, first)
	// 首次采集原始输出（进入证据包 raw/）。
	if err := os.WriteFile(filepath.Join(run, delivery.RawDirName, "nvidia-smi.txt"), []byte("GPU 0: H100\n"), 0o644); err != nil {
		t.Fatalf("写 raw 文件失败: %v", err)
	}

	// 压测计划：温度保护 80°C、2 秒。
	plan := delivery.StressPlan{
		SchemaVersion: "1.0",
		Profile: contract.StressProfile{
			Name:  "gpu-burn-30m",
			Tools: []contract.StressTool{{Name: "gpuburn", Duration: 1800}},
		},
		TempGuard: contract.TempGuard{MaxCelsius: 80, SampleSec: 2},
		RunDir:    run,
		CreatedAt: "2026-12-22T10:30:00Z",
	}
	if err := delivery.WriteStressPlan(run, plan); err != nil {
		t.Fatalf("写 stress-plan.json 失败: %v", err)
	}
	reportDir(t, run, delivery.StressDirName)
	tempCSV := "timestamp,gpu,temp_c,power_w\n" +
		"2026-12-22T10:31:00Z,0,45,120.50\n" +
		"2026-12-22T10:31:02Z,0,62.5,240.00\n" +
		"2026-12-22T10:31:04Z,0,[N/A],[N/A]\n"
	if err := os.WriteFile(filepath.Join(run, delivery.StressDirName, "temp-task-1.csv"), []byte(tempCSV), 0o644); err != nil {
		t.Fatalf("写温度 CSV 失败: %v", err)
	}
	xidContent := "# 任务 task-1 结束后 dmesg NVRM Xid 记录\n" +
		"# 任务状态: completed（已完成）\n" +
		"# NVRM Xid 条数: 1\n" +
		"NVRM: Xid (PCI:0000:01:00): 79, GPU has fallen off the bus\n"
	if err := os.WriteFile(filepath.Join(run, delivery.StressDirName, "xid-task-1.txt"), []byte(xidContent), 0o644); err != nil {
		t.Fatalf("写 Xid 文件失败: %v", err)
	}

	// 交付状态：已压测 + 人工复核通过。
	state, err := flow.LoadState(root, id)
	if err != nil {
		t.Fatalf("LoadState error = %v", err)
	}
	rec := state.Phases[contract.PhaseStress]
	rec.Status = contract.PhaseDone
	rec.TaskID = "task-1"
	rec.Detail = "压测任务 task-1 已完成"
	state.Phases[contract.PhaseStress] = rec
	flow.SetReview(state, contract.ReviewRecord{
		Verdict:    contract.VerdictPass,
		Reviewer:   "张三",
		Reason:     "复测通过",
		ReviewedAt: "2026-12-22T12:00:00Z",
	})
	flow.MarkPhase(state, contract.PhaseReview, contract.PhaseDone, "复核通过")
	if err := flow.SaveState(root, state); err != nil {
		t.Fatalf("SaveState error = %v", err)
	}

	// collect-2：real 模式且 GPU 温度变化，应展示压测后硬件快照。
	second := reportSampleReport()
	gpu := second.Modules["gpu"]
	gpu.Data["gpus"] = []contract.Record{
		{
			"index":       contract.NewMeasurement(0, "", "nvidia-smi", contract.StatusOK, ""),
			"model":       contract.NewMeasurement("NVIDIA H100 80GB", "", "nvidia-smi", contract.StatusOK, ""),
			"serial":      contract.NewMeasurement("GPU-SN-1", "", "nvidia-smi", contract.StatusOK, ""),
			"temperature": contract.NewMeasurement("41", "C", "nvidia-smi", contract.StatusOK, ""),
		},
	}
	if err := delivery.WriteJSON(filepath.Join(delivery.CollectDir(run, delivery.StageCollect2), "report.json"), second); err != nil {
		t.Fatalf("写 collect-2/report.json 失败: %v", err)
	}

	code, out := runWithRuntime(rt, "--machine-id", id, "report")
	if code != 0 {
		t.Fatalf("report 退出码 = %d，输出:\n%s", code, out)
	}
	for _, want := range []string{
		"正式报告已生成", "config-sheet.json", "report.pdf", "evidence-package.json", "evidence-package.tar.gz",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("输出缺少 %q:\n%s", want, out)
		}
	}

	// 配置单
	var sheet contract.ConfigSheet
	if err := delivery.ReadJSON(filepath.Join(run, "config-sheet.json"), &sheet); err != nil {
		t.Fatalf("读取 config-sheet.json 失败: %v", err)
	}
	if sheet.Device.Identity != "SN-REPORT-001" {
		t.Errorf("配置单设备标识 = %q", sheet.Device.Identity)
	}
	fields := map[string]contract.SheetItem{}
	for _, item := range sheet.Items {
		fields[item.Module+"|"+item.Field] = item
	}
	for key, wantValue := range map[string]string{
		"cpu|CPU 型号":     "Xeon 8592+",
		"gpu|GPU 型号[0]":  "NVIDIA H100 80GB",
		"gpu|GPU 序列号[0]": "GPU-SN-1",
		"memory|内存总容量":   "2048 GiB",
		"disk|硬盘名称[0]":   "sda",
	} {
		item, ok := fields[key]
		if !ok {
			t.Errorf("配置单缺少条目 %s，现有: %+v", key, sheet.Items)
			continue
		}
		if item.Value != wantValue {
			t.Errorf("配置单 %s 值 = %q，期望 %q", key, item.Value, wantValue)
		}
	}

	// PDF
	pdfBytes, err := os.ReadFile(filepath.Join(run, "report.pdf"))
	if err != nil {
		t.Fatalf("读取 report.pdf 失败: %v", err)
	}
	if !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
		t.Errorf("report.pdf 文件头不是 %%PDF-")
	}
	if !bytes.Contains(pdfBytes, []byte("%%EOF")) || len(pdfBytes) < 5000 {
		t.Errorf("report.pdf 结构异常（len=%d）", len(pdfBytes))
	}

	// 证据包清单
	var ev contract.EvidencePackage
	if err := delivery.ReadJSON(filepath.Join(run, "evidence-package.json"), &ev); err != nil {
		t.Fatalf("读取 evidence-package.json 失败: %v", err)
	}
	if ev.Dir != run || ev.PDF != "report.pdf" || ev.RawLogs != "raw" || ev.ConfigSheet != "config-sheet.json" {
		t.Errorf("证据包清单字段异常: %+v", ev)
	}
	levels := map[string]string{}
	for _, a := range ev.Anomalies {
		levels[a.Module] = a.Level
	}
	if levels["bmc"] != "warning" {
		t.Errorf("bmc missing 不应归集为 error 异常，应为 warning: %+v", ev.Anomalies)
	}
	if levels["disk"] != "warning" {
		t.Errorf("disk partial 应归集为 warning 异常: %+v", ev.Anomalies)
	}
	if len(ev.Unverified) < 5 {
		t.Errorf("Unverified 声明过少: %d", len(ev.Unverified))
	}

	// 证据包 tar.gz 内容
	names := reportTarNames(t, filepath.Join(run, delivery.EvidenceArchiveName))
	for _, want := range []string{
		"config-sheet.json", "report.pdf", "evidence-package.json", "raw/nvidia-smi.txt",
		"stress/temp-task-1.csv", "stress/xid-task-1.txt", "stress-plan.json",
	} {
		if !names[want] {
			t.Errorf("证据包缺少 %s，包含: %v", want, names)
		}
	}
	if names["evidence-package.tar.gz"] {
		t.Errorf("证据包不应包含自身 evidence-package.tar.gz")
	}

	// 状态推进
	state, err = flow.LoadState(root, id)
	if err != nil {
		t.Fatalf("LoadState error = %v", err)
	}
	if state.Phases[contract.PhaseReport].Status != contract.PhaseDone {
		t.Errorf("Z6 分区状态 = %q，期望 done", state.Phases[contract.PhaseReport].Status)
	}
	if !strings.Contains(state.Phases[contract.PhaseReport].Detail, "配置单") {
		t.Errorf("Z6 分区 detail 未记录产物信息: %q", state.Phases[contract.PhaseReport].Detail)
	}
}

func reportTarNames(t *testing.T, path string) map[string]bool {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("打开证据包失败: %v", err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("解压 gzip 失败: %v", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	names := map[string]bool{}
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("读取 tar 失败: %v", err)
		}
		names[hdr.Name] = true
	}
	return names
}

func TestReportHandlesOptionalArtifactsAndMockSecondCollect(t *testing.T) {
	rt := testRuntime(t)
	id := "node-report-min"
	run, err := delivery.NewRunDir(rt.Store.Root(), id)
	if err != nil {
		t.Fatalf("NewRunDir error = %v", err)
	}
	reportWriteCollect1(t, run, reportSampleReport())
	// collect-2 为 mock：不能进入正式报告，应被忽略。
	mockSecond := reportSampleReport()
	mockSecond.Mode = contract.ModeMock
	if err := delivery.WriteJSON(filepath.Join(delivery.CollectDir(run, delivery.StageCollect2), "report.json"), mockSecond); err != nil {
		t.Fatalf("写 collect-2 mock 失败: %v", err)
	}

	before, after, err := reportCompareRuns(run, reportSampleReport())
	if err != nil {
		t.Fatalf("reportCompareRuns error = %v", err)
	}
	if len(before.Rows) != 1 || !strings.Contains(before.Headers[0], "GPU") {
		t.Fatalf("压测前快照应有 1 行 GPU 数据: %+v", before)
	}
	if len(after.Rows) != 0 || !strings.Contains(after.Note, "mock") || !strings.Contains(after.Note, "忽略") {
		t.Fatalf("mock 的 collect-2 不应生成压测后快照: rows=%v note=%q", after.Rows, after.Note)
	}

	code, out := runWithRuntime(rt, "--machine-id", id, "report")
	if code != 0 {
		t.Fatalf("无压测产物时也应生成报告，code=%d 输出:\n%s", code, out)
	}
	if !strings.Contains(out, "正式报告已生成") {
		t.Errorf("输出缺少完成提示:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(run, "report.pdf")); err != nil {
		t.Errorf("缺少 report.pdf: %v", err)
	}
	var ev contract.EvidencePackage
	if err := delivery.ReadJSON(filepath.Join(run, "evidence-package.json"), &ev); err != nil {
		t.Fatalf("读取证据包清单失败: %v", err)
	}
	if len(ev.Anomalies) == 0 || len(ev.Unverified) == 0 {
		t.Errorf("证据包应包含异常与未验证声明: %+v", ev)
	}
}

func TestReportParsers(t *testing.T) {
	dir := t.TempDir()
	csvPath := filepath.Join(dir, "temp-task-x.csv")
	content := "timestamp,gpu,temp_c,power_w\n" +
		"2026-12-22T10:00:00Z,0,50,100\n" +
		"2026-12-22T10:00:02Z,1,[N/A],[N/A]\n" +
		"bad-row\n"
	if err := os.WriteFile(csvPath, []byte(content), 0o644); err != nil {
		t.Fatalf("写 CSV 失败: %v", err)
	}
	samples, err := reportReadTempCSV(csvPath)
	if err != nil {
		t.Fatalf("reportReadTempCSV error = %v", err)
	}
	if len(samples) != 2 {
		t.Fatalf("样本数 = %d，期望 2: %+v", len(samples), samples)
	}
	if !samples[0].HasTemp || samples[0].TempC != 50 || samples[0].PowerW != 100 || samples[0].GPU != 0 {
		t.Errorf("第一行解析错误: %+v", samples[0])
	}
	if samples[1].HasTemp || samples[1].GPU != 1 {
		t.Errorf("[N/A] 温度应标记 HasTemp=false: %+v", samples[1])
	}

	xidPath := filepath.Join(dir, "xid-task-x.txt")
	xid := "# 任务 task-x 结束后 dmesg NVRM Xid 记录\n# NVRM Xid 条数: 2\nNVRM: Xid 1\nNVRM: Xid 2\n"
	if err := os.WriteFile(xidPath, []byte(xid), 0o644); err != nil {
		t.Fatalf("写 Xid 失败: %v", err)
	}
	lines, count, err := reportReadXidFile(xidPath)
	if err != nil {
		t.Fatalf("reportReadXidFile error = %v", err)
	}
	if count != 2 || len(lines) != 2 || lines[0] != "NVRM: Xid 1" {
		t.Errorf("Xid 解析错误: count=%d lines=%v", count, lines)
	}
	emptyXid := filepath.Join(dir, "xid-empty.txt")
	if err := os.WriteFile(emptyXid, []byte("# NVRM Xid 条数: 0\n（未发现 NVRM Xid）\n"), 0o644); err != nil {
		t.Fatalf("写空 Xid 失败: %v", err)
	}
	lines, count, err = reportReadXidFile(emptyXid)
	if err != nil || count != 0 || len(lines) != 0 {
		t.Errorf("空 Xid 解析错误: count=%d lines=%v err=%v", count, lines, err)
	}

	if got := reportTaskIDFromName("temp-abc-123.csv", "temp-", ".csv"); got != "abc-123" {
		t.Errorf("任务 ID 提取 = %q", got)
	}
}
func TestReportLoadStressCleansTaskIDs(t *testing.T) {
	run := t.TempDir()
	reportDir(t, run, delivery.StressDirName)
	tempCSV := "timestamp,gpu,temp_c,power_w\n" +
		"2026-12-22T10:31:00Z,0,45,120.50\n" +
		"2026-12-22T10:31:02Z,0,62.5,240.00\n"
	if err := os.WriteFile(filepath.Join(run, delivery.StressDirName, "temp-task-x.csv"), []byte(tempCSV), 0o644); err != nil {
		t.Fatalf("写温度 CSV 失败: %v", err)
	}
	xid := "# 任务 task-x 结束后 dmesg NVRM Xid 记录\n" +
		"# NVRM Xid 条数: 1\n" +
		"NVRM: Xid 79\n"
	if err := os.WriteFile(filepath.Join(run, delivery.StressDirName, "xid-task-x.txt"), []byte(xid), 0o644); err != nil {
		t.Fatalf("写 Xid 文件失败: %v", err)
	}
	state := &contract.DeliveryState{
		Phases: map[contract.Phase]contract.PhaseRecord{
			contract.PhaseStress: {TaskID: "task-x", Detail: "压测任务 task-x 已完成"},
		},
	}
	plan := &delivery.StressPlan{
		Profile: contract.StressProfile{
			Name:  "smoke",
			Tools: []contract.StressTool{{Name: "gpuburn", Duration: 90}},
		},
	}
	art, err := reportLoadStress(run, state, plan)
	if err != nil {
		t.Fatalf("reportLoadStress error = %v", err)
	}
	if art.TaskID != "task-x" {
		t.Errorf("art.TaskID = %q，内部应保留 task-x", art.TaskID)
	}
	if len(art.Tools) != 1 {
		t.Fatalf("art.Tools 长度 = %d，期望 1", len(art.Tools))
	}
	if art.Tools[0].Params != "默认参数" {
		t.Errorf("art.Tools[0].Params = %q，期望默认参数（时长单独展示）", art.Tools[0].Params)
	}
	joined := strings.Join(append(append([]string{}, art.LogSummaries...), art.XidSummary), "\n")
	if strings.Contains(joined, "task-") {
		t.Errorf("展示摘要不应包含任务 ID: %s", joined)
	}
	if strings.Contains(joined, "stress/") {
		t.Errorf("展示摘要不应包含内部路径: %s", joined)
	}
}

func TestReportLoadStressSanitizesLegacyTaskDetail(t *testing.T) {
	run := t.TempDir()
	reportDir(t, run, delivery.StressDirName)
	plan := &delivery.StressPlan{
		Profile: contract.StressProfile{
			Name:  "验收短压测",
			Tools: []contract.StressTool{{Name: "gpu_burn", Duration: 90}},
		},
	}
	cases := []struct {
		name   string
		detail string
		want   string
	}{
		{
			name:   "旧格式含任务ID",
			detail: "计划 验收短压测 工具 1/1：任务 task-61bce9af-1703-4786-832b-3b3865848db5（已完成）",
			want:   "计划 验收短压测；压测执行记录详见证据包",
		},
		{
			name:   "计划名含任务字样不误替换",
			detail: "计划 压测任务 A；压测执行记录详见证据包",
			want:   "计划 压测任务 A；压测执行记录详见证据包",
		},
		{
			name:   "空详情回退不含内部日志提示",
			detail: "",
			want:   "压测任务已记录（详见证据包）",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := &contract.DeliveryState{
				Phases: map[contract.Phase]contract.PhaseRecord{
					contract.PhaseStress: {
						TaskID: "task-61bce9af-1703-4786-832b-3b3865848db5",
						Detail: tc.detail,
					},
				},
			}
			art, err := reportLoadStress(run, state, plan)
			if err != nil {
				t.Fatalf("reportLoadStress error = %v", err)
			}
			if art.TaskDetail != tc.want {
				t.Errorf("TaskDetail = %q, want %q", art.TaskDetail, tc.want)
			}
		})
	}
}

func TestBuildReportInputFormatsTimesAndReviewer(t *testing.T) {
	rep := reportSampleReport()
	rep.Device.CollectedAt = "2026-12-22T10:00:00Z"
	state := &contract.DeliveryState{
		Review: &contract.ReviewRecord{
			Verdict:    contract.VerdictPass,
			Reviewer:   "李四",
			Reason:     "复测通过",
			ReviewedAt: "2026-12-22T18:36:49+08:00",
		},
	}
	now := time.Date(2026, 12, 22, 19, 0, 0, 0, time.UTC)
	in := buildReportInput(rep, state, &contract.ConfigSheet{}, nil, nil, reportStressArtifacts{}, pdf.HardwareSnapshot{}, pdf.HardwareSnapshot{}, now)
	if in.Device.CollectedAt != "2026年12月22日 10:00:00" {
		t.Errorf("CollectedAt = %q", in.Device.CollectedAt)
	}
	if in.ReviewedAt != "2026年12月22日 18:36:49" {
		t.Errorf("ReviewedAt = %q", in.ReviewedAt)
	}
	if !strings.Contains(in.GeneratedAt, "年") {
		t.Errorf("GeneratedAt = %q，应为中文时间", in.GeneratedAt)
	}
	if in.Reviewer != "交付实施部" {
		t.Errorf("Reviewer = %q，期望统一为交付实施部", in.Reviewer)
	}
	if in.Verdict != "通过" {
		t.Errorf("Verdict = %q，期望通过", in.Verdict)
	}
}

func TestStressProgressDetail(t *testing.T) {
	got := stressProgressDetail("P", []string{"gpu_burn（已完成）", "gpuburn（已完成）"})
	want := "计划 P；gpu_burn（已完成）、gpuburn（已完成）"
	if got != want {
		t.Fatalf("stressProgressDetail = %q, want %q", got, want)
	}
	if got := stressProgressDetail("P", nil); got != "计划 P" {
		t.Errorf("空进度 = %q, want %q", got, "计划 P")
	}
}

func TestReportRunFlagSelectsHistoricalRun(t *testing.T) {
	rt := testRuntime(t)
	const machine = "node-report-runflag"
	r1, err := delivery.NewRunDir(rt.Store.Root(), machine)
	if err != nil {
		t.Fatal(err)
	}
	r2, err := delivery.NewRunDir(rt.Store.Root(), machine)
	if err != nil {
		t.Fatal(err)
	}
	rep := reportSampleReport()
	reportWriteCollect1(t, r1, rep)
	reportWriteCollect1(t, r2, rep)

	// 指定历史 run 001：输出必须落在 001，002 不得生成报告。
	code, out := runWithRuntime(rt, "--machine-id", machine, "report", "--run", "1")
	if code != 0 {
		t.Fatalf("report --run 1 失败（code=%d）:\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(r1, "report.pdf")); err != nil {
		t.Errorf("--run 1 应在 001 生成 report.pdf: %v", err)
	}
	for _, name := range []string{"report.pdf", "config-sheet.json", "evidence-package.json"} {
		if _, err := os.Stat(filepath.Join(r2, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("--run 1 不应在最新 run 002 生成 %s", name)
		}
	}
	if !strings.Contains(out, r1) {
		t.Errorf("输出应说明使用了运行目录 %s:\n%s", r1, out)
	}

	// 默认（无 --run）仍取最近一次 run 002。
	code, out = runWithRuntime(rt, "--machine-id", machine, "report")
	if code != 0 {
		t.Fatalf("report 默认失败（code=%d）:\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(r2, "report.pdf")); err != nil {
		t.Errorf("默认应在 002 生成 report.pdf: %v", err)
	}

	// 不存在的 run 编号应明确报错。
	code, out = runWithRuntime(rt, "--machine-id", machine, "report", "--run", "999")
	if code == 0 {
		t.Fatalf("--run 999 应失败:\n%s", out)
	}
	if !strings.Contains(out, "定位指定运行目录失败") || !strings.Contains(out, "999") {
		t.Errorf("错误信息应包含定位失败与编号:\n%s", out)
	}
}

func TestReportCompareRunsBuildsTwoChineseSnapshotTables(t *testing.T) {
	rt := testRuntime(t)
	id := "node-report-snapshots"
	run, err := delivery.NewRunDir(rt.Store.Root(), id)
	if err != nil {
		t.Fatalf("NewRunDir error = %v", err)
	}
	newReport := func(temp, power string) *contract.Report {
		rep := reportSampleReport()
		gpu := rep.Modules["gpu"]
		// 拓扑/互联原始多行字段不属于第四章主要 GPU 硬件快照。
		gpu.Data["nvlink_topology"] = contract.NewMeasurement("\x1b[4mGPU0\tX\x1b[0m", "", "nvidia-smi", contract.StatusOK, "")
		gpu.Data["p2p_pcie"] = contract.NewMeasurement("\x1b[4mGPU0\tX\x1b[0m", "", "nvidia-smi", contract.StatusOK, "")
		gpu.Data["gpus"] = []contract.Record{
			{
				"index":                   contract.NewMeasurement(0, "", "nvidia-smi", contract.StatusOK, ""),
				"pci_bus_id":              contract.NewMeasurement("00000000:01:00.0", "", "nvidia-smi", contract.StatusOK, ""),
				"model":                   contract.NewMeasurement("\x1b[1mNVIDIA H100 80GB\x1b[0m", "", "nvidia-smi", contract.StatusOK, ""),
				"architecture":            contract.NewMeasurement("Hopper", "", "nvidia-smi", contract.StatusOK, ""),
				"memory":                  contract.NewMeasurement("81559 MiB", "", "nvidia-smi", contract.StatusOK, ""),
				"serial":                  contract.NewMeasurement("GPU-SN-1", "", "nvidia-smi", contract.StatusOK, ""),
				"pcie_gen_current":        contract.NewMeasurement(5, "", "nvidia-smi", contract.StatusOK, ""),
				"pcie_link_width_current": contract.NewMeasurement("16x", "", "nvidia-smi", contract.StatusOK, ""),
				"temperature":             contract.NewMeasurement(temp, "C", "nvidia-smi", contract.StatusOK, ""),
				"power":                   contract.NewMeasurement(power, "W", "nvidia-smi", contract.StatusOK, ""),
				"current_power_limit":     contract.NewMeasurement("700", "W", "nvidia-smi", contract.StatusOK, ""),
				"vbios_version":           contract.NewMeasurement("96.00.61.00.01", "", "nvidia-smi", contract.StatusOK, ""),
				"ecc_mode_current":        contract.NewMeasurement("N/A", "", "nvidia-smi", contract.StatusOK, ""),
			},
		}
		return rep
	}
	first := newReport("35", "120.5")
	second := newReport("41", "9.2")
	if err := delivery.WriteJSON(filepath.Join(delivery.CollectDir(run, delivery.StageCollect2), "report.json"), second); err != nil {
		t.Fatalf("写 collect-2/report.json 失败: %v", err)
	}

	before, after, err := reportCompareRuns(run, first)
	if err != nil {
		t.Fatalf("reportCompareRuns error = %v", err)
	}
	if before.Title != "表 4-1 压测前硬件快照（首次采集 collect-1）" || after.Title != "表 4-2 压测后硬件快照（二次采集 collect-2）" {
		t.Fatalf("快照表题异常: before=%q after=%q", before.Title, after.Title)
	}
	wantHeaders := []string{"GPU", "总线地址", "型号", "架构", "显存", "序列号", "PCIe 链路", "温度 摄氏度", "功耗", "功耗上限", "VBIOS 版本"}
	for _, snap := range []pdf.HardwareSnapshot{before, after} {
		if len(snap.Headers) != len(wantHeaders) {
			t.Fatalf("快照表头数量 = %d，期望 %d: %v", len(snap.Headers), len(wantHeaders), snap.Headers)
		}
		for i := range wantHeaders {
			if snap.Headers[i] != wantHeaders[i] {
				t.Fatalf("快照表头[%d] = %q，期望 %q", i, snap.Headers[i], wantHeaders[i])
			}
		}
		if len(snap.Rows) != 1 || len(snap.Rows[0]) != len(wantHeaders) {
			t.Fatalf("快照应有一行 GPU 且列数与表头一致: %+v", snap.Rows)
		}
		joined := strings.Join(snap.Headers, "|") + "|" + strings.Join(snap.Rows[0], "|") + "|" + snap.Note
		for _, forbidden := range []string{"gpus[0]", "temperature", "current_power_limit", "nvlink_topology", "p2p_pcie", "\x1b"} {
			if strings.Contains(joined, forbidden) {
				t.Errorf("快照不应含原始键名/拓扑原始输出/ANSI %q: %q", forbidden, joined)
			}
		}
	}
	wantBeforeRow := []string{"0", "01:00.0", "NVIDIA H100 80GB", "Hopper", "81559 MiB", "GPU-SN-1", "Gen 5 x16", "35", "120.5 W", "700 W", "96.00.61.00.01"}
	wantAfterRow := []string{"0", "01:00.0", "NVIDIA H100 80GB", "Hopper", "81559 MiB", "GPU-SN-1", "Gen 5 x16", "41", "9.2 W", "700 W", "96.00.61.00.01"}
	for i := range wantBeforeRow {
		if before.Rows[0][i] != wantBeforeRow[i] {
			t.Errorf("压测前快照[%d] = %q，期望 %q", i, before.Rows[0][i], wantBeforeRow[i])
		}
		if after.Rows[0][i] != wantAfterRow[i] {
			t.Errorf("压测后快照[%d] = %q，期望 %q", i, after.Rows[0][i], wantAfterRow[i])
		}
	}
	if strings.Contains(before.Note, "差异") || strings.Contains(after.Note, "差异") {
		t.Errorf("快照说明不应再包含差异对照: before=%q after=%q", before.Note, after.Note)
	}

	// 二次采集尚未执行时：压测前快照照常展示，压测后只给中文说明。
	noSecondBefore, noSecondAfter, err := reportCompareRuns(t.TempDir(), first)
	if err != nil {
		t.Fatalf("无 collect-2 时 reportCompareRuns error = %v", err)
	}
	if len(noSecondBefore.Rows) != 1 || len(noSecondAfter.Rows) != 0 || !strings.Contains(noSecondAfter.Note, "未找到 collect-2/report.json") {
		t.Errorf("无 collect-2 时应仅展示压测前快照: beforeRows=%d after=%+v", len(noSecondBefore.Rows), noSecondAfter)
	}
}
