package stress

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func makeToolFile(t *testing.T, dir, name string, mode os.FileMode) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatalf("写入测试工具 %s 失败: %v", p, err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatalf("chmod %s 失败: %v", p, err)
	}
	return p
}

// fakeToolFS 将逻辑工具路径映射到临时目录中的真实文件，并记录 Stat 调用。
type fakeToolFS struct {
	files map[string]string
	calls []string
}

func (f *fakeToolFS) stat(p string) (os.FileInfo, error) {
	f.calls = append(f.calls, p)
	if real, ok := f.files[p]; ok {
		return os.Stat(real)
	}
	return nil, &os.PathError{Op: "stat", Path: p, Err: os.ErrNotExist}
}

type fakeLookPath struct {
	paths map[string]string
	calls []string
}

func (f *fakeLookPath) look(name string) (string, error) {
	f.calls = append(f.calls, name)
	if p, ok := f.paths[name]; ok {
		return p, nil
	}
	return "", exec.ErrNotFound
}

func TestDefaultToolPaths(t *testing.T) {
	want := map[string]string{
		"gpu_burn":        "/opt/aisuan/tools/gpu-burn/gpu_burn",
		"nvbandwidth":     "/opt/aisuan/tools/nvbandwidth/nvbandwidth",
		"dcgmi":           "/usr/bin/dcgmi",
		"all_reduce_perf": "/opt/aisuan/tools/nccl-tests/build/all_reduce_perf",
		"fieldiag":        "/opt/aisuan/tools/fieldiag/629-24287-XXXX-FLD-40946/fieldiag.sh",
	}
	got := DefaultToolPaths()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DefaultToolPaths() = %#v, want %#v", got, want)
	}
	if _, ok := got["nvidia-smi"]; ok {
		t.Errorf("DefaultToolPaths() 不应包含 nvidia-smi")
	}
	// 每次调用返回独立 map，避免调用方修改影响后续结果。
	got["gpu_burn"] = "/mutated"
	if again := DefaultToolPaths(); again["gpu_burn"] != want["gpu_burn"] {
		t.Errorf("DefaultToolPaths() 被调用方修改污染: %q", again["gpu_burn"])
	}
}

func TestNewToolResolverDefaults(t *testing.T) {
	r := NewToolResolver(Config{})
	if r.Stat == nil {
		t.Errorf("NewToolResolver().Stat = nil, want os.Stat")
	}
	if r.LookPath == nil {
		t.Errorf("NewToolResolver().LookPath = nil, want exec.LookPath")
	}
}

func TestResolverConfigTakesPrecedence(t *testing.T) {
	dir := t.TempDir()
	cfgTool := makeToolFile(t, dir, "custom-gpu-burn", 0o755)
	defaultBacking := makeToolFile(t, dir, "default-gpu-burn", 0o755)
	fs := &fakeToolFS{files: map[string]string{
		cfgTool:                        cfgTool,
		DefaultToolPaths()["gpu_burn"]: defaultBacking,
	}}
	lp := &fakeLookPath{paths: map[string]string{"gpu_burn": "/usr/local/bin/gpu_burn"}}

	r := ToolResolver{
		Config:   Config{Tools: map[string]string{"gpu_burn": cfgTool}},
		Stat:     fs.stat,
		LookPath: lp.look,
	}
	got, err := r.Resolve([]string{"gpu_burn"})
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if got["gpu_burn"] != cfgTool {
		t.Errorf("Resolve()[gpu_burn] = %q, want %q", got["gpu_burn"], cfgTool)
	}
	if len(lp.calls) != 0 {
		t.Errorf("LookPath called %v, want no fallback", lp.calls)
	}
}

func TestResolverUsesDefaultPathWhenExecutable(t *testing.T) {
	dir := t.TempDir()
	backing := makeToolFile(t, dir, "default-gpu-burn", 0o755)
	defaultPath := DefaultToolPaths()["gpu_burn"]
	fs := &fakeToolFS{files: map[string]string{defaultPath: backing}}
	lp := &fakeLookPath{paths: map[string]string{"gpu_burn": "/usr/local/bin/gpu_burn"}}

	r := ToolResolver{Stat: fs.stat, LookPath: lp.look}
	got, err := r.Resolve([]string{"gpu_burn"})
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if got["gpu_burn"] != defaultPath {
		t.Errorf("Resolve()[gpu_burn] = %q, want default %q", got["gpu_burn"], defaultPath)
	}
	if len(lp.calls) != 0 {
		t.Errorf("LookPath called %v, want default path to win", lp.calls)
	}
}

