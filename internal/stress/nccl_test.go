package stress

import (
	"bytes"
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"aisuan/internal/task"
)

func TestNCCLTestInterface(t *testing.T) {
	var adapter task.Adapter = NCCLTest{}
	if got := adapter.Type(); got != "nccl-test" {
		t.Errorf("Type() = %q, want %q", got, "nccl-test")
	}
	if got, want := adapter.Description(), "NCCL all_reduce 性能测试（all_reduce_perf）"; got != want {
		t.Errorf("Description() = %q, want %q", got, want)
	}
	if got, want := adapter.RequiredTools(), []string{"nvidia-smi", "all_reduce_perf"}; !reflect.DeepEqual(got, want) {
		t.Errorf("RequiredTools() = %#v, want %#v", got, want)
	}
}

func TestNCCLTestWorkDir(t *testing.T) {
	adapter := NCCLTest{}
	for _, toolPath := range []string{
		"",
		"/opt/aisuan/tools/nccl-tests/build/all_reduce_perf",
		"all_reduce_perf",
	} {
		if got := adapter.WorkDir(toolPath); got != "" {
			t.Errorf("WorkDir(%q) = %q, want empty", toolPath, got)
		}
	}
}

func TestNCCLTestValidate(t *testing.T) {
	adapter := NCCLTest{}

	valid := []task.Params{
		nil,
		{},
		{"gpu_ids": []int{0, 1}},
		{"timeout_min": 5},
		{"gpu_ids": []int{0}, "timeout_min": 1},
	}
	for i, params := range valid {
		if err := adapter.Validate(params); err != nil {
			t.Errorf("valid[%d] Validate(%#v) error = %v, want nil", i, params, err)
		}
	}

	invalid := []struct {
		name   string
		params task.Params
		key    string
	}{
		{"size key", task.Params{"size": "20G"}, "size"},
		{"begin key", task.Params{"begin": 256}, "begin"},
		{"unknown key", task.Params{"gpu_ids": []int{0}, "extra": true}, "extra"},
		{"short flag key", task.Params{"-b": 256}, "-b"},
	}
	for _, tc := range invalid {
		err := adapter.Validate(tc.params)
		if err == nil {
			t.Errorf("%s: Validate(%#v) = nil, want error", tc.name, tc.params)
			continue
		}
		if !strings.Contains(err.Error(), tc.key) {
			t.Errorf("%s: error %q 未包含参数名 %q", tc.name, err.Error(), tc.key)
		}
	}
}

func TestNCCLTestBuildProbeGPUCount(t *testing.T) {
	adapter := NCCLTest{}
	const (
		nvidiaSmi    = "/usr/bin/nvidia-smi"
		allReduce    = "/opt/aisuan/tools/nccl-tests/build/all_reduce_perf"
		wantProbe    = "--query-gpu=index"
		wantProbeFmt = "--format=csv,noheader"
	)

	cases := []struct {
		name      string
		probeOut  string
		wantCount string
	}{
		{"three_gpus", "0\n1\n2\n", "3"},
		{"blank_lines_ignored", "\n0\n\n1\n2\n \n", "3"},
		{"single_gpu", "0\n", "1"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			exec := &scriptedExecutor{responses: []scriptedResponse{{stdout: tc.probeOut, exitCode: 0}}}
			in := task.BuildInput{
				Tools:    map[string]string{"nvidia-smi": nvidiaSmi, "all_reduce_perf": allReduce},
				Params:   task.Params{},
				Executor: exec,
			}
			res, err := adapter.Build(context.Background(), in)
			if err != nil {
				t.Fatalf("Build() error = %v", err)
			}
			wantCmd := []string{allReduce, "-b", "256", "-e", "20G", "-f", "2", "-g", tc.wantCount}
			if !reflect.DeepEqual(res.Command, wantCmd) {
				t.Errorf("Command = %#v, want %#v", res.Command, wantCmd)
			}
			if res.Tool != allReduce {
				t.Errorf("Tool = %q, want %q", res.Tool, allReduce)
			}
			if res.ToolVersion != "" {
				t.Errorf("ToolVersion = %q, want empty", res.ToolVersion)
			}
			if len(exec.calls) != 1 {
				t.Fatalf("Run 调用次数 = %d, want 1", len(exec.calls))
			}
			wantProbeCmd := []string{nvidiaSmi, wantProbe, wantProbeFmt}
			if !reflect.DeepEqual(exec.calls[0].command, wantProbeCmd) {
				t.Errorf("探测命令 = %#v, want %#v", exec.calls[0].command, wantProbeCmd)
			}
			if exec.calls[0].cwd != "" {
				t.Errorf("探测 cwd = %q, want empty", exec.calls[0].cwd)
			}
			if exec.calls[0].env != nil {
				t.Errorf("探测 env = %#v, want nil", exec.calls[0].env)
			}
			for _, arg := range res.Command {
				for _, forbidden := range []string{"-n", "-w", "-c", "-d", "-o", "-a", "-t"} {
					if arg == forbidden {
						t.Errorf("Command 包含禁止参数 %q: %#v", forbidden, res.Command)
					}
				}
			}
		})
	}
}

