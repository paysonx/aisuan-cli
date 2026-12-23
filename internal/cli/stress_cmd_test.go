package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"aisuan/internal/contract"
	"aisuan/internal/stress"
	"aisuan/internal/task"
)

type stressResult struct {
	code int
	out  string
}

// withStressRun 为 cliFakeExecutor.Run 注入 nvidia-smi 等探测命令的返回值。
func withStressRun(fn func(ctx context.Context, command []string) (string, int, error)) testRuntimeOption {
	return func(c *testRuntimeConfig) {
		c.exec.runFn = func(ctx context.Context, command []string, cwd string, env []string) (string, int, error) {
			return fn(ctx, command)
		}
	}
}

func newStressConfig(t *testing.T, tools map[string]string) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"tools": tools})
	if err != nil {
		t.Fatalf("marshal stress config: %v", err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatalf("write stress config: %v", err)
	}
	return path
}

func fakeExecutable(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake executable %s: %v", name, err)
	}
	return path
}

// stressConfigFor 为每个工具名创建临时可执行文件并写入显式配置。
func stressConfigFor(t *testing.T, names ...string) (string, map[string]string) {
	t.Helper()
	dir := t.TempDir()
	tools := make(map[string]string, len(names))
	for _, name := range names {
		fileName := strings.ReplaceAll(name, "-", "_")
		tools[name] = fakeExecutable(t, dir, fileName)
	}
	return newStressConfig(t, tools), tools
}

func joinStressLines(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

// fakeNvidiaSmi 按 nvidia-smi 查询参数分别返回 compute capability 与 GPU 索引。
func fakeNvidiaSmi(caps, indexes []string) func(context.Context, []string) (string, int, error) {
	return func(ctx context.Context, command []string) (string, int, error) {
		joined := strings.Join(command, " ")
		switch {
		case strings.Contains(joined, "compute_cap"):
			return joinStressLines(caps), 0, nil
		case strings.Contains(joined, "query-gpu=index"):
			return joinStressLines(indexes), 0, nil
		default:
			return "", 1, fmt.Errorf("unexpected nvidia-smi command: %s", joined)
		}
	}
}

func newStressRuntime(t *testing.T, runFn func(context.Context, []string) (string, int, error), names ...string) (*runtime, string, map[string]string) {
	t.Helper()
	cfg, tools := stressConfigFor(t, names...)
	rt := testRuntime(t, withStressRun(runFn))
	return rt, cfg, tools
}

func listStressTasks(t *testing.T, rt *runtime) []*task.Task {
	t.Helper()
	tasks, err := rt.Store.List()
	if err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	return tasks
}

func onlyStressTask(t *testing.T, rt *runtime) *task.Task {
	t.Helper()
	tasks := listStressTasks(t, rt)
	if len(tasks) != 1 {
		t.Fatalf("len(tasks) = %d, want 1", len(tasks))
	}
	return tasks[0]
}

func assertNoStressTask(t *testing.T, rt *runtime) {
	t.Helper()
	if tasks := listStressTasks(t, rt); len(tasks) != 0 {
		t.Fatalf("expected no tasks, got %d", len(tasks))
	}
}

func assertStressParam(t *testing.T, params task.Params, key, wantJSON string) {
	t.Helper()
	raw, ok := params[key]
	if !ok {
		t.Errorf("params 缺少 %q: %v", key, params)
		return
	}
	b, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("marshal params[%q]: %v", key, err)
	}
	if string(b) != wantJSON {
		t.Errorf("params[%q] = %s, want %s", key, b, wantJSON)
	}
}

func assertStressCommand(t *testing.T, got, want []string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("command = %#v, want %#v", got, want)
	}
}

func TestGPUStressGPUBurnDetach(t *testing.T) {
	rt, cfg, tools := newStressRuntime(t, fakeNvidiaSmi([]string{"9.0"}, nil), "nvidia-smi", "gpu_burn")
	code, out := runWithRuntime(rt, "--config", cfg, "gpu", "stress", "gpuburn", "--detach")
	if code != contract.ExitOK {
		t.Fatalf("gpuburn --detach exit = %d, want 0; output=%s", code, out)
	}
	tsk := onlyStressTask(t, rt)
	if tsk.Type != "gpuburn" {
		t.Errorf("task type = %q, want gpuburn", tsk.Type)
	}
	if tsk.Tool != tools["gpu_burn"] {
		t.Errorf("task tool = %q, want %q", tsk.Tool, tools["gpu_burn"])
	}
	assertStressCommand(t, tsk.Command, []string{tools["gpu_burn"]})
	if _, ok := tsk.Params["duration_sec"]; ok {
		t.Errorf("未指定时长时 params 不应含 duration_sec: %v", tsk.Params)
	}
	assertStressParam(t, tsk.Params, "doubles", "false")
	assertStressParam(t, tsk.Params, "tensor_cores", "false")
	assertStressParam(t, tsk.Params, "gpu_ids", "[]")
	assertStressParam(t, tsk.Params, "timeout_min", "0")
	for _, want := range []string{
		"任务 ID: " + tsk.ID,
		"日志路径: " + tsk.LogPath,
		"aisuan task logs " + tsk.ID + " -f",
		"aisuan task cancel " + tsk.ID,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("detach 输出缺少 %q:\n%s", want, out)
		}
	}
}

