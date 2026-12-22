package stress

import (
	"os"
	"path/filepath"
	"testing"
)

func writeTestFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("写入测试文件 %s 失败: %v", p, err)
	}
	return p
}

func TestDefaultConfigPath(t *testing.T) {
	const want = "/etc/aisuan/config.json"
	if DefaultConfigPath != want {
		t.Fatalf("DefaultConfigPath = %q, want %q", DefaultConfigPath, want)
	}
}

func TestLoadConfigValid(t *testing.T) {
	dir := t.TempDir()
	path := writeTestFile(t, dir, "config.json", `{"tools":{"gpu_burn":"/custom/gpu_burn","dcgmi":"/usr/bin/dcgmi"}}`)

	cfg, err := LoadConfig(path, true)
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if cfg.Tools == nil {
		t.Fatalf("LoadConfig() Tools = nil, want map")
	}
	if got := cfg.Tools["gpu_burn"]; got != "/custom/gpu_burn" {
		t.Errorf("Tools[gpu_burn] = %q, want /custom/gpu_burn", got)
	}
	if got := cfg.Tools["dcgmi"]; got != "/usr/bin/dcgmi" {
		t.Errorf("Tools[dcgmi] = %q, want /usr/bin/dcgmi", got)
	}
	if len(cfg.Tools) != 2 {
		t.Errorf("len(Tools) = %d, want 2", len(cfg.Tools))
	}
}

func TestLoadConfigExplicitMissingErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.json")
	if _, err := LoadConfig(path, true); err == nil {
		t.Fatalf("LoadConfig(explicit missing) error = nil, want error")
	}
}

func TestLoadConfigExplicitBadJSONErrors(t *testing.T) {
	dir := t.TempDir()
	path := writeTestFile(t, dir, "bad.json", `{"tools":`)
	if _, err := LoadConfig(path, true); err == nil {
		t.Fatalf("LoadConfig(explicit bad JSON) error = nil, want error")
	}
}

func TestLoadConfigNonExplicitMissingReturnsEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.json")
	cfg, err := LoadConfig(path, false)
	if err != nil {
		t.Fatalf("LoadConfig(non-explicit missing) error = %v, want nil", err)
	}
	if len(cfg.Tools) != 0 {
		t.Errorf("Tools = %v, want empty", cfg.Tools)
	}
}

func TestLoadConfigNonExplicitBadJSONErrors(t *testing.T) {
	dir := t.TempDir()
	path := writeTestFile(t, dir, "bad.json", `not json`)
	if _, err := LoadConfig(path, false); err == nil {
		t.Fatalf("LoadConfig(non-explicit bad JSON) error = nil, want error")
	}
}

func TestLoadConfigMissingToolsField(t *testing.T) {
	dir := t.TempDir()
	path := writeTestFile(t, dir, "empty.json", `{}`)
	cfg, err := LoadConfig(path, true)
	if err != nil {
		t.Fatalf("LoadConfig({}) error = %v, want nil", err)
	}
	if len(cfg.Tools) != 0 {
		t.Errorf("Tools = %v, want empty", cfg.Tools)
	}
}
