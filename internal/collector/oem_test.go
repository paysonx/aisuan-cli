package collector

import (
	"context"
	"testing"

	"aisuan/internal/contract"
)

func TestParseOEM(t *testing.T) {
	system := readTestdata(t, "dmidecode-system.txt")
	bios := readTestdata(t, "dmidecode-bios.txt")
	baseboard := readTestdata(t, "dmidecode-baseboard.txt")
	m := parseOEM(system, bios, baseboard)

	if m.Status != contract.ModuleOK {
		t.Fatalf("status = %v, want ok", m.Status)
	}

	want := map[string]string{
		"server_name":       "MS-7E59",
		"serial":            "To be filled by O.E.M.",
		"server_version":    "1.0",
		"server_vendor":     "Micro-Star International Co., Ltd.",
		"bios_version":      "1.A92",
		"bios_vendor":       "American Megatrends International, LLC.",
		"bios_release_date": "06/25/2026",
		"board_model":       "MPG X870E EDGE TI WIFI (MS-7E59)",
		"board_version":     "1.0",
		"board_serial":      "07E5910_P11B057522",
	}
	for key, expected := range want {
		value, ok := m.Data[key]
		if !ok {
			t.Errorf("Data missing %q", key)
			continue
		}
		got, ok := value.(contract.Measurement)
		if !ok {
			t.Errorf("Data[%q] = %T, want Measurement", key, value)
			continue
		}
		if got.Value != expected {
			t.Errorf("Data[%q] = %v, want %q", key, got.Value, expected)
		}
	}
	if _, ok := m.Data["uuid"]; ok {
		t.Errorf("OEM Data should not include uuid: %v", m.Data)
	}
}

func TestOEMMetadata(t *testing.T) {
	var oem OEM
	if oem.Name() != "oem" {
		t.Errorf("Name() = %q, want oem", oem.Name())
	}
	req := oem.RequiredTools()
	if len(req) != 1 || req[0] != "dmidecode" {
		t.Errorf("RequiredTools() = %v, want [dmidecode]", req)
	}
}

func TestOEMMock(t *testing.T) {
	var oem OEM
	m, err := oem.Collect(context.Background(), contract.ModeMock)
	if err != nil {
		t.Fatalf("Collect(mock) err = %v", err)
	}
	if m.Status != contract.ModuleOK {
		t.Fatalf("status = %v, want ok", m.Status)
	}
	for key, value := range m.Data {
		meas, ok := value.(contract.Measurement)
		if !ok {
			t.Errorf("Data[%q] = %T, want Measurement", key, value)
			continue
		}
		if meas.Source != "mock" {
			t.Errorf("Data[%q].Source = %q, want mock", key, meas.Source)
		}
	}
	if _, ok := m.Data["uuid"]; ok {
		t.Errorf("OEM mock Data should not include uuid: %v", m.Data)
	}
}