func TestGPUStressGPUBurnFlagForms(t *testing.T) {
	cases := []struct {
		name        string
		args        []string
		wantExtra   []string
		wantDurJSON string
	}{
		{"short_d", []string{"gpuburn", "-d", "--detach"}, []string{"-d"}, ""},
		{"short_tc", []string{"gpuburn", "-tc", "--detach"}, []string{"-tc"}, ""},
		{"short_d_tc_60", []string{"gpuburn", "-d", "-tc", "60", "--detach"}, []string{"-d", "-tc", "60"}, "60"},
		{"long_d_tc_60", []string{"gpuburn", "--d", "--tc", "60", "--detach"}, []string{"-d", "-tc", "60"}, "60"},
		{"short_d_60", []string{"gpuburn", "-d", "60", "--detach"}, []string{"-d", "60"}, "60"},
		{"short_tc_60", []string{"gpuburn", "-tc", "60", "--detach"}, []string{"-tc", "60"}, "60"},
		{"flags_after_seconds", []string{"gpuburn", "60", "-d", "--detach"}, []string{"-d", "60"}, "60"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt, cfg, tools := newStressRuntime(t, fakeNvidiaSmi([]string{"9.0"}, nil), "nvidia-smi", "gpu_burn")
			args := append([]string{"--config", cfg, "gpu", "stress"}, tc.args...)
			code, out := runWithRuntime(rt, args...)
			if code != contract.ExitOK {
				t.Fatalf("exit = %d, want 0; output=%s", code, out)
			}
			tsk := onlyStressTask(t, rt)
			want := append([]string{tools["gpu_burn"]}, tc.wantExtra...)
			assertStressCommand(t, tsk.Command, want)
			if tc.wantDurJSON == "" {
				if _, ok := tsk.Params["duration_sec"]; ok {
					t.Errorf("params 不应含 duration_sec: %v", tsk.Params)
				}
			} else {
				assertStressParam(t, tsk.Params, "duration_sec", tc.wantDurJSON)
			}
		})
	}
}

func TestGPUStressGPUBurnInvalidArgs(t *testing.T) {
	cases := []struct {
		name       string
		args       []string
		wantOutput string
	}{
		{"zero", []string{"gpuburn", "0", "--detach"}, "时长必须为正整数"},
		{"non_numeric", []string{"gpuburn", "abc", "--detach"}, "时长必须为正整数"},
		{"extra_args", []string{"gpuburn", "10", "20", "--detach"}, "最多接受 1 个时长参数"},
		{"negative", []string{"gpuburn", "-1", "--detach"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt, cfg, _ := newStressRuntime(t, fakeNvidiaSmi([]string{"9.0"}, nil), "nvidia-smi", "gpu_burn")
			args := append([]string{"--config", cfg, "gpu", "stress"}, tc.args...)
			code, out := runWithRuntime(rt, args...)
			if code != contract.ExitError {
				t.Fatalf("exit = %d, want 1; output=%s", code, out)
			}
			if tc.wantOutput != "" && !strings.Contains(out, tc.wantOutput) {
				t.Errorf("输出缺少 %q:\n%s", tc.wantOutput, out)
			}
			assertNoStressTask(t, rt)
		})
	}
}

func TestGPUStressGPUBurnArchPreflight(t *testing.T) {
	cases := []struct {
		name       string
		caps       []string
		wantCode   int
		wantOutput []string
	}{
		{"sm_80_unsupported", []string{"8.0"}, contract.ExitError, []string{"不支持的 GPU 架构", "sm_80", "H100", "RTX 5090", "B300"}},
		{"sm_121_unsupported", []string{"12.1"}, contract.ExitError, []string{"不支持的 GPU 架构", "sm_121", "H100", "RTX 5090", "B300"}},
		{"sm_120_supported", []string{"12.0"}, contract.ExitOK, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt, cfg, _ := newStressRuntime(t, fakeNvidiaSmi(tc.caps, nil), "nvidia-smi", "gpu_burn")
			code, out := runWithRuntime(rt, "--config", cfg, "gpu", "stress", "gpuburn", "--detach")
			if code != tc.wantCode {
				t.Fatalf("exit = %d, want %d; output=%s", code, tc.wantCode, out)
			}
			for _, want := range tc.wantOutput {
				if !strings.Contains(out, want) {
					t.Errorf("输出缺少 %q:\n%s", want, out)
				}
			}
			if tc.wantCode == contract.ExitOK {
				onlyStressTask(t, rt)
			} else {
				assertNoStressTask(t, rt)
			}
		})
	}
}

