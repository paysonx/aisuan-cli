package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aisuan/internal/contract"
	"aisuan/internal/delivery"
	"aisuan/internal/flow"
	"aisuan/internal/task"
)

func eccTestReport(status contract.ModuleStatus, gpus []contract.Record, warnings []string) *contract.Report {
	return &contract.Report{
		SchemaVersion: "1.0",
		Mode:          contract.ModeReal,
		Modules: map[string]*contract.Module{
			"gpu": {Status: status, Data: map[string]any{"gpus": gpus}, Warnings: warnings},
		},
	}
}

func TestEvaluateSecondCollectECC(t *testing.T) {
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

	mock := evaluateSecondCollectECC(eccTestReport(contract.ModuleOK, nil, nil), contract.ModeMock, now)
	if mock.Status != "mock" || !strings.Contains(mock.Note, "模拟模式") {
		t.Fatalf("mock ECC 状态不符: %+v", mock)
	}

	failed := evaluateSecondCollectECC(eccTestReport(contract.ModuleOK, []contract.Record{{
		"ecc_mode_current": contract.NewMeasurement("N/A", "", "nvidia-smi", contract.StatusOK, ""),
	}}, []string{"nvidia-smi -q -d ECC 失败: timeout"}), contract.ModeReal, now)
	if failed.Status != "failed" || !strings.Contains(failed.Error, "nvidia-smi -q -d ECC 失败") || !strings.Contains(failed.Error, "timeout") {
		t.Fatalf("ECC 查询失败应标记 failed: %+v", failed)
	}

	na := evaluateSecondCollectECC(eccTestReport(contract.ModuleOK, []contract.Record{{
		"ecc_mode_current":     contract.NewMeasurement("N/A", "", "nvidia-smi", contract.StatusOK, ""),
		"ecc_dram_correctable": contract.NewMeasurement("Not Supported", "", "nvidia-smi", contract.StatusOK, ""),
	}}, nil), contract.ModeReal, now)
	if na.Status != "captured" || na.GPUs != 1 {
		t.Fatalf("N/A ECC 应记为已采集但不支持: %+v", na)
	}
	if !strings.Contains(na.Note, "N/A") || !strings.Contains(na.Note, "不支持") {
		t.Fatalf("N/A ECC 说明缺少原值/不支持: %q", na.Note)
	}

	numeric := evaluateSecondCollectECC(eccTestReport(contract.ModuleOK, []contract.Record{{
		"ecc_mode_current":     contract.NewMeasurement("Enabled", "", "nvidia-smi", contract.StatusOK, ""),
		"ecc_dram_correctable": contract.NewMeasurement("3", "", "nvidia-smi", contract.StatusOK, ""),
	}}, nil), contract.ModeReal, now)
	if numeric.Status != "captured" || numeric.GPUs != 1 {
		t.Fatalf("有数值 ECC 统计不符: %+v", numeric)
	}
	if strings.Contains(numeric.Note, "不支持") || !strings.Contains(numeric.Note, "已采集 ECC 字段 2 项，其中有效值 2 项") {
		t.Fatalf("有数值 ECC 说明不符: %q", numeric.Note)
	}

	missing := evaluateSecondCollectECC(eccTestReport(contract.ModuleOK, []contract.Record{{
		"model": contract.NewMeasurement("RTX", "", "nvidia-smi", contract.StatusOK, ""),
	}}, nil), contract.ModeReal, now)
	if missing.Status != "failed" || !strings.Contains(missing.Error, "缺少 ECC 字段") {
		t.Fatalf("无 ECC 字段应标记 failed: %+v", missing)
	}

	partial := evaluateSecondCollectECC(eccTestReport(contract.ModulePartial, []contract.Record{{
		"ecc_mode_current": contract.NewMeasurement("Enabled", "", "nvidia-smi", contract.StatusOK, ""),
	}}, nil), contract.ModeReal, now)
	if partial.Status != "failed" || !strings.Contains(partial.Error, "GPU 模块状态") {
		t.Fatalf("gpu 模块 abnormal 应标记 failed: %+v", partial)
	}

	unavailable := evaluateSecondCollectECC(eccTestReport(contract.ModuleOK, []contract.Record{{
		"ecc_mode_current": contract.NewMeasurement(nil, "", "nvidia-smi", contract.StatusUnsupported, "device does not support ECC"),
	}}, nil), contract.ModeReal, now)
	if unavailable.Status != "captured" || !strings.Contains(unavailable.Note, "不支持") {
		t.Fatalf("unavailable ECC 不应算有效值: %+v", unavailable)
	}
}

