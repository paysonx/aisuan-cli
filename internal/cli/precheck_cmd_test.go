package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"aisuan/internal/collector"
	"aisuan/internal/contract"
	"aisuan/internal/flow"
)

func allToolsPresent(string) (string, error) { return "/usr/bin/tool", nil }

func TestPrecheckSuccessMarksPhaseDone(t *testing.T) {
	rt := testRuntime(t)
	rt.LookPath = allToolsPresent
	code, out := runWithRuntime(rt, "precheck", "--machine-id", "node-pre")
	if code != contract.ExitOK {
		t.Fatalf("precheck exit = %d, want 0; output:\n%s", code, out)
	}
	for _, want := range []string{"环境预检通过", "已完成"} {
		if !strings.Contains(out, want) {
			t.Errorf("precheck 输出缺少 %q:\n%s", want, out)
		}
	}
	s, err := flow.LoadState(rt.Store.Root(), "node-pre")
	if err != nil {
		t.Fatal(err)
	}
	rec := s.Phases[contract.PhasePrecheck]
	if rec.Status != contract.PhaseDone {
		t.Errorf("PhasePrecheck status = %s, want done", rec.Status)
	}
	if rec.StartedAt == "" || rec.EndedAt == "" {
		t.Errorf("PhasePrecheck 时间未记录: %+v", rec)
	}
	if rec.Detail == "" {
		t.Errorf("PhasePrecheck 说明为空")
	}
	// 状态文件应已落盘且下一分区为 collect。
	saved, err := flow.LoadState(rt.Store.Root(), "node-pre")
	if err != nil {
		t.Fatal(err)
	}
	if next, ok := flow.NextPhase(saved); !ok || next != contract.PhaseCollect {
		t.Errorf("NextPhase = %s/%v, want collect/true", next, ok)
	}
}

func TestPrecheckFailureRecordsPhaseInProgress(t *testing.T) {
	required := collector.RequiredTools()
	if len(required) == 0 {
		t.Fatal("RequiredTools 为空")
	}
	missing := required[0]
	rt := testRuntime(t)
	rt.LookPath = func(name string) (string, error) {
		if name == missing {
			return "", errors.New("not found")
		}
		return "/usr/bin/" + name, nil
	}
	code, out := runWithRuntime(rt, "precheck", "--machine-id", "node-fail")
	if code != contract.ExitPartial {
		t.Fatalf("precheck 缺失工具 exit = %d, want %d; output:\n%s", code, contract.ExitPartial, out)
	}
	for _, want := range []string{"环境预检未通过", missing} {
		if !strings.Contains(out, want) {
			t.Errorf("失败输出缺少 %q:\n%s", want, out)
		}
	}
	s, err := flow.LoadState(rt.Store.Root(), "node-fail")
	if err != nil {
		t.Fatal(err)
	}
	rec := s.Phases[contract.PhasePrecheck]
	if rec.Status != contract.PhaseInProgress {
		t.Errorf("失败后 PhasePrecheck status = %s, want in_progress", rec.Status)
	}
	if !strings.Contains(rec.Detail, missing) {
		t.Errorf("失败说明未记录缺失工具 %s: %q", missing, rec.Detail)
	}
	// check-tools 本身不应改动流程状态。
	rt2 := testRuntime(t)
	rt2.LookPath = allToolsPresent
	if code, _ := runWithRuntime(rt2, "check-tools"); code != contract.ExitOK {
		t.Fatalf("check-tools exit = %d, want 0", code)
	}
	// check-tools 不应写状态文件：其状态目录下不应出现状态文件。
	entries, err := os.ReadDir(filepath.Join(rt2.Store.Root(), "state"))
	if err == nil {
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), "delivery-") {
				t.Errorf("check-tools 不应写交付状态文件: %s", e.Name())
			}
		}
	}
	// 初始空状态 precheck 应为 pending。
	s2, err := flow.LoadState(rt2.Store.Root(), "check-only")
	if err != nil {
		t.Fatal(err)
	}
	if s2.Phases[contract.PhasePrecheck].Status != contract.PhasePending {
		t.Errorf("初始空状态 precheck 应为 pending，got %s", s2.Phases[contract.PhasePrecheck].Status)
	}
}

func TestPrecheckAcceptsMockAndRootQueryFlags(t *testing.T) {
	rt := testRuntime(t)
	rt.LookPath = allToolsPresent
	code, out := runWithRuntime(rt, "--mock", "--all", "precheck", "--machine-id", "node-flag")
	if code != contract.ExitOK {
		t.Fatalf("--mock --all precheck exit = %d, want 0; output:\n%s", code, out)
	}
}

func TestCheckToolsCommandStillWorks(t *testing.T) {
	rt := testRuntime(t)
	rt.LookPath = allToolsPresent
	code, out := runWithRuntime(rt, "check-tools")
	if code != contract.ExitOK {
		t.Fatalf("check-tools exit = %d, want 0; output:\n%s", code, out)
	}
	for _, tool := range collector.RequiredTools() {
		if !strings.Contains(out, tool) {
			t.Errorf("check-tools 输出缺少工具 %s:\n%s", tool, out)
		}
	}
}

var (
	wantPrecheckRequired = []string{
		"all_reduce_perf", "dcgmi", "dmidecode", "fieldiag", "gpu_burn",
		"ip", "ipmitool", "lsblk", "lscpu", "lspci",
		"nvbandwidth", "nvidia-smi", "smartctl", "storcli64",
	}
	wantPrecheckOptional = []string{"ethtool", "ibstat", "mlxconfig", "mlxfwmanager", "mst"}
)

