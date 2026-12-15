package collector

import (
	"context"
	"testing"

	"aisuan/internal/contract"
)

func TestParseGPU(t *testing.T) {
	mod := parseGPU(readTestdata(t, "nvidia-smi.csv"))

	if mod.Status != contract.ModuleOK {
		t.Fatalf("module status = %q, want ok", mod.Status)
	}
	gpus, ok := mod.Data["gpus"].([]contract.Record)
	if !ok || len(gpus) != 1 {
		t.Fatalf("gpus = %v, want 1 record", mod.Data["gpus"])
	}
	g := gpus[0]
	want := map[string]any{
		"model":        "NVIDIA GeForce RTX 5060 Ti",
		"memory":       "16311 MiB",
		"power":        "21.81 W",
		"temperature":  "30.78",
		"ecc_status":   "N/A",
	}
	for k, w := range want {
		m := g[k]
		if m.Value != w {
			t.Errorf("g[%q].Value = %v, want %v", k, m.Value, w)
		}
		if m.Status != contract.StatusOK {
			t.Errorf("g[%q].Status = %q, want ok", k, m.Status)
		}
	}
}

func TestParseGPUNoDevices(t *testing.T) {
	mod := parseGPU("No devices were found")

	if mod.Status != contract.ModuleMissing {
		t.Fatalf("module status = %q, want missing", mod.Status)
	}
	gpus, _ := mod.Data["gpus"].([]contract.Record)
	if len(gpus) != 0 {
		t.Errorf("gpus len = %d, want 0", len(gpus))
	}
}

func TestParsePCIeInfo(t *testing.T) {
	info := parsePCIeInfo(readTestdata(t, "nvidia-smi-q.txt"))

	if info.Status != contract.StatusOK {
		t.Fatalf("info.Status = %q, want ok (%q)", info.Status, info.Detail)
	}
	if info.Value != "Gen 5, Width 8x" {
		t.Errorf("info.Value = %v, want Gen 5, Width 8x", info.Value)
	}
}

func TestParseECCDetail(t *testing.T) {
	correctable, uncorrectable := parseECCDetail(readTestdata(t, "nvidia-smi-q.txt"))

	if correctable.Value != "N/A" {
		t.Errorf("correctable.Value = %v, want N/A", correctable.Value)
	}
	if uncorrectable.Value != "N/A" {
		t.Errorf("uncorrectable.Value = %v, want N/A", uncorrectable.Value)
	}
}

func TestGPUMetadata(t *testing.T) {
	c := GPU{}
	if c.Name() != "gpu" {
		t.Errorf("Name() = %q, want gpu", c.Name())
	}
	if !contains(c.RequiredTools(), "nvidia-smi") {
		t.Errorf("RequiredTools() missing nvidia-smi")
	}
}

func TestGPUMock(t *testing.T) {
	mod, err := (GPU{}).Collect(context.Background(), contract.ModeMock)
	if err != nil {
		t.Fatalf("Collect(mock) err = %v", err)
	}
	if mod.Status != contract.ModuleOK {
		t.Errorf("mock module status = %q, want ok", mod.Status)
	}
	gpus, _ := mod.Data["gpus"].([]contract.Record)
	if len(gpus) != 1 {
		t.Fatalf("mock gpus len = %d, want 1", len(gpus))
	}
	model := gpus[0]["model"]
	if model.Source != "mock" {
		t.Errorf("mock model.Source = %q, want mock", model.Source)
	}
}
