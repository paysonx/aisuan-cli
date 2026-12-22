package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aisuan/internal/contract"
	"aisuan/internal/delivery"
	"aisuan/internal/flow"
)

// prepInput 是 stress-prep 默认交互输入：选择默认预设、不改动直接完成。
const prepInput = "\n\n"

func readPlan(t *testing.T, run string) delivery.StressPlan {
	t.Helper()
	plan, err := delivery.ReadStressPlan(delivery.StressPlanPath(run))
	if err != nil {
		t.Fatalf("读取 stress-plan.json 失败: %v", err)
	}
	return plan
}

func TestStressPrepGpuPrecheckFail(t *testing.T) {
	rt, cfg, _ := newStressRuntime(t, func(ctx context.Context, command []string) (string, int, error) {
		return "", 1, errors.New("nvidia-smi 不可用")
	}, "nvidia-smi")
	code, out := runWithInput(t, rt, prepInput, "--config", cfg, "--machine-id", "node-fail", "stress-prep")
	if code != contract.ExitError {
		t.Fatalf("预检失败时 stress-prep exit = %d, want ExitError; out=%s", code, out)
	}
	if !strings.Contains(out, "GPU 预检未通过") {
		t.Errorf("输出缺少 GPU 预检失败提示:\n%s", out)
	}
	base := filepath.Join(rt.Store.Root(), "delivery", "node-fail")
	if _, err := os.Stat(base); err == nil {
		t.Errorf("预检失败不应创建 run 目录: %s", base)
	}
	statePath := flow.StatePath(rt.Store.Root(), "node-fail")
	if _, err := os.Stat(statePath); err == nil {
		t.Errorf("预检失败不应写入流程状态: %s", statePath)
	}
}

