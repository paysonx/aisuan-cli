package collector

import (
	"context"
	"strings"
	"testing"

	"aisuan/internal/contract"
)

func TestParseBMC(t *testing.T) {
	mod := parseBMC(
		readTestdata(t, "ipmitool-mc.txt"),
		readTestdata(t, "ipmitool-sdr.txt"),
		readTestdata(t, "ipmitool-sel.txt"),
		readTestdata(t, "ipmitool-fru.txt"),
	)

	if mod.Status != contract.ModuleOK {
		t.Fatalf("module status = %q, want ok", mod.Status)
	}

	controller := mod.Data["controller"].(contract.Measurement)
	if controller.Value != "Supermicro X11DPH-T" {
		t.Errorf("controller.Value = %v, want Supermicro X11DPH-T", controller.Value)
	}

	firmware := mod.Data["firmware"].(contract.Measurement)
	if firmware.Value != "1.23" {
		t.Errorf("firmware.Value = %v, want 1.23", firmware.Value)
	}

	sensors := mod.Data["sensors"].(contract.Measurement)
	if sensors.Status != contract.StatusOK {
		t.Fatalf("sensors.Status = %q, want ok", sensors.Status)
	}
	sdrText, _ := sensors.Value.(string)
	for _, want := range []string{"CPU1 Temp", "FAN1", "PS1 Input Power", "PS1 Status"} {
		if !strings.Contains(sdrText, want) {
			t.Errorf("sensors raw output missing %q:\n%s", want, sdrText)
		}
	}

	sel := mod.Data["sel_log"].(contract.Measurement)
	if sel.Status != contract.StatusOK || sel.Value == "" {
		t.Errorf("sel_log = %+v, want non-empty ok", sel)
	}
	if selText, _ := sel.Value.(string); !strings.Contains(selText, "Power Unit #0") {
		t.Errorf("sel_log raw output missing event line:\n%s", selText)
	}

	fru := mod.Data["fru"].(contract.Measurement)
	if fru.Status != contract.StatusOK {
		t.Fatalf("fru.Status = %q, want ok", fru.Status)
	}
	if fruText, _ := fru.Value.(string); !strings.Contains(fruText, "Board Product") || !strings.Contains(fruText, "X11DPH-T") {
		t.Errorf("fru raw output missing fields:\n%s", fruText)
	}
}

func TestBMCMetadata(t *testing.T) {
	c := BMC{}
	if c.Name() != "bmc" {
		t.Errorf("Name() = %q, want bmc", c.Name())
	}
	if !contains(c.RequiredTools(), "ipmitool") {
		t.Errorf("RequiredTools() missing ipmitool")
	}
}

func TestBMCMock(t *testing.T) {
	mod, err := (BMC{}).Collect(context.Background(), contract.ModeMock)
	if err != nil {
		t.Fatalf("Collect(mock) err = %v", err)
	}
	if mod.Status != contract.ModuleOK {
		t.Errorf("mock module status = %q, want ok", mod.Status)
	}
	controller := mod.Data["controller"].(contract.Measurement)
	if controller.Source != "mock" {
		t.Errorf("mock controller.Source = %q, want mock", controller.Source)
	}
	for _, key := range []string{"sensors", "sel_log", "fru"} {
		m := mod.Data[key].(contract.Measurement)
		if m.Source != "mock" || m.Status != contract.StatusOK {
			t.Errorf("mock %s = %+v, want ok mock measurement", key, m)
		}
	}
}

func TestBMCMissingTool(t *testing.T) {
	mod := bmcMissingTool()

	if mod.Status != contract.ModuleError {
		t.Fatalf("module status = %q, want error", mod.Status)
	}
	for _, key := range []string{"controller", "firmware", "sensors", "sel_log", "fru"} {
		m := mod.Data[key].(contract.Measurement)
		if m.Status != contract.StatusError {
			t.Errorf("%s.Status = %q, want error", key, m.Status)
		}
		if m.Detail != "ipmitool 未安装" {
			t.Errorf("%s.Detail = %q, want ipmitool 未安装", key, m.Detail)
		}
	}
}

func TestIsCommandNotFound(t *testing.T) {
	_, err := run(context.Background(), "aisuan-definitely-not-a-command")
	if !isCommandNotFound(err) {
		t.Errorf("isCommandNotFound(err) = false, want true (err = %v)", err)
	}
}
