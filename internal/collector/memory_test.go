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
	wantLocators := []string{"DIMMA1", "DIMMA2", "DIMMB1", "DIMMB2"}
	for i, want := range wantLocators {
		if got := dimms[i]["locator"].Value; got != want {
			t.Errorf("dimms[%d].locator = %v, want %s", i, got, want)
		}
	}
	if got := dimms[1]["size"]; got.Value != "48" || got.Unit != "GB" || got.Status != contract.StatusOK {
		t.Errorf("dimms[1].size = %+v, want value 48 unit GB ok", got)
	}
	for _, old := range []string{"slot", "capacity", "vendor"} {
		if _, ok := dimms[1][old]; ok {
			t.Errorf("dimms still contains old field %q", old)
		}
	}
	if _, ok := dimms[1]["manufacturer"]; !ok {
		t.Errorf("dimms missing manufacturer field")
	}
	if dimms[0]["size"].Status != contract.StatusUnknown {
		t.Errorf("empty slot size status = %q, want unknown", dimms[0]["size"].Status)
	}
	if dimms[0]["size"].Value != nil {
		t.Errorf("empty slot size value = %v, want nil", dimms[0]["size"].Value)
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
	if dimms[0]["locator"].Value != "DIMMA1" {
		t.Errorf("dimms[0].locator = %v, want DIMMA1", dimms[0]["locator"].Value)
	}
	if dimms[0]["size"].Status != contract.StatusUnknown {
		t.Errorf("empty slot size status = %q, want unknown", dimms[0]["size"].Status)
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

func TestParseDmidecodeMemoryMalformedSizeIsUnknown(t *testing.T) {
	out := "Memory Device\n" +
		"\tSize: 48GB\n" +
		"\tLocator: DIMMA1\n"
	mod := parseDmidecodeMemory(out)
	dimms := mod.Data["dimms"].([]contract.Record)
	if dimms[0]["size"].Status != contract.StatusUnknown {
		t.Errorf("malformed size status = %q, want unknown", dimms[0]["size"].Status)
	}
	if dimms[0]["size"].Value != nil {
		t.Errorf("malformed size value = %v, want nil", dimms[0]["size"].Value)
	}
	totalCap := mod.Data["total_capacity"].(contract.Measurement)
	if totalCap.Status != contract.StatusUnknown {
		t.Errorf("total_capacity status = %q, want unknown when size malformed", totalCap.Status)
	}
}
