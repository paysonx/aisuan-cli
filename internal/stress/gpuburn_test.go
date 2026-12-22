package stress

import (
	"bytes"
	"context"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"aisuan/internal/task"
)

func TestGPUBurnInterface(t *testing.T) {
	var adapter task.Adapter = GPUBurn{}
	if got := adapter.Type(); got != "gpuburn" {
		t.Errorf("Type() = %q, want %q", got, "gpuburn")
	}
	if got, want := adapter.Description(), "GPU 浮点/显存压力测试（gpu_burn）"; got != want {
		t.Errorf("Description() = %q, want %q", got, want)
	}
	if got, want := adapter.RequiredTools(), []string{"nvidia-smi", "gpu_burn"}; !reflect.DeepEqual(got, want) {
		t.Errorf("RequiredTools() = %#v, want %#v", got, want)
	}
}

func TestGPUBurnSupportedModelsText(t *testing.T) {
	text := SupportedModelsText()
	for _, needle := range []string{
		"sm_89", "sm_90", "sm_100", "sm_103", "sm_120",
		"L4", "L40S", "RTX 6000 Ada", "H100", "H200", "H800", "GH200",
		"B100", "B200", "GB200", "B300", "GB300", "RTX 5090", "RTX 5080",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("SupportedModelsText() = %q, 缺少 %q", text, needle)
		}
	}
}

func TestGPUBurnWorkDir(t *testing.T) {
	adapter := GPUBurn{}
	cases := []struct {
		toolPath string
		want     string
	}{
		{"/opt/aisuan/tools/gpu-burn/gpu_burn", "/opt/aisuan/tools/gpu-burn"},
		{"/srv/custom/gpu-burn/gpu_burn", "/srv/custom/gpu-burn"},
		{"/usr/local/bin/gpu_burn", "/usr/local/bin"},
	}
	for _, tc := range cases {
		if got := adapter.WorkDir(tc.toolPath); got != tc.want {
			t.Errorf("WorkDir(%q) = %q, want %q", tc.toolPath, got, tc.want)
		}
	}
}

func TestGPUBurnWorkDirFollowsConfigOverride(t *testing.T) {
	// 配置覆盖 tools.gpu_burn 后，Build 输出该路径，WorkDir 跟随其所在目录。
	const custom = "/data/custom/gpu-burn/gpu_burn"
	exec := &scriptedExecutor{responses: []scriptedResponse{{stdout: "9.0\n", exitCode: 0}}}
	in := task.BuildInput{
		Tools:    map[string]string{"nvidia-smi": "/usr/bin/nvidia-smi", "gpu_burn": custom},
		Params:   task.Params{},
		Executor: exec,
	}
	res, err := (GPUBurn{}).Build(context.Background(), in)
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if res.Tool != custom {
		t.Errorf("Build().Tool = %q, want %q", res.Tool, custom)
	}
	if got, want := (GPUBurn{}).WorkDir(res.Tool), "/data/custom/gpu-burn"; got != want {
		t.Errorf("WorkDir(Build().Tool) = %q, want %q", got, want)
	}
}

func TestGPUBurnEnv(t *testing.T) {
	adapter := GPUBurn{}

	withIDs := &task.Task{Params: task.Params{"gpu_ids": []int{0, 1}}}
	if got, want := adapter.Env(withIDs), []string{"CUDA_VISIBLE_DEVICES=0,1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Env(gpu_ids=[0,1]) = %#v, want %#v", got, want)
	}

	if got := adapter.Env(&task.Task{}); got != nil {
		t.Errorf("Env(no gpu_ids) = %#v, want nil", got)
	}
	if got := adapter.Env(nil); got != nil {
		t.Errorf("Env(nil) = %#v, want nil", got)
	}

	decoded := &task.Task{Params: task.Params{"gpu_ids": []any{float64(2), float64(0)}}}
	if got, want := adapter.Env(decoded), []string{"CUDA_VISIBLE_DEVICES=2,0"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Env(json gpu_ids) = %#v, want %#v", got, want)
	}
}