func TestPrecheckJSONListsCompleteTools(t *testing.T) {
	rt := testRuntime(t)
	rt.LookPath = allToolsPresent
	code, out := runWithRuntime(rt, "precheck", "--json", "--machine-id", "node-all-tools")
	if code != contract.ExitOK {
		t.Fatalf("precheck --json exit = %d, want 0; output:\n%s", code, out)
	}
	var got precheckJSON
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("precheck JSON 解析失败: %v\n%s", err, out)
	}
	if !reflect.DeepEqual(got.Required, wantPrecheckRequired) {
		t.Errorf("required = %v, want %v", got.Required, wantPrecheckRequired)
	}
	if !reflect.DeepEqual(got.Optional, wantPrecheckOptional) {
		t.Errorf("optional = %v, want %v", got.Optional, wantPrecheckOptional)
	}
	if len(got.Tools) != len(wantPrecheckRequired)+len(wantPrecheckOptional) {
		t.Errorf("tools 数量 = %d, want %d: %v", len(got.Tools), len(wantPrecheckRequired)+len(wantPrecheckOptional), got.Tools)
	}
	for _, name := range append(append([]string{}, wantPrecheckRequired...), wantPrecheckOptional...) {
		info, ok := got.Tools[name]
		if !ok {
			t.Errorf("tools 缺少 %s", name)
			continue
		}
		if !info.Present {
			t.Errorf("tools[%s].present = false, want true", name)
		}
	}
	if len(got.Missing) != 0 || len(got.OptionalMissing) != 0 {
		t.Errorf("missing=%v optional_missing=%v, want both empty", got.Missing, got.OptionalMissing)
	}
	if !got.OK || got.ExitCode != contract.ExitOK || got.PhaseStatus != contract.PhaseDone {
		t.Errorf("ok=%v exit=%d phase=%s, want true/0/done", got.OK, got.ExitCode, got.PhaseStatus)
	}
}

func TestPrecheckOptionalToolMissingStillPasses(t *testing.T) {
	rt := testRuntime(t)
	rt.LookPath = func(name string) (string, error) {
		if name == "ethtool" {
			return "", errors.New("not found")
		}
		return allToolsPresent(name)
	}
	code, out := runWithRuntime(rt, "precheck", "--json", "--machine-id", "node-optional-missing")
	if code != contract.ExitOK {
		t.Fatalf("可选工具缺失时 precheck exit = %d, want 0; output:\n%s", code, out)
	}
	var got precheckJSON
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("precheck JSON 解析失败: %v\n%s", err, out)
	}
	if want := []string{"ethtool"}; !reflect.DeepEqual(got.OptionalMissing, want) {
		t.Errorf("optional_missing = %v, want %v", got.OptionalMissing, want)
	}
	if len(got.Missing) != 0 || !got.OK || got.Tools["ethtool"].Present {
		t.Errorf("可选工具缺失结果异常: missing=%v ok=%v ethtool=%+v", got.Missing, got.OK, got.Tools["ethtool"])
	}
	if got.PhaseStatus != contract.PhaseDone {
		t.Errorf("phase_status = %s, want done", got.PhaseStatus)
	}
}

func TestPrecheckStressToolMissingFails(t *testing.T) {
	rt := testRuntime(t)
	rt.LookPath = func(name string) (string, error) {
		if name == "gpu_burn" {
			return "", errors.New("not found")
		}
		return allToolsPresent(name)
	}
	code, out := runWithRuntime(rt, "precheck", "--json", "--machine-id", "node-stress-missing")
	if code != contract.ExitPartial {
		t.Fatalf("压测工具缺失时 precheck exit = %d, want %d; output:\n%s", code, contract.ExitPartial, out)
	}
	var got precheckJSON
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("precheck JSON 解析失败: %v\n%s", err, out)
	}
	if want := []string{"gpu_burn"}; !reflect.DeepEqual(got.Missing, want) {
		t.Errorf("missing = %v, want %v", got.Missing, want)
	}
	if got.OK || got.ExitCode != contract.ExitPartial || got.PhaseStatus != contract.PhaseInProgress {
		t.Errorf("ok=%v exit=%d phase=%s, want false/2/in_progress", got.OK, got.ExitCode, got.PhaseStatus)
	}
	if got.Tools["gpu_burn"].Present {
		t.Errorf("tools[gpu_burn].present = true, want false")
	}
}

func TestCheckToolsJSONListsCompleteTools(t *testing.T) {
	rt := testRuntime(t)
	rt.LookPath = allToolsPresent
	code, out := runWithRuntime(rt, "check-tools", "--json")
	if code != contract.ExitOK {
		t.Fatalf("check-tools --json exit = %d, want 0; output:\n%s", code, out)
	}
	var got toolDetectionJSON
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("check-tools JSON 解析失败: %v\n%s", err, out)
	}
	if !reflect.DeepEqual(got.Required, wantPrecheckRequired) {
		t.Errorf("required = %v, want %v", got.Required, wantPrecheckRequired)
	}
	if !reflect.DeepEqual(got.Optional, wantPrecheckOptional) {
		t.Errorf("optional = %v, want %v", got.Optional, wantPrecheckOptional)
	}
	if len(got.Tools) != 19 {
		t.Errorf("tools 数量 = %d, want 19", len(got.Tools))
	}
}
