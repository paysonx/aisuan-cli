package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aisuan/internal/collector"
	"aisuan/internal/contract"
	"aisuan/internal/delivery"
	"aisuan/internal/flow"
)

func TestCollectWritesCollect1ReportAndRaw(t *testing.T) {
	rt := testRuntime(t)
	seedState, err := flow.LoadState(rt.Store.Root(), "node-col")
	if err != nil {
		t.Fatal(err)
	}
	flow.MarkPhase(seedState, contract.PhasePrecheck, contract.PhaseDone, "工具齐全")
	if err := flow.SaveState(rt.Store.Root(), seedState); err != nil {
		t.Fatal(err)
	}
	code, out := runWithRuntime(rt, "collect", "--mock", "--machine-id", "node-col")
	if code != contract.ExitOK {
		t.Fatalf("collect exit = %d, want 0; output:\n%s", code, out)
	}
	run := filepath.Join(rt.Store.Root(), "delivery", "node-col", "001")
	reportPath := filepath.Join(run, "collect-1", "report.json")
	var report contract.Report
	if err := delivery.ReadJSON(reportPath, &report); err != nil {
		t.Fatalf("读取 collect-1/report.json 失败: %v", err)
	}
	if report.Mode != contract.ModeMock {
		t.Errorf("report.Mode = %s, want mock", report.Mode)
	}
	if len(report.Modules) != len(collector.All()) {
		t.Errorf("采集模块数 = %d, want %d", len(report.Modules), len(collector.All()))
	}
	for _, c := range collector.All() {
		m := report.Modules[c.Name()]
		if m == nil {
			t.Errorf("报告缺少模块 %s", c.Name())
			continue
		}
		if m.Status != contract.ModuleOK {
			t.Errorf("mock 模块 %s 状态 = %s, want ok", c.Name(), m.Status)
		}
		rawFile := filepath.Join(run, "collect-1", "raw", c.Name()+".json")
		if _, err := os.Stat(rawFile); err != nil {
			t.Errorf("缺少模块原始数据文件 %s: %v", rawFile, err)
		}
		if _, err := os.Stat(filepath.Join(run, "raw", c.Name()+".json")); err != nil {
			t.Errorf("缺少 run 顶层 raw 模块文件: %v", err)
		}
	}
	// mock 模式不得生成证据包。
	if err := filepath.Walk(run, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		if info.Name() == "evidence-package.tar.gz" || info.Name() == "evidence-package.json" {
			t.Errorf("mock 模式不应生成证据包文件: %s", path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// 流程状态：Z2 done。
	state, err := flow.LoadState(rt.Store.Root(), "node-col")
	if err != nil {
		t.Fatal(err)
	}
	rec := state.Phases[contract.PhaseCollect]
	if rec.Status != contract.PhaseDone {
		t.Errorf("PhaseCollect status = %s, want done", rec.Status)
	}
	if !strings.Contains(rec.Detail, "001") {
		t.Errorf("PhaseCollect detail 未记录 run 序号: %q", rec.Detail)
	}
	if next, ok := flow.NextPhase(state); !ok || next != contract.PhaseStressPrep {
		t.Errorf("NextPhase = %s/%v, want stress_prep/true", next, ok)
	}
	for _, want := range []string{"collect-1", "001", "模拟数据", "stress-prep", "已完成"} {
		if !strings.Contains(out, want) {
			t.Errorf("collect 输出缺少 %q:\n%s", want, out)
		}
	}
}

func TestCollectAllFlagAndSecondRunSequence(t *testing.T) {
	rt := testRuntime(t)
	code, out := runWithRuntime(rt, "collect", "--mock", "--all", "--machine-id", "node-seq")
	if code != contract.ExitOK {
		t.Fatalf("collect --all exit = %d; output:\n%s", code, out)
	}
	code, out = runWithRuntime(rt, "collect", "--mock", "--machine-id", "node-seq")
	if code != contract.ExitOK {
		t.Fatalf("second collect exit = %d; output:\n%s", code, out)
	}
	base := filepath.Join(rt.Store.Root(), "delivery", "node-seq")
	for _, name := range []string{"001", "002"} {
		info, err := os.Stat(filepath.Join(base, name, "collect-1", "report.json"))
		if err != nil || info.IsDir() {
			t.Errorf("缺少第 %s 次采集报告: %v", name, err)
		}
	}
	state, _ := flow.LoadState(rt.Store.Root(), "node-seq")
	if !strings.Contains(state.Phases[contract.PhaseCollect].Detail, "002") {
		t.Errorf("第二次采集后 detail = %q，应记录 002", state.Phases[contract.PhaseCollect].Detail)
	}
}

func TestCollectRejectsConflictingModuleFlags(t *testing.T) {
	rt := testRuntime(t)
	code, _ := runWithRuntime(rt, "collect", "--mock", "--cpu", "--memory", "--machine-id", "node-conflict")
	if code != contract.ExitError {
		t.Errorf("collect 冲突 flag exit = %d, want %d", code, contract.ExitError)
	}
	// 冲突时不应创建 run 目录。
	base := filepath.Join(rt.Store.Root(), "delivery", "node-conflict")
	if entries, err := os.ReadDir(base); err == nil && len(entries) > 0 {
		t.Errorf("参数错误时不应创建 run 目录: %v", entries)
	}
}

func TestCollectJSONOutputsReport(t *testing.T) {
	rt := testRuntime(t)
	code, out := runWithRuntime(rt, "collect", "--mock", "--json", "--gpu", "--machine-id", "node-json")
	if code != contract.ExitOK {
		t.Fatalf("collect --json exit = %d; output:\n%s", code, out)
	}
	if !strings.Contains(out, `"schema_version"`) || !strings.Contains(out, `"gpu"`) {
		t.Errorf("collect --json 未输出报告 JSON:\n%s", out)
	}
}

func TestCollectRunDir(t *testing.T) {
	rt := testRuntime(t)
	code, out := runWithRuntime(rt, "collect", "--mock", "--json", "--gpu", "--machine-id", "node-rundir")
	if code != contract.ExitOK {
		t.Fatalf("collect --json exit = %d; output:\n%s", code, out)
	}
	var got contract.Report
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("collect --json 输出不是合法 Report JSON: %v\n%s", err, out)
	}
	if got.RunDir != "001" {
		t.Errorf("--json 输出 RunDir = %q, want %q", got.RunDir, "001")
	}
	reportPath := filepath.Join(rt.Store.Root(), "delivery", "node-rundir", "001", "collect-1", "report.json")
	var onDisk contract.Report
	if err := delivery.ReadJSON(reportPath, &onDisk); err != nil {
		t.Fatalf("读取 collect-1/report.json 失败: %v", err)
	}
	if onDisk.RunDir != "001" {
		t.Errorf("report.json RunDir = %q, want %q", onDisk.RunDir, "001")
	}
}

func TestWriteRawOutputs(t *testing.T) {
	report, err := collector.CollectReport(context.Background(), contract.ModeMock, []string{"cpu", "gpu"})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "raw")
	cmds := []collector.RawCommand{
		{Module: "gpu", Name: "nvidia-smi", Args: []string{"--query-gpu=name"}, Stdout: "GPU-A", Stderr: "", ExitCode: 0},
		{Module: "gpu", Name: "nvidia-smi", Args: []string{"-q"}, Stdout: "detail", Stderr: "warn", ExitCode: 0},
		{Module: "cpu", Name: "lscpu", Args: []string{"-J"}, Stdout: `{"cpus":[]}`, ExitCode: 0},
		{Module: "cpu", Name: "../evil name", Stdout: "x", ExitCode: 1, Err: "boom"},
	}
	if err := writeRawOutputs(dir, report, cmds); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"cpu.json", "gpu.json"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("缺少模块 JSON %s: %v", name, err)
		}
	}
	g1 := filepath.Join(dir, "gpu", "001-nvidia-smi.txt")
	data, err := os.ReadFile(g1)
	if err != nil {
		t.Fatalf("缺少命令原始输出 %s: %v", g1, err)
	}
	for _, want := range []string{"nvidia-smi --query-gpu=name", "退出码: 0", "GPU-A"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("命令输出文件缺少 %q:\n%s", want, data)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "gpu", "002-nvidia-smi.txt")); err != nil {
		t.Errorf("缺少第二条 nvidia-smi 输出: %v", err)
	}
	c2, err := os.ReadFile(filepath.Join(dir, "cpu", "002-_evil_name.txt"))
	if err != nil {
		t.Fatalf("缺少清洗后的命令文件名: %v", err)
	}
	if !strings.Contains(string(c2), "退出码: 1") || !strings.Contains(string(c2), "boom") {
		t.Errorf("失败命令记录不完整:\n%s", c2)
	}
	// 所有路径不得逃出 raw 目录。
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "evil name")); err == nil {
		t.Error("模块/命令文件名未清洗，写出到 raw 目录之外")
	}
}