func TestGPUBurnValidate(t *testing.T) {
	adapter := GPUBurn{}

	valid := []task.Params{
		nil,
		{},
		{"duration_sec": 60},
		{"duration_sec": int64(60)},
		{"duration_sec": float64(60)},
		{"duration_sec": float64(1.0)},
		{"doubles": true},
		{"doubles": false},
		{"tensor_cores": true},
		{"tensor_cores": false},
		{"gpu_ids": []int{0, 1}},
		{"timeout_min": 5},
		{"duration_sec": 60, "doubles": true, "tensor_cores": false, "gpu_ids": []int{0}, "timeout_min": 1},
	}
	for i, params := range valid {
		if err := adapter.Validate(params); err != nil {
			t.Errorf("valid[%d] Validate(%#v) error = %v, want nil", i, params, err)
		}
	}

	invalid := []struct {
		name   string
		params task.Params
	}{
		{"zero int duration", task.Params{"duration_sec": 0}},
		{"negative int duration", task.Params{"duration_sec": -5}},
		{"zero int64 duration", task.Params{"duration_sec": int64(0)}},
		{"negative int64 duration", task.Params{"duration_sec": int64(-1)}},
		{"zero float duration", task.Params{"duration_sec": float64(0)}},
		{"negative float duration", task.Params{"duration_sec": float64(-1)}},
		{"fractional float duration", task.Params{"duration_sec": 1.5}},
		{"NaN duration", task.Params{"duration_sec": math.NaN()}},
		{"Inf duration", task.Params{"duration_sec": math.Inf(1)}},
		{"string duration", task.Params{"duration_sec": "60"}},
		{"bool duration", task.Params{"duration_sec": true}},
		{"nil duration", task.Params{"duration_sec": nil}},
		{"doubles string", task.Params{"doubles": "true"}},
		{"doubles int", task.Params{"doubles": 1}},
		{"doubles nil", task.Params{"doubles": nil}},
		{"tensor_cores string", task.Params{"tensor_cores": "false"}},
		{"tensor_cores int", task.Params{"tensor_cores": 0}},
		{"tensor_cores nil", task.Params{"tensor_cores": nil}},
		{"unknown key", task.Params{"unknown": 1}},
		{"unknown key with valid duration", task.Params{"duration_sec": 10, "extra": true}},
	}
	for _, tc := range invalid {
		if err := adapter.Validate(tc.params); err == nil {
			t.Errorf("%s: Validate(%#v) = nil, want error", tc.name, tc.params)
		}
	}
}

func TestGPUBurnBuildCommand(t *testing.T) {
	adapter := GPUBurn{}
	const (
		nvidiaSmi = "/usr/bin/nvidia-smi"
		gpuBurn   = "/opt/aisuan/tools/gpu-burn/gpu_burn"
	)
	baseQuery := []string{nvidiaSmi, "--query-gpu=compute_cap", "--format=csv,noheader"}

	cases := []struct {
		name      string
		params    task.Params
		gpuIDs    []int
		wantCmd   []string
		wantQuery []string
	}{
		{
			name:      "no_params",
			params:    task.Params{},
			wantCmd:   []string{gpuBurn},
			wantQuery: baseQuery,
		},
		{
			name:      "false_flags_not_appended",
			params:    task.Params{"doubles": false, "tensor_cores": false},
			wantCmd:   []string{gpuBurn},
			wantQuery: baseQuery,
		},
		{
			name:      "doubles",
			params:    task.Params{"doubles": true},
			wantCmd:   []string{gpuBurn, "-d"},
			wantQuery: baseQuery,
		},
		{
			name:      "tensor_cores",
			params:    task.Params{"tensor_cores": true},
			wantCmd:   []string{gpuBurn, "-tc"},
			wantQuery: baseQuery,
		},
		{
			name:      "doubles_and_tensor_cores",
			params:    task.Params{"doubles": true, "tensor_cores": true},
			wantCmd:   []string{gpuBurn, "-d", "-tc"},
			wantQuery: baseQuery,
		},
		{
			name:      "duration_int",
			params:    task.Params{"duration_sec": 60},
			wantCmd:   []string{gpuBurn, "60"},
			wantQuery: baseQuery,
		},
		{
			name:      "duration_int64",
			params:    task.Params{"duration_sec": int64(60)},
			wantCmd:   []string{gpuBurn, "60"},
			wantQuery: baseQuery,
		},
		{
			name:      "duration_float_whole",
			params:    task.Params{"duration_sec": float64(60)},
			wantCmd:   []string{gpuBurn, "60"},
			wantQuery: baseQuery,
		},
		{
			name:      "doubles_tensor_cores_and_duration_order",
			params:    task.Params{"duration_sec": 60, "doubles": true, "tensor_cores": true},
			wantCmd:   []string{gpuBurn, "-d", "-tc", "60"},
			wantQuery: baseQuery,
		},
		{
			name:      "tensor_cores_alone_with_duration",
			params:    task.Params{"duration_sec": 30, "tensor_cores": true},
			wantCmd:   []string{gpuBurn, "-tc", "30"},
			wantQuery: baseQuery,
		},
		{
			name:      "gpu_ids_passed_to_precheck",
			params:    task.Params{"gpu_ids": []int{0, 2}},
			gpuIDs:    []int{0, 2},
			wantCmd:   []string{gpuBurn},
			wantQuery: []string{nvidiaSmi, "-i", "0,2", "--query-gpu=compute_cap", "--format=csv,noheader"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			exec := &scriptedExecutor{responses: []scriptedResponse{{stdout: "9.0\n", exitCode: 0}}}
			in := task.BuildInput{
				Tools:    map[string]string{"nvidia-smi": nvidiaSmi, "gpu_burn": gpuBurn},
				Params:   tc.params,
				GPUIds:   tc.gpuIDs,
				Executor: exec,
			}
			res, err := adapter.Build(context.Background(), in)
			if err != nil {
				t.Fatalf("Build() error = %v", err)
			}
			if !reflect.DeepEqual(res.Command, tc.wantCmd) {
				t.Errorf("Command = %#v, want %#v", res.Command, tc.wantCmd)
			}
			if res.Tool != gpuBurn {
				t.Errorf("Tool = %q, want %q", res.Tool, gpuBurn)
			}
			if res.ToolVersion != "" {
				t.Errorf("ToolVersion = %q, want empty", res.ToolVersion)
			}
			if len(exec.calls) != 1 {
				t.Fatalf("Run 调用次数 = %d, want 1", len(exec.calls))
			}
			if !reflect.DeepEqual(exec.calls[0].command, tc.wantQuery) {
				t.Errorf("预检命令 = %#v, want %#v", exec.calls[0].command, tc.wantQuery)
			}
			if exec.calls[0].cwd != "" || exec.calls[0].env != nil {
				t.Errorf("预检 cwd=%q env=%v, want empty and nil", exec.calls[0].cwd, exec.calls[0].env)
			}
		})
	}
}