func TestResolverSkipsNonExecutableDefaultPath(t *testing.T) {
	dir := t.TempDir()
	backing := makeToolFile(t, dir, "default-gpu-burn", 0o644)
	defaultPath := DefaultToolPaths()["gpu_burn"]
	fs := &fakeToolFS{files: map[string]string{defaultPath: backing}}
	lp := &fakeLookPath{paths: map[string]string{"gpu_burn": "/usr/local/bin/gpu_burn"}}

	r := ToolResolver{Stat: fs.stat, LookPath: lp.look}
	got, err := r.Resolve([]string{"gpu_burn"})
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if got["gpu_burn"] != "/usr/local/bin/gpu_burn" {
		t.Errorf("Resolve()[gpu_burn] = %q, want LookPath fallback", got["gpu_burn"])
	}
}

func TestResolverNonExecutableFieldiagDefaultReportsChmodHint(t *testing.T) {
	dir := t.TempDir()
	backing := makeToolFile(t, dir, "default-fieldiag", 0o644)
	defaultPath := DefaultToolPaths()["fieldiag"]
	fs := &fakeToolFS{files: map[string]string{defaultPath: backing}}
	lp := &fakeLookPath{paths: map[string]string{}}

	r := ToolResolver{Stat: fs.stat, LookPath: lp.look}
	got, err := r.Resolve([]string{"fieldiag"})
	if err == nil {
		t.Fatalf("Resolve() error = nil, want chmod hint error")
	}
	if got != nil {
		t.Errorf("Resolve() result = %v, want nil on error", got)
	}
	if !strings.Contains(err.Error(), "fieldiag") {
		t.Errorf("error %q 未包含工具名 fieldiag", err.Error())
	}
	if !strings.Contains(err.Error(), "chmod +x fieldiag.sh partnerdiag") {
		t.Errorf("error %q 缺少 chmod 提示", err.Error())
	}
	if !reflect.DeepEqual(lp.calls, []string{"fieldiag"}) {
		t.Errorf("LookPath calls = %v, want [fieldiag]", lp.calls)
	}
}

func TestResolverNonExecutableFieldiagDefaultFallsBackToLookPath(t *testing.T) {
	dir := t.TempDir()
	backing := makeToolFile(t, dir, "default-fieldiag", 0o644)
	fallback := makeToolFile(t, dir, "path-fieldiag", 0o755)
	defaultPath := DefaultToolPaths()["fieldiag"]
	fs := &fakeToolFS{files: map[string]string{defaultPath: backing}}
	lp := &fakeLookPath{paths: map[string]string{"fieldiag": fallback}}

	r := ToolResolver{Stat: fs.stat, LookPath: lp.look}
	got, err := r.Resolve([]string{"fieldiag"})
	if err != nil {
		t.Fatalf("Resolve() error = %v, want LookPath fallback", err)
	}
	if got["fieldiag"] != fallback {
		t.Errorf("Resolve()[fieldiag] = %q, want LookPath fallback %q", got["fieldiag"], fallback)
	}
}

func TestResolverLookPathFallbackForNvidiaSmi(t *testing.T) {
	dir := t.TempDir()
	backing := makeToolFile(t, dir, "nvidia-smi", 0o755)
	fs := &fakeToolFS{files: map[string]string{"/usr/bin/nvidia-smi": backing}}
	lp := &fakeLookPath{paths: map[string]string{"nvidia-smi": "/usr/bin/nvidia-smi"}}

	r := ToolResolver{Stat: fs.stat, LookPath: lp.look}
	got, err := r.Resolve([]string{"nvidia-smi"})
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if got["nvidia-smi"] != "/usr/bin/nvidia-smi" {
		t.Errorf("Resolve()[nvidia-smi] = %q, want /usr/bin/nvidia-smi", got["nvidia-smi"])
	}
	if !reflect.DeepEqual(lp.calls, []string{"nvidia-smi"}) {
		t.Errorf("LookPath calls = %v, want [nvidia-smi]", lp.calls)
	}
}