func TestRunXidCommandAndBaselineFilter(t *testing.T) {
	exec := &cliFakeExecutor{}
	rt := testRuntime(t, withTestExecutor(exec))
	run, err := delivery.NewRunDir(rt.Store.Root(), "node-xid")
	if err != nil {
		t.Fatalf("NewRunDir error = %v", err)
	}
	baseLine := "[ 1.0] NVRM: Xid (PCI:0000:01:00): 79, GPU has fallen off the bus"
	base := xidBaseline{
		SchemaVersion: secondMetaVersion,
		Source:        XidSourceDmesg,
		CapturedAt:    "2026-12-25T10:00:00+08:00",
		Status:        "ok",
		Count:         1,
		Lines:         []string{baseLine},
	}
	if err := delivery.WriteJSON(delivery.XidBaselinePath(run), base); err != nil {
		t.Fatalf("写基线失败: %v", err)
	}
	exec.runFn = func(ctx context.Context, command []string, cwd string, env []string) (string, int, error) {
		if len(command) == 1 && command[0] == "dmesg" {
			return baseLine + "\n[ 2.0] NVRM: Xid (PCI:0000:01:00): 13, Graphics Exception\n", 0, nil
		}
		return "", 1, errors.New("unexpected command")
	}
	snap, err := performSecondCollectXid(context.Background(), rt, run, XidSourceAuto, secondCollectOptions{})
	if err != nil {
		t.Fatalf("performSecondCollectXid error = %v", err)
	}
	if snap.Status != XidStatusFound || snap.Source != XidSourceDmesg || snap.CurrentCount != 2 || snap.FilteredCount != 1 || snap.NewCount != 1 {
		t.Fatalf("基线过滤后状态不符: %+v", snap)
	}
	if !snap.BaselineAvailable || snap.BaselineCount != 1 || len(snap.NewLines) != 1 || !strings.Contains(snap.NewLines[0], ": 13") {
		t.Fatalf("压测后新增 Xid 行不符: %+v", snap)
	}
	var got xidCheckSnapshot
	if err := delivery.ReadJSON(delivery.XidCheckPath(run), &got); err != nil {
		t.Fatalf("读取 xid-check.json 失败: %v", err)
	}
	if got.Status != XidStatusFound || got.NewCount != 1 || len(got.NewLines) != 1 {
		t.Fatalf("xid-check.json 落盘不符: %+v", got)
	}

	// 同基线、无新增：应判定为 clean 且过滤历史基线。
	exec.runFn = func(ctx context.Context, command []string, cwd string, env []string) (string, int, error) {
		return baseLine + "\n", 0, nil
	}
	clean, err := performSecondCollectXid(context.Background(), rt, run, XidSourceAuto, secondCollectOptions{})
	if err != nil {
		t.Fatalf("clean performSecondCollectXid error = %v", err)
	}
	if clean.Status != XidStatusClean || clean.NewCount != 0 || clean.FilteredCount != 1 {
		t.Fatalf("无新增时应为 clean 并过滤基线: %+v", clean)
	}
}

