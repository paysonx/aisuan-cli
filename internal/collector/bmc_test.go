package collector

import (
	"context"
	"testing"

	"aisuan/internal/contract"
)

func TestParseBMC(t *testing.T) {
	mod := parseBMC(
		readTestdata(t, "ipmitool-mc.txt"),
		readTestdata(t, "ipmitool-sdr.txt"),
		readTestdata(t, "ipmitool-sel.txt"),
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

	sensors := mod.Data["sensors"].(map[string][]contract.Record)
	if len(sensors["temperature"]) != 3 {
		t.Errorf("temperature sensors = %d, want 3", len(sensors["temperature"]))
	}
	if len(sensors["fan"]) != 2 {
		t.Errorf("fan sensors = %d, want 2", len(sensors["fan"]))
	}
	if len(sensors["power"]) != 2 {
		t.Errorf("power sensors = %d, want 2", len(sensors["power"]))
	}

	sel := mod.Data["sel_log"].(contract.Measurement)
	if sel.Status != contract.StatusOK || sel.Value == "" {
		t.Errorf("sel_log = %+v, want non-empty ok", sel)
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
}

func TestBMCMissingTool(t *testing.T) {
	mod := bmcMissingTool()

	if mod.Status != contract.ModuleError {
		t.Fatalf("module status = %q, want error", mod.Status)
	}
	for _, key := range []string{"controller", "firmware", "sel_log"} {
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
