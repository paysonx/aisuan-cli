package collector

import (
	"testing"

	"aisuan/internal/contract"
)

func TestParseDmidecodeMemory(t *testing.T) {
	out := readTestdata(t, "dmidecode-memory.txt")
	mod := parseDmidecodeMemory(out)

	if mod.Status != contract.ModuleOK {
		t.Fatalf("module status = %q, want ok", mod.Status)
	}

	dimms := mod.Data["dimms"].([]contract.Record)
	if len(dimms) != 4 {
		t.Fatalf("dimms len = %d, want 4 (all slots)", len(dimms))
	}
	wantSlots := []string{"DIMMA1", "DIMMA2", "DIMMB1", "DIMMB2"}
	for i, want := range wantSlots {
		if got := dimms[i]["slot"].Value; got != want {
			t.Errorf("dimms[%d].slot = %v, want %s", i, got, want)
		}
	}
	if dimms[1]["capacity"].Value != 48.0 {
		t.Errorf("dimms[1].capacity = %v, want 48.0", dimms[1]["capacity"].Value)
	}
	if dimms[0]["capacity"].Status != contract.StatusUnknown {
		t.Errorf("empty slot capacity status = %q, want unknown", dimms[0]["capacity"].Status)
	}
	if dimms[0]["capacity"].Value != nil {
		t.Errorf("empty slot capacity value = %v, want nil", dimms[0]["capacity"].Value)
	}

	totalModules := mod.Data["total_modules"].(contract.Measurement)
	if totalModules.Value != 2 {
		t.Errorf("total_modules = %v, want 2", totalModules.Value)
	}
	totalCap := mod.Data["total_capacity"].(contract.Measurement)
	if totalCap.Value != 96.0 {
		t.Errorf("total_capacity = %v, want 96.0", totalCap.Value)
	}
}

func TestParseDmidecodeMemoryEmpty(t *testing.T) {
	empty := "Handle 0x000E, DMI type 17, 100 bytes\n" +
		"Memory Device\n" +
		"\tSize: No Module Installed\n" +
		"\tLocator: DIMMA1\n" +
		"\tType: Unknown\n" +
		"\tSpeed: Unknown\n"

	mod := parseDmidecodeMemory(empty)

	if mod.Status != contract.ModuleMissing {
		t.Fatalf("module status = %q, want missing", mod.Status)
	}
	dimms := mod.Data["dimms"].([]contract.Record)
	if len(dimms) != 1 {
		t.Fatalf("dimms len = %d, want 1 (slot placeholder row)", len(dimms))
	}
	if dimms[0]["slot"].Value != "DIMMA1" {
		t.Errorf("dimms[0].slot = %v, want DIMMA1", dimms[0]["slot"].Value)
	}
	if dimms[0]["capacity"].Status != contract.StatusUnknown {
		t.Errorf("empty slot capacity status = %q, want unknown", dimms[0]["capacity"].Status)
	}
	totalModules := mod.Data["total_modules"].(contract.Measurement)
	if totalModules.Value != 0 {
		t.Errorf("total_modules = %v, want 0", totalModules.Value)
	}
}

func TestParseDmidecodeMemorySpeedFields(t *testing.T) {
	out := "Memory Device\n" +
		"\tSize: 48 GB\n" +
		"\tLocator: DIMMA1\n" +
		"\tType: DDR5\n" +
		"\tSpeed: 5600 MT/s\n" +
		"\tConfigured Memory Speed: 4800 MT/s\n"
	mod := parseDmidecodeMemory(out)
	dimms := mod.Data["dimms"].([]contract.Record)
	if got := dimms[0]["speed"].Value; got != "5600 MT/s" {
		t.Errorf("max speed = %v, want 5600 MT/s", got)
	}
	if got := dimms[0]["configured_speed"].Value; got != "4800 MT/s" {
		t.Errorf("configured_speed = %v, want 4800 MT/s", got)
	}
}
