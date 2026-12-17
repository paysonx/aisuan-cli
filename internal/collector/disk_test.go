package collector

import (
	"testing"

	"aisuan/internal/contract"
)

func TestParseDisks(t *testing.T) {
	mod := parseDisks(readTestdata(t, "lsblk.json"))

	if mod.Status != contract.ModuleOK {
		t.Fatalf("module status = %q, want ok", mod.Status)
	}
	disks := mod.Data["disks"].([]contract.Record)
	if len(disks) != 4 {
		t.Fatalf("disks len = %d, want 4 (usb excluded)", len(disks))
	}
	for _, d := range disks {
		if d["name"].Value == "sdc" {
			t.Errorf("usb disk sdc should be excluded")
		}
	}

	d0 := disks[0]
	if d0["name"].Value != "sda" {
		t.Errorf("disks[0].name = %v, want sda", d0["name"].Value)
	}
	if d0["model"].Value != "SSD" {
		t.Errorf("disks[0].model = %v, want SSD", d0["model"].Value)
	}
	if d0["capacity"].Value != int64(256060514304) {
		t.Errorf("disks[0].capacity = %v, want 256060514304", d0["capacity"].Value)
	}
	if d0["serial"].Value != "S7HUNJOX10201103737#" {
		t.Errorf("disks[0].serial = %v", d0["serial"].Value)
	}
	if d0["interface"].Value != "sata" {
		t.Errorf("disks[0].interface = %v, want sata", d0["interface"].Value)
	}
	if d0["firmware"].Value != "01A2" {
		t.Errorf("disks[0].firmware = %v, want 01A2", d0["firmware"].Value)
	}

	var nvme contract.Record
	for _, d := range disks {
		if d["name"].Value == "nvme0n1" {
			nvme = d
		}
	}
	if nvme == nil {
		t.Fatalf("missing nvme0n1")
	}
	if nvme["interface"].Value != "nvme" {
		t.Errorf("nvme0n1.interface = %v, want nvme", nvme["interface"].Value)
	}
}

func TestAttachSMART(t *testing.T) {
	mod := parseDisks(readTestdata(t, "lsblk.json"))
	attachSMART(mod, readTestdata(t, "smartctl.txt"))

	disks := mod.Data["disks"].([]contract.Record)
	d0 := disks[0]
	if d0["power_on_hours"].Value != 1198 {
		t.Errorf("sda power_on_hours = %v, want 1198", d0["power_on_hours"].Value)
	}
	if d0["temperature"].Value != 32 {
		t.Errorf("sda temperature = %v, want 32", d0["temperature"].Value)
	}
	if d0["smart_errors"].Value != 0 {
		t.Errorf("sda smart_errors = %v, want 0", d0["smart_errors"].Value)
	}
	if d0["power_on_hours"].Status != contract.StatusOK {
		t.Errorf("sda power_on_hours status = %q, want ok", d0["power_on_hours"].Status)
	}
	if d0["power_cycles"].Value != 255 {
		t.Errorf("sda power_cycles = %v, want 255", d0["power_cycles"].Value)
	}
	if d0["unsafe_shutdowns"].Value != 3 {
		t.Errorf("sda unsafe_shutdowns = %v, want 3", d0["unsafe_shutdowns"].Value)
	}
	if d0["smart_test_result"].Value != "PASSED" {
		t.Errorf("sda smart_test_result = %v, want PASSED", d0["smart_test_result"].Value)
	}
}

func TestParseSMARTNVMe(t *testing.T) {
	info := parseSMART(readTestdata(t, "smartctl-nvme0n1.txt"))

	if info.serial != "ZTC84T0AB2551200FP" {
		t.Errorf("serial = %q, want ZTC84T0AB2551200FP", info.serial)
	}
	if info.powerOnHours.Value != 4460 {
		t.Errorf("power_on_hours = %v, want 4460", info.powerOnHours.Value)
	}
	if info.powerCycles.Value != 263 {
		t.Errorf("power_cycles = %v, want 263", info.powerCycles.Value)
	}
	if info.unsafeShutdowns.Value != 85 {
		t.Errorf("unsafe_shutdowns = %v, want 85", info.unsafeShutdowns.Value)
	}
	if info.temperature.Value != 27 {
		t.Errorf("temperature = %v, want 27", info.temperature.Value)
	}
	if info.smartErrors.Value != 0 {
		t.Errorf("smart_errors = %v, want 0", info.smartErrors.Value)
	}
	if info.smartTestResult.Value != "PASSED" {
		t.Errorf("smart_test_result = %v, want PASSED", info.smartTestResult.Value)
	}
}

func TestParseSMARTFailed(t *testing.T) {
	info := parseSMART("Serial Number: X\nSMART overall-health self-assessment test result: FAILED!\n")
	if info.smartTestResult.Value != "不合格" {
		t.Errorf("smart_test_result = %v, want 不合格", info.smartTestResult.Value)
	}
	if info.smartTestResult.Status != contract.StatusOK {
		t.Errorf("smart_test_result status = %q, want ok", info.smartTestResult.Status)
	}
}

func TestParseDisksEmpty(t *testing.T) {
	mod := parseDisks(`{"blockdevices":[]}`)

	if mod.Status != contract.ModuleMissing {
		t.Fatalf("module status = %q, want missing", mod.Status)
	}
	disks := mod.Data["disks"].([]contract.Record)
	if len(disks) != 0 {
		t.Fatalf("disks len = %d, want 0", len(disks))
	}
}

func TestParseDisksAllUSB(t *testing.T) {
	mod := parseDisks(`{"blockdevices":[{"name":"sdc","tran":"usb"}]}`)
	if mod.Status != contract.ModuleMissing {
		t.Fatalf("module status = %q, want missing", mod.Status)
	}
	disks := mod.Data["disks"].([]contract.Record)
	if len(disks) != 0 {
		t.Fatalf("disks len = %d, want 0", len(disks))
	}
}