func TestPerformSecondCollectXidFallbackAndFailures(t *testing.T) {
	exec := &cliFakeExecutor{}
	rt := testRuntime(t, withTestExecutor(exec))
	run, err := delivery.NewRunDir(rt.Store.Root(), "node-xid-fallback")
	if err != nil {
		t.Fatalf("NewRunDir error = %v", err)
	}
	exec.runFn = func(ctx context.Context, command []string, cwd string, env []string) (string, int, error) {
		if len(command) > 0 && command[0] == "dmesg" {
			return "", 1, errors.New("permission denied")
		}
		if len(command) > 1 && command[0] == "journalctl" {
			return "[ 3.0] NVRM: Xid (PCI:0000:01:00): 13, Graphics Exception\n", 0, nil
		}
		return "", 1, errors.New("unexpected command")
	}
	snap, err := performSecondCollectXid(context.Background(), rt, run, XidSourceAuto, secondCollectOptions{})
	if err != nil {
		t.Fatalf("fallback performSecondCollectXid error = %v", err)
	}
	if snap.Source != XidSourceJournal || snap.Status != XidStatusFound || snap.BaselineAvailable || snap.NewCount != 1 {
		t.Fatalf("dmesg 失败应回退 journalctl: %+v", snap)
	}
	if !strings.Contains(snap.Command, "journalctl") {
		t.Fatalf("回退命令未记录 journalctl: %q", snap.Command)
	}

	runFail, err := delivery.NewRunDir(rt.Store.Root(), "node-xid-fail")
	if err != nil {
		t.Fatalf("NewRunDir error = %v", err)
	}
	exec.runFn = func(ctx context.Context, command []string, cwd string, env []string) (string, int, error) {
		return "", 1, errors.New("blocked")
	}
	failed, err := performSecondCollectXid(context.Background(), rt, runFail, XidSourceAuto, secondCollectOptions{})
	if err != nil {
		t.Fatalf("双失败不应返回 IO error: %v", err)
	}
	if failed.Status != XidStatusFailed || !strings.Contains(failed.Error, "dmesg 失败") || !strings.Contains(failed.Error, "journalctl") {
		t.Fatalf("dmesg/journalctl 均失败应记录 failed: %+v", failed)
	}
	var got xidCheckSnapshot
	if err := delivery.ReadJSON(delivery.XidCheckPath(runFail), &got); err != nil || got.Status != XidStatusFailed {
		t.Fatalf("失败快照未落盘: got=%+v err=%v", got, err)
	}

	called := 0
	exec.runFn = func(ctx context.Context, command []string, cwd string, env []string) (string, int, error) {
		called++
		return "", 0, nil
	}
	skipped, err := performSecondCollectXid(context.Background(), rt, runFail, XidSourceAuto, secondCollectOptions{NoXid: true})
	if err != nil || skipped.Status != XidStatusSkipped || !strings.Contains(skipped.Reason, "--no-xid") || called != 0 {
		t.Fatalf("--no-xid 应跳过且不执行命令: snap=%+v err=%v called=%d", skipped, err, called)
	}
}

func TestDiffXidLinesMultiset(t *testing.T) {
	old := []string{"a", "a", "b"}
	current := []string{"a", "a", "a", "b", "c"}
	got := diffXidLines(current, old)
	if len(got) != 2 || got[0] != "a" || got[1] != "c" {
		t.Fatalf("diffXidLines 多重集差集不符: %v", got)
	}
	if got := diffXidLines(nil, nil); len(got) != 0 {
		t.Fatalf("nil 差集应为空: %v", got)
	}
}