func TestGPUStressGPUBurnPreflightFailures(t *testing.T) {
	cases := []struct {
		name       string
		runFn      func(context.Context, []string) (string, int, error)
		wantOutput string
	}{
		{
			"nvidia_smi_error",
			func(ctx context.Context, command []string) (string, int, error) {
				return "", 1, errors.New("boom")
			},
			"查询 GPU 架构失败",
		},
		{
			"nvidia_smi_empty",
			fakeNvidiaSmi(nil, nil),
			"未返回任何 compute capability",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt, cfg, _ := newStressRuntime(t, tc.runFn, "nvidia-smi", "gpu_burn")
			code, out := runWithRuntime(rt, "--config", cfg, "gpu", "stress", "gpuburn", "--detach")
			if code != contract.ExitError {
				t.Fatalf("exit = %d, want 1; output=%s", code, out)
			}
			if !strings.Contains(out, tc.wantOutput) {
				t.Errorf("输出缺少 %q:\n%s", tc.wantOutput, out)
			}
			assertNoStressTask(t, rt)
		})
	}
}

func TestGPUStressGPUBurnGPUIdsAndTimeout(t *testing.T) {
	var commands [][]string
	runFn := func(ctx context.Context, command []string) (string, int, error) {
		commands = append(commands, append([]string(nil), command...))
		return "9.0\n", 0, nil
	}
	rt, cfg, tools := newStressRuntime(t, runFn, "nvidia-smi", "gpu_burn")
	code, out := runWithRuntime(rt, "--config", cfg, "gpu", "stress", "--gpu-ids", "0,1", "--timeout", "30", "gpuburn", "60", "--detach")
	if code != contract.ExitOK {
		t.Fatalf("exit = %d, want 0; output=%s", code, out)
	}
	tsk := onlyStressTask(t, rt)
	assertStressParam(t, tsk.Params, "gpu_ids", "[0,1]")
	assertStressParam(t, tsk.Params, "timeout_min", "30")
	assertStressParam(t, tsk.Params, "duration_sec", "60")
	assertStressCommand(t, tsk.Command, []string{tools["gpu_burn"], "60"})
	if slices.Contains(tsk.Command, "-i") {
		t.Errorf("gpuburn 命令不应包含 -i: %v", tsk.Command)
	}
	if len(commands) != 1 {
		t.Fatalf("nvidia-smi 调用次数 = %d, want 1", len(commands))
	}
	wantPreflight := []string{tools["nvidia-smi"], "-i", "0,1", "--query-gpu=compute_cap", "--format=csv,noheader"}
	assertStressCommand(t, commands[0], wantPreflight)
}

func TestGPUStressDCGM(t *testing.T) {
	t.Run("default_level_4", func(t *testing.T) {
		rt, cfg, tools := newStressRuntime(t, fakeNvidiaSmi([]string{"9.0"}, nil), "nvidia-smi", "dcgmi")
		code, out := runWithRuntime(rt, "--config", cfg, "gpu", "stress", "dcgm", "--detach")
		if code != contract.ExitOK {
			t.Fatalf("exit = %d, want 0; output=%s", code, out)
		}
		tsk := onlyStressTask(t, rt)
		if tsk.Type != "dcgm" {
			t.Errorf("task type = %q, want dcgm", tsk.Type)
		}
		if tsk.Tool != tools["dcgmi"] {
			t.Errorf("task tool = %q, want %q", tsk.Tool, tools["dcgmi"])
		}
		assertStressCommand(t, tsk.Command, []string{tools["dcgmi"], "diag", "-r", "4"})
		assertStressParam(t, tsk.Params, "level", "4")
		assertStressParam(t, tsk.Params, "gpu_ids", "[]")
		assertStressParam(t, tsk.Params, "timeout_min", "0")
		if slices.Contains(tsk.Command, "-j") {
			t.Errorf("dcgm 命令不应包含 -j: %v", tsk.Command)
		}
	})

	t.Run("level_1", func(t *testing.T) {
		rt, cfg, tools := newStressRuntime(t, fakeNvidiaSmi([]string{"9.0"}, nil), "nvidia-smi", "dcgmi")
		code, out := runWithRuntime(rt, "--config", cfg, "gpu", "stress", "dcgm", "1", "--detach")
		if code != contract.ExitOK {
			t.Fatalf("exit = %d, want 0; output=%s", code, out)
		}
		tsk := onlyStressTask(t, rt)
		assertStressCommand(t, tsk.Command, []string{tools["dcgmi"], "diag", "-r", "1"})
		assertStressParam(t, tsk.Params, "level", "1")
	})

	t.Run("gpu_ids", func(t *testing.T) {
		rt, cfg, tools := newStressRuntime(t, fakeNvidiaSmi([]string{"9.0"}, nil), "nvidia-smi", "dcgmi")
		code, out := runWithRuntime(rt, "--config", cfg, "gpu", "stress", "--gpu-ids", "0,1", "dcgm", "1", "--detach")
		if code != contract.ExitOK {
			t.Fatalf("exit = %d, want 0; output=%s", code, out)
		}
		tsk := onlyStressTask(t, rt)
		assertStressCommand(t, tsk.Command, []string{tools["dcgmi"], "diag", "-r", "1", "-i", "0,1"})
		assertStressParam(t, tsk.Params, "gpu_ids", "[0,1]")
	})

	for _, tc := range []struct {
		name string
		args []string
	}{
		{"level_0", []string{"dcgm", "0", "--detach"}},
		{"level_5", []string{"dcgm", "5", "--detach"}},
		{"level_x", []string{"dcgm", "x", "--detach"}},
		{"extra_args", []string{"dcgm", "1", "2", "--detach"}},
	} {
		t.Run("invalid_"+tc.name, func(t *testing.T) {
			rt, cfg, _ := newStressRuntime(t, fakeNvidiaSmi([]string{"9.0"}, nil), "nvidia-smi", "dcgmi")
			args := append([]string{"--config", cfg, "gpu", "stress"}, tc.args...)
			code, out := runWithRuntime(rt, args...)
			if code != contract.ExitError {
				t.Fatalf("exit = %d, want 1; output=%s", code, out)
			}
			if !strings.Contains(out, "诊断级别") {
				t.Errorf("输出缺少 %q:\n%s", "诊断级别", out)
			}
			assertNoStressTask(t, rt)
		})
	}
}

