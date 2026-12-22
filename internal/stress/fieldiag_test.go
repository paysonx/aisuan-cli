package stress

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"aisuan/internal/task"
)

func TestFieldDiagInterface(t *testing.T) {
	var adapter task.Adapter = FieldDiag{}
	if got := adapter.Type(); got != "fieldiag" {
		t.Errorf("Type() = %q, want %q", got, "fieldiag")
	}
	if got, want := adapter.Description(), "Hopper HGX 8-GPU 现场诊断（fieldiag）"; got != want {
		t.Errorf("Description() = %q, want %q", got, want)
	}
	if got, want := adapter.RequiredTools(), []string{"nvidia-smi", "fieldiag"}; !reflect.DeepEqual(got, want) {
		t.Errorf("RequiredTools() = %#v, want %#v", got, want)
	}
}

func TestFieldDiagWorkDir(t *testing.T) {
	adapter := FieldDiag{}
	cases := []struct {
		toolPath string
		want     string
	}{
		{"/opt/aisuan/tools/fieldiag/629-24287-XXXX-FLD-40946/fieldiag.sh", "/opt/aisuan/tools/fieldiag/629-24287-XXXX-FLD-40946"},
		{"/srv/custom/fieldiag.sh", "/srv/custom"},
		{"fieldiag.sh", "."},
	}
	for _, tc := range cases {
		if got := adapter.WorkDir(tc.toolPath); got != tc.want {
			t.Errorf("WorkDir(%q) = %q, want %q", tc.toolPath, got, tc.want)
		}
	}
}

func TestFieldDiagValidate(t *testing.T) {
	adapter := FieldDiag{}

	valid := []task.Params{
		nil,
		{},
		{"timeout_min": 5},
		{"gpu_ids": []int{}},
		{"gpu_ids": []any{}},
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
		{"gpu_ids ints", task.Params{"gpu_ids": []int{0}}, "fieldiag 不支持 --gpu-ids"},
		{"gpu_ids multiple", task.Params{"gpu_ids": []int{0, 1}}, "fieldiag 不支持 --gpu-ids"},
		{"gpu_ids json", task.Params{"gpu_ids": []any{float64(3)}}, "fieldiag 不支持 --gpu-ids"},
		{"gpu_ids with timeout", task.Params{"gpu_ids": []int{0}, "timeout_min": 5}, "fieldiag 不支持 --gpu-ids"},
		{"unknown key level", task.Params{"level": 2}, "level"},
		{"unknown key extra", task.Params{"timeout_min": 1, "extra": true}, "extra"},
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

func TestFieldDiagEnv(t *testing.T) {
	adapter := FieldDiag{}
	for _, tk := range []*task.Task{nil, {}, {Params: task.Params{"gpu_ids": []int{0, 1}}}} {
		if got := adapter.Env(tk); got != nil {
			t.Errorf("Env(%#v) = %#v, want nil", tk, got)
		}
	}
}

func TestFieldDiagWrapStdout(t *testing.T) {
	var buf bytes.Buffer
	dst := &buf
	got := (FieldDiag{}).WrapStdout(dst)
	if got != dst {
		t.Fatalf("WrapStdout() 未原样返回 dst")
	}
	if _, err := got.Write([]byte("raw fieldiag output\nPASS\n")); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if want := "raw fieldiag output\nPASS\n"; buf.String() != want {
		t.Errorf("输出 = %q, want %q", buf.String(), want)
	}
}

func TestFieldDiagPreRun(t *testing.T) {
	exec := &scriptedExecutor{responses: []scriptedResponse{
		{stdout: "Persistence mode is now enabled\n", exitCode: 0},
		{stdout: "Enabled\nEnabled\nEnabled\nEnabled\nEnabled\nEnabled\nEnabled\nEnabled\n", exitCode: 0},
	}}
	var log bytes.Buffer

	if err := (FieldDiag{}).PreRun(context.Background(), exec, &task.Task{}, &log); err != nil {
		t.Fatalf("PreRun() error = %v", err)
	}

	wantCalls := [][]string{
		{"nvidia-smi", "-pm", "1"},
		{"nvidia-smi", "--query-gpu=persistence_mode", "--format=csv,noheader"},
	}
	if len(exec.calls) != len(wantCalls) {
		t.Fatalf("Run 调用次数 = %d, want %d", len(exec.calls), len(wantCalls))
	}
	for i, want := range wantCalls {
		if !reflect.DeepEqual(exec.calls[i].command, want) {
			t.Errorf("调用 %d 命令 = %#v, want %#v", i, exec.calls[i].command, want)
		}
	}
	if !strings.Contains(log.String(), "$ nvidia-smi -pm 1\n") {
		t.Errorf("日志未包含持久模式开启命令: %q", log.String())
	}
}

func TestFieldDiagPreRunFailure(t *testing.T) {
	exec := &scriptedExecutor{responses: []scriptedResponse{
		{stdout: "Enabled\n", exitCode: 0},
		{stdout: "Disabled\n", exitCode: 0},
	}}
	var log bytes.Buffer
	err := (FieldDiag{}).PreRun(context.Background(), exec, &task.Task{}, &log)
	if err == nil {
		t.Fatalf("PreRun() error = nil, want error for Disabled")
	}
	if !strings.Contains(err.Error(), "Disabled") {
		t.Errorf("error %q 未包含 Disabled", err.Error())
	}
}

func makeFieldDiagPackage(t *testing.T, dir string, fieldiagPerm, partnerPerm os.FileMode) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", dir, err)
	}
	script := []byte("#!/bin/sh\nexit 0\n")
	fieldiag := filepath.Join(dir, "fieldiag.sh")
	if err := os.WriteFile(fieldiag, script, 0o644); err != nil {
		t.Fatalf("WriteFile(fieldiag.sh) error = %v", err)
	}
	if fieldiagPerm != 0 {
		if err := os.Chmod(fieldiag, fieldiagPerm); err != nil {
			t.Fatalf("Chmod(fieldiag.sh) error = %v", err)
		}
	}
	partner := filepath.Join(dir, "partnerdiag")
	if err := os.WriteFile(partner, script, 0o644); err != nil {
		t.Fatalf("WriteFile(partnerdiag) error = %v", err)
	}
	if partnerPerm != 0 {
		if err := os.Chmod(partner, partnerPerm); err != nil {
			t.Fatalf("Chmod(partnerdiag) error = %v", err)
		}
	}
	return fieldiag
}

