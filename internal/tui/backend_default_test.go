package tui

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"aisuan/internal/contract"
	"aisuan/internal/delivery"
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