func TestGPUStressNVBandwidth(t *testing.T) {
	rt, cfg, tools := newStressRuntime(t, fakeNvidiaSmi([]string{"9.0"}, nil), "nvidia-smi", "nvbandwidth")
	code, out := runWithRuntime(rt, "--config", cfg, "gpu", "stress", "--timeout", "15", "nvbandwidth", "--detach")
	if code != contract.ExitOK {
		t.Fatalf("exit = %d, want 0; output=%s", code, out)
	}
	tsk := onlyStressTask(t, rt)
	if tsk.Type != "nvbandwidth" {
		t.Errorf("task type = %q, want nvbandwidth", tsk.Type)
	}
	if tsk.Tool != tools["nvbandwidth"] {
		t.Errorf("task tool = %q, want %q", tsk.Tool, tools["nvbandwidth"])
	}
	want := []string{
		tools["nvbandwidth"],
		"-p", "host_to_device_memcpy",
		"-p", "host_to_device_bidirectional_memcpy",
		"-p", "device_to_host_memcpy",
		"-p", "device_to_host_bidirectional_memcpy",
		"-p", "device_to_device_memcpy",
		"-p", "device_to_device_bidirectional_memcpy",
	}
	assertStressCommand(t, tsk.Command, want)
	for _, forbidden := range []string{"--format", "-t", "-b", "-i", "--force-le-variant"} {
		if slices.Contains(tsk.Command, forbidden) {
			t.Errorf("nvbandwidth 命令不应包含 %q: %v", forbidden, tsk.Command)
		}
	}
	assertStressParam(t, tsk.Params, "timeout_min", "15")
	assertStressParam(t, tsk.Params, "gpu_ids", "[]")
}

func TestGPUStressNCCL(t *testing.T) {
	t.Run("probe_gpu_count", func(t *testing.T) {
		rt, cfg, tools := newStressRuntime(t, fakeNvidiaSmi(nil, []string{"0", "1", "2"}), "nvidia-smi", "all_reduce_perf")
		code, out := runWithRuntime(rt, "--config", cfg, "gpu", "stress", "nccl-test", "--detach")
		if code != contract.ExitOK {
			t.Fatalf("exit = %d, want 0; output=%s", code, out)
		}
		tsk := onlyStressTask(t, rt)
		if tsk.Type != "nccl-test" {
			t.Errorf("task type = %q, want nccl-test", tsk.Type)
		}
		if tsk.Tool != tools["all_reduce_perf"] {
			t.Errorf("task tool = %q, want %q", tsk.Tool, tools["all_reduce_perf"])
		}
		assertStressCommand(t, tsk.Command, []string{tools["all_reduce_perf"], "-b", "256", "-e", "20G", "-f", "2", "-g", "3"})
	})

	t.Run("gpu_ids_skip_probe", func(t *testing.T) {
		calls := 0
		runFn := func(ctx context.Context, command []string) (string, int, error) {
			calls++
			return "", 1, errors.New("不应调用 nvidia-smi")
		}
		rt, cfg, tools := newStressRuntime(t, runFn, "nvidia-smi", "all_reduce_perf")
		code, out := runWithRuntime(rt, "--config", cfg, "gpu", "stress", "--gpu-ids", "0,1", "nccl-test", "--detach")
		if code != contract.ExitOK {
			t.Fatalf("exit = %d, want 0; output=%s", code, out)
		}
		if calls != 0 {
			t.Errorf("指定 --gpu-ids 时不应探测 nvidia-smi，实际调用 %d 次", calls)
		}
		tsk := onlyStressTask(t, rt)
		assertStressCommand(t, tsk.Command, []string{tools["all_reduce_perf"], "-b", "256", "-e", "20G", "-f", "2", "-g", "2"})
		assertStressParam(t, tsk.Params, "gpu_ids", "[0,1]")
	})

	t.Run("empty_probe_fails", func(t *testing.T) {
		rt, cfg, _ := newStressRuntime(t, fakeNvidiaSmi(nil, nil), "nvidia-smi", "all_reduce_perf")
		code, out := runWithRuntime(rt, "--config", cfg, "gpu", "stress", "nccl-test", "--detach")
		if code != contract.ExitError {
			t.Fatalf("exit = %d, want 1; output=%s", code, out)
		}
		if !strings.Contains(out, "探测可见 GPU 数失败") {
			t.Errorf("输出缺少探测失败说明:\n%s", out)
		}
		assertNoStressTask(t, rt)
	})
}

