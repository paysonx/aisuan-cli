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
	if len(disks) != 5 {
		t.Fatalf("disks len = %d, want 5", len(disks))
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

	nvme := disks[3]
	if nvme["name"].Value != "nvme0n1" {
		t.Errorf("disks[3].name = %v, want nvme0n1", nvme["name"].Value)
	}
	if nvme["interface"].Value != "nvme" {
		t.Errorf("disks[3].interface = %v, want nvme", nvme["interface"].Value)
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
}

func TestParseSMARTNVMe(t *testing.T) {
	serial, poH, temp, errs := parseSMART(readTestdata(t, "smartctl-nvme0n1.txt"))

	if serial != "ZTC84T0AB2551200FP" {
		t.Errorf("serial = %q, want ZTC84T0AB2551200FP", serial)
	}
	if poH.Value != 4460 {
		t.Errorf("power_on_hours = %v, want 4460", poH.Value)
	}
	if temp.Value != 27 {
		t.Errorf("temperature = %v, want 27", temp.Value)
	}
	if errs.Value != 0 {
		t.Errorf("smart_errors = %v, want 0", errs.Value)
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
