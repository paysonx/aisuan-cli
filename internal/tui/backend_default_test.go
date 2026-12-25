package tui

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"aisuan/internal/cli"
	"aisuan/internal/contract"
	"aisuan/internal/delivery"
	"aisuan/internal/flow"
	"aisuan/internal/stress"
	"aisuan/internal/task"
)

func defaultBackendTestCfg(t *testing.T) Config {
	t.Helper()
	cfg := Config{Root: t.TempDir(), MachineID: "m1", RunID: "run-1"}.normalized()
	cfg.Now = func() time.Time { return time.Date(2026, 12, 22, 10, 30, 0, 0, time.UTC) }
	return cfg
}

func TestDefaultBackendStressPlanRoundTrip(t *testing.T) {
	cfg := defaultBackendTestCfg(t)
	b := newDefaultBackend(cfg)

	if _, exists, err := b.LoadStressPlan(context.Background()); err != nil || exists {
		t.Fatalf("不存在时应返回 exists=false, nil；实际 exists=%v err=%v", exists, err)
	}
	plan := StressPlan{Profile: contract.DefaultStressProfile(), TempGuard: contract.DefaultTempGuard()}
	plan.Profile.Tools[0].Duration = 600
	path, err := b.SaveStressPlan(context.Background(), plan)
	if err != nil {
		t.Fatalf("SaveStressPlan: %v", err)
	}
	wantPath := filepath.Join(cfg.runDir(), "stress-plan.json")
	if path != wantPath {
		t.Fatalf("计划路径应为 %s，实际 %s", wantPath, path)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("计划文件未落盘: %v", err)
	}
	loaded, exists, err := b.LoadStressPlan(context.Background())
	if err != nil || !exists {
		t.Fatalf("LoadStressPlan: exists=%v err=%v", exists, err)
	}
	if !reflect.DeepEqual(loaded, plan) {
		t.Fatalf("计划读写不一致:\nwant=%+v\ngot=%+v", plan, loaded)
	}
	// 损坏的 JSON 必须报错而不是返回空计划。
	if err := os.WriteFile(path, []byte("{bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.LoadStressPlan(context.Background()); err == nil || !strings.Contains(err.Error(), "解析压测计划失败") {
		t.Fatalf("损坏计划应报解析错误，实际 %v", err)
	}
}

func TestDefaultBackendCollectReports(t *testing.T) {
	cfg := defaultBackendTestCfg(t)
	b := newDefaultBackend(cfg)

	if _, err := b.LoadCollectReport(context.Background(), "collect-1"); err == nil || !strings.Contains(err.Error(), "尚无交付运行目录") {
		t.Fatalf("无 run 目录时应提示尚无交付运行目录，实际 %v", err)
	}
	runDir, err := delivery.NewRunDir(cfg.Root, cfg.MachineID)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(runDir, "collect-1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	rep := gpuReport("A100", 60, nil)
	if err := writeJSONFile(filepath.Join(dir, "report.json"), rep); err != nil {
		t.Fatal(err)
	}
	loaded, err := b.LoadCollectReport(context.Background(), "collect-1")
	if err != nil {
		t.Fatalf("LoadCollectReport: %v", err)
	}
	if loaded.SchemaVersion != rep.SchemaVersion || loaded.Mode != rep.Mode || loaded.Modules["gpu"] == nil {
		t.Fatalf("采集报告读取不完整: %+v", loaded)
	}
	if err := os.WriteFile(filepath.Join(dir, "report.json"), []byte("not-json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := b.LoadCollectReport(context.Background(), "collect-1"); err == nil || !strings.Contains(err.Error(), "解析 collect-1 报告失败") {
		t.Fatalf("损坏报告应报解析错误，实际 %v", err)
	}
}

func TestDefaultBackendReportGenerationWithoutRun(t *testing.T) {
	cfg := defaultBackendTestCfg(t)
	b := newDefaultBackend(cfg)

	if _, err := b.GenerateReport(context.Background()); err == nil || !strings.Contains(err.Error(), "运行目录") {
		t.Fatalf("无 run 目录时生成报告应报错，实际 %v", err)
	}
	if _, _, err := b.LoadReportResult(context.Background()); err == nil || !strings.Contains(err.Error(), "尚无交付运行目录") {
		t.Fatalf("无 run 目录时读取报告应报错，实际 %v", err)
	}
	runDir, err := delivery.NewRunDir(cfg.Root, cfg.MachineID)
	if err != nil {
		t.Fatal(err)
	}
	if _, exists, err := b.LoadReportResult(context.Background()); err != nil || exists {
		t.Fatalf("无报告产物时应为未生成: exists=%v err=%v", exists, err)
	}
	if err := os.WriteFile(filepath.Join(runDir, "config-sheet.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	arts, exists, err := b.LoadReportResult(context.Background())
	if err != nil || !exists {
		t.Fatalf("已有配置单应恢复产物: exists=%v err=%v", exists, err)
	}
	want := ReportArtifacts{
		Dir:             runDir,
		ConfigSheet:     filepath.Join(runDir, "config-sheet.json"),
		PDF:             filepath.Join(runDir, "report.pdf"),
		EvidencePackage: filepath.Join(runDir, "evidence-package.tar.gz"),
	}
	if !reflect.DeepEqual(arts, want) {
		t.Fatalf("报告产物路径不符合约定: want=%+v got=%+v", want, arts)
	}
}

func TestDefaultBackendSampleStressFallsBackToInvalid(t *testing.T) {
	cfg := defaultBackendTestCfg(t)
	b := newDefaultBackend(cfg)
	t.Setenv("PATH", t.TempDir())

	tel, err := b.SampleStress(context.Background(), "task-1")
	if err != nil {
		t.Fatalf("采样失败应返回 Valid=false 而非 error: %v", err)
	}
	if tel.Valid {
		t.Fatalf("nvidia-smi 不可用时应标记无效: %+v", tel)
	}
	if tel.Detail == "" || tel.At != "2026-12-22T10:30:00Z" {
		t.Fatalf("无效采样应带说明与时间: %+v", tel)
	}
}

func TestDefaultBackendStartStressValidatesPlan(t *testing.T) {
	cfg := defaultBackendTestCfg(t)
	b := newDefaultBackend(cfg)

	empty := StressPlan{Profile: contract.StressProfile{Name: "x"}, TempGuard: contract.DefaultTempGuard()}
	if _, err := b.StartStress(context.Background(), empty); err == nil || !strings.Contains(err.Error(), "不含任何工具") {
		t.Fatalf("空计划应报错，实际 %v", err)
	}
	unknown := StressPlan{Profile: contract.StressProfile{Name: "x", Tools: []contract.StressTool{{Name: "no-such-tool", Duration: 60}}}, TempGuard: contract.DefaultTempGuard()}
	if _, err := b.StartStress(context.Background(), unknown); err == nil || !strings.Contains(err.Error(), "未知压测工具") {
		t.Fatalf("未知工具应报错，实际 %v", err)
	}
}

func TestDefaultBackendStartStressRunsPlanPipeline(t *testing.T) {
	cfg := defaultBackendTestCfg(t)
	db := newDefaultBackend(cfg).(*defaultBackend)
	db.startPlanFn = func(ctx context.Context, runDir string, onStarted func(idx, total int, name, taskID string)) error {
		onStarted(0, 2, "gpuburn", "task-a")
		onStarted(1, 2, "dcgm", "task-b")
		return nil
	}
	plan := StressPlan{
		Profile: contract.StressProfile{Name: "p", Tools: []contract.StressTool{
			{Name: "gpuburn", Duration: 60},
			{Name: "dcgm", Duration: 60},
		}},
		TempGuard: contract.DefaultTempGuard(),
	}
	id, err := db.StartStress(context.Background(), plan)
	if err != nil {
		t.Fatalf("StartStress: %v", err)
	}
	if id != "task-a" {
		t.Fatalf("应返回首个工具任务 ID task-a，实际 %s", id)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		prog, perr := db.StressPlanProgress(context.Background())
		if perr != nil {
			t.Fatalf("StressPlanProgress: %v", perr)
		}
		if !prog.Running {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("计划管线超时未结束")
		}
		time.Sleep(10 * time.Millisecond)
	}
	prog, err := db.StressPlanProgress(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if prog.Total != 2 || prog.Current != 2 || prog.LastTaskID != "task-b" || prog.Running || prog.LastErr != "" {
		t.Fatalf("计划进度不符合预期: %+v", prog)
	}
}

func assertNoTaskSideEffects(t *testing.T, root string) {
	t.Helper()
	for _, p := range []string{
		filepath.Join(root, "state"),
		filepath.Join(root, "evidence"),
		filepath.Join(root, "state", ".lock"),
	} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("只读方法不应创建 %s（stat err=%v）", p, err)
		}
	}
}

func TestDefaultBackendQueryHardwareDelegates(t *testing.T) {
	cfg := defaultBackendTestCfg(t)
	db := newDefaultBackend(cfg).(*defaultBackend)
	var gotModule, gotSection string
	db.queryHardwareFn = func(ctx context.Context, c cli.SeamConfig, module, gpuSection string) (cli.HardwareQueryResult, error) {
		gotModule, gotSection = module, gpuSection
		return cli.HardwareQueryResult{Status: contract.ModulePartial, Text: "gpu 部分采集"}, nil
	}
	res, err := db.QueryHardware(context.Background(), HardwareQuery{Module: "gpu", GPUSection: "topo"})
	if err != nil {
		t.Fatalf("QueryHardware: %v", err)
	}
	if gotModule != "gpu" || gotSection != "topo" {
		t.Fatalf("seam 收到的参数不符: module=%q section=%q", gotModule, gotSection)
	}
	if res.Status != contract.ModulePartial || res.Text != "gpu 部分采集" {
		t.Fatalf("结果映射不符: %+v", res)
	}
}

func TestDefaultBackendListTasksReadOnlyEmpty(t *testing.T) {
	cfg := defaultBackendTestCfg(t)
	b := newDefaultBackend(cfg)

	tasks, err := b.ListTasks(context.Background())
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	if tasks != nil {
		t.Fatalf("空 root 应返回 nil 切片，实际 %v", tasks)
	}
	assertNoTaskSideEffects(t, cfg.Root)
}

func TestDefaultBackendLoadTaskReadOnly(t *testing.T) {
	cfg := defaultBackendTestCfg(t)
	b := newDefaultBackend(cfg)
	id := "task-00000000-0000-4000-8000-000000000001"
	if _, err := b.LoadTask(context.Background(), id); err == nil {
		t.Fatal("缺失任务应报错")
	}
	assertNoTaskSideEffects(t, cfg.Root)
}

func TestDefaultBackendReadTaskLogReadOnly(t *testing.T) {
	cfg := defaultBackendTestCfg(t)
	b := newDefaultBackend(cfg)
	id := "task-00000000-0000-4000-8000-000000000001"
	if _, err := b.ReadTaskLog(context.Background(), id); err == nil {
		t.Fatal("缺失日志应报错")
	}
	assertNoTaskSideEffects(t, cfg.Root)
}

func TestDefaultBackendListTasksPreservesRunning(t *testing.T) {
	cfg := defaultBackendTestCfg(t)
	b := newDefaultBackend(cfg)
	st := task.NewStore(cfg.Root)
	id := "task-00000000-0000-4000-8000-000000000001"
	now := time.Now()
	if err := st.Save(&task.Task{ID: id, Type: "stress", Status: contract.TaskRunning, StartedAt: now, Params: task.Params{}, Summary: map[string]any{}}); err != nil {
		t.Fatal(err)
	}

	tasks, err := b.ListTasks(context.Background())
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	if len(tasks) != 1 || tasks[0].Status != contract.TaskRunning {
		t.Fatalf("应原样返回 running 任务: %+v", tasks)
	}

	reloaded, err := st.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Status != contract.TaskRunning {
		t.Fatalf("running 任务 JSON 被改写为 %s", reloaded.Status)
	}
}

func TestDefaultBackendCancelTaskViaManager(t *testing.T) {
	cfg := defaultBackendTestCfg(t)
	b := newDefaultBackend(cfg)
	st := task.NewStore(cfg.Root)
	id := "task-00000000-0000-4000-8000-000000000001"
	if err := st.Save(&task.Task{ID: id, Type: "stress", Status: contract.TaskCompleted, StartedAt: time.Now(), Params: task.Params{}, Summary: map[string]any{}}); err != nil {
		t.Fatal(err)
	}
	err := b.CancelTask(context.Background(), id)
	if err == nil || !strings.Contains(err.Error(), "仅运行中的任务可取消") {
		t.Fatalf("CancelTask 应经 Manager.Cancel 校验状态，实际 %v", err)
	}
}

func TestDefaultBackendListRunsArtifacts(t *testing.T) {
	cfg := defaultBackendTestCfg(t)
	b := newDefaultBackend(cfg)

	runs, err := b.ListRuns(context.Background())
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	if runs != nil {
		t.Fatalf("无 run 时应返回 nil，实际 %v", runs)
	}

	runDir, err := delivery.NewRunDir(cfg.Root, cfg.MachineID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runDir, "config-sheet.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(runDir, "raw", name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	runs, err = b.ListRuns(context.Background())
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	if len(runs) != 1 {
		t.Fatalf("应有 1 个 run，实际 %d", len(runs))
	}
	r := runs[0]
	if r.Name != "001" || r.Path != runDir {
		t.Fatalf("run 名称/路径不符: %+v", r)
	}
	if r.ModTime == nil {
		t.Fatal("ModTime 应为非 nil")
	}
	if len(r.Artifacts) != 9 {
		t.Fatalf("固定产物数量应为 9，实际 %d", len(r.Artifacts))
	}
	got := map[string]ArtifactInfo{}
	for _, a := range r.Artifacts {
		got[a.Name] = a
	}
	if a, ok := got["config-sheet.json"]; !ok || !a.Exists {
		t.Fatalf("config-sheet.json 应存在: %+v", a)
	}
	if a, ok := got["raw"]; !ok || !a.Exists || a.Files != 2 {
		t.Fatalf("raw 目录应存在且 Files=2: %+v", a)
	}
	if a, ok := got["stress-plan.json"]; !ok || a.Exists {
		t.Fatalf("stress-plan.json 应不存在: %+v", a)
	}
}

func TestDefaultBackendLoadRunState(t *testing.T) {
	cfg := defaultBackendTestCfg(t)
	b := newDefaultBackend(cfg)
	runDir, err := delivery.NewRunDir(cfg.Root, cfg.MachineID)
	if err != nil {
		t.Fatal(err)
	}

	// 状态文件缺失 → DeliveryState=nil、StateErr=nil，且产物保留。
	d, err := b.LoadRun(context.Background(), "001")
	if err != nil {
		t.Fatalf("LoadRun: %v", err)
	}
	if d.DeliveryState != nil || d.StateErr != nil {
		t.Fatalf("状态文件缺失时应为 nil/nil: state=%v err=%v", d.DeliveryState, d.StateErr)
	}
	if d.Path != runDir || len(d.Artifacts) != 9 {
		t.Fatalf("产物信息应保留: %+v", d.RunSummary)
	}

	// 合法状态 → 返回状态。
	if err := flow.SaveState(cfg.Root, flow.NewState(cfg.MachineID)); err != nil {
		t.Fatal(err)
	}
	d, err = b.LoadRun(context.Background(), "001")
	if err != nil {
		t.Fatalf("LoadRun: %v", err)
	}
	if d.DeliveryState == nil || d.StateErr != nil {
		t.Fatalf("合法状态应返回 DeliveryState: %v %v", d.DeliveryState, d.StateErr)
	}
	if d.DeliveryState.MachineID != cfg.MachineID {
		t.Fatalf("状态 MachineID 不符: %+v", d.DeliveryState)
	}

	// 损坏状态 → DeliveryState=nil、StateErr!=nil，且产物保留。
	if err := os.WriteFile(flow.StatePath(cfg.Root, cfg.MachineID), []byte("{bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	d, err = b.LoadRun(context.Background(), "001")
	if err != nil {
		t.Fatalf("LoadRun 不应因状态损坏而报错: %v", err)
	}
	if d.DeliveryState != nil || d.StateErr == nil {
		t.Fatalf("损坏状态应为 nil/StateErr!=nil: %v %v", d.DeliveryState, d.StateErr)
	}
	if d.Path != runDir {
		t.Fatalf("损坏状态下产物信息应保留: %+v", d.RunSummary)
	}
}

func TestDefaultBackendStartTestToolNoDeliveryWrite(t *testing.T) {
	cfg := defaultBackendTestCfg(t)
	db := newDefaultBackend(cfg).(*defaultBackend)
	dur := 60
	var got stress.StartRequest
	db.startTestToolFn = func(ctx context.Context, c cli.SeamConfig, req stress.StartRequest) (string, error) {
		got = req
		return "task-00000000-0000-4000-8000-000000000001", nil
	}
	req := TestToolRequest{Tool: "gpuburn", GPUIds: []int{0, 1}, TimeoutMin: 30, DurationSec: &dur, Doubles: true, TensorCores: true, DCGMLevel: 4}
	id, err := db.StartTestTool(context.Background(), req)
	if err != nil {
		t.Fatalf("StartTestTool: %v", err)
	}
	if id != "task-00000000-0000-4000-8000-000000000001" {
		t.Fatalf("taskID 不符: %s", id)
	}
	want := stress.StartRequest{Tool: "gpuburn", GPUIds: []int{0, 1}, TimeoutMin: 30, DurationSec: &dur, Doubles: true, TensorCores: true, DCGMLevel: 4}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("StartRequest 转换不符:\nwant=%+v\ngot=%+v", want, got)
	}
	if _, err := os.Stat(delivery.DeliveryBase(cfg.Root, cfg.MachineID)); !os.IsNotExist(err) {
		t.Fatalf("StartTestTool 不应创建 delivery 目录（stat err=%v）", err)
	}
}