func TestNCCLTestBuildWithGPUIds(t *testing.T) {
	adapter := NCCLTest{}
	const (
		nvidiaSmi = "/usr/bin/nvidia-smi"
		allReduce = "/opt/aisuan/tools/nccl-tests/build/all_reduce_perf"
		custom    = "/srv/custom/nccl-tests/all_reduce_perf"
	)

	cases := []struct {
		name      string
		toolPath  string
		gpuIDs    []int
		wantCount string
	}{
		{"two_gpu_ids", allReduce, []int{0, 1}, "2"},
		{"four_gpu_ids", allReduce, []int{0, 1, 2, 3}, "4"},
		{"one_gpu_id", allReduce, []int{2}, "1"},
		{"custom_path", custom, []int{0, 1}, "2"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			exec := &scriptedExecutor{}
			in := task.BuildInput{
				Tools:    map[string]string{"nvidia-smi": nvidiaSmi, "all_reduce_perf": tc.toolPath},
				Params:   task.Params{"gpu_ids": []any{float64(0), float64(1)}},
				GPUIds:   tc.gpuIDs,
				Executor: exec,
			}
			res, err := adapter.Build(context.Background(), in)
			if err != nil {
				t.Fatalf("Build() error = %v", err)
			}
			wantCmd := []string{tc.toolPath, "-b", "256", "-e", "20G", "-f", "2", "-g", tc.wantCount}
			if !reflect.DeepEqual(res.Command, wantCmd) {
				t.Errorf("Command = %#v, want %#v", res.Command, wantCmd)
			}
			if res.Tool != tc.toolPath {
				t.Errorf("Tool = %q, want %q", res.Tool, tc.toolPath)
			}
			if len(exec.calls) != 0 {
				t.Errorf("指定 gpu_ids 时不应探测 nvidia-smi，实际调用 %d 次: %#v", len(exec.calls), exec.calls)
			}
		})
	}
}

func TestNCCLTestBuildProbeErrors(t *testing.T) {
	const nvidiaSmi = "/usr/bin/nvidia-smi"
	cases := []struct {
		name string
		resp scriptedResponse
	}{
		{"executor error", scriptedResponse{stdout: "", exitCode: 0, err: errors.New("nvidia-smi 不可用")}},
		{"nonzero exit", scriptedResponse{stdout: "0\n1\n", exitCode: 1}},
		{"empty output", scriptedResponse{stdout: "", exitCode: 0}},
		{"whitespace only", scriptedResponse{stdout: " \n\n\t\n", exitCode: 0}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			exec := &scriptedExecutor{responses: []scriptedResponse{tc.resp}}
			in := task.BuildInput{
				Tools:    map[string]string{"nvidia-smi": nvidiaSmi, "all_reduce_perf": "/opt/aisuan/tools/nccl-tests/build/all_reduce_perf"},
				Params:   task.Params{},
				Executor: exec,
			}
			res, err := (NCCLTest{}).Build(context.Background(), in)
			if err == nil {
				t.Fatalf("Build() error = nil, want error for %s", tc.name)
			}
			if len(res.Command) != 0 {
				t.Errorf("Build() 失败时 Command = %#v, want empty", res.Command)
			}
			if len(exec.calls) != 1 {
				t.Fatalf("Run 调用次数 = %d, want 1", len(exec.calls))
			}
			wantProbeCmd := []string{nvidiaSmi, "--query-gpu=index", "--format=csv,noheader"}
			if !reflect.DeepEqual(exec.calls[0].command, wantProbeCmd) {
				t.Errorf("探测命令 = %#v, want %#v", exec.calls[0].command, wantProbeCmd)
			}
		})
	}
}