func TestFieldDiagBuildPreflight(t *testing.T) {
	dir := t.TempDir()
	tool := makeFieldDiagPackage(t, dir, 0o755, 0o755)
	nvidiaSmi := filepath.Join(dir, "fake-nvidia-smi")
	exec := &scriptedExecutor{responses: []scriptedResponse{
		{stdout: strings.Repeat("9.0\n", 8), exitCode: 0},
	}}
	in := task.BuildInput{
		Tools:    map[string]string{"fieldiag": tool, "nvidia-smi": nvidiaSmi},
		Params:   task.Params{},
		Executor: exec,
	}

	adapter := FieldDiag{}
	res, err := adapter.Build(context.Background(), in)
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	wantCmd := []string{"./fieldiag.sh", "--level2", "--no_bmc"}
	if !reflect.DeepEqual(res.Command, wantCmd) {
		t.Errorf("Command = %#v, want %#v", res.Command, wantCmd)
	}
	if res.Tool != tool {
		t.Errorf("Tool = %q, want %q", res.Tool, tool)
	}
	if res.ToolVersion != "" {
		t.Errorf("ToolVersion = %q, want empty", res.ToolVersion)
	}
	if got := adapter.WorkDir(res.Tool); got != dir {
		t.Errorf("WorkDir(Tool) = %q, want %q", got, dir)
	}

	if len(exec.calls) != 1 {
		t.Fatalf("Run 调用次数 = %d, want 1", len(exec.calls))
	}
	wantProbe := []string{nvidiaSmi, "--query-gpu=compute_cap", "--format=csv,noheader"}
	if !reflect.DeepEqual(exec.calls[0].command, wantProbe) {
		t.Errorf("探测命令 = %#v, want %#v（不得带 -i）", exec.calls[0].command, wantProbe)
	}
	if exec.calls[0].cwd != "" {
		t.Errorf("探测 cwd = %q, want empty", exec.calls[0].cwd)
	}
	if exec.calls[0].env != nil {
		t.Errorf("探测 env = %#v, want nil", exec.calls[0].env)
	}
}

