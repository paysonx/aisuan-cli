package stress

import (
	"bytes"
	"context"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"

	"aisuan/internal/task"
)

func TestDCGMInterface(t *testing.T) {
	var adapter task.Adapter = DCGM{}
	if got := adapter.Type(); got != "dcgm" {
		t.Errorf("Type() = %q, want %q", got, "dcgm")
	}
	if got, want := adapter.Description(), "GPU 诊断（dcgmi diag）"; got != want {
		t.Errorf("Description() = %q, want %q", got, want)
	}
	if got, want := adapter.RequiredTools(), []string{"nvidia-smi", "dcgmi"}; !reflect.DeepEqual(got, want) {
		t.Errorf("RequiredTools() = %#v, want %#v", got, want)
	}
}

func TestDCGMWorkDir(t *testing.T) {
	adapter := DCGM{}
	for _, toolPath := range []string{"", "/usr/bin/dcgmi", "dcgmi"} {
		if got := adapter.WorkDir(toolPath); got != "" {
			t.Errorf("WorkDir(%q) = %q, want empty", toolPath, got)
		}
	}
}

func TestDCGMValidate(t *testing.T) {
	adapter := DCGM{}

	valid := []task.Params{
		{"level": 1},
		{"level": 2},
		{"level": 3},
		{"level": 4},
		{"level": int64(2)},
		{"level": float64(3)},
		{"level": 4, "gpu_ids": []int{0, 1}},
		{"level": 1, "gpu_ids": []int{0}, "timeout_min": 5},
	}
	for i, params := range valid {
		if err := adapter.Validate(params); err != nil {
			t.Errorf("valid[%d] Validate(%#v) error = %v, want nil", i, params, err)
		}
	}

	invalid := []struct {
		name   string
		params task.Params
		needle string
	}{
		{"nil params", nil, "level"},
		{"empty params", task.Params{}, "level"},
		{"missing level with gpu_ids", task.Params{"gpu_ids": []int{0}}, "level"},
		{"missing level with timeout", task.Params{"timeout_min": 5}, "level"},
		{"level zero", task.Params{"level": 0}, "level"},
		{"level five", task.Params{"level": 5}, "level"},
		{"level negative", task.Params{"level": -1}, "level"},
		{"level string", task.Params{"level": "4"}, "level"},
		{"level fractional", task.Params{"level": 1.5}, "level"},
		{"level float zero", task.Params{"level": float64(0)}, "level"},
		{"level float five", task.Params{"level": float64(5)}, "level"},
		{"level NaN", task.Params{"level": math.NaN()}, "level"},
		{"level Inf", task.Params{"level": math.Inf(1)}, "level"},
		{"level nil", task.Params{"level": nil}, "level"},
		{"level bool", task.Params{"level": true}, "level"},
		{"unknown key", task.Params{"level": 2, "extra": true}, "extra"},
		{"json key", task.Params{"level": 2, "-j": true}, "-j"},
	}
	for _, tc := range invalid {
		err := adapter.Validate(tc.params)
		if err == nil {
			t.Errorf("%s: Validate(%#v) = nil, want error", tc.name, tc.params)
			continue
		}
		if !strings.Contains(err.Error(), tc.needle) {
			t.Errorf("%s: error %q 未包含 %q", tc.name, err.Error(), tc.needle)
		}
	}
}