func fieldDiagRuntime(t *testing.T, caps []string) (*runtime, string, string) {
	t.Helper()
	dir := t.TempDir()
	smi := fakeExecutable(t, dir, "nvidia-smi")
	script := fakeExecutable(t, dir, "fieldiag.sh")
	fakeExecutable(t, dir, "partnerdiag")
	cfg := newStressConfig(t, map[string]string{"nvidia-smi": smi, "fieldiag": script})
	rt := testRuntime(t, withStressRun(fakeNvidiaSmi(caps, nil)))
	return rt, cfg, script
}

func TestGPUStressFieldDiag(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		caps := []string{"9.0", "9.0", "9.0", "9.0", "9.0", "9.0", "9.0", "9.0"}
		rt, cfg, script := fieldDiagRuntime(t, caps)
		code, out := runWithRuntime(rt, "--config", cfg, "gpu", "stress", "fieldiag", "--detach")
		if code != contract.ExitOK {
			t.Fatalf("exit = %d, want 0; output=%s", code, out)
		}
		tsk := onlyStressTask(t, rt)
		if tsk.Type != "fieldiag" {
			t.Errorf("task type = %q, want fieldiag", tsk.Type)
		}
		if tsk.Tool != script {
			t.Errorf("task tool = %q, want %q", tsk.Tool, script)
		}
		assertStressCommand(t, tsk.Command, []string{"./fieldiag.sh", "--level2", "--no_bmc"})
		if got, want := (stress.FieldDiag{}).WorkDir(tsk.Tool), filepath.Dir(script); got != want {
			t.Errorf("fieldiag 工作目录 = %q, want %q", got, want)
		}
		assertStressParam(t, tsk.Params, "gpu_ids", "[]")
		assertStressParam(t, tsk.Params, "timeout_min", "0")
		if _, ok := tsk.Params["level"]; ok {
			t.Errorf("fieldiag params 不应含 level: %v", tsk.Params)
		}
	})

	t.Run("missing_tool", func(t *testing.T) {
		dir := t.TempDir()
		smi := fakeExecutable(t, dir, "nvidia-smi")
		missing := filepath.Join(dir, "missing-fieldiag.sh")
		cfg := newStressConfig(t, map[string]string{"nvidia-smi": smi, "fieldiag": missing})
		rt := testRuntime(t, withStressRun(fakeNvidiaSmi([]string{"9.0"}, nil)))
		code, out := runWithRuntime(rt, "--config", cfg, "gpu", "stress", "fieldiag", "--detach")
		if code != contract.ExitError {
			t.Fatalf("exit = %d, want 1; output=%s", code, out)
		}
		for _, want := range []string{"fieldiag", "不可用"} {
			if !strings.Contains(out, want) {
				t.Errorf("输出缺少 %q:\n%s", want, out)
			}
		}
		assertNoStressTask(t, rt)
	})

	t.Run("gpu_ids_rejected", func(t *testing.T) {
		caps := []string{"9.0", "9.0", "9.0", "9.0", "9.0", "9.0", "9.0", "9.0"}
		rt, cfg, _ := fieldDiagRuntime(t, caps)
		code, out := runWithRuntime(rt, "--config", cfg, "gpu", "stress", "--gpu-ids", "0", "fieldiag", "--detach")
		if code != contract.ExitError {
			t.Fatalf("exit = %d, want 1; output=%s", code, out)
		}
		if !strings.Contains(out, "fieldiag 不支持 --gpu-ids") {
			t.Errorf("输出缺少 fieldiag 拒绝 --gpu-ids 的说明:\n%s", out)
		}
		assertNoStressTask(t, rt)
	})
}

