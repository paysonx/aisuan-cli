package collector

import (
	"context"
	"os"
	"path/filepath"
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

func TestBMCMissingToolModule(t *testing.T) {
	mod := bmcMissingToolModule()

	if mod.Status != contract.ModuleMissing {
		t.Fatalf("module status = %q, want missing", mod.Status)
	}
	if len(mod.Warnings) == 0 || !strings.Contains(strings.Join(mod.Warnings, "\n"), "缺少 ipmitool") {
		t.Fatalf("module warnings = %v, want 缺少 ipmitool warning", mod.Warnings)
	}
	for _, key := range []string{"controller", "firmware", "sensors", "sel_log", "fru"} {
		m := mod.Data[key].(contract.Measurement)
		if m.Status != contract.StatusUnknown {
			t.Errorf("%s.Status = %q, want unknown", key, m.Status)
		}
		if !strings.Contains(m.Detail, "缺少 ipmitool") {
			t.Errorf("%s.Detail = %q, want 缺少 ipmitool", key, m.Detail)
		}
	}
}

func TestParseBMCEmptySuccessIsMissing(t *testing.T) {
	mod := parseBMC("", "", "", "")
	if mod.Status != contract.ModuleMissing {
		t.Fatalf("module status = %q, want missing", mod.Status)
	}
}

func TestBMCCollectUnopenableDeviceIsLimited(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\necho 'Could not open device at /dev/ipmi0' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "ipmitool"), []byte(script), 0o755); err != nil {
		t.Fatalf("write fake ipmitool: %v", err)
	}
	t.Setenv("PATH", dir)

	mod, err := (BMC{}).Collect(context.Background(), contract.ModeReal)
	if err != nil {
		t.Fatalf("Collect(real) err = %v, want nil", err)
	}
	if mod.Status != contract.ModuleLimited {
		t.Fatalf("module status = %q, want limited", mod.Status)
	}
	if len(mod.Warnings) == 0 {
		t.Fatalf("module warnings empty, want warning carrying mc info error")
	}
	if !strings.Contains(strings.Join(mod.Warnings, "\n"), "Could not open device") {
		t.Errorf("warnings = %v, want to mention 'Could not open device'", mod.Warnings)
	}
}

func TestBMCCollectNoDeviceWithMissingPathIsLimited(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\necho 'Could not open device at /dev/ipmi0 or /dev/ipmi/0 or /dev/ipmidev/0: No such file or directory' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "ipmitool"), []byte(script), 0o755); err != nil {
		t.Fatalf("write fake ipmitool: %v", err)
	}
	t.Setenv("PATH", dir)

	mod, err := (BMC{}).Collect(context.Background(), contract.ModeReal)
	if err != nil {
		t.Fatalf("Collect(real) err = %v, want nil", err)
	}
	if mod.Status != contract.ModuleLimited {
		t.Fatalf("无设备节点应判定 limited（BMC 未识别/检测受限），得到 %q", mod.Status)
	}
	if !strings.Contains(strings.Join(mod.Warnings, "\n"), "Could not open device") {
		t.Errorf("warnings = %v, want to mention 'Could not open device'", mod.Warnings)
	}
}

func TestBMCCollectRealFailureIsError(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stderr string
	}{
		{"permission denied", "Could not open device at /dev/ipmi0: Permission denied"},
		{"rmcp session failure", "Error: Unable to establish IPMI v2 / RMCP+ session"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			script := "#!/bin/sh\necho '" + tc.stderr + "' >&2\nexit 1\n"
			if err := os.WriteFile(filepath.Join(dir, "ipmitool"), []byte(script), 0o755); err != nil {
				t.Fatalf("write fake ipmitool: %v", err)
			}
			t.Setenv("PATH", dir)

			mod, err := (BMC{}).Collect(context.Background(), contract.ModeReal)
			if err != nil {
				t.Fatalf("Collect(real) err = %v, want nil", err)
			}
			if mod.Status != contract.ModuleError {
				t.Fatalf("真实 ipmitool 失败应判定 error，得到 %q（warnings=%v）", mod.Status, mod.Warnings)
			}
			joined := strings.Join(mod.Warnings, "\n")
			if !strings.Contains(joined, "ipmitool mc info 失败") || !strings.Contains(joined, tc.stderr) {
				t.Errorf("warnings = %v, want to carry 'ipmitool mc info 失败' 与 stderr %q", mod.Warnings, tc.stderr)
			}
		})
	}
}

func TestBMCCollectMissingIpitoolIsMissing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	mod, err := (BMC{}).Collect(context.Background(), contract.ModeReal)
	if err != nil {
		t.Fatalf("Collect(real) err = %v, want nil", err)
	}
	if mod.Status != contract.ModuleMissing {
		t.Fatalf("module status = %q, want missing", mod.Status)
	}
	if !strings.Contains(strings.Join(mod.Warnings, "\n"), "缺少 ipmitool") {
		t.Fatalf("module warnings = %v, want 缺少 ipmitool warning", mod.Warnings)
	}
}

func TestIsCommandNotFound(t *testing.T) {
	_, err := run(context.Background(), "aisuan-definitely-not-a-command")
	if !isCommandNotFound(err) {
		t.Errorf("isCommandNotFound(err) = false, want true (err = %v)", err)
	}
}
