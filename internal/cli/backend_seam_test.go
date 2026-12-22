package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aisuan/internal/contract"
	"aisuan/internal/delivery"
)

func TestBackendLatestRun(t *testing.T) {
	root := t.TempDir()
	cfg := SeamConfig{Root: root, MachineID: "m1"}

	if _, err := BackendLatestRun(cfg); !errors.Is(err, delivery.ErrNoRun) {
		t.Fatalf("无 run 时应返回 delivery.ErrNoRun，实际 %v", err)
	}

	runDir := filepath.Join(delivery.DeliveryBase(root, "m1"), "001")
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := BackendLatestRun(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got != runDir {
		t.Fatalf("应返回最近 run 目录 %s，实际 %s", runDir, got)
	}
}

func TestBackendEnsureRunCreatesRun(t *testing.T) {
	root := t.TempDir()
	cfg := SeamConfig{Root: root, MachineID: "m1"}

	run, err := BackendEnsureRun(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(run); err != nil {
		t.Fatalf("run 目录未创建: %v", err)
	}
	again, err := BackendEnsureRun(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if again != run {
		t.Fatalf("重复调用应返回同一 run 目录，实际 %s vs %s", again, run)
	}
}

func TestBackendSaveStressPlanMarksZ3(t *testing.T) {
	root := t.TempDir()
	cfg := SeamConfig{Root: root, MachineID: "m1"}
	var out strings.Builder

	plan := delivery.StressPlan{
		Profile: contract.StressProfile{
			Name:  "单工具默认",
			Tools: []contract.StressTool{{Name: "gpuburn", Duration: 60}},
		},
		TempGuard: contract.DefaultTempGuard(),
	}
	runDir, err := BackendSaveStressPlan(&out, cfg, plan)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(delivery.StressPlanPath(runDir))
	if err != nil {
		t.Fatalf("stress-plan.json 未落盘: %v", err)
	}
	if !strings.Contains(string(data), `"gpuburn"`) {
		t.Fatalf("计划文件缺少工具: %s", data)
	}
	state, err := loadDeliveryState(seamOpts(cfg), seamRuntime(cfg))
	if err != nil {
		t.Fatal(err)
	}
	if st := state.Phases[contract.PhaseStressPrep].Status; st != contract.PhaseDone {
		t.Fatalf("Z3 分区应为 done，实际 %s", st)
	}
}

func TestBackendReviewValidates(t *testing.T) {
	cfg := SeamConfig{Root: t.TempDir(), MachineID: "m1"}
	var out strings.Builder

	if err := BackendReview(&out, cfg, contract.Verdict("非法"), ""); err == nil ||
		!strings.Contains(err.Error(), "复核结论无效") {
		t.Fatalf("非法结论应报错，实际 %v", err)
	}

	// 经办人不再由调用方提供：成功写入后固定为交付实施部。
	rt := seamRuntime(cfg)
	opts := seamOpts(cfg)
	if err := BackendReview(&out, cfg, contract.VerdictPass, "复测通过"); err != nil {
		t.Fatalf("BackendReview error = %v", err)
	}
	state, lerr := loadDeliveryState(opts, rt)
	if lerr != nil {
		t.Fatalf("loadDeliveryState error = %v", lerr)
	}
	if state.Review == nil || state.Review.Reviewer != reviewerDept {
		t.Errorf("Review.Reviewer = %v，期望固定为 %q", state.Review, reviewerDept)
	}
}

func TestBackendStartStressPlanMissingPlan(t *testing.T) {
	root := t.TempDir()
	cfg := SeamConfig{Root: root, MachineID: "m1"}
	var out strings.Builder
	err := BackendStartStressPlan(context.Background(), &out, cfg, filepath.Join(root, "no-such.json"), nil)
	if err == nil {
		t.Fatal("不存在的计划文件应报错")
	}
}