func TestGPUStressInvalidGPUIds(t *testing.T) {
	rt, cfg, _ := newStressRuntime(t, fakeNvidiaSmi([]string{"9.0"}, nil), "nvidia-smi", "gpu_burn")
	code, out := runWithRuntime(rt, "--config", cfg, "gpu", "stress", "--gpu-ids", "0,x", "gpuburn", "60", "--detach")
	if code != contract.ExitError {
		t.Fatalf("exit = %d, want 1; output=%s", code, out)
	}
	if !strings.Contains(out, "非法 GPU ID") {
		t.Errorf("输出缺少非法 GPU ID 说明:\n%s", out)
	}
	assertNoStressTask(t, rt)
}

func TestGPUStressTimeoutNegative(t *testing.T) {
	rt, cfg, _ := newStressRuntime(t, fakeNvidiaSmi([]string{"9.0"}, nil), "nvidia-smi", "gpu_burn")
	code, out := runWithRuntime(rt, "--config", cfg, "gpu", "stress", "--timeout=-5", "gpuburn", "--detach")
	if code != contract.ExitError {
		t.Fatalf("exit = %d, want 1; output=%s", code, out)
	}
	if !strings.Contains(out, "超时时间") {
		t.Errorf("输出缺少超时时间校验说明:\n%s", out)
	}
	assertNoStressTask(t, rt)
}

func TestGPUStressConfigResolution(t *testing.T) {
	t.Run("override_tool_path", func(t *testing.T) {
		dir := t.TempDir()
		smi := fakeExecutable(t, dir, "nvidia-smi")
		burn := fakeExecutable(t, dir, "custom_gpu_burn")
		cfg := newStressConfig(t, map[string]string{"nvidia-smi": smi, "gpu_burn": burn})
		rt := testRuntime(t, withStressRun(fakeNvidiaSmi([]string{"9.0"}, nil)))
		code, out := runWithRuntime(rt, "--config", cfg, "gpu", "stress", "gpuburn", "--detach")
		if code != contract.ExitOK {
			t.Fatalf("exit = %d, want 0; output=%s", code, out)
		}
		tsk := onlyStressTask(t, rt)
		if tsk.Tool != burn {
			t.Errorf("task tool = %q, want %q", tsk.Tool, burn)
		}
		assertStressCommand(t, tsk.Command, []string{burn})
	})

	t.Run("explicit_missing_config", func(t *testing.T) {
		rt, _, _ := newStressRuntime(t, fakeNvidiaSmi([]string{"9.0"}, nil), "nvidia-smi", "gpu_burn")
		missing := filepath.Join(t.TempDir(), "missing.json")
		code, out := runWithRuntime(rt, "--config", missing, "gpu", "stress", "gpuburn", "--detach")
		if code != contract.ExitError {
			t.Fatalf("exit = %d, want 1; output=%s", code, out)
		}
		if !strings.Contains(out, "读取配置文件") {
			t.Errorf("输出缺少读取配置失败说明:\n%s", out)
		}
		assertNoStressTask(t, rt)
	})

	t.Run("invalid_config_json", func(t *testing.T) {
		rt, _, _ := newStressRuntime(t, fakeNvidiaSmi([]string{"9.0"}, nil), "nvidia-smi", "gpu_burn")
		bad := filepath.Join(t.TempDir(), "bad.json")
		if err := os.WriteFile(bad, []byte("{bad"), 0o644); err != nil {
			t.Fatalf("write bad config: %v", err)
		}
		code, out := runWithRuntime(rt, "--config", bad, "gpu", "stress", "gpuburn", "--detach")
		if code != contract.ExitError {
			t.Fatalf("exit = %d, want 1; output=%s", code, out)
		}
		if !strings.Contains(out, "解析配置文件") {
			t.Errorf("输出缺少解析配置失败说明:\n%s", out)
		}
		assertNoStressTask(t, rt)
	})
}

