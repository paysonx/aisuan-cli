package stress

import (
	"bytes"
	"context"
	"os"
	"reflect"
	"strings"
	"testing"

	"aisuan/internal/task"
)

func TestNVBandwidthInterface(t *testing.T) {
	var adapter task.Adapter = NVBandwidth{}
	if got := adapter.Type(); got != "nvbandwidth" {
		t.Errorf("Type() = %q, want %q", got, "nvbandwidth")
	}
	if got, want := adapter.Description(), "GPU 带宽测试（nvbandwidth，H2D/D2H/D2D）"; got != want {
		t.Errorf("Description() = %q, want %q", got, want)
	}
	if got, want := adapter.RequiredTools(), []string{"nvidia-smi", "nvbandwidth"}; !reflect.DeepEqual(got, want) {
		t.Errorf("RequiredTools() = %#v, want %#v", got, want)
	}
}

func TestNVBandwidthValidate(t *testing.T) {
	adapter := NVBandwidth{}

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
		{"unknown key", task.Params{"duration_sec": 60}, "duration_sec"},
		{"format key", task.Params{"format": "json"}, "format"},
		{"testcase flag", task.Params{"-t": "host_to_device_memcpy_ce"}, "-t"},
		{"unknown key with valid params", task.Params{"gpu_ids": []int{0}, "timeout_min": 2, "extra": true}, "extra"},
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

func TestNVBandwidthBuildCommand(t *testing.T) {
	adapter := NVBandwidth{}
	const (
		nvidiaSmi = "/usr/bin/nvidia-smi"
		tool      = "/opt/aisuan/tools/nvbandwidth/nvbandwidth"
		custom    = "/srv/custom/nvbandwidth/nvbandwidth"
	)
	prefixes := []string{
		"-p", "host_to_device_memcpy",
		"-p", "host_to_device_bidirectional_memcpy",
		"-p", "device_to_host_memcpy",
		"-p", "device_to_host_bidirectional_memcpy",
		"-p", "device_to_device_memcpy",
		"-p", "device_to_device_bidirectional_memcpy",
	}

	cases := []struct {
		name    string
		tools   map[string]string
		params  task.Params
		toolArg string
	}{
		{
			name:    "default_path_with_gpu_ids",
			tools:   map[string]string{"nvidia-smi": nvidiaSmi, "nvbandwidth": tool},
			params:  task.Params{"gpu_ids": []int{0, 1}, "timeout_min": 5},
			toolArg: tool,
		},
		{
			name:    "custom_path_no_params",
			tools:   map[string]string{"nvidia-smi": nvidiaSmi, "nvbandwidth": custom},
			params:  task.Params{},
			toolArg: custom,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			exec := &scriptedExecutor{}
			in := task.BuildInput{
				Tools:    tc.tools,
				Params:   tc.params,
				GPUIds:   []int{0, 1},
				Executor: exec,
			}
			res, err := adapter.Build(context.Background(), in)
			if err != nil {
				t.Fatalf("Build() error = %v", err)
			}
			wantCmd := append([]string{tc.toolArg}, prefixes...)
			if !reflect.DeepEqual(res.Command, wantCmd) {
				t.Errorf("Command = %#v, want %#v", res.Command, wantCmd)
			}
			if res.Tool != tc.toolArg {
				t.Errorf("Tool = %q, want %q", res.Tool, tc.toolArg)
			}
			if res.ToolVersion != "" {
				t.Errorf("ToolVersion = %q, want empty", res.ToolVersion)
			}
			if len(exec.calls) != 0 {
				t.Errorf("Build() 不应调用执行器，实际调用 %d 次", len(exec.calls))
			}
			for _, arg := range res.Command {
				for _, forbidden := range []string{"--format", "-F", "-t", "-b", "-i", "--force-le-variant"} {
					if arg == forbidden {
						t.Errorf("Command 包含禁止参数 %q: %#v", forbidden, res.Command)
					}
				}
			}
		})
	}
}

func TestNVBandwidthWorkDir(t *testing.T) {
	adapter := NVBandwidth{}
	for _, toolPath := range []string{
		"/opt/aisuan/tools/nvbandwidth/nvbandwidth",
		"/srv/custom/nvbandwidth",
		"nvbandwidth",
	} {
		if got := adapter.WorkDir(toolPath); got != "" {
			t.Errorf("WorkDir(%q) = %q, want empty", toolPath, got)
		}
	}
}

