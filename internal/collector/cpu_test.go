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

	maxClock := mod.Data["max_clock_mhz"].(contract.Measurement)
	if maxClock.Status != contract.StatusOK {
		t.Errorf("max_clock_mhz.Status = %q, want ok", maxClock.Status)
	}
	if maxClock.Value != 5752.0 {
		t.Errorf("max_clock_mhz.Value = %v, want 5752.0", maxClock.Value)
	}

	minClock := mod.Data["min_clock_mhz"].(contract.Measurement)
	if minClock.Status != contract.StatusOK {
		t.Errorf("min_clock_mhz.Status = %q, want ok", minClock.Status)
	}
	if minClock.Value != 600.0 {
		t.Errorf("min_clock_mhz.Value = %v, want 600.0", minClock.Value)
	}

	if _, ok := mod.Data["base_clock_mhz"]; ok {
		t.Errorf("Data 仍包含已废弃的 base_clock_mhz 字段")
	}

	cpus := mod.Data["cpus"].([]contract.Record)
	if len(cpus) != 1 {
		t.Fatalf("cpus len = %d, want 1", len(cpus))
	}
	if got := cpus[0]["model"].Value; got != "AMD Ryzen 9 9950X3D 16-Core Processor" {
		t.Errorf("cpus[0].model = %v, want lscpu model", got)
	}
	if got := cpus[0]["logical_threads"].Value; got != 32 {
		t.Errorf("cpus[0].logical_threads = %v, want 32", got)
	}
	if got := mod.Data["total_cores"].(contract.Measurement).Value; got != 16 {
		t.Errorf("total_cores = %v, want 16", got)
	}
	if got := mod.Data["total_threads"].(contract.Measurement).Value; got != 32 {
		t.Errorf("total_threads = %v, want 32", got)
	}
}

func TestParseCPUsDualSocketOneInstalled(t *testing.T) {
	lscpuOut := readTestdata(t, "lscpu.json")
	procOut := readTestdata(t, "dmidecode-processor.txt")
	mod := parseCPUs(lscpuOut, procOut)

	if mod.Status != contract.ModuleOK {
		t.Fatalf("module status = %q, want ok", mod.Status)
	}
	sockets := mod.Data["sockets"].(contract.Measurement)
	if sockets.Value != 2 {
		t.Errorf("sockets.Value = %v, want 2", sockets.Value)
	}
	cpus := mod.Data["cpus"].([]contract.Record)
	if len(cpus) != 2 {
		t.Fatalf("cpus len = %d, want 2 (including empty socket)", len(cpus))
	}
	if got := cpus[0]["socket"].Value; got != "CPU0" {
		t.Errorf("cpus[0].socket = %v, want CPU0", got)
	}
	if got := cpus[0]["model"].Value; got != "AMD Ryzen 9 9950X3D 16-Core Processor" {
		t.Errorf("cpus[0].model = %v, want lscpu model", got)
	}
	if got := cpus[0]["cores"].Value; got != 16 {
		t.Errorf("cpus[0].cores = %v, want 16", got)
	}
	if got := cpus[1]["socket"].Value; got != "CPU1" {
		t.Errorf("cpus[1].socket = %v, want CPU1", got)
	}
	secondModel := cpus[1]["model"]
	if secondModel.Status != contract.StatusUnknown || secondModel.Value != nil {
		t.Errorf("cpus[1].model = %+v, want unknown with nil value", secondModel)
	}
	if got := mod.Data["total_cores"].(contract.Measurement).Value; got != 16 {
		t.Errorf("total_cores = %v, want 16 (only installed socket)", got)
	}
	if got := mod.Data["total_threads"].(contract.Measurement).Value; got != 32 {
		t.Errorf("total_threads = %v, want 32 (only installed socket)", got)
	}
}

func TestCPUMetadata(t *testing.T) {
	c := CPU{}
	if c.Name() != "cpu" {
		t.Errorf("Name() = %q, want cpu", c.Name())
	}
	for _, tool := range []string{"lscpu", "dmidecode"} {
		if !contains(c.RequiredTools(), tool) {
			t.Errorf("RequiredTools() missing %s", tool)
		}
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

	cpus := mod.Data["cpus"].([]contract.Record)
	if len(cpus) != 2 {
		t.Fatalf("mock cpus len = %d, want 2 rows", len(cpus))
	}
	for i, cpu := range cpus {
		if got := cpu["socket"].Value; got != "CPU"+string(rune('0'+i)) {
			t.Errorf("mock cpus[%d].socket = %v", i, got)
		}
		if cpu["model"].Value != "Mock CPU Model" || cpu["model"].Source != "mock" {
			t.Errorf("mock cpus[%d].model = %+v, want Mock CPU Model/mock", i, cpu["model"])
		}
		if cpu["cores"].Value != 8 || cpu["threads"].Value != 2 {
			t.Errorf("mock cpus[%d] cores/threads = %v/%v, want 8/2", i, cpu["cores"].Value, cpu["threads"].Value)
		}
		if cpu["logical_threads"].Value != 16 {
			t.Errorf("mock cpus[%d].logical_threads = %v, want 16", i, cpu["logical_threads"].Value)
		}
		if cpu["max_clock_mhz"].Value != 4200.0 || cpu["min_clock_mhz"].Value != 800.0 {
			t.Errorf("mock cpus[%d] clock = %v/%v, want 4200/800", i, cpu["max_clock_mhz"].Value, cpu["min_clock_mhz"].Value)
		}
	}
	if got := mod.Data["sockets"].(contract.Measurement).Value; got != 2 {
		t.Errorf("mock sockets = %v, want 2", got)
	}
	if got := mod.Data["total_cores"].(contract.Measurement).Value; got != 16 {
		t.Errorf("mock total_cores = %v, want 16", got)
	}
	if got := mod.Data["total_threads"].(contract.Measurement).Value; got != 32 {
		t.Errorf("mock total_threads = %v, want 32", got)
	}

	maxClock := mod.Data["max_clock_mhz"].(contract.Measurement)
	if maxClock.Source != "mock" || maxClock.Value != 4200.0 {
		t.Errorf("mock max_clock_mhz = %+v, want source=mock value=4200.0", maxClock)
	}
	minClock := mod.Data["min_clock_mhz"].(contract.Measurement)
	if minClock.Source != "mock" || minClock.Value != 800.0 {
		t.Errorf("mock min_clock_mhz = %+v, want source=mock value=800.0", minClock)
	}
	if _, ok := mod.Data["base_clock_mhz"]; ok {
		t.Errorf("mock Data 仍包含已废弃的 base_clock_mhz 字段")
	}
}