func TestGPUBurnBuildAcceptsSupportedComputeCaps(t *testing.T) {
	for _, output := range []string{"9.0\n", "10.3\n", "12.0\n", "9.0\n10.3\n12.0\n"} {
		exec := &scriptedExecutor{responses: []scriptedResponse{{stdout: output, exitCode: 0}}}
		_, err := (GPUBurn{}).Build(context.Background(), task.BuildInput{
			Tools:    map[string]string{"nvidia-smi": "/usr/bin/nvidia-smi", "gpu_burn": "/opt/aisuan/tools/gpu-burn/gpu_burn"},
			Params:   task.Params{},
			Executor: exec,
		})
		if err != nil {
			t.Errorf("compute_cap=%q: Build() error = %v, want nil", output, err)
		}
	}
}

func TestGPUBurnBuildPrecheckErrors(t *testing.T) {
	cases := []struct {
		name string
		resp scriptedResponse
		want []string
	}{
		{
			name: "sm_80_unsupported",
			resp: scriptedResponse{stdout: "8.0\n", exitCode: 0},
			want: []string{"sm_80", "sm_89", "L4", "H200", "B300", "RTX 5090"},
		},
		{
			name: "sm_121_unsupported",
			resp: scriptedResponse{stdout: "12.1\n", exitCode: 0},
			want: []string{"sm_121", "sm_120", "RTX 5090"},
		},
		{
			name: "mixed_supported_and_unsupported",
			resp: scriptedResponse{stdout: "9.0\n8.0\n", exitCode: 0},
			want: []string{"sm_80", "sm_90", "H100"},
		},
		{
			name: "query_run_error",
			resp: scriptedResponse{stdout: "", exitCode: -1, err: errors.New("boom")},
			want: []string{"boom", "sm_89", "sm_120"},
		},
		{
			name: "query_nonzero_exit",
			resp: scriptedResponse{stdout: "NVIDIA-SMI has failed\n", exitCode: 9},
			want: []string{"9", "NVIDIA-SMI has failed", "sm_89"},
		},
		{
			name: "query_empty_output",
			resp: scriptedResponse{stdout: " \n\n", exitCode: 0},
			want: []string{"compute capability", "sm_89", "H100"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			exec := &scriptedExecutor{responses: []scriptedResponse{tc.resp}}
			_, err := (GPUBurn{}).Build(context.Background(), task.BuildInput{
				Tools:    map[string]string{"nvidia-smi": "/usr/bin/nvidia-smi", "gpu_burn": "/opt/aisuan/tools/gpu-burn/gpu_burn"},
				Params:   task.Params{},
				Executor: exec,
			})
			if err == nil {
				t.Fatalf("Build() error = nil, want error")
			}
			for _, needle := range tc.want {
				if !strings.Contains(err.Error(), needle) {
					t.Errorf("error %q 缺少 %q", err.Error(), needle)
				}
			}
			if !strings.Contains(err.Error(), SupportedModelsText()) {
				t.Errorf("error %q 未包含完整 SupportedModelsText()", err.Error())
			}
		})
	}
}

