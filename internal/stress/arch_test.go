package stress

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestArchFromComputeCap(t *testing.T) {
	valid := []struct {
		in   string
		want string
	}{
		{"9.0", "sm_90"},
		{"10.3", "sm_103"},
		{"12.0", "sm_120"},
		{" 10.3 ", "sm_103"},
		{"8.0", "sm_80"},
		{"12.1", "sm_121"},
	}
	for _, c := range valid {
		got, err := ArchFromComputeCap(c.in)
		if err != nil {
			t.Errorf("ArchFromComputeCap(%q) error = %v, want nil", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("ArchFromComputeCap(%q) = %q, want %q", c.in, got, c.want)
		}
	}

	invalid := []string{"bad", "12", "", "9.", ".0", "9.0.1", "a.0", "9.b", "-1.0", "9.-1"}
	for _, in := range invalid {
		if got, err := ArchFromComputeCap(in); err == nil {
			t.Errorf("ArchFromComputeCap(%q) = %q, want error", in, got)
		}
	}
}

func TestGPUArchModelsTable(t *testing.T) {
	want := []ArchInfo{
		{Arch: "sm_89", Family: "Ada", Models: []string{"L4", "L40", "L40S", "RTX 4090", "RTX 6000 Ada"}},
		{Arch: "sm_90", Family: "Hopper", Models: []string{"H100", "H200", "H800", "GH200"}},
		{Arch: "sm_100", Family: "Blackwell", Models: []string{"B100", "B200", "GB200"}},
		{Arch: "sm_103", Family: "Blackwell Ultra", Models: []string{"B300", "GB300"}},
		{Arch: "sm_120", Family: "Blackwell", Models: []string{"RTX 5090", "RTX 5080", "RTX PRO 6000 Blackwell"}},
	}
	if !reflect.DeepEqual(GPUArchModels, want) {
		t.Fatalf("GPUArchModels = %#v, want %#v", GPUArchModels, want)
	}
}

func TestSupportedModelsText(t *testing.T) {
	text := SupportedModelsText()
	for _, needle := range []string{
		"sm_89", "Ada", "L4", "L40S", "RTX 6000 Ada",
		"sm_90", "Hopper", "H100", "H200", "H800", "GH200",
		"sm_100", "Blackwell", "B100", "B200", "GB200",
		"sm_103", "Blackwell Ultra", "B300", "GB300",
		"sm_120", "RTX 5090", "RTX 5080", "RTX PRO 6000 Blackwell",
		"sm_89 Ada（", "）；sm_90 Hopper（",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("SupportedModelsText() = %q, 缺少 %q", text, needle)
		}
	}
}

func TestCheckArchSupported(t *testing.T) {
	if err := CheckArchSupported([]string{"12.0"}); err != nil {
		t.Errorf("CheckArchSupported(12.0) error = %v, want nil", err)
	}
	if err := CheckArchSupported([]string{"9.0", "10.3"}); err != nil {
		t.Errorf("CheckArchSupported(9.0,10.3) error = %v, want nil", err)
	}

	err := CheckArchSupported([]string{"8.0"})
	if err == nil {
		t.Fatalf("CheckArchSupported(8.0) error = nil, want error")
	}
	for _, needle := range []string{"sm_80", "sm_89", "L4", "H200", "B300", "RTX 5090"} {
		if !strings.Contains(err.Error(), needle) {
			t.Errorf("8.0 error = %q, 缺少 %q", err.Error(), needle)
		}
	}

	err = CheckArchSupported([]string{"12.1"})
	if err == nil {
		t.Fatalf("CheckArchSupported(12.1) error = nil, want error")
	}
	if !strings.Contains(err.Error(), "sm_121") || !strings.Contains(err.Error(), "RTX 5090") {
		t.Errorf("12.1 error = %q, 应包含实际架构 sm_121 与支持表", err.Error())
	}

	err = CheckArchSupported([]string{"9.0", "8.0", "12.1"})
	if err == nil {
		t.Fatalf("CheckArchSupported(mixed) error = nil, want error")
	}
	if !strings.Contains(err.Error(), "sm_80") || !strings.Contains(err.Error(), "sm_121") {
		t.Errorf("mixed error = %q, 应列出所有不支持架构", err.Error())
	}

	if err := CheckArchSupported([]string{"bad"}); err == nil {
		t.Errorf("CheckArchSupported(bad) error = nil, want parse error")
	}
}

func TestQueryComputeCaps(t *testing.T) {
	exec := &scriptedExecutor{responses: []scriptedResponse{
		{stdout: "9.0\n10.3\n\n12.0\n", exitCode: 0},
	}}
	caps, err := QueryComputeCaps(context.Background(), exec, "/usr/bin/nvidia-smi", nil)
	if err != nil {
		t.Fatalf("QueryComputeCaps() error = %v", err)
	}
	if want := []string{"9.0", "10.3", "12.0"}; !reflect.DeepEqual(caps, want) {
		t.Errorf("QueryComputeCaps() = %#v, want %#v", caps, want)
	}
	wantCmd := []string{"/usr/bin/nvidia-smi", "--query-gpu=compute_cap", "--format=csv,noheader"}
	if len(exec.calls) != 1 || !reflect.DeepEqual(exec.calls[0].command, wantCmd) {
		t.Fatalf("命令 = %#v, want %#v", exec.calls, wantCmd)
	}
	if exec.calls[0].cwd != "" || exec.calls[0].env != nil {
		t.Errorf("cwd=%q env=%v, want \"\" and nil", exec.calls[0].cwd, exec.calls[0].env)
	}
}

func TestQueryComputeCapsWithGPUIdsAndTrim(t *testing.T) {
	exec := &scriptedExecutor{responses: []scriptedResponse{
		{stdout: " 9.0 \n10.3\n", exitCode: 0},
	}}
	caps, err := QueryComputeCaps(context.Background(), exec, "nvidia-smi", []int{0, 2})
	if err != nil {
		t.Fatalf("QueryComputeCaps() error = %v", err)
	}
	if want := []string{"9.0", "10.3"}; !reflect.DeepEqual(caps, want) {
		t.Errorf("QueryComputeCaps() = %#v, want %#v", caps, want)
	}
	wantCmd := []string{"nvidia-smi", "-i", "0,2", "--query-gpu=compute_cap", "--format=csv,noheader"}
	if len(exec.calls) != 1 || !reflect.DeepEqual(exec.calls[0].command, wantCmd) {
		t.Fatalf("命令 = %#v, want %#v", exec.calls, wantCmd)
	}
}

func TestQueryComputeCapsErrors(t *testing.T) {
	cases := []struct {
		name string
		resp scriptedResponse
	}{
		{"run error", scriptedResponse{exitCode: -1, err: errors.New("启动失败")}},
		{"nonzero exit", scriptedResponse{stdout: "NVIDIA-SMI has failed\n", exitCode: 9}},
		{"empty output", scriptedResponse{stdout: " \n\n", exitCode: 0}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			exec := &scriptedExecutor{responses: []scriptedResponse{c.resp}}
			caps, err := QueryComputeCaps(context.Background(), exec, "nvidia-smi", nil)
			if err == nil {
				t.Fatalf("QueryComputeCaps() = %v, error = nil, want error", caps)
			}
			if out := strings.TrimSpace(c.resp.stdout); c.resp.exitCode != 0 && out != "" && !strings.Contains(err.Error(), out) {
				t.Errorf("error %q 未包含 nvidia-smi 输出 %q", err.Error(), out)
			}
		})
	}
}