func TestDCGMBuildCommand(t *testing.T) {
	adapter := DCGM{}
	const (
		nvidiaSmi = "/usr/bin/nvidia-smi"
		dcgmi     = "/usr/bin/dcgmi"
		custom    = "/srv/custom/dcgmi"
	)

	cases := []struct {
		name    string
		tools   map[string]string
		params  task.Params
		gpuIDs  []int
		wantCmd []string
	}{
		{
			name:    "default_level_when_missing",
			tools:   map[string]string{"nvidia-smi": nvidiaSmi, "dcgmi": dcgmi},
			params:  task.Params{},
			wantCmd: []string{dcgmi, "diag", "-r", "4"},
		},
		{
			name:    "level_1",
			tools:   map[string]string{"nvidia-smi": nvidiaSmi, "dcgmi": dcgmi},
			params:  task.Params{"level": 1},
			wantCmd: []string{dcgmi, "diag", "-r", "1"},
		},
		{
			name:    "level_2",
			tools:   map[string]string{"nvidia-smi": nvidiaSmi, "dcgmi": dcgmi},
			params:  task.Params{"level": 2},
			wantCmd: []string{dcgmi, "diag", "-r", "2"},
		},
		{
			name:    "level_3",
			tools:   map[string]string{"nvidia-smi": nvidiaSmi, "dcgmi": dcgmi},
			params:  task.Params{"level": 3},
			wantCmd: []string{dcgmi, "diag", "-r", "3"},
		},
		{
			name:    "level_4",
			tools:   map[string]string{"nvidia-smi": nvidiaSmi, "dcgmi": dcgmi},
			params:  task.Params{"level": 4},
			wantCmd: []string{dcgmi, "diag", "-r", "4"},
		},
		{
			name:    "level_int64",
			tools:   map[string]string{"nvidia-smi": nvidiaSmi, "dcgmi": dcgmi},
			params:  task.Params{"level": int64(2)},
			wantCmd: []string{dcgmi, "diag", "-r", "2"},
		},
		{
			name:    "level_float64",
			tools:   map[string]string{"nvidia-smi": nvidiaSmi, "dcgmi": dcgmi},
			params:  task.Params{"level": float64(3)},
			wantCmd: []string{dcgmi, "diag", "-r", "3"},
		},
		{
			name:    "gpu_ids_appended",
			tools:   map[string]string{"nvidia-smi": nvidiaSmi, "dcgmi": dcgmi},
			params:  task.Params{"level": 3},
			gpuIDs:  []int{0, 1},
			wantCmd: []string{dcgmi, "diag", "-r", "3", "-i", "0,1"},
		},
		{
			name:    "default_level_with_gpu_ids",
			tools:   map[string]string{"nvidia-smi": nvidiaSmi, "dcgmi": dcgmi},
			params:  task.Params{},
			gpuIDs:  []int{2},
			wantCmd: []string{dcgmi, "diag", "-r", "4", "-i", "2"},
		},
		{
			name:    "custom_path_multiple_gpu_ids",
			tools:   map[string]string{"nvidia-smi": nvidiaSmi, "dcgmi": custom},
			params:  task.Params{"level": 2},
			gpuIDs:  []int{0, 1, 2},
			wantCmd: []string{custom, "diag", "-r", "2", "-i", "0,1,2"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			exec := &scriptedExecutor{}
			in := task.BuildInput{
				Tools:    tc.tools,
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
			if wantTool := tc.tools["dcgmi"]; res.Tool != wantTool {
				t.Errorf("Tool = %q, want %q", res.Tool, wantTool)
			}
			if res.ToolVersion != "" {
				t.Errorf("ToolVersion = %q, want empty", res.ToolVersion)
			}
			if len(exec.calls) != 0 {
				t.Errorf("Build() 不应调用执行器，实际调用 %d 次", len(exec.calls))
			}
			for _, arg := range res.Command {
				if arg == "-j" || arg == "--json" {
					t.Errorf("Command 包含禁止参数 %q: %#v", arg, res.Command)
				}
			}
		})
	}
}

func TestDCGMBuildInvalidLevel(t *testing.T) {
	invalid := []task.Params{
		{"level": 0},
		{"level": 5},
		{"level": "4"},
		{"level": 1.5},
		{"level": nil},
	}
	for _, params := range invalid {
		_, err := (DCGM{}).Build(context.Background(), task.BuildInput{
			Tools:    map[string]string{"nvidia-smi": "/usr/bin/nvidia-smi", "dcgmi": "/usr/bin/dcgmi"},
			Params:   params,
			Executor: &scriptedExecutor{},
		})
		if err == nil {
			t.Errorf("Build(%#v) error = nil, want error", params)
		}
	}
}

func TestDCGMEnv(t *testing.T) {
	adapter := DCGM{}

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

func TestDCGMPreRun(t *testing.T) {
	exec := &scriptedExecutor{responses: []scriptedResponse{
		{stdout: "Persistence mode is now enabled\n", exitCode: 0},
		{stdout: "Enabled\nEnabled\n", exitCode: 0},
	}}
	tk := &task.Task{Params: task.Params{"level": 1, "gpu_ids": []int{0, 1}}}
	var log bytes.Buffer

	if err := (DCGM{}).PreRun(context.Background(), exec, tk, &log); err != nil {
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

func TestDCGMPreRunFailure(t *testing.T) {
	exec := &scriptedExecutor{responses: []scriptedResponse{
		{stdout: "Enabled\n", exitCode: 0},
		{stdout: "Disabled\n", exitCode: 0},
	}}
	var log bytes.Buffer
	err := (DCGM{}).PreRun(context.Background(), exec, &task.Task{}, &log)
	if err == nil {
		t.Fatalf("PreRun() error = nil, want error for Disabled")
	}
	if !strings.Contains(err.Error(), "Disabled") {
		t.Errorf("error %q 未包含 Disabled", err.Error())
	}
}

func TestDCGMWrapStdout(t *testing.T) {
	var buf bytes.Buffer
	dst := &buf
	got := (DCGM{}).WrapStdout(dst)
	if got != dst {
		t.Fatalf("WrapStdout() 未原样返回 dst")
	}
	if _, err := got.Write([]byte("raw line 1\nraw line 2\n")); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if want := "raw line 1\nraw line 2\n"; buf.String() != want {
		t.Errorf("输出 = %q, want %q", buf.String(), want)
	}
}

func TestParseDCGMFixture(t *testing.T) {
	data, err := os.ReadFile("../../testdata/dcgmi-diag.txt")
	if err != nil {
		t.Fatalf("读取 fixture 失败: %v", err)
	}
	fixture := string(data)
	adapter := DCGM{}

	got := adapter.ParseSummary(fixture)
	want := map[string]any{"result": "pass"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseSummary(fixture) = %#v, want %#v", got, want)
	}

	// 把 fixture 中第一个 Pass 改为 Fail（表格单元格）。
	failedCell := strings.Replace(fixture, "Pass", "Fail", 1)
	if got := adapter.ParseSummary(failedCell); !reflect.DeepEqual(got, map[string]any{"result": "fail"}) {
		t.Errorf("ParseSummary(表格 Fail) = %#v, want result=fail", got)
	}

	// 把 GPU0: Pass 改为 GPU0: Fail。
	failedGPU := strings.Replace(fixture, "GPU0: Pass", "GPU0: Fail", 1)
	if got := adapter.ParseSummary(failedGPU); !reflect.DeepEqual(got, map[string]any{"result": "fail"}) {
		t.Errorf("ParseSummary(GPU0: Fail) = %#v, want result=fail", got)
	}
}

func TestParseDCGMFailTakesPrecedence(t *testing.T) {
	adapter := DCGM{}
	output := "| software | Pass |\n| hardware | Fail |\n"
	if got, want := adapter.ParseSummary(output), map[string]any{"result": "fail"}; !reflect.DeepEqual(got, want) {
		t.Errorf("ParseSummary(pass then fail) = %#v, want %#v", got, want)
	}

	variants := []string{
		"GPU0:Fail\n",
		"GPU0 : Fail\n",
		"| GPU1 | Fail |\n",
		"Result: Fail\n",
	}
	for _, output := range variants {
		if got, want := adapter.ParseSummary(output), map[string]any{"result": "fail"}; !reflect.DeepEqual(got, want) {
			t.Errorf("ParseSummary(%q) = %#v, want %#v", output, got, want)
		}
	}

	passVariants := []string{
		"GPU0: Pass\n",
		"| software | Pass |\n",
		"Result: Pass\n",
	}
	for _, output := range passVariants {
		if got, want := adapter.ParseSummary(output), map[string]any{"result": "pass"}; !reflect.DeepEqual(got, want) {
			t.Errorf("ParseSummary(%q) = %#v, want %#v", output, got, want)
		}
	}
}

func TestParseDCGMNoResult(t *testing.T) {
	adapter := DCGM{}
	inputs := []string{
		"",
		"   \n\n",
		"random garbage\nno diagnostic result\n",
		"| DCGM Version | 4.8.0 |\n| Driver Version Detected | 620.70.06 |\n",
		"Failures: none\nPassed all checks\n",
		"| Diagnostic | Pass/Fail |\n",
		"| Result | Passed |\n",
	}
	for _, input := range inputs {
		if got := adapter.ParseSummary(input); got != nil {
			t.Errorf("ParseSummary(%q) = %#v, want nil", input, got)
		}
	}
}