func TestGPUBurnParseSummary(t *testing.T) {
	adapter := GPUBurn{}

	one := adapter.ParseSummary("Tested 1 GPUs:\nGPU 0: OK\n")
	wantOne := map[string]any{"ok_gpus": 1, "faulty_gpus": 0}
	if !reflect.DeepEqual(one, wantOne) {
		t.Errorf("ParseSummary(one) = %#v, want %#v", one, wantOne)
	}

	mixed := adapter.ParseSummary("Tested 4 GPUs:\nGPU 0: OK\nGPU 1: FAULTY\nGPU 2: OK\nGPU 3: FAULTY\n")
	wantMixed := map[string]any{"ok_gpus": 2, "faulty_gpus": 2}
	if !reflect.DeepEqual(mixed, wantMixed) {
		t.Errorf("ParseSummary(mixed) = %#v, want %#v", mixed, wantMixed)
	}

	allFaulty := adapter.ParseSummary("GPU 7: FAULTY\n")
	wantFaulty := map[string]any{"ok_gpus": 0, "faulty_gpus": 1}
	if !reflect.DeepEqual(allFaulty, wantFaulty) {
		t.Errorf("ParseSummary(faulty) = %#v, want %#v", allFaulty, wantFaulty)
	}

	withWhitespace := adapter.ParseSummary("  GPU 0: OK\r\nGPU 1:  OK \n")
	wantWhitespace := map[string]any{"ok_gpus": 2, "faulty_gpus": 0}
	if !reflect.DeepEqual(withWhitespace, wantWhitespace) {
		t.Errorf("ParseSummary(whitespace) = %#v, want %#v", withWhitespace, wantWhitespace)
	}

	for _, output := range []string{"", "no gpu lines\n", "GPU 0: OTHER\n", "GPU 0: OKAY\n"} {
		if got := adapter.ParseSummary(output); got != nil {
			t.Errorf("ParseSummary(%q) = %#v, want nil", output, got)
		}
	}
}

func TestGPUBurnPreRun(t *testing.T) {
	exec := &scriptedExecutor{responses: []scriptedResponse{
		{stdout: "Persistence mode is now enabled\n", exitCode: 0},
		{stdout: "Enabled\nEnabled\n", exitCode: 0},
	}}
	tk := &task.Task{Params: task.Params{"gpu_ids": []int{0, 1}}}
	var log bytes.Buffer

	if err := (GPUBurn{}).PreRun(context.Background(), exec, tk, &log); err != nil {
		t.Fatalf("PreRun() error = %v", err)
	}

	wantCalls := [][]string{
		{"nvidia-smi", "-i", "0,1", "-pm", "1"},
		{"nvidia-smi", "-i", "0,1", "--query-gpu=persistence_mode", "--format=csv,noheader"},
	}
	if len(exec.calls) != len(wantCalls) {
		t.Fatalf("Run 调用次数 = %d, want %d", len(exec.calls), len(wantCalls))
	}
	for i, want := range wantCalls {
		if !reflect.DeepEqual(exec.calls[i].command, want) {
			t.Errorf("调用 %d 命令 = %#v, want %#v", i, exec.calls[i].command, want)
		}
	}
	if !strings.Contains(log.String(), "$ nvidia-smi -i 0,1 -pm 1\n") {
		t.Errorf("日志未包含持久模式开启命令: %q", log.String())
	}
}

func TestGPUBurnPreRunFailure(t *testing.T) {
	exec := &scriptedExecutor{responses: []scriptedResponse{
		{stdout: "Enabled\n", exitCode: 0},
		{stdout: "Disabled\n", exitCode: 0},
	}}
	var log bytes.Buffer
	err := (GPUBurn{}).PreRun(context.Background(), exec, &task.Task{}, &log)
	if err == nil {
		t.Fatalf("PreRun() error = nil, want error for Disabled")
	}
	if !strings.Contains(err.Error(), "Disabled") {
		t.Errorf("error %q 未包含 Disabled", err.Error())
	}
}