func TestCaptureXidBaseline(t *testing.T) {
	exec := &cliFakeExecutor{}
	rt := testRuntime(t, withTestExecutor(exec))
	run, err := delivery.NewRunDir(rt.Store.Root(), "node-xid-base")
	if err != nil {
		t.Fatalf("NewRunDir error = %v", err)
	}
	exec.runFn = func(ctx context.Context, command []string, cwd string, env []string) (string, int, error) {
		return "[ 1.0] NVRM: Xid (PCI:0000:01:00): 79, old\n", 0, nil
	}
	if err := captureXidBaseline(context.Background(), rt, run, XidSourceAuto); err != nil {
		t.Fatalf("captureXidBaseline error = %v", err)
	}
	var base xidBaseline
	if err := delivery.ReadJSON(delivery.XidBaselinePath(run), &base); err != nil {
		t.Fatalf("读取基线失败: %v", err)
	}
	if base.Status != "ok" || base.Count != 1 || base.Source != XidSourceDmesg || len(base.Lines) != 1 {
		t.Fatalf("基线内容不符: %+v", base)
	}

	exec.runFn = func(ctx context.Context, command []string, cwd string, env []string) (string, int, error) {
		return "", 1, errors.New("denied")
	}
	run2, err := delivery.NewRunDir(rt.Store.Root(), "node-xid-base-fail")
	if err != nil {
		t.Fatalf("NewRunDir error = %v", err)
	}
	if err := captureXidBaseline(context.Background(), rt, run2, XidSourceAuto); err != nil {
		t.Fatalf("基线失败不应阻断压测: %v", err)
	}
	var failed xidBaseline
	if err := delivery.ReadJSON(delivery.XidBaselinePath(run2), &failed); err != nil {
		t.Fatalf("读取失败基线失败: %v", err)
	}
	if failed.Status != "failed" || !strings.Contains(failed.Error, "dmesg 失败") {
		t.Fatalf("基线失败状态不符: %+v", failed)
	}
}