func TestNVBandwidthEnv(t *testing.T) {
	adapter := NVBandwidth{}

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

func TestNVBandwidthPreRun(t *testing.T) {
	exec := &scriptedExecutor{responses: []scriptedResponse{
		{stdout: "Persistence mode is now enabled\n", exitCode: 0},
		{stdout: "Enabled\nEnabled\n", exitCode: 0},
	}}
	tk := &task.Task{Params: task.Params{"gpu_ids": []int{0, 1}}}
	var log bytes.Buffer

	if err := (NVBandwidth{}).PreRun(context.Background(), exec, tk, &log); err != nil {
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

func TestNVBandwidthPreRunFailure(t *testing.T) {
	exec := &scriptedExecutor{responses: []scriptedResponse{
		{stdout: "Enabled\n", exitCode: 0},
		{stdout: "Disabled\n", exitCode: 0},
	}}
	var log bytes.Buffer
	err := (NVBandwidth{}).PreRun(context.Background(), exec, &task.Task{}, &log)
	if err == nil {
		t.Fatalf("PreRun() error = nil, want error for Disabled")
	}
	if !strings.Contains(err.Error(), "Disabled") {
		t.Errorf("error %q 未包含 Disabled", err.Error())
	}
}

func TestNVBandwidthWrapStdout(t *testing.T) {
	var buf bytes.Buffer
	dst := &buf
	got := (NVBandwidth{}).WrapStdout(dst)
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

func TestParseNVBandwidthFixture(t *testing.T) {
	data, err := os.ReadFile("../../testdata/nvbandwidth-text.txt")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	summary := (NVBandwidth{}).ParseSummary(string(data))
	if summary == nil {
		t.Fatalf("ParseSummary(fixture) = nil, want summary")
	}

	h2d, ok := summary["h2d"].(map[string]map[string]any)
	if !ok {
		t.Fatalf("summary[h2d] 类型 = %T, want map[string]map[string]any", summary["h2d"])
	}
	wantH2DCE := map[string]any{"status": "ok", "min": 25.5, "avg": 26.0, "max": 26.5, "min_gpu": 0}
	if got := h2d["host_to_device_memcpy_ce"]; !reflect.DeepEqual(got, wantH2DCE) {
		t.Errorf("h2d host_to_device_memcpy_ce = %#v, want %#v", got, wantH2DCE)
	}
	wantH2DSM := map[string]any{"status": "ok", "min": 20.0, "avg": 21.0, "max": 22.0, "min_gpu": 1}
	if got := h2d["host_to_device_memcpy_sm"]; !reflect.DeepEqual(got, wantH2DSM) {
		t.Errorf("h2d host_to_device_memcpy_sm = %#v, want %#v", got, wantH2DSM)
	}
	wantH2DTMA := map[string]any{"status": "ok", "min": 18.5, "avg": 19.0, "max": 19.5, "min_gpu": 0}
	if got := h2d["host_to_device_memcpy_tma"]; !reflect.DeepEqual(got, wantH2DTMA) {
		t.Errorf("h2d host_to_device_memcpy_tma = %#v, want %#v", got, wantH2DTMA)
	}
	// CE/SM/TMA 必须分别存在，不合并。
	for _, key := range []string{"host_to_device_memcpy_ce", "host_to_device_memcpy_sm", "host_to_device_memcpy_tma"} {
		if _, ok := h2d[key]; !ok {
			t.Errorf("h2d 缺少独立 key %q: %#v", key, h2d)
		}
	}
	wantH2DBidir := map[string]any{"status": "no_data"}
	if got := h2d["host_to_device_bidirectional_memcpy_ce"]; !reflect.DeepEqual(got, wantH2DBidir) {
		t.Errorf("h2d host_to_device_bidirectional_memcpy_ce = %#v, want %#v", got, wantH2DBidir)
	}
	if len(h2d) != 4 {
		t.Errorf("len(h2d) = %d, want 4: %#v", len(h2d), h2d)
	}

	d2h, ok := summary["d2h"].(map[string]map[string]any)
	if !ok {
		t.Fatalf("summary[d2h] 类型 = %T, want map[string]map[string]any", summary["d2h"])
	}
	wantD2HCE := map[string]any{"status": "ok", "min": 24.25, "avg": 25.0, "max": 25.75, "min_gpu": 1}
	if got := d2h["device_to_host_memcpy_ce"]; !reflect.DeepEqual(got, wantD2HCE) {
		t.Errorf("d2h device_to_host_memcpy_ce = %#v, want %#v", got, wantD2HCE)
	}
	if len(d2h) != 1 {
		t.Errorf("len(d2h) = %d, want 1: %#v", len(d2h), d2h)
	}

	d2d, ok := summary["d2d"].(map[string]map[string]any)
	if !ok {
		t.Fatalf("summary[d2d] 类型 = %T, want map[string]map[string]any", summary["d2d"])
	}
	wantD2DRead := map[string]any{
		"status":   "ok",
		"min":      240.5,
		"avg":      245.375,
		"max":      250.25,
		"min_pair": []int{0, 1},
	}
	if got := d2d["device_to_device_memcpy_read_ce"]; !reflect.DeepEqual(got, wantD2DRead) {
		t.Errorf("d2d device_to_device_memcpy_read_ce = %#v, want %#v", got, wantD2DRead)
	}
	wantD2DWaived := map[string]any{"status": "waived"}
	if got := d2d["device_to_device_memcpy_write_ce"]; !reflect.DeepEqual(got, wantD2DWaived) {
		t.Errorf("d2d device_to_device_memcpy_write_ce = %#v, want %#v", got, wantD2DWaived)
	}
	if len(d2d) != 2 {
		t.Errorf("len(d2d) = %d, want 2: %#v", len(d2d), d2d)
	}
}

func TestParseNVBandwidthEmptyAndGarbage(t *testing.T) {
	adapter := NVBandwidth{}
	inputs := []string{
		"",
		"   \n\n",
		"random garbage\nno testcase here\n",
		"Running all_to_host_memcpy_ce.\nmemcpy CE GPU(row) -> GPU(column) bandwidth (GB/s)\n 0 1\n 0 0.00 10.00\n 1 10.00 0.00\n",
		"Waived all_to_host_memcpy_ce: unsupported\n",
	}
	for _, input := range inputs {
		if got := adapter.ParseSummary(input); got != nil {
			t.Errorf("ParseSummary(%q) = %#v, want nil", input, got)
		}
	}
}

func TestParseNVBandwidthWaivedAndNoData(t *testing.T) {
	adapter := NVBandwidth{}

	waivedOnly := "Waived device_to_device_memcpy_read_sm: requires at least 2 GPUs\n"
	got := adapter.ParseSummary(waivedOnly)
	want := map[string]any{
		"d2d": map[string]map[string]any{
			"device_to_device_memcpy_read_sm": {"status": "waived"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseSummary(waived) = %#v, want %#v", got, want)
	}

	noData := "Running host_to_device_memcpy_ce.\n\nRunning device_to_host_memcpy_sm.\nError: failed\n"
	got = adapter.ParseSummary(noData)
	want = map[string]any{
		"h2d": map[string]map[string]any{
			"host_to_device_memcpy_ce": {"status": "no_data"},
		},
		"d2h": map[string]map[string]any{
			"device_to_host_memcpy_sm": {"status": "no_data"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseSummary(no data) = %#v, want %#v", got, want)
	}
}

func TestParseNVBandwidthRobustMatrix(t *testing.T) {
	adapter := NVBandwidth{}

	// 非连续行列号、无效单元格跳过（bad）、多余单元格忽略、对角线排除。
	input := `Running device_to_device_memcpy_read_sm.
memcpy SM GPU(row) -> GPU(column) bandwidth (GB/s)
          1         3         5
 1      0.00    120.00       bad     999.00
 3    130.00      0.00    140.00
`
	got := adapter.ParseSummary(input)
	want := map[string]any{
		"d2d": map[string]map[string]any{
			"device_to_device_memcpy_read_sm": {
				"status":   "ok",
				"min":      120.0,
				"avg":      130.0,
				"max":      140.0,
				"min_pair": []int{1, 3},
			},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseSummary(robust) = %#v, want %#v", got, want)
	}

	allSkipped := `Running device_to_device_memcpy_read_ce.
memcpy CE GPU(row) -> GPU(column) bandwidth (GB/s)
          0         1
 0      0.00       N/A
 1         -      0.00
`
	got = adapter.ParseSummary(allSkipped)
	wantSkipped := map[string]any{
		"d2d": map[string]map[string]any{
			"device_to_device_memcpy_read_ce": {"status": "no_data"},
		},
	}
	if !reflect.DeepEqual(got, wantSkipped) {
		t.Errorf("ParseSummary(all skipped) = %#v, want %#v", got, wantSkipped)
	}

	// 行数/列数不匹配时按列头位置对应，缺失单元格忽略。
	sparse := `Running host_to_device_memcpy_ce.
memcpy CE CPU(row) -> GPU(column) bandwidth (GB/s)
          2         4         6
 0     10.00     20.00
`
	got = adapter.ParseSummary(sparse)
	wantSparse := map[string]any{
		"h2d": map[string]map[string]any{
			"host_to_device_memcpy_ce": {
				"status":  "ok",
				"min":     10.0,
				"avg":     15.0,
				"max":     20.0,
				"min_gpu": 2,
			},
		},
	}
	if !reflect.DeepEqual(got, wantSparse) {
		t.Errorf("ParseSummary(sparse) = %#v, want %#v", got, wantSparse)
	}
}