func TestStressPrepDefaultMockOnNewRunAndLatestRun(t *testing.T) {
	rt := testRuntime(t)
	code, out := runWithInput(t, rt, prepInput, "--mock", "--machine-id", "node-prep", "stress-prep")
	if code != contract.ExitOK {
		t.Fatalf("stress-prep exit = %d, want 0; out=%s", code, out)
	}
	run := filepath.Join(rt.Store.Root(), "delivery", "node-prep", "001")
	plan := readPlan(t, run)
	if plan.Profile.Name != contract.DefaultStressProfile().Name || len(plan.Profile.Tools) != 1 ||
		plan.Profile.Tools[0].Name != "gpuburn" || plan.Profile.Tools[0].Duration != 1800 {
		t.Errorf("默认预设不符: %+v", plan.Profile)
	}
	if plan.TempGuard != (contract.TempGuard{MaxCelsius: 85, SampleSec: 2}) {
		t.Errorf("默认 TempGuard = %+v, want 85/2", plan.TempGuard)
	}
	if plan.RunDir != run || plan.CreatedAt == "" {
		t.Errorf("plan RunDir/CreatedAt 未填写: %+v", plan)
	}
	state, err := flow.LoadState(rt.Store.Root(), "node-prep")
	if err != nil {
		t.Fatal(err)
	}
	if rec := state.Phases[contract.PhaseStressPrep]; rec.Status != contract.PhaseDone || !strings.Contains(rec.Detail, "001") {
		t.Errorf("Z3 状态记录不符: %+v", rec)
	}
	for _, want := range []string{"GPU 预检通过", "模拟", "gpu-burn-30m", "85", "stress-plan.json", "下一步"} {
		if !strings.Contains(out, want) {
			t.Errorf("输出缺少 %q:\n%s", want, out)
		}
	}

	// 已有 run 时复用最近一份，不递增序号。
	code, out = runWithInput(t, rt, prepInput, "--mock", "--machine-id", "node-prep", "stress-prep")
	if code != contract.ExitOK {
		t.Fatalf("第二次 stress-prep exit = %d; out=%s", code, out)
	}
	entries, err := os.ReadDir(filepath.Join(rt.Store.Root(), "delivery", "node-prep"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "001" {
		t.Errorf("stress-prep 应复用最近 run 001，实际目录: %v", entries)
	}
}

func TestStressPrepReusesCollectedRun(t *testing.T) {
	rt := testRuntime(t)
	code, out := runWithRuntime(rt, "collect", "--mock", "--machine-id", "node-reuse")
	if code != contract.ExitOK {
		t.Fatalf("collect exit=%d out=%s", code, out)
	}
	code, out = runWithInput(t, rt, prepInput, "--mock", "--machine-id", "node-reuse", "stress-prep")
	if code != contract.ExitOK {
		t.Fatalf("stress-prep exit=%d out=%s", code, out)
	}
	entries, err := os.ReadDir(filepath.Join(rt.Store.Root(), "delivery", "node-reuse"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "001" {
		t.Fatalf("collect 后 stress-prep 不应新建 run: %v", entries)
	}
	run := filepath.Join(rt.Store.Root(), "delivery", "node-reuse", "001")
	if _, err := os.Stat(filepath.Join(run, "collect-1", "report.json")); err != nil {
		t.Errorf("原 collect-1 报告丢失: %v", err)
	}
	_ = readPlan(t, run)
}

func TestStressPrepGpuPrecheckSuccessAndInteractiveEdits(t *testing.T) {
	rt, cfg, _ := newStressRuntime(t, fakeNvidiaSmi([]string{"9.0"}, nil), "nvidia-smi")
	// 选择预设 1；改 gpuburn 时长 600；添加 nvbandwidth 300；删除第 1 个（gpuburn）；温度保护 80/1；完成。
	input := "1\nd\n1\n600\na\n2\n300\n\nr\n1\ng\n80\n1\n\n"
	code, out := runWithInput(t, rt, input, "--config", cfg, "--machine-id", "node-edit", "stress-prep")
	if code != contract.ExitOK {
		t.Fatalf("stress-prep exit = %d, want 0; out=%s", code, out)
	}
	if !strings.Contains(out, "GPU 预检通过") || !strings.Contains(out, "9.0") {
		t.Errorf("输出缺少 GPU 预检成功信息:\n%s", out)
	}
	run := filepath.Join(rt.Store.Root(), "delivery", "node-edit", "001")
	plan := readPlan(t, run)
	if plan.TempGuard.MaxCelsius != 80 || plan.TempGuard.SampleSec != 1 {
		t.Errorf("TempGuard = %+v, want 80/1", plan.TempGuard)
	}
	if len(plan.Profile.Tools) != 1 || plan.Profile.Tools[0].Name != "nvbandwidth" || plan.Profile.Tools[0].Duration != 300 {
		t.Errorf("编辑后的工具组合 = %+v", plan.Profile.Tools)
	}
	for _, want := range []string{"增删", "改时长", "温度保护", "nvbandwidth"} {
		if !strings.Contains(out, want) {
			t.Errorf("交互输出缺少 %q:\n%s", want, out)
		}
	}
}

func TestStressPrepSelectsUserPreset(t *testing.T) {
	rt := testRuntime(t)
	code, out := runWithRuntime(rt, "presets", "add", `{"name":"bw-only","tools":[{"name":"nvbandwidth","duration":240}]}`)
	if code != contract.ExitOK {
		t.Fatalf("presets add exit=%d out=%s", code, out)
	}
	code, out = runWithInput(t, rt, "2\n\n", "--mock", "--machine-id", "node-user", "stress-prep")
	if code != contract.ExitOK {
		t.Fatalf("stress-prep exit=%d out=%s", code, out)
	}
	plan := readPlan(t, filepath.Join(rt.Store.Root(), "delivery", "node-user", "001"))
	if plan.Profile.Name != "bw-only" || len(plan.Profile.Tools) != 1 || plan.Profile.Tools[0].Name != "nvbandwidth" {
		t.Errorf("未选中用户预设: %+v", plan.Profile)
	}
}

func TestStressPrepInteractiveRejectsBadInputs(t *testing.T) {
	presets := []contract.StressProfile{contract.DefaultStressProfile()}
	guard := contract.DefaultTempGuard()
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{"非法预设序号", "9\n\n", "预设序号"},
		{"删除最后一个工具", "\nr\n1\n\n", "至少保留"},
		{"非法工具序号", "\na\n9\n\n", "工具序号"},
		{"非法时长", "\nd\n1\n0\n\n", "时长"},
		{"非法温度", "\ng\n0\n", "温度上限"},
		{"非法采样间隔", "\ng\n80\n0\n", "采样间隔"},
		{"未知操作", "\nq\n", "未知操作"},
		{"输入不足", "", "输入结束"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			_, _, err := interactStressPrep(strings.NewReader(tc.input), &out, presets, guard)
			if err == nil {
				t.Fatalf("期望错误，实际成功；输出:\n%s", out.String())
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("错误 = %q, want 包含 %q", err, tc.want)
			}
		})
	}
}
