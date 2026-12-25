package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aisuan/internal/contract"
	"aisuan/internal/flow"
	"aisuan/internal/stress"
	"aisuan/internal/task"
)

func TestBackendStartStressToolMockRejected(t *testing.T) {
	_, err := BackendStartStressTool(context.Background(), SeamConfig{Mock: true}, stress.NewStartRequest("gpuburn"))
	if err == nil || !strings.Contains(err.Error(), stressMockMessage) {
		t.Fatalf("mock 配置应返回 stressMockMessage，got %v", err)
	}
}

func TestBackendStartStressToolUnknownTool(t *testing.T) {
	_, err := BackendStartStressTool(context.Background(), SeamConfig{Root: t.TempDir()}, stress.StartRequest{Tool: "bogus"})
	if err == nil || !strings.Contains(err.Error(), "未知压测工具") {
		t.Fatalf("未知工具应返回原始错误，got %v", err)
	}
}

func TestBackendStartStressToolNegativeTimeout(t *testing.T) {
	_, err := BackendStartStressTool(context.Background(), SeamConfig{Root: t.TempDir()}, stress.StartRequest{Tool: "gpuburn", TimeoutMin: -5})
	if err == nil || !strings.Contains(err.Error(), "超时时间不能为负数") {
		t.Fatalf("负超时应返回原始错误，got %v", err)
	}
}

func TestBackendStartStressToolFieldDiagGPUIdsRejected(t *testing.T) {
	_, err := BackendStartStressTool(context.Background(), SeamConfig{Root: t.TempDir()}, stress.StartRequest{Tool: "fieldiag", GPUIds: []int{0}})
	if err == nil || !strings.Contains(err.Error(), "fieldiag 不支持 --gpu-ids") {
		t.Fatalf("fieldiag 非空 GPU 应返回原始错误，got %v", err)
	}
}

func TestBackendStartStressToolSuccessNoSideEffects(t *testing.T) {
	root := t.TempDir()
	cfgPath, tools := stressConfigFor(t, "nvidia-smi", "gpu_burn")
	rt := testRuntime(t, withStressRun(fakeNvidiaSmi([]string{"9.0"}, nil)))
	rt.Store = task.NewStore(root)

	orig := seamStressRuntime
	seamStressRuntime = func(SeamConfig) *runtime { return rt }
	t.Cleanup(func() { seamStressRuntime = orig })

	cfg := SeamConfig{Root: root, Config: cfgPath}
	id, err := BackendStartStressTool(context.Background(), cfg, stress.NewStartRequest("gpuburn"))
	if err != nil {
		t.Fatalf("BackendStartStressTool error = %v", err)
	}
	if id == "" {
		t.Fatal("任务 ID 为空")
	}

	// <root>/state/task-*.json 存在，且 Type/Params 与 CLI 等价。
	tsk := onlyStressTask(t, rt)
	if tsk.Type != "gpuburn" {
		t.Errorf("task type = %q, want gpuburn", tsk.Type)
	}
	assertStressCommand(t, tsk.Command, []string{tools["gpu_burn"]})
	assertStressParamKeys(t, tsk.Params, "gpu_ids", "timeout_min", "doubles", "tensor_cores")
	assertStressParam(t, tsk.Params, "gpu_ids", "[]")
	assertStressParam(t, tsk.Params, "timeout_min", "0")

	// <root>/delivery 未创建。
	if _, err := os.Stat(filepath.Join(root, "delivery")); !os.IsNotExist(err) {
		t.Errorf("delivery 目录不应创建（err=%v）", err)
	}
	// state/delivery-* 未创建。
	entries, err := os.ReadDir(filepath.Join(root, "state"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "delivery-") {
			t.Errorf("不应创建交付状态文件 %s", e.Name())
		}
	}
	// Z4 未标记。
	state, err := flow.LoadState(root, "m1")
	if err != nil {
		t.Fatal(err)
	}
	if rec := state.Phases[contract.PhaseStress]; rec.Status != contract.PhasePending {
		t.Errorf("Z4 状态应为 pending，got %s", rec.Status)
	}
}
