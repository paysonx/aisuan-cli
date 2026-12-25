package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aisuan/internal/contract"
	"aisuan/internal/delivery"
	"aisuan/internal/flow"
	"aisuan/internal/task"
)

func reportStressTestLog(t *testing.T, store *task.Store, id, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(store.LogPath(id)), 0o755); err != nil {
		t.Fatalf("mkdir log dir: %v", err)
	}
	raw := "===== aisuan task =====\n" +
		"id: " + id + "\n" +
		"type: test\n" +
		"========================\n" + body
	if err := os.WriteFile(store.LogPath(id), []byte(raw), 0o644); err != nil {
		t.Fatalf("write run.log: %v", err)
	}
}

func TestReportBuildStressToolReportsPerTool(t *testing.T) {
	rt := testRuntime(t)
	run, err := delivery.NewRunDir(rt.Store.Root(), "node-report-stress")
	if err != nil {
		t.Fatalf("NewRunDir error = %v", err)
	}
	id1 := "task-" + testUUID1
	id2 := "task-" + testUUID2
	seedStoredTask(t, rt.Store, task.Task{
		ID:      id1,
		Type:    "gpuburn",
		Status:  contract.TaskCompleted,
		Command: []string{"/opt/aisuan/tools/gpu-burn/gpu_burn", "1800"},
		Summary: map[string]any{"ok_gpus": 8.0, "faulty_gpus": 0.0},
	})
	seedStoredTask(t, rt.Store, task.Task{
		ID:      id2,
		Type:    "dcgm",
		Status:  contract.TaskCompleted,
		Command: []string{"/usr/bin/dcgmi", "diag", "-r", "4"},
		Summary: map[string]any{"result": "pass"},
	})
	reportStressTestLog(t, rt.Store, id1, "gpuburn start\ngpuburn done\n")
	reportStressTestLog(t, rt.Store, id2, "dcgm start\ndcgm pass\n")

	stressDir := delivery.StressDir(run)
	if err := os.MkdirAll(stressDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// 旧构建遗留的归档应在新一次报告构建时被清理。
	if err := os.WriteFile(filepath.Join(stressDir, "raw-99-stale.log"), []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(delivery.TempCSVPath(run, id1),
		[]byte("timestamp,gpu,temp_c,power_w\n2026-12-22T10:00:00Z,0,45.5,320\n2026-12-22T10:00:02Z,0,46.0,325\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(delivery.XidPath(run, id2),
		[]byte("# NVRM Xid 条数: 1\nNVRM: Xid (PCI:0000:01:00): 79, GPU has fallen off the bus\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := delivery.WriteStressTaskMap(run, delivery.StressTaskMap{
		SchemaVersion: "1.0",
		Tasks: []delivery.StressTaskRef{
			{Index: 1, Tool: "gpuburn", TaskID: id1},
			{Index: 2, Tool: "dcgm", TaskID: id2},
		},
	}); err != nil {
		t.Fatalf("WriteStressTaskMap error = %v", err)
	}
	plan := &delivery.StressPlan{
		SchemaVersion: "1.0",
		Profile: contract.StressProfile{
			Name: "mix",
			Tools: []contract.StressTool{
				{Name: "gpuburn", Duration: 1800, Args: []string{"-i", "0"}},
				{Name: "dcgm", Duration: 300},
			},
		},
		TempGuard: contract.TempGuard{MaxCelsius: 85, SampleSec: 2},
		RunDir:    run,
	}

	got, err := reportBuildStressToolReports(run, plan, nil, rt.Store, "", 85)
	if err != nil {
		t.Fatalf("reportBuildStressToolReports error = %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("工具数 = %d, want 2", len(got))
	}
	a, b := got[0], got[1]
	if a.Name != "gpuburn" || a.Index != 1 || a.Total != 2 || a.DurationSec != 1800 || a.Params != "参数 -i 0" {
		t.Errorf("工具1基本信息不符: %+v", a)
	}
	if a.Command != "/opt/aisuan/tools/gpu-burn/gpu_burn 1800" || b.Command != "/usr/bin/dcgmi diag -r 4" {
		t.Errorf("工具原始命令不符: a=%q b=%q", a.Command, b.Command)
	}
	if !strings.Contains(a.Status, "完成") {
		t.Errorf("工具1状态 = %q，期望包含“完成”", a.Status)
	}
	if len(a.Metrics) != 2 {
		t.Fatalf("工具1指标数 = %d, want 2: %+v", len(a.Metrics), a.Metrics)
	}
	if a.Metrics[0].Label != "正常 GPU 数（ok_gpus）" || a.Metrics[0].Value != "8" ||
		a.Metrics[1].Label != "异常 GPU 数（faulty_gpus）" || a.Metrics[1].Value != "0" {
		t.Errorf("工具1指标顺序/取值不符: %+v", a.Metrics)
	}
	if len(a.TempSamples) != 2 || !a.TempSamples[0].HasTemp || a.TempThreshold != 85 {
		t.Errorf("工具1温度采样不符: samples=%+v threshold=%v", a.TempSamples, a.TempThreshold)
	}
	if len(a.XidLines) != 0 || len(b.XidLines) != 1 || !strings.Contains(b.XidSummary, "1 条") {
		t.Errorf("工具1/2 Xid 归属不符: a=%v/%q b=%v/%q", a.XidLines, a.XidSummary, b.XidLines, b.XidSummary)
	}
	if len(b.TempSamples) != 0 {
		t.Errorf("工具2不应继承工具1的温度采样: %+v", b.TempSamples)
	}
	if b.Name != "dcgm" || b.Params != "默认参数" || len(b.Metrics) != 1 || b.Metrics[0].Label != "诊断结果（result）" || b.Metrics[0].Value != "pass" {
		t.Errorf("工具2基本/实测信息不符: %+v", b)
	}

	if a.LogFileTag != "raw-01-gpuburn.log" || b.LogFileTag != "raw-02-dcgm.log" {
		t.Errorf("日志归档名不符: a=%q b=%q", a.LogFileTag, b.LogFileTag)
	}
	if got := strings.Join(a.LogLines, "\n"); got != "gpuburn start\ngpuburn done" {
		t.Errorf("工具1贴图日志未剥离任务头或不完整: %q", got)
	}
	if got := strings.Join(b.LogLines, "\n"); got != "dcgm start\ndcgm pass" {
		t.Errorf("工具2贴图日志不符: %q", got)
	}
	if !strings.Contains(a.LogNote, "stress/raw-01-gpuburn.log") {
		t.Errorf("工具1日志说明缺少归档路径: %q", a.LogNote)
	}
	if _, err := os.Stat(filepath.Join(stressDir, "raw-99-stale.log")); !os.IsNotExist(err) {
		t.Errorf("旧 raw 日志应被清理, stat err = %v", err)
	}
	raw1, err := os.ReadFile(filepath.Join(stressDir, "raw-01-gpuburn.log"))
	if err != nil {
		t.Fatalf("读取归档日志失败: %v", err)
	}
	if !strings.Contains(string(raw1), "===== aisuan task =====\n") || !strings.Contains(string(raw1), "gpuburn done") {
		t.Errorf("归档日志应保留完整任务头与工具输出: %q", raw1)
	}
}

func TestReportStressToolArtifactsEndToEnd(t *testing.T) {
	rt := testRuntime(t)
	root := rt.Store.Root()
	id := "node-report-stress-e2e"
	run, err := delivery.NewRunDir(root, id)
	if err != nil {
		t.Fatalf("NewRunDir error = %v", err)
	}
	reportWriteCollect1(t, run, reportSampleReport())

	id1 := "task-" + testUUID1
	id2 := "task-" + testUUID2
	seedStoredTask(t, rt.Store, task.Task{
		ID: id1, Type: "gpuburn", Status: contract.TaskCompleted,
		Summary: map[string]any{"ok_gpus": 8.0, "faulty_gpus": 0.0},
	})
	seedStoredTask(t, rt.Store, task.Task{
		ID: id2, Type: "dcgm", Status: contract.TaskCompleted,
		Summary: map[string]any{"result": "pass"},
	})
	reportStressTestLog(t, rt.Store, id1, "gpuburn output line\n")
	reportStressTestLog(t, rt.Store, id2, "dcgm output line\n")

	plan := delivery.StressPlan{
		SchemaVersion: "1.0",
		Profile: contract.StressProfile{
			Name: "stress-e2e",
			Tools: []contract.StressTool{
				{Name: "gpuburn", Duration: 1800, Args: []string{"-i", "0"}},
				{Name: "dcgm", Duration: 300},
			},
		},
		TempGuard: contract.TempGuard{MaxCelsius: 85, SampleSec: 2},
		RunDir:    run,
	}
	if err := delivery.WriteStressPlan(run, plan); err != nil {
		t.Fatalf("WriteStressPlan error = %v", err)
	}
	if err := delivery.WriteStressTaskMap(run, delivery.StressTaskMap{
		Tasks: []delivery.StressTaskRef{
			{Index: 1, Tool: "gpuburn", TaskID: id1},
			{Index: 2, Tool: "dcgm", TaskID: id2},
		},
	}); err != nil {
		t.Fatalf("WriteStressTaskMap error = %v", err)
	}
	if err := os.WriteFile(delivery.TempCSVPath(run, id1),
		[]byte("timestamp,gpu,temp_c,power_w\n2026-12-22T10:00:00Z,0,52.5,300\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(delivery.XidPath(run, id2),
		[]byte("# NVRM Xid 条数: 0\n未发现 NVRM Xid 记录\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	state, err := flow.LoadState(root, id)
	if err != nil {
		t.Fatalf("LoadState error = %v", err)
	}
	flow.SetReview(state, contract.ReviewRecord{
		Verdict: contract.VerdictPass, Reviewer: "张三", Reason: "复测通过", ReviewedAt: "2026-12-22T12:00:00Z",
	})
	if err := flow.SaveState(root, state); err != nil {
		t.Fatalf("SaveState error = %v", err)
	}

	code, out := runWithRuntime(rt, "--machine-id", id, "report")
	if code != 0 {
		t.Fatalf("report 退出码 = %d，输出:\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(run, "report.pdf")); err != nil {
		t.Fatalf("report.pdf 未生成: %v", err)
	}
	names := reportTarNames(t, filepath.Join(run, delivery.EvidenceArchiveName))
	for _, want := range []string{
		"stress/raw-01-gpuburn.log", "stress/raw-02-dcgm.log",
		"stress/temp-" + id1 + ".csv", "stress/xid-" + id2 + ".txt", "stress-tasks.json",
	} {
		if !names[want] {
			t.Errorf("证据包缺少 %s，包含: %v", want, names)
		}
	}
}

func TestReportBuildStressToolReportsDoesNotGuessWithoutMapping(t *testing.T) {
	rt := testRuntime(t)
	run, err := delivery.NewRunDir(rt.Store.Root(), "node-report-stress-nomap")
	if err != nil {
		t.Fatalf("NewRunDir error = %v", err)
	}
	id1 := "task-" + testUUID1
	seedStoredTask(t, rt.Store, task.Task{
		ID:      id1,
		Type:    "gpuburn",
		Status:  contract.TaskCompleted,
		Summary: map[string]any{"ok_gpus": 8.0},
	})
	reportStressTestLog(t, rt.Store, id1, "gpuburn done\n")
	plan := &delivery.StressPlan{
		Profile: contract.StressProfile{
			Tools: []contract.StressTool{{Name: "gpuburn"}, {Name: "dcgm"}},
		},
		TempGuard: contract.TempGuard{MaxCelsius: 85},
	}
	state := &contract.DeliveryState{
		Phases: map[contract.Phase]contract.PhaseRecord{
			contract.PhaseStress: {TaskID: id1},
		},
	}
	got, err := reportBuildStressToolReports(run, plan, state, rt.Store, id1, 85)
	if err != nil {
		t.Fatalf("reportBuildStressToolReports error = %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("工具数 = %d, want 2", len(got))
	}
	if len(got[0].Metrics) == 0 || got[0].Status == "尚无执行记录" {
		t.Errorf("单工具旧流程允许按相同 TaskID 回退，但类型一致的第一项未挂接: %+v", got[0])
	}
	if got[1].Status != "尚无执行记录" || len(got[1].Metrics) != 0 || len(got[1].LogLines) != 0 {
		t.Errorf("无映射时多工具计划的第二项不得猜测归属状态: %+v", got[1])
	}

	// 映射文件存在时，即使计划条目缺失映射，也不得再回退到旧 state.TaskID。
	if err := delivery.WriteStressTaskMap(run, delivery.StressTaskMap{
		Tasks: []delivery.StressTaskRef{{Index: 1, Tool: "gpuburn", TaskID: id1}},
	}); err != nil {
		t.Fatal(err)
	}
	got, err = reportBuildStressToolReports(run, plan, state, rt.Store, id1, 85)
	if err != nil {
		t.Fatalf("reportBuildStressToolReports(mapped) error = %v", err)
	}
	if len(got[0].Metrics) == 0 {
		t.Errorf("映射后的工具1应挂接任务: %+v", got[0])
	}
	if strings.Contains(strings.Join(got[1].LogLines, "\n"), "gpuburn") || got[1].Status != "尚无执行记录" {
		t.Errorf("映射存在时未映射工具不得回退到其他任务: %+v", got[1])
	}
}

func TestReportStressMetricsNvbandwidthAndUnknown(t *testing.T) {
	summary := map[string]any{
		"h2d": map[string]any{
			"ce": map[string]any{"status": "ok", "min": 4.0, "avg": 5.5, "max": 6.0, "min_gpu": 1.0},
		},
		"d2h": map[string]any{
			"sm": map[string]any{"status": "waived"},
		},
		"note": "extra",
	}
	got := reportStressMetrics("nvbandwidth", summary)
	if len(got) != 3 {
		t.Fatalf("指标数 = %d, want 3: %+v", len(got), got)
	}
	if got[0].Label != "H2D ce" || !strings.Contains(got[0].Value, "最小 4") || !strings.Contains(got[0].Value, "GB/s") || !strings.Contains(got[0].Value, "最差 GPU 1") {
		t.Errorf("H2D 指标不符: %+v", got[0])
	}
	if got[1].Label != "D2H sm" || got[1].Value != "跳过（waived）" {
		t.Errorf("D2H 指标不符: %+v", got[1])
	}
	if got[2].Label != "note" || got[2].Value != "extra" {
		t.Errorf("未知键应按字母序兜底输出: %+v", got[2])
	}
	// 通用兜底：所有值最终都必须转换为字符串，不得为空表。
	if vals := reportStressMetrics("custom", map[string]any{"b": 2, "a": true}); len(vals) != 2 || vals[0].Label != "a" || vals[0].Value != "true" || vals[1].Label != "b" {
		t.Errorf("未知工具排序/转换不符: %+v", vals)
	}
}
