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
	if len(dimms) != 2 {
		t.Fatalf("dimms len = %d, want 2", len(dimms))
	}
	if dimms[0]["slot"].Value != "DIMMA2" {
		t.Errorf("dimms[0].slot = %v, want DIMMA2", dimms[0]["slot"].Value)
	}
	if dimms[1]["slot"].Value != "DIMMB2" {
		t.Errorf("dimms[1].slot = %v, want DIMMB2", dimms[1]["slot"].Value)
	}
	if dimms[0]["capacity"].Value != 48.0 {
		t.Errorf("dimms[0].capacity = %v, want 48.0", dimms[0]["capacity"].Value)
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
	if len(dimms) != 0 {
		t.Fatalf("dimms len = %d, want 0", len(dimms))
	}
	totalModules := mod.Data["total_modules"].(contract.Measurement)
	if totalModules.Value != 0 {
		t.Errorf("total_modules = %v, want 0", totalModules.Value)
	}
}
