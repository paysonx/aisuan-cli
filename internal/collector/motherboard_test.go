package collector

import (
	"context"
	"testing"

	"aisuan/internal/contract"
)

func TestParseMotherboard(t *testing.T) {
	baseboard := readTestdata(t, "dmidecode-baseboard.txt")
	bios := readTestdata(t, "dmidecode-bios.txt")
	m := parseMotherboard(baseboard, bios)

	if m.Status != contract.ModuleOK {
		t.Fatalf("status = %v, want ok", m.Status)
	}

	if got := m.Data["serial"].(contract.Measurement).Value.(string); got != "07E5910_P11B057522" {
		t.Errorf("serial = %q, want 07E5910_P11B057522", got)
	}
	if got := m.Data["vendor"].(contract.Measurement).Value.(string); got != "Micro-Star International Co., Ltd." {
		t.Errorf("vendor = %q, want Micro-Star International Co., Ltd.", got)
	}
	if got := m.Data["bios_version"].(contract.Measurement).Value.(string); got != "1.A92" {
		t.Errorf("bios_version = %q, want 1.A92", got)
	}
}

func TestMotherboardMetadata(t *testing.T) {
	var mb Motherboard
	if mb.Name() != "motherboard" {
		t.Errorf("Name() = %q, want motherboard", mb.Name())
	}
	req := mb.RequiredTools()
	if len(req) != 1 || req[0] != "dmidecode" {
		t.Errorf("RequiredTools() = %v, want [dmidecode]", req)
	}
}

func TestMotherboardMock(t *testing.T) {
	var mb Motherboard
	m, err := mb.Collect(context.Background(), contract.ModeMock)
	if err != nil {
		t.Fatalf("Collect(mock) err = %v", err)
	}
	if m.Status != contract.ModuleOK {
		t.Fatalf("status = %v, want ok", m.Status)
	}
	if got := m.Data["serial"].(contract.Measurement).Source; got != "mock" {
		t.Errorf("serial.Source = %q, want mock", got)
	}
}
