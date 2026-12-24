package cli

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"

	"aisuan/internal/contract"
)

func TestSelectedModulesMultiFlagFixedOrder(t *testing.T) {
	got, err := (&rootOpts{
		cpu: true, memory: true, disk: true, network: true, gpu: true,
		bmc: true, raid: true, oem: true, psu: true,
	}).selectedModules()
	if err != nil {
		t.Fatalf("多模块 selectedModules error = %v", err)
	}
	wantAll := []string{"cpu", "memory", "disk", "network", "gpu", "bmc", "raid", "oem", "psu"}
	if !reflect.DeepEqual(got, wantAll) {
		t.Errorf("多模块 selectedModules = %v, want %v", got, wantAll)
	}

	tests := []struct {
		name string
		opts rootOpts
		want []string
	}{
		{"bmc+psu", rootOpts{bmc: true, psu: true}, []string{"bmc", "psu"}},
		{"psu+bmc", rootOpts{psu: true, bmc: true}, []string{"bmc", "psu"}},
		{"psu+cpu+bmc", rootOpts{psu: true, cpu: true, bmc: true}, []string{"cpu", "bmc", "psu"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.opts.selectedModules()
			if err != nil {
				t.Fatalf("selectedModules error = %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("selectedModules = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSelectedModulesErrorsPreserved(t *testing.T) {
	if _, err := (&rootOpts{all: true, cpu: true}).selectedModules(); err == nil || !strings.Contains(err.Error(), "互斥") {
		t.Errorf("--all --cpu error = %v, want 互斥错误", err)
	}
	if _, err := (&rootOpts{}).selectedModules(); err == nil || !strings.Contains(err.Error(), "需指定一个查询模块") {
		t.Errorf("无 flag error = %v, want 需指定一个查询模块", err)
	}
	if got, err := (&rootOpts{all: true}).selectedModules(); err != nil || got != nil {
		t.Errorf("--all = %v, %v, want nil, nil", got, err)
	}
}

func reportModuleNames(t *testing.T, label, out string) []string {
	t.Helper()
	var report contract.Report
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("%s: stdout 不是合法 Report JSON: %v\n%s", label, err, out)
	}
	names := make([]string, 0, len(report.Modules))
	for name := range report.Modules {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func TestCollectMultiModuleMock(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want []string // 已排序，与报告 JSON 的模块键集合比较
	}{
		{
			name: "collect cpu+memory",
			args: []string{"collect", "--mock", "--json", "--cpu", "--memory", "--machine-id", "node-multi-cpu-mem"},
			want: []string{"cpu", "memory"},
		},
		{
			name: "collect bmc+psu (服务端仅重试异常模块命令形态)",
			args: []string{"collect", "--mock", "--bmc", "--psu", "--json", "--no-pager", "--machine-id", "node-multi-bmc-psu"},
			want: []string{"bmc", "psu"},
		},
		{
			name: "collect psu+bmc 顺序无关",
			args: []string{"collect", "--mock", "--psu", "--bmc", "--json", "--no-pager", "--machine-id", "node-multi-psu-bmc"},
			want: []string{"bmc", "psu"},
		},
		{
			name: "根命令 cpu+memory",
			args: []string{"--mock", "--json", "--cpu", "--memory", "--machine-id", "node-root-multi"},
			want: []string{"cpu", "memory"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rt := testRuntime(t)
			code, stdout, stderr := runStd(t, rt, tc.args...)
			if code != contract.ExitOK && code != contract.ExitPartial {
				t.Fatalf("exit = %d, want 0 或 2; stderr=%q\nstdout=%s", code, stderr, stdout)
			}
			if strings.Contains(stderr, "互斥") || strings.Contains(stderr, "只能指定一个") {
				t.Errorf("多模块不应报互斥错误: %q", stderr)
			}
			got := reportModuleNames(t, strings.Join(tc.args, " "), stdout)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("模块集合 = %v, want %v", got, tc.want)
			}
		})
	}
}