func TestResolverMissingToolsAggregated(t *testing.T) {
	fs := &fakeToolFS{files: map[string]string{}}
	lp := &fakeLookPath{paths: map[string]string{}}
	r := ToolResolver{Stat: fs.stat, LookPath: lp.look}

	required := []string{"gpu_burn", "nvbandwidth", "fieldiag"}
	got, err := r.Resolve(required)
	if err == nil {
		t.Fatalf("Resolve() error = nil, want missing tools error")
	}
	if got != nil {
		t.Errorf("Resolve() result = %v, want nil on error", got)
	}
	for _, name := range required {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error %q 缺少缺失工具名 %q", err.Error(), name)
		}
	}
}

func TestResolverConfigPathMissingDoesNotFallback(t *testing.T) {
	dir := t.TempDir()
	missingCfg := filepath.Join(dir, "does-not-exist")
	backing := makeToolFile(t, dir, "default-gpu-burn", 0o755)
	defaultPath := DefaultToolPaths()["gpu_burn"]
	fs := &fakeToolFS{files: map[string]string{defaultPath: backing}}
	lp := &fakeLookPath{paths: map[string]string{"gpu_burn": "/usr/local/bin/gpu_burn"}}

	r := ToolResolver{
		Config:   Config{Tools: map[string]string{"gpu_burn": missingCfg}},
		Stat:     fs.stat,
		LookPath: lp.look,
	}
	_, err := r.Resolve([]string{"gpu_burn"})
	if err == nil {
		t.Fatalf("Resolve() error = nil, want error for missing configured tool")
	}
	if !strings.Contains(err.Error(), missingCfg) {
		t.Errorf("error %q 未包含配置路径 %q", err.Error(), missingCfg)
	}
	if !strings.Contains(err.Error(), "gpu_burn") {
		t.Errorf("error %q 未包含工具名 gpu_burn", err.Error())
	}
	if len(lp.calls) != 0 {
		t.Errorf("LookPath called %v, want no fallback for configured tool", lp.calls)
	}
}

func TestResolverConfigPathNotExecutableDoesNotFallback(t *testing.T) {
	dir := t.TempDir()
	cfgTool := makeToolFile(t, dir, "custom-gpu-burn", 0o644)
	fs := &fakeToolFS{files: map[string]string{cfgTool: cfgTool}}
	lp := &fakeLookPath{paths: map[string]string{"gpu_burn": "/usr/local/bin/gpu_burn"}}

	r := ToolResolver{
		Config:   Config{Tools: map[string]string{"gpu_burn": cfgTool}},
		Stat:     fs.stat,
		LookPath: lp.look,
	}
	_, err := r.Resolve([]string{"gpu_burn"})
	if err == nil {
		t.Fatalf("Resolve() error = nil, want error for non-executable configured tool")
	}
	if !strings.Contains(err.Error(), cfgTool) {
		t.Errorf("error %q 未包含配置路径 %q", err.Error(), cfgTool)
	}
	if len(lp.calls) != 0 {
		t.Errorf("LookPath called %v, want no fallback", lp.calls)
	}
}

func TestResolverEmptyConfigValueFallsThrough(t *testing.T) {
	dir := t.TempDir()
	backing := makeToolFile(t, dir, "nvidia-smi", 0o755)
	fs := &fakeToolFS{files: map[string]string{"/usr/bin/nvidia-smi": backing}}
	lp := &fakeLookPath{paths: map[string]string{"nvidia-smi": "/usr/bin/nvidia-smi"}}

	r := ToolResolver{
		Config:   Config{Tools: map[string]string{"nvidia-smi": ""}},
		Stat:     fs.stat,
		LookPath: lp.look,
	}
	got, err := r.Resolve([]string{"nvidia-smi"})
	if err != nil {
		t.Fatalf("Resolve() error = %v, want fallback for empty config value", err)
	}
	if got["nvidia-smi"] != "/usr/bin/nvidia-smi" {
		t.Errorf("Resolve()[nvidia-smi] = %q, want /usr/bin/nvidia-smi", got["nvidia-smi"])
	}
}

func TestResolverLookPathFailureIsReported(t *testing.T) {
	fs := &fakeToolFS{files: map[string]string{}}
	lp := &fakeLookPath{paths: map[string]string{}}
	r := ToolResolver{Stat: fs.stat, LookPath: lp.look}
	if _, err := r.Resolve([]string{"dcgmi"}); err == nil {
		t.Fatalf("Resolve() error = nil, want error when LookPath fails")
	}
}