func TestSecondCollectJSONIncludesECCXidAndPhase(t *testing.T) {
	rt := testRuntime(t)
	run, err := delivery.NewRunDir(rt.Store.Root(), "node-second-json")
	if err != nil {
		t.Fatalf("NewRunDir error = %v", err)
	}
	firstPath := filepath.Join(delivery.CollectDir(run, delivery.StageCollect1), "report.json")
	if err := delivery.WriteJSON(firstPath, sampleGPUReport("Old GPU Model", "30")); err != nil {
		t.Fatalf("写首次报告失败: %v", err)
	}

	code, out := runWithRuntime(rt, "--machine-id", "node-second-json", "--mock", "second-collect", "--json", "--no-xid")
	if code != 0 {
		t.Fatalf("second-collect --json exit = %d，输出:\n%s", code, out)
	}
	var payload struct {
		SchemaVersion     string               `json:"schema_version"`
		Phase             contract.Phase       `json:"phase"`
		PhaseStatus       contract.PhaseStatus `json:"phase_status"`
		NextCommand       string               `json:"next_command"`
		SecondCollectMeta string               `json:"second_collect_meta"`
		XidCheckPath      string               `json:"xid_check_path"`
		ECC               secondCollectECC     `json:"ecc"`
		Xid               xidCheckSnapshot     `json:"xid"`
		Rows              []GPUCompareRow      `json:"rows"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("second-collect --json 输出不是合法 JSON: %v\n%s", err, out)
	}
	if payload.Phase != contract.PhaseReview || payload.PhaseStatus != contract.PhaseInProgress || payload.NextCommand != "aisuan review" {
		t.Fatalf("Z5 状态/下一步不符: phase=%s status=%s next=%q", payload.Phase, payload.PhaseStatus, payload.NextCommand)
	}
	if payload.ECC.Status != "mock" || payload.Xid.Status != XidStatusSkipped || !strings.Contains(payload.Xid.Reason, "模拟模式") {
		t.Fatalf("ECC/Xid 快照字段不符: ecc=%+v xid=%+v", payload.ECC, payload.Xid)
	}
	if len(payload.Rows) == 0 {
		t.Fatalf("rows 对比数组为空")
	}
	for _, p := range []string{payload.SecondCollectMeta, payload.XidCheckPath} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("业务快照文件未落盘 %s: %v", p, err)
		}
	}
	state, err := flow.LoadState(rt.Store.Root(), "node-second-json")
	if err != nil {
		t.Fatalf("LoadState error = %v", err)
	}
	if rec := state.Phases[contract.PhaseReview]; rec.Status != contract.PhaseInProgress || rec.Detail == "" {
		t.Fatalf("second-collect 后 Z5 应为 in_progress: %+v", rec)
	}
}

func TestSecondCollectActiveTaskGuardAndOptionValidation(t *testing.T) {
	rt := testRuntime(t)
	taskID := "task-" + testUUID1
	seedStoredTask(t, rt.Store, task.Task{ID: taskID, Type: "gpuburn", Status: contract.TaskPending})
	code, out := runWithRuntime(rt, "--machine-id", "node-active", "second-collect", "--mock")
	if code != contract.ExitError || !strings.Contains(out, "未结束的压测任务") || !strings.Contains(out, taskID) || !strings.Contains(out, "task cancel") {
		t.Fatalf("未结束任务应拒绝二次采集: code=%d out=%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(rt.Store.Root(), "delivery", "node-active")); !os.IsNotExist(err) {
		t.Fatalf("拒绝后不应创建运行目录: %v", err)
	}

	rt2 := testRuntime(t)
	code, out = runWithRuntime(rt2, "--machine-id", "node-badopt", "second-collect", "--xid-source", "bogus")
	if code != contract.ExitError || !strings.Contains(out, "无效的 --xid-source") {
		t.Fatalf("非法 --xid-source 应报错: code=%d out=%s", code, out)
	}
	code, out = runWithRuntime(rt2, "--machine-id", "node-badopt", "second-collect", "--no-xid", "--xid-source", "dmesg")
	if code != contract.ExitError || !strings.Contains(out, "--no-xid 与 --xid-source 不能同时使用") {
		t.Fatalf("--no-xid 与 --xid-source 冲突应报错: code=%d out=%s", code, out)
	}
}

func TestReportSecondCollectXidRecordStates(t *testing.T) {
	rt := testRuntime(t)
	run, err := delivery.NewRunDir(rt.Store.Root(), "node-report-xid-state")
	if err != nil {
		t.Fatalf("NewRunDir error = %v", err)
	}

	missing := reportBuildSecondCollectXidRecord(run)
	if missing.TaskID != "second-collect" || !strings.Contains(missing.Status, "未检查") || !strings.Contains(missing.Summary, "不能判定") {
		t.Fatalf("缺失快照应标未检查: %+v", missing)
	}

	if err := delivery.WriteJSON(delivery.XidCheckPath(run), xidCheckSnapshot{
		SchemaVersion: secondMetaVersion, Status: XidStatusClean, Source: XidSourceDmesg,
		Command: "dmesg", CheckedAt: "2026-12-25T10:05:00+08:00",
		BaselineAvailable: true, BaselineCount: 2, BaselineCapturedAt: "2026-12-25T10:00:00+08:00",
		CurrentCount: 2, NewCount: 0, FilteredCount: 2, NewLines: []string{},
	}); err != nil {
		t.Fatalf("写 clean 快照失败: %v", err)
	}
	clean := reportBuildSecondCollectXidRecord(run)
	if clean.Status != "无异常（未发现压测后 NVRM Xid）" || !strings.Contains(clean.Summary, "未发现压测后新增") || !strings.Contains(clean.Summary, "过滤 2 条") {
		t.Fatalf("clean 记录不符: %+v", clean)
	}
	if !strings.Contains(strings.Join(clean.RawLines, "\n"), "压测前基线: 2 条历史 NVRM Xid") {
		t.Fatalf("clean 原始记录缺少基线说明: %v", clean.RawLines)
	}

	if err := delivery.WriteJSON(delivery.XidCheckPath(run), xidCheckSnapshot{
		SchemaVersion: secondMetaVersion, Status: XidStatusFound, Source: XidSourceDmesg,
		Command: "dmesg", CheckedAt: "2026-12-25T10:05:00+08:00",
		BaselineAvailable: true, BaselineCount: 1, CurrentCount: 2, NewCount: 1, FilteredCount: 1,
		NewLines: []string{"[ 2.0] NVRM: Xid (PCI:0000:01:00): 13, Graphics Exception"},
	}); err != nil {
		t.Fatalf("写 found 快照失败: %v", err)
	}
	found := reportBuildSecondCollectXidRecord(run)
	if found.Status != "发现压测后 NVRM Xid 1 条" || !strings.Contains(found.Summary, "发现 NVRM Xid 记录 1 条") ||
		!strings.Contains(strings.Join(found.RawLines, "\n"), "Xid (PCI:0000:01:00): 13") {
		t.Fatalf("found 记录不符: %+v", found)
	}

	if err := delivery.WriteJSON(delivery.XidCheckPath(run), xidCheckSnapshot{
		SchemaVersion: secondMetaVersion, Status: XidStatusFailed, Source: XidSourceAuto,
		Command: "dmesg", CheckedAt: "2026-12-25T10:05:00+08:00", Error: "dmesg 失败: permission denied；journalctl 失败: denied",
	}); err != nil {
		t.Fatalf("写 failed 快照失败: %v", err)
	}
	failed := reportBuildSecondCollectXidRecord(run)
	if failed.Status != "Xid 检查失败" || !strings.Contains(failed.Summary, "不能判定") || !strings.Contains(failed.Summary, "permission denied") {
		t.Fatalf("failed 记录不符: %+v", failed)
	}

	if err := delivery.WriteJSON(delivery.XidCheckPath(run), xidCheckSnapshot{
		SchemaVersion: secondMetaVersion, Status: XidStatusSkipped, CheckedAt: "2026-12-25T10:05:00+08:00", Reason: "已按 --no-xid 跳过压测后 Xid 检查",
	}); err != nil {
		t.Fatalf("写 skipped 快照失败: %v", err)
	}
	skipped := reportBuildSecondCollectXidRecord(run)
	if skipped.Status != "已跳过（未执行 Xid 检查）" || !strings.Contains(skipped.Summary, "--no-xid") || !strings.Contains(skipped.Summary, "不能判定") {
		t.Fatalf("skipped 记录不符: %+v", skipped)
	}
}

func TestReportBuildXidRecordsIncludesSecondCollectGlobal(t *testing.T) {
	rt := testRuntime(t)
	run, err := delivery.NewRunDir(rt.Store.Root(), "node-report-xid-global")
	if err != nil {
		t.Fatalf("NewRunDir error = %v", err)
	}
	if err := delivery.WriteJSON(delivery.XidCheckPath(run), xidCheckSnapshot{
		SchemaVersion: secondMetaVersion, Status: XidStatusClean, Source: XidSourceDmesg,
		Command: "dmesg", CheckedAt: "2026-12-25T10:05:00+08:00", BaselineAvailable: true,
		BaselineCount: 1, CurrentCount: 1, NewCount: 0, FilteredCount: 1, NewLines: []string{},
	}); err != nil {
		t.Fatalf("写快照失败: %v", err)
	}
	records, err := reportBuildXidRecords(run, nil, rt.Store)
	if err != nil {
		t.Fatalf("reportBuildXidRecords error = %v", err)
	}
	if len(records) != 1 || records[0].Index != 1 || records[0].TaskID != "second-collect" ||
		records[0].Source != "collect-2/xid-check.json" || !strings.Contains(records[0].Summary, "未发现压测后新增") {
		t.Fatalf("应包含全系统二次采集 Xid 记录: %+v", records)
	}
}

func TestReportCompareRunsAppliesSecondCollectMeta(t *testing.T) {
	rt := testRuntime(t)
	run, err := delivery.NewRunDir(rt.Store.Root(), "node-report-meta")
	if err != nil {
		t.Fatalf("NewRunDir error = %v", err)
	}
	second := &contract.Report{
		SchemaVersion: "1.0",
		Mode:          contract.ModeReal,
		Modules: map[string]*contract.Module{
			"gpu": {
				Status: contract.ModuleOK,
				Data: map[string]any{"gpus": []contract.Record{{
					"ecc_mode_current": contract.NewMeasurement("N/A", "", "nvidia-smi", contract.StatusOK, ""),
				}}},
			},
		},
	}
	collect2 := delivery.CollectDir(run, delivery.StageCollect2)
	if err := delivery.WriteJSON(filepath.Join(collect2, "report.json"), second); err != nil {
		t.Fatalf("写 collect-2 报告失败: %v", err)
	}
	meta := secondCollectMeta{
		SchemaVersion: secondMetaVersion, RunDir: run, Mode: contract.ModeReal,
		CollectedAt: "2026-12-25T10:05:00+08:00",
		GPUStatus:   "",
		ECC: secondCollectECC{
			Status: "captured", GPUs: 1, Command: "nvidia-smi -q -d ECC",
			CapturedAt: "2026-12-25T10:05:00+08:00", Note: "设备返回 N/A 等占位值",
		},
	}
	if err := delivery.WriteJSON(delivery.SecondCollectMetaPath(run), meta); err != nil {
		t.Fatalf("写业务快照失败: %v", err)
	}
	_, ecc, err := reportCompareRuns(run)
	if err != nil {
		t.Fatalf("reportCompareRuns error = %v", err)
	}
	if !strings.Contains(ecc.Note, "二次采集快照：") || !strings.Contains(ecc.Note, "ECC 状态：已采集") ||
		!strings.Contains(ecc.Note, "采集时间 2026-12-25T10:05:00+08:00") || !strings.Contains(ecc.Note, "N/A") {
		t.Fatalf("ECC 表未体现业务快照时间/状态: %q", ecc.Note)
	}

	meta.ECC = secondCollectECC{Status: "failed", Error: "nvidia-smi -q -d ECC 超时", CapturedAt: "2026-12-25T10:05:00+08:00"}
	if err := delivery.WriteJSON(delivery.SecondCollectMetaPath(run), meta); err != nil {
		t.Fatalf("写失败业务快照失败: %v", err)
	}
	after, failedECC, err := reportCompareRuns(run)
	if err != nil {
		t.Fatalf("reportCompareRuns failed meta error = %v", err)
	}
	if !strings.Contains(failedECC.Note, "压测后 ECC 查询失败") || !strings.Contains(failedECC.Note, "nvidia-smi -q -d ECC 超时") {
		t.Fatalf("ECC 失败快照应覆盖说明: %q", failedECC.Note)
	}
	if len(after.Rows) == 0 {
		t.Fatalf("第二次采集快照仍应正常展示")
	}
}

func TestReportXidFileSummaryDistinguishesFailureAndNone(t *testing.T) {
	dir := t.TempDir()
	failPath := filepath.Join(dir, "xid-fail.txt")
	if err := os.WriteFile(failPath, []byte("# 查询失败\ndmesg 采集失败: permission denied\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, summary, err := reportXidFileSummary(failPath)
	if err != nil || !strings.Contains(summary, "Xid 检查失败") || !strings.Contains(summary, "不能判定") {
		t.Fatalf("dmesg 失败摘要应明确失败: summary=%q err=%v", summary, err)
	}
	okPath := filepath.Join(dir, "xid-ok.txt")
	if err := os.WriteFile(okPath, []byte("# NVRM Xid 条数: 0\n（未发现 NVRM Xid）\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, summary, err = reportXidFileSummary(okPath)
	if err != nil || summary != "Xid 查询成功：未发现 NVRM Xid 记录。" {
		t.Fatalf("无 Xid 成功摘要不符: summary=%q err=%v", summary, err)
	}
}
