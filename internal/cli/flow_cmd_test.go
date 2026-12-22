package cli

import (
	"strings"
	"testing"

	"aisuan/internal/contract"
	"aisuan/internal/flow"
)

func TestFlowStatusTableAndNextHint(t *testing.T) {
	rt := testRuntime(t)
	root := rt.Store.Root()
	s, err := flow.LoadState(root, "node-01")
	if err != nil {
		t.Fatal(err)
	}
	flow.MarkPhase(s, contract.PhasePrecheck, contract.PhaseDone, "工具齐全")
	flow.MarkPhase(s, contract.PhaseCollect, contract.PhaseInProgress, "采集中")
	if err := flow.SaveState(root, s); err != nil {
		t.Fatal(err)
	}

	code, out := runWithRuntime(rt, "flow", "status", "--machine-id", "node-01")
	if code != contract.ExitOK {
		t.Fatalf("flow status exit = %d, want 0; output=%s", code, out)
	}
	for _, want := range []string{"交付流程状态", "node-01", "环境预检", "已完成", "硬件采集", "进行中", "下一步", "aisuan collect"} {
		if !strings.Contains(out, want) {
			t.Errorf("flow status 输出缺少 %q:\n%s", want, out)
		}
	}
	// 六个分区中文名都应出现。
	for _, p := range contract.Phases() {
		if !strings.Contains(out, p.Label()) {
			t.Errorf("flow status 缺少分区 %s:\n%s", p.Label(), out)
		}
	}
}

func TestFlowStatusFreshState(t *testing.T) {
	rt := testRuntime(t)
	code, out := runWithRuntime(rt, "flow", "status", "--machine-id", "node-empty")
	if code != contract.ExitOK {
		t.Fatalf("exit = %d; output=%s", code, out)
	}
	for _, want := range []string{"未开始", "下一步", "aisuan precheck"} {
		if !strings.Contains(out, want) {
			t.Errorf("fresh flow status 缺少 %q:\n%s", want, out)
		}
	}
}

func TestFlowStatusAllDone(t *testing.T) {
	rt := testRuntime(t)
	root := rt.Store.Root()
	s, _ := flow.LoadState(root, "node-done")
	for _, p := range contract.Phases() {
		flow.MarkPhase(s, p, contract.PhaseDone, "完成")
	}
	// 精确设置复核结论，验证输出。
	s.Review = &contract.ReviewRecord{Verdict: contract.VerdictPass, Reviewer: "李四", ReviewedAt: "2026-12-22T12:00:00Z"}
	if err := flow.SaveState(root, s); err != nil {
		t.Fatal(err)
	}
	code, out := runWithRuntime(rt, "flow", "status", "--machine-id", "node-done")
	if code != contract.ExitOK {
		t.Fatalf("exit = %d; output=%s", code, out)
	}
	for _, want := range []string{"全部完成", "复核结论", "通过", "李四"} {
		if !strings.Contains(out, want) {
			t.Errorf("all-done flow status 缺少 %q:\n%s", want, out)
		}
	}
}

func TestFlowStatusBadState(t *testing.T) {
	rt := testRuntime(t)
	// 写入损坏的状态文件应返回错误码而不是 panic。
	path := flow.StatePath(rt.Store.Root(), "node-bad")
	if err := writeJSONFile(path, "{bad"); err != nil {
		t.Fatal(err)
	}
	code, out := runWithRuntime(rt, "flow", "status", "--machine-id", "node-bad")
	if code != contract.ExitError {
		t.Fatalf("exit = %d, want %d; output=%s", code, contract.ExitError, out)
	}
}
