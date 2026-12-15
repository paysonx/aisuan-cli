package collector

import (
	"context"
	"os"
	"testing"

	"aisuan/internal/contract"
)

func readTestdata(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../../testdata/" + name)
	if err != nil {
		t.Fatalf("read testdata %s: %v", name, err)
	}
	return string(b)
}

func TestParseLscpu(t *testing.T) {
	out := readTestdata(t, "lscpu.json")
	mod := parseLscpu(out)

	if mod.Status != contract.ModuleOK {
		t.Fatalf("module status = %q, want ok", mod.Status)
	}

	model := mod.Data["model"].(contract.Measurement)
	if model.Value != "AMD Ryzen 9 9950X3D 16-Core Processor" {
		t.Errorf("model.Value = %v, want AMD Ryzen 9 9950X3D 16-Core Processor", model.Value)
	}

	sockets := mod.Data["sockets"].(contract.Measurement)
	if sockets.Value != 1 {
		t.Errorf("sockets.Value = %v, want 1", sockets.Value)
	}

	base := mod.Data["base_clock_mhz"].(contract.Measurement)
	if base.Status != contract.StatusOK {
		t.Errorf("base_clock_mhz.Status = %q, want ok", base.Status)
	}
}

func TestCPUMetadata(t *testing.T) {
	c := CPU{}
	if c.Name() != "cpu" {
		t.Errorf("Name() = %q, want cpu", c.Name())
	}
	if !contains(c.RequiredTools(), "lscpu") {
		t.Errorf("RequiredTools() missing lscpu")
	}
}

func TestCPUMock(t *testing.T) {
	mod, err := (CPU{}).Collect(context.Background(), contract.ModeMock)
	if err != nil {
		t.Fatalf("Collect(mock) err = %v", err)
	}
	if mod.Status != contract.ModuleOK {
		t.Errorf("mock module status = %q, want ok", mod.Status)
	}
	model := mod.Data["model"].(contract.Measurement)
	if model.Source != "mock" {
		t.Errorf("mock model.Source = %q, want mock", model.Source)
	}
}