func TestGPUStressHelpMockAndNoSubcommand(t *testing.T) {
	t.Run("gpuburn_help", func(t *testing.T) {
		rt := testRuntime(t)
		code, out := runWithRuntime(rt, "gpu", "stress", "gpuburn", "--help")
		if code != contract.ExitOK {
			t.Fatalf("help exit = %d, want 0; output=%s", code, out)
		}
		for _, want := range []string{"sm_89", "sm_120", "H100", "RTX 5090", "B300"} {
			if !strings.Contains(out, want) {
				t.Errorf("gpuburn --help 输出缺少 %q:\n%s", want, out)
			}
		}
		assertNoStressTask(t, rt)
	})

	t.Run("stress_help", func(t *testing.T) {
		rt := testRuntime(t)
		code, out := runWithRuntime(rt, "gpu", "stress")
		if code != contract.ExitOK {
			t.Fatalf("stress exit = %d, want 0; output=%s", code, out)
		}
		for _, want := range []string{"gpuburn", "nvbandwidth", "dcgm", "nccl-test", "fieldiag"} {
			if !strings.Contains(out, want) {
				t.Errorf("gpu stress 帮助输出缺少 %q:\n%s", want, out)
			}
		}
		assertNoStressTask(t, rt)
	})

	t.Run("unknown_subcommand", func(t *testing.T) {
		rt := testRuntime(t)
		code, out := runWithRuntime(rt, "gpu", "stress", "unknown")
		if code != contract.ExitError {
			t.Fatalf("exit = %d, want 1; output=%s", code, out)
		}
		if !strings.Contains(out, "未知 stress 子命令") {
			t.Errorf("输出缺少未知子命令说明:\n%s", out)
		}
		assertNoStressTask(t, rt)
	})

	t.Run("mock_rejected", func(t *testing.T) {
		rt, cfg, _ := newStressRuntime(t, fakeNvidiaSmi([]string{"9.0"}, nil), "nvidia-smi", "gpu_burn")
		code, out := runWithRuntime(rt, "--config", cfg, "--mock", "gpu", "stress", "gpuburn", "--detach")
		if code != contract.ExitError {
			t.Fatalf("exit = %d, want 1; output=%s", code, out)
		}
		if !strings.Contains(out, "mock") {
			t.Errorf("输出缺少 mock 拒绝说明:\n%s", out)
		}
		assertNoStressTask(t, rt)
	})
}

func runWithTimeout(t *testing.T, rt *runtime, timeout time.Duration, args ...string) (int, string) {
	t.Helper()
	done := make(chan stressResult, 1)
	go func() {
		code, out := runWithRuntime(rt, args...)
		done <- stressResult{code: code, out: out}
	}()
	select {
	case res := <-done:
		return res.code, res.out
	case <-time.After(timeout):
		t.Fatalf("CLI 未在 %s 内返回（可能错误地跟随了任务）", timeout)
		return 0, ""
	}
}

func TestGPUStressJSON(t *testing.T) {
	t.Run("json_detach", func(t *testing.T) {
		rt, cfg, tools := newStressRuntime(t, fakeNvidiaSmi([]string{"9.0"}, nil), "nvidia-smi", "gpu_burn")
		code, out := runWithRuntime(rt, "--json", "--config", cfg, "gpu", "stress", "gpuburn", "60", "--detach")
		if code != contract.ExitOK {
			t.Fatalf("exit = %d, want 0; output=%s", code, out)
		}
		trimmed := strings.TrimSpace(out)
		if !strings.HasPrefix(trimmed, "{") {
			t.Fatalf("--json 输出必须是纯任务 JSON:\n%s", out)
		}
		var got task.Task
		if err := json.Unmarshal([]byte(trimmed), &got); err != nil {
			t.Fatalf("解析任务 JSON 失败: %v\n%s", err, out)
		}
		if got.Type != "gpuburn" {
			t.Errorf("json task type = %q, want gpuburn", got.Type)
		}
		if got.Status != contract.TaskRunning {
			t.Errorf("json task status = %q, want running", got.Status)
		}
		assertStressCommand(t, got.Command, []string{tools["gpu_burn"], "60"})
	})

	t.Run("json_without_detach_does_not_follow", func(t *testing.T) {
		rt, cfg, _ := newStressRuntime(t, fakeNvidiaSmi([]string{"9.0"}, nil), "nvidia-smi", "gpu_burn")
		code, out := runWithTimeout(t, rt, 2*time.Second, "--json", "--config", cfg, "gpu", "stress", "gpuburn", "60")
		if code != contract.ExitOK {
			t.Fatalf("exit = %d, want 0; output=%s", code, out)
		}
		trimmed := strings.TrimSpace(out)
		var got task.Task
		if err := json.Unmarshal([]byte(trimmed), &got); err != nil {
			t.Fatalf("解析任务 JSON 失败: %v\n%s", err, out)
		}
		if got.Status != contract.TaskRunning {
			t.Errorf("json task status = %q, want running", got.Status)
		}
	})
}

