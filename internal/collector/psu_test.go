package collector

import (
	"context"
	"testing"

	"aisuan/internal/contract"
)

func TestParsePSUs(t *testing.T) {
	mod := parsePSUs(readTestdata(t, "dmidecode-psu.txt"))

	if mod.Status != contract.ModuleOK {
		t.Fatalf("module status = %q, want ok", mod.Status)
	}
	psus, ok := mod.Data["psus"].([]contract.Record)
	if !ok {
		t.Fatalf("psus type = %T, want []contract.Record", mod.Data["psus"])
	}
	if len(psus) != 4 {
		t.Fatalf("len(psus) = %d, want 4", len(psus))
	}

	first := psus[0]
	want := map[string]string{
		"location":           "PSU1",
		"name":               "CRPS2700D2",
		"manufacturer":       "Great Wall",
		"serial_number":      "Q0Q84073518",
		"revision":           "1",
		"type":               "Switching",
		"max_power_capacity": "2700 W",
		"status":             "Present, OK",
		"plugged":            "Yes",
		"hot_replaceable":    "Yes",
	}
	for key, expected := range want {
		m, ok := first[key]
		if !ok {
			t.Errorf("first PSU missing %q", key)
			continue
		}
		if m.Status != contract.StatusOK {
			t.Errorf("first PSU %s.Status = %q, want ok", key, m.Status)
		}
		if got := m.Value; got != expected {
			t.Errorf("first PSU %s = %v, want %q", key, got, expected)
		}
	}

	fourth := psus[3]
	if got := fourth["location"].Value; got != "PSU4" {
		t.Errorf("fourth location = %v, want PSU4", got)
	}
	if got := fourth["serial_number"].Value; got != "Q0Q84073521" {
		t.Errorf("fourth serial_number = %v, want Q0Q84073521", got)
	}
}

func TestParsePSUsNoEntries(t *testing.T) {
	out := "# dmidecode 3.5\nGetting SMBIOS data from sysfs.\nSMBIOS 3.8.0 present.\n"
	mod := parsePSUs(out)

	if mod.Status != contract.ModuleMissing {
		t.Fatalf("module status = %q, want missing", mod.Status)
	}
	psus, ok := mod.Data["psus"].([]contract.Record)
	if !ok || len(psus) != 0 {
		t.Errorf("psus = %v, want empty []contract.Record", mod.Data["psus"])
	}
}

func TestPSUMetadata(t *testing.T) {
	var psu PSU
	if psu.Name() != "psu" {
		t.Errorf("Name() = %q, want psu", psu.Name())
	}
	req := psu.RequiredTools()
	if len(req) != 1 || req[0] != "dmidecode" {
		t.Errorf("RequiredTools() = %v, want [dmidecode]", req)
	}
}

func TestPSUMock(t *testing.T) {
	var psu PSU
	mod, err := psu.Collect(context.Background(), contract.ModeMock)
	if err != nil {
		t.Fatalf("Collect(mock) err = %v", err)
	}
	if mod.Status != contract.ModuleOK {
		t.Fatalf("status = %q, want ok", mod.Status)
	}
	psus, ok := mod.Data["psus"].([]contract.Record)
	if !ok || len(psus) != 4 {
		t.Fatalf("psus = %v, want 4 records", mod.Data["psus"])
	}
	if got := psus[0]["location"].Value; got != "PSU1" {
		t.Errorf("mock first location = %v, want PSU1", got)
	}
	if got := psus[0]["manufacturer"].Source; got != "mock" {
		t.Errorf("mock manufacturer Source = %q, want mock", got)
	}
}