func TestNCCLTestEnv(t *testing.T) {
	adapter := NCCLTest{}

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

func TestNCCLTestPreRun(t *testing.T) {
	exec := &scriptedExecutor{responses: []scriptedResponse{
		{stdout: "Persistence mode is now enabled\n", exitCode: 0},
		{stdout: "Enabled\nEnabled\n", exitCode: 0},
	}}
	tk := &task.Task{Params: task.Params{"gpu_ids": []int{0, 1}}}
	var log bytes.Buffer

	if err := (NCCLTest{}).PreRun(context.Background(), exec, tk, &log); err != nil {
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

func TestNCCLTestPreRunFailure(t *testing.T) {
	exec := &scriptedExecutor{responses: []scriptedResponse{
		{stdout: "Enabled\n", exitCode: 0},
		{stdout: "Disabled\n", exitCode: 0},
	}}
	var log bytes.Buffer
	err := (NCCLTest{}).PreRun(context.Background(), exec, &task.Task{}, &log)
	if err == nil {
		t.Fatalf("PreRun() error = nil, want error for Disabled")
	}
	if !strings.Contains(err.Error(), "Disabled") {
		t.Errorf("error %q 未包含 Disabled", err.Error())
	}
}

func TestNCCLTestWrapStdout(t *testing.T) {
	var buf bytes.Buffer
	dst := &buf
	got := (NCCLTest{}).WrapStdout(dst)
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

func TestParseNCCLFixture(t *testing.T) {
	data, err := os.ReadFile("../../testdata/all-reduce-perf.txt")
	if err != nil {
		t.Fatalf("读取 fixture 失败: %v", err)
	}
	got := (NCCLTest{}).ParseSummary(string(data))
	want := map[string]any{
		"out_of_bounds_ok":  true,
		"avg_bus_bandwidth": 0.0,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseSummary(fixture) = %#v, want %#v", got, want)
	}
}

func TestParseNCCLSummary(t *testing.T) {
	adapter := NCCLTest{}

	nonzero := "# Out of bounds values : 0 OK\n# Avg bus bandwidth    : 123.45 \n"
	want := map[string]any{"out_of_bounds_ok": true, "avg_bus_bandwidth": 123.45}
	if got := adapter.ParseSummary(nonzero); !reflect.DeepEqual(got, want) {
		t.Errorf("ParseSummary(nonzero) = %#v, want %#v", got, want)
	}

	whitespace := "Out  of  bounds  values:\t0   OK\nAvg   bus   bandwidth:\t12.5\n"
	want = map[string]any{"out_of_bounds_ok": true, "avg_bus_bandwidth": 12.5}
	if got := adapter.ParseSummary(whitespace); !reflect.DeepEqual(got, want) {
		t.Errorf("ParseSummary(whitespace) = %#v, want %#v", got, want)
	}

	onlyBounds := "# Out of bounds values : 0 OK\n"
	if got, want := adapter.ParseSummary(onlyBounds), map[string]any{"out_of_bounds_ok": true}; !reflect.DeepEqual(got, want) {
		t.Errorf("ParseSummary(only bounds) = %#v, want %#v", got, want)
	}

	onlyAvg := "# Avg bus bandwidth : 56.78\n"
	if got, want := adapter.ParseSummary(onlyAvg), map[string]any{"avg_bus_bandwidth": 56.78}; !reflect.DeepEqual(got, want) {
		t.Errorf("ParseSummary(only avg) = %#v, want %#v", got, want)
	}

	noMatch := []string{
		"",
		"   \n\n",
		"random garbage\n",
		"# Out of bounds values : 1 FAIL\n# Avg bus bandwidth : N/A\n",
		"# Out of bounds values : 0 OKAY\n",
	}
	for _, input := range noMatch {
		if got := adapter.ParseSummary(input); got != nil {
			t.Errorf("ParseSummary(%q) = %#v, want nil", input, got)
		}
	}
}