func TestFieldDiagBuildExecutablePrecheck(t *testing.T) {
	cases := []struct {
		name         string
		fieldiagPerm os.FileMode
		partnerPerm  os.FileMode
		removePart   bool
		missingTool  bool
		needle       string
	}{
		{"fieldiag_not_executable", 0o644, 0o755, false, false, "fieldiag.sh"},
		{"partnerdiag_not_executable", 0o755, 0o644, false, false, "partnerdiag"},
		{"partnerdiag_missing", 0o755, 0o755, true, false, "partnerdiag"},
		{"fieldiag_missing", 0o755, 0o755, false, true, "fieldiag.sh"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			tool := makeFieldDiagPackage(t, dir, tc.fieldiagPerm, tc.partnerPerm)
			if tc.removePart {
				if err := os.Remove(filepath.Join(dir, "partnerdiag")); err != nil {
					t.Fatalf("Remove(partnerdiag) error = %v", err)
				}
			}
			if tc.missingTool {
				if err := os.Remove(tool); err != nil {
					t.Fatalf("Remove(fieldiag.sh) error = %v", err)
				}
			}
			exec := &scriptedExecutor{responses: []scriptedResponse{{stdout: strings.Repeat("9.0\n", 8), exitCode: 0}}}
			in := task.BuildInput{
				Tools:    map[string]string{"fieldiag": tool, "nvidia-smi": "/usr/bin/nvidia-smi"},
				Params:   task.Params{},
				Executor: exec,
			}
			res, err := (FieldDiag{}).Build(context.Background(), in)
			if err == nil {
				t.Fatalf("Build() error = nil, want error")
			}
			if !strings.Contains(err.Error(), tc.needle) {
				t.Errorf("error %q 未包含 %q", err.Error(), tc.needle)
			}
			if !strings.Contains(err.Error(), "chmod +x fieldiag.sh partnerdiag") {
				t.Errorf("error %q 未包含 chmod 提示", err.Error())
			}
			if len(res.Command) != 0 {
				t.Errorf("Build() 失败时 Command = %#v, want empty", res.Command)
			}
			if len(exec.calls) != 0 {
				t.Errorf("文件预检失败时不应调用执行器，实际调用 %d 次", len(exec.calls))
			}
		})
	}
}

func TestFieldDiagBuildPlatformPrecheckErrors(t *testing.T) {
	dir := t.TempDir()
	tool := makeFieldDiagPackage(t, dir, 0o755, 0o755)
	const nvidiaSmi = "/usr/bin/nvidia-smi"
	const platformNeedle = "仅支持 Hopper HGX 8-GPU（sm_90×8）"

	mixed := strings.Repeat("9.0\n", 7) + "8.0\n"
	cases := []struct {
		name    string
		resp    scriptedResponse
		needles []string
	}{
		{
			name:    "executor_error",
			resp:    scriptedResponse{exitCode: -1, err: errors.New("nvidia-smi 不可用")},
			needles: []string{"nvidia-smi"},
		},
		{
			name:    "nonzero_exit",
			resp:    scriptedResponse{stdout: "NVIDIA-SMI has failed\n", exitCode: 9},
			needles: []string{"nvidia-smi"},
		},
		{
			name:    "empty_output",
			resp:    scriptedResponse{stdout: "", exitCode: 0},
			needles: []string{"nvidia-smi"},
		},
		{
			name:    "whitespace_only",
			resp:    scriptedResponse{stdout: " \n\n\t\n", exitCode: 0},
			needles: []string{"nvidia-smi"},
		},
		{
			name:    "seven_gpus",
			resp:    scriptedResponse{stdout: strings.Repeat("9.0\n", 7), exitCode: 0},
			needles: []string{platformNeedle, "当前检测到 7 个 GPU"},
		},
		{
			name:    "nine_gpus",
			resp:    scriptedResponse{stdout: strings.Repeat("9.0\n", 9), exitCode: 0},
			needles: []string{platformNeedle, "当前检测到 9 个 GPU"},
		},
		{
			name:    "eight_gpus_mixed_sm_80",
			resp:    scriptedResponse{stdout: mixed, exitCode: 0},
			needles: []string{platformNeedle, "当前检测到 8 个 GPU", "sm_80"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			exec := &scriptedExecutor{responses: []scriptedResponse{tc.resp}}
			in := task.BuildInput{
				Tools:    map[string]string{"fieldiag": tool, "nvidia-smi": nvidiaSmi},
				Params:   task.Params{},
				Executor: exec,
			}
			res, err := (FieldDiag{}).Build(context.Background(), in)
			if err == nil {
				t.Fatalf("Build() error = nil, want error")
			}
			for _, needle := range tc.needles {
				if !strings.Contains(err.Error(), needle) {
					t.Errorf("error %q 未包含 %q", err.Error(), needle)
				}
			}
			if len(res.Command) != 0 {
				t.Errorf("Build() 失败时 Command = %#v, want empty", res.Command)
			}
			if len(exec.calls) != 1 {
				t.Fatalf("Run 调用次数 = %d, want 1", len(exec.calls))
			}
			wantProbe := []string{nvidiaSmi, "--query-gpu=compute_cap", "--format=csv,noheader"}
			if !reflect.DeepEqual(exec.calls[0].command, wantProbe) {
				t.Errorf("探测命令 = %#v, want %#v", exec.calls[0].command, wantProbe)
			}
		})
	}
}

