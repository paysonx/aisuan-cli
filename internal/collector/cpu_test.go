package collector

import (
	"context"
	"os"
	"strings"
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

func TestParseLscpuSummary(t *testing.T) {
	out := readTestdata(t, "lscpu.json")
	mod := parseLscpu(out)

	if mod.Status != contract.ModulePartial {
		t.Fatalf("module status = %q, want partial (no dmidecode slots)", mod.Status)
	}
	cpus := mod.Data["cpus"].([]contract.Record)
	if len(cpus) != 0 {
		t.Errorf("cpus len = %d, want 0 (no fabricated rows)", len(cpus))
	}
	if len(mod.Warnings) == 0 {
		t.Errorf("expected warning for missing dmidecode processor data")
	}

	model := mod.Data["model"].(contract.Measurement)
	if model.Value != "AMD Ryzen 9 9950X3D 16-Core Processor" {
		t.Errorf("model.Value = %v, want AMD Ryzen 9 9950X3D 16-Core Processor", model.Value)
	}
	sockets := mod.Data["sockets"].(contract.Measurement)
	if sockets.Value != 1 {
		t.Errorf("sockets.Value = %v, want 1", sockets.Value)
	}
	if maxClock := mod.Data["max_clock_mhz"].(contract.Measurement); maxClock.Value != 5752.0 {
		t.Errorf("max_clock_mhz.Value = %v, want 5752.0", maxClock.Value)
	}
	if minClock := mod.Data["min_clock_mhz"].(contract.Measurement); minClock.Value != 600.0 {
		t.Errorf("min_clock_mhz.Value = %v, want 600.0", minClock.Value)
	}
	if _, ok := mod.Data["base_clock_mhz"]; ok {
		t.Errorf("Data 仍包含已废弃的 base_clock_mhz 字段")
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
	if got := cpus[0]["manufacturer"].Value; got != "Advanced Micro Devices, Inc." {
		t.Errorf("cpus[0].manufacturer = %v, want Advanced Micro Devices, Inc.", got)
	}
	if got := cpus[0]["family"].Value; got != "Zen" {
		t.Errorf("cpus[0].family = %v, want Zen", got)
	}
	if got := cpus[0]["core_count"].Value; got != 96 {
		t.Errorf("cpus[0].core_count = %v, want 96", got)
	}
	if got := cpus[0]["core_enabled"].Value; got != 96 {
		t.Errorf("cpus[0].core_enabled = %v, want 96", got)
	}
	if got := cpus[0]["thread_count"].Value; got != 192 {
		t.Errorf("cpus[0].thread_count = %v, want 192", got)
	}
	if got := cpus[0]["thread_enabled"].Value; got != 192 {
		t.Errorf("cpus[0].thread_enabled = %v, want 192", got)
	}
	if got := cpus[1]["socket"].Value; got != "CPU1" {
		t.Errorf("cpus[1].socket = %v, want CPU1", got)
	}
	secondModel := cpus[1]["model"]
	if secondModel.Status != contract.StatusUnknown || secondModel.Value != nil {
		t.Errorf("cpus[1].model = %+v, want unknown with nil value", secondModel)
	}
	if got := mod.Data["total_cores"].(contract.Measurement).Value; got != 16 {
		t.Errorf("total_cores = %v, want 16 (lscpu Socket(s)=1)", got)
	}
	if got := mod.Data["total_threads"].(contract.Measurement).Value; got != 32 {
		t.Errorf("total_threads = %v, want 32 (lscpu Socket(s)=1)", got)
	}
}

func TestParseCPUsNoProcessorDataDoesNotFabricateRows(t *testing.T) {
	mod := parseCPUs(readTestdata(t, "lscpu.json"), "")
	if mod.Status != contract.ModulePartial {
		t.Fatalf("module status = %q, want partial", mod.Status)
	}
	if cpus := mod.Data["cpus"].([]contract.Record); len(cpus) != 0 {
		t.Errorf("cpus len = %d, want 0", len(cpus))
	}
	if len(mod.Warnings) == 0 || !strings.Contains(mod.Warnings[0], "dmidecode") {
		t.Errorf("warnings = %v, want dmidecode warning", mod.Warnings)
	}
}

func TestParseCPUsUnpopulatedOnlyIsPartial(t *testing.T) {
	procOut := "Processor Information\n" +
		"\tSocket Designation: CPU0\n" +
		"\tStatus: Unpopulated\n"
	mod := parseCPUs(readTestdata(t, "lscpu.json"), procOut)
	if mod.Status != contract.ModulePartial {
		t.Fatalf("module status = %q, want partial", mod.Status)
	}
	cpus := mod.Data["cpus"].([]contract.Record)
	if len(cpus) != 1 {
		t.Fatalf("cpus len = %d, want 1", len(cpus))
	}
	if cpus[0]["socket"].Value != "CPU0" {
		t.Errorf("socket = %v, want CPU0", cpus[0]["socket"].Value)
	}
	if cpus[0]["model"].Status != contract.StatusUnknown {
		t.Errorf("unpopulated model status = %q, want unknown", cpus[0]["model"].Status)
	}
	if len(mod.Warnings) == 0 || !strings.Contains(mod.Warnings[0], "在位") {
		t.Errorf("warnings = %v, want in-place warning", mod.Warnings)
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
		if cpu["manufacturer"].Value != "Mock CPU Manufacturer" || cpu["family"].Value != "Mock CPU Family" {
			t.Errorf("mock cpus[%d] manufacturer/family = %v/%v", i, cpu["manufacturer"].Value, cpu["family"].Value)
		}
		if cpu["core_count"].Value != 8 || cpu["core_enabled"].Value != 8 ||
			cpu["thread_count"].Value != 16 || cpu["thread_enabled"].Value != 16 {
			t.Errorf("mock cpus[%d] dmidecode counts missing or wrong", i)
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
	if _, ok := mod.Data["base_clock_mhz"]; ok {
		t.Errorf("mock Data 仍包含已废弃的 base_clock_mhz 字段")
	}
}