func runStressFollowCase(t *testing.T, status contract.TaskStatus, exitCode int, logLine string) (stressResult, string) {
	t.Helper()
	rt, cfg, _ := newStressRuntime(t, fakeNvidiaSmi([]string{"9.0"}, nil), "nvidia-smi", "gpu_burn")
	done := make(chan stressResult, 1)
	go func() {
		code, out := runWithRuntime(rt, "--config", cfg, "gpu", "stress", "gpuburn", "60")
		done <- stressResult{code: code, out: out}
	}()

	var tsk *task.Task
	deadline := time.Now().Add(3 * time.Second)
	for {
		tasks, err := rt.Store.List()
		if err == nil && len(tasks) == 1 {
			tsk = tasks[0]
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待任务启动超时")
		}
		time.Sleep(2 * time.Millisecond)
	}

	f, err := os.OpenFile(rt.Store.LogPath(tsk.ID), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("打开任务日志: %v", err)
	}
	if _, err := f.WriteString(logLine); err != nil {
		t.Fatalf("写入任务日志: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("关闭任务日志: %v", err)
	}
	if err := finishStoredTask(rt.Store, tsk.ID, status, exitCode); err != nil {
		t.Fatalf("结束任务: %v", err)
	}

	select {
	case res := <-done:
		return res, tsk.ID
	case <-time.After(3 * time.Second):
		t.Fatalf("默认跟随未在任务结束后退出")
		return stressResult{}, ""
	}
}

func TestGPUStressFollowCompleted(t *testing.T) {
	res, id := runStressFollowCase(t, contract.TaskCompleted, 0, "gpuburn: 100% pass\n")
	if res.code != contract.ExitOK {
		t.Fatalf("default follow exit = %d, want 0; output=%s", res.code, res.out)
	}
	for _, want := range []string{"gpuburn: 100% pass", id, "日志路径"} {
		if !strings.Contains(res.out, want) {
			t.Errorf("跟随输出缺少 %q:\n%s", want, res.out)
		}
	}
}

func TestGPUStressFollowFailed(t *testing.T) {
	res, _ := runStressFollowCase(t, contract.TaskFailed, 1, "gpuburn: failed\n")
	if res.code != contract.ExitError {
		t.Fatalf("default follow exit = %d, want 1; output=%s", res.code, res.out)
	}
	if !strings.Contains(res.out, "gpuburn: failed") {
		t.Errorf("跟随输出缺少日志内容:\n%s", res.out)
	}
}

// assertStressParamKeys 断言任务参数恰好包含给定键集合（无多余键）。
func assertStressParamKeys(t *testing.T, params task.Params, want ...string) {
	t.Helper()
	if len(params) != len(want) {
		t.Errorf("params 键数量 = %d, want %d: %v", len(params), len(want), params)
	}
	for _, k := range want {
		if _, ok := params[k]; !ok {
			t.Errorf("params 缺少键 %q: %v", k, params)
		}
	}
}

// TestGPUStressParamsKeys 断言各工具经共享 StartRequest 构造的任务参数键集合与空 gpu_ids 序列化。
func TestGPUStressParamsKeys(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		runFn    func(context.Context, []string) (string, int, error)
		tools    []string
		wantKeys []string
	}{
		{
			name:     "gpuburn",
			args:     []string{"gpuburn", "60", "--detach"},
			runFn:    fakeNvidiaSmi([]string{"9.0"}, nil),
			tools:    []string{"nvidia-smi", "gpu_burn"},
			wantKeys: []string{"gpu_ids", "timeout_min", "doubles", "tensor_cores", "duration_sec"},
		},
		{
			name:     "nvbandwidth",
			args:     []string{"nvbandwidth", "--detach"},
			runFn:    fakeNvidiaSmi([]string{"9.0"}, nil),
			tools:    []string{"nvidia-smi", "nvbandwidth"},
			wantKeys: []string{"gpu_ids", "timeout_min"},
		},
		{
			name:     "dcgm",
			args:     []string{"dcgm", "3", "--detach"},
			runFn:    fakeNvidiaSmi([]string{"9.0"}, nil),
			tools:    []string{"nvidia-smi", "dcgmi"},
			wantKeys: []string{"gpu_ids", "timeout_min", "level"},
		},
		{
			name:     "nccl_test",
			args:     []string{"nccl-test", "--detach"},
			runFn:    fakeNvidiaSmi(nil, []string{"0", "1", "2"}),
			tools:    []string{"nvidia-smi", "all_reduce_perf"},
			wantKeys: []string{"gpu_ids", "timeout_min"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt, cfg, _ := newStressRuntime(t, tc.runFn, tc.tools...)
			args := append([]string{"--config", cfg, "gpu", "stress"}, tc.args...)
			code, out := runWithRuntime(rt, args...)
			if code != contract.ExitOK {
				t.Fatalf("exit = %d, want 0; output=%s", code, out)
			}
			tsk := onlyStressTask(t, rt)
			assertStressParamKeys(t, tsk.Params, tc.wantKeys...)
			assertStressParam(t, tsk.Params, "gpu_ids", "[]")
		})
	}

	t.Run("fieldiag", func(t *testing.T) {
		caps := []string{"9.0", "9.0", "9.0", "9.0", "9.0", "9.0", "9.0", "9.0"}
		rt, cfg, _ := fieldDiagRuntime(t, caps)
		code, out := runWithRuntime(rt, "--config", cfg, "gpu", "stress", "fieldiag", "--detach")
		if code != contract.ExitOK {
			t.Fatalf("exit = %d, want 0; output=%s", code, out)
		}
		tsk := onlyStressTask(t, rt)
		assertStressParamKeys(t, tsk.Params, "gpu_ids", "timeout_min")
		assertStressParam(t, tsk.Params, "gpu_ids", "[]")
	})
}
