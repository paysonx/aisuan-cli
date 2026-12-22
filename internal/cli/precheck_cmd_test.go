package cli

import (
	"errors"
	"os"
	"path/filepath"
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