func TestFieldDiagBuildConfigOverride(t *testing.T) {
	customDir := filepath.Join(t.TempDir(), "custom-fieldiag-pkg")
	customTool := makeFieldDiagPackage(t, customDir, 0o755, 0o755)
	customSmi := filepath.Join(customDir, "custom-nvidia-smi")
	exec := &scriptedExecutor{responses: []scriptedResponse{
		{stdout: strings.Repeat("9.0\n", 8), exitCode: 0},
	}}
	in := task.BuildInput{
		Tools:    map[string]string{"fieldiag": customTool, "nvidia-smi": customSmi},
		Params:   task.Params{"timeout_min": 30},
		Executor: exec,
	}
	adapter := FieldDiag{}
	res, err := adapter.Build(context.Background(), in)
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if res.Tool != customTool {
		t.Errorf("Tool = %q, want %q", res.Tool, customTool)
	}
	if got := adapter.WorkDir(res.Tool); got != customDir {
		t.Errorf("WorkDir(Tool) = %q, want %q", got, customDir)
	}
	if len(exec.calls) != 1 {
		t.Fatalf("Run 调用次数 = %d, want 1", len(exec.calls))
	}
	wantProbe := []string{customSmi, "--query-gpu=compute_cap", "--format=csv,noheader"}
	if !reflect.DeepEqual(exec.calls[0].command, wantProbe) {
		t.Errorf("探测命令 = %#v, want %#v", exec.calls[0].command, wantProbe)
	}
	wantCmd := []string{"./fieldiag.sh", "--level2", "--no_bmc"}
	if !reflect.DeepEqual(res.Command, wantCmd) {
		t.Errorf("Command = %#v, want %#v", res.Command, wantCmd)
	}
}

func TestFieldDiagParseSummary(t *testing.T) {
	adapter := FieldDiag{}
	cases := []struct {
		name   string
		output string
		want   string
	}{
		{"pass_line", "PASS\n", "PASS"},
		{"fail_line", "FAIL\n", "FAIL"},
		{"retest_line", "RETEST\n", "RETEST"},
		{"result_prefix", "Result: PASS\n", "PASS"},
		{"table_last_result", "| GPU0 | PASS |\n| Result | FAIL |\n", "FAIL"},
		{"multiple_tokens_last", "PASS FAIL\n", "FAIL"},
		{"pass_then_retest", "PASS\nRETEST\n", "RETEST"},
		{"embedded_separator", "GPU0:PASS GPU1:FAIL\n", "FAIL"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := adapter.ParseSummary(tc.output)
			want := map[string]any{"result": tc.want}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("ParseSummary(%q) = %#v, want %#v", tc.output, got, want)
			}
		})
	}

	noMatch := []string{
		"",
		"   \n\n",
		"random garbage\nno diagnostic result\n",
		"Pass\nFail\nRetest\n",
		"PASSED\n",
		"FAILURE\n",
		"BYPASS\n",
		"RETESTED\n",
		"| GPU0 | Pass |\n",
	}
	for _, output := range noMatch {
		if got := adapter.ParseSummary(output); got != nil {
			t.Errorf("ParseSummary(%q) = %#v, want nil", output, got)
		}
	}
}
