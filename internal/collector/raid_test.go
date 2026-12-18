package collector

import (
	"context"
	"strings"
	"testing"

	"aisuan/internal/contract"
)

func TestParseRAID(t *testing.T) {
	out := readTestdata(t, "storcli-show.txt")
	m := parseRAID(out)

	if m.Status != contract.ModuleOK {
		t.Fatalf("status = %v, want ok", m.Status)
	}

	controller := m.Data["controller_model"].(contract.Measurement)
	if got := controller.Value.(string); got != "AVAGO MegaRAID SAS 9361-8i" {
		t.Errorf("controller_model = %q, want AVAGO MegaRAID SAS 9361-8i", got)
	}

	serial := m.Data["serial_number"].(contract.Measurement)
	if got := serial.Value.(string); got != "SK01234567" {
		t.Errorf("serial_number = %q, want SK01234567", got)
	}

	firmware := m.Data["firmware_version"].(contract.Measurement)
	if got := firmware.Value.(string); got != "4.680.00-8446" {
		t.Errorf("firmware_version = %q, want 4.680.00-8446", got)
	}

	packageBuild := m.Data["firmware_package_build"].(contract.Measurement)
	if got := packageBuild.Value.(string); got != "24.12.0-0017" {
		t.Errorf("firmware_package_build = %q, want 24.12.0-0017", got)
	}

	vds := m.Data["logical_drives"].([]contract.Record)
	if len(vds) != 2 {
		t.Fatalf("logical_drives len = %d, want 2", len(vds))
	}
	if got := vds[0]["raid_level"].Value.(string); got != "RAID1" {
		t.Errorf("logical_drives[0].raid_level = %q, want RAID1", got)
	}
	if got := vds[0]["size"].Value.(string); got != "558.912 GB" {
		t.Errorf("logical_drives[0].size = %q, want 558.912 GB", got)
	}

	pds := m.Data["physical_drives"].([]contract.Record)
	if len(pds) != 2 {
		t.Fatalf("physical_drives len = %d, want 2", len(pds))
	}
	if got := pds[0]["slot"].Value.(string); got != "8:0" {
		t.Errorf("physical_drives[0].slot = %q, want 8:0", got)
	}
	if got := pds[0]["model"].Value.(string); got != "WD6003FFBX-68K9LN0" {
		t.Errorf("physical_drives[0].model = %q, want WD6003FFBX-68K9LN0", got)
	}

	if got := m.Data["raid_level"].(contract.Measurement).Value.(string); got != "RAID1" {
		t.Errorf("raid_level = %q, want RAID1", got)
	}
	if got := m.Data["controller_status"].(contract.Measurement).Value.(string); got != "Optimal" {
		t.Errorf("controller_status = %q, want Optimal", got)
	}
}

func TestParseVirtualDrivesSkipsMalformedRows(t *testing.T) {
	raw := "Virtual Drives :\n==============\n" +
		"0/0 RAID1 Optl RW Yes RWBD - ON\n" + // 8 段，缺 Size
		"0/0 RAID1 Optl RW Yes RWBD - ON 558.912\n" + // 9 段，缺单位
		"0/0 RAID1 Optl RW Yes RWBD - ON 558.912 GB\n" + // 10 段，缺 Name
		"0/0 RAID1 Optl RW Yes RWBD - ON 558.912 GB VD0\n" +
		"\nPhysical Drives :\n==============\n"
	vds := parseVirtualDrives(raw)
	if len(vds) != 2 {
		t.Fatalf("len(vds) = %d, want 2 (8/9-field rows skipped)", len(vds))
	}
	if got := vds[0]["name"].Value.(string); got != "" {
		t.Errorf("10-field row name = %q, want empty", got)
	}
	if got := vds[1]["name"].Value.(string); got != "VD0" {
		t.Errorf("11-field row name = %q, want VD0", got)
	}
}

func TestParseRAIDHealthUsesControllerStatus(t *testing.T) {
	m := parseRAID(readTestdata(t, "storcli-show.txt"))
	if got := m.Data["controller_status"].(contract.Measurement).Value.(string); got != "Optimal" {
		t.Fatalf("controller_status = %q, want Optimal", got)
	}

	raw := "Product Name = RAID Controller\nController Status = Needs attention\n\nVirtual Drives :\n==============\n------------------------------------------------------------------------------\nDG/VD TYPE  State Access Consist Cache Cac sCC      Size Name\n------------------------------------------------------------------------------\n0/0   RAID1 Optl  RW     Yes     RWBD  -   ON  558.912 GB VD0\n\nPhysical Drives :\n==============\n-------------------------------------------------------------------------------\nEID:Slt DID State DG      Size Intf Med SED PI SeSz Model Sp\n-------------------------------------------------------------------------------\n8:0      14 Onln   0 558.912 GB SATA HDD N   N  512B WD6003FFBX-68K9LN0 U\n"
	m = parseRAID(raw)
	if got := m.Data["controller_status"].(contract.Measurement).Value.(string); got != "Needs attention" {
		t.Errorf("controller_status = %q, want raw Controller Status value Needs attention", got)
	}

	raw = strings.Replace(readTestdata(t, "storcli-show.txt"), "Controller Status = Optimal\n", "", 1)
	m = parseRAID(raw)
	if got := m.Data["controller_status"].(contract.Measurement).Value.(string); got != "" {
		t.Errorf("controller_status = %q, want empty when Controller Status is absent (no fallback)", got)
	}
}

func TestRAIDMetadata(t *testing.T) {
	var r RAID
	if r.Name() != "raid" {
		t.Errorf("Name() = %q, want raid", r.Name())
	}
	req := r.RequiredTools()
	if len(req) != 1 || req[0] != "storcli64" {
		t.Errorf("RequiredTools() = %v, want [storcli64]", req)
	}
}

func TestRAIDMock(t *testing.T) {
	var r RAID
	m, err := r.Collect(context.Background(), contract.ModeMock)
	if err != nil {
		t.Fatalf("Collect(mock) err = %v", err)
	}
	if m.Status != contract.ModuleOK {
		t.Fatalf("status = %v, want ok", m.Status)
	}
	if got := m.Data["controller_model"].(contract.Measurement).Source; got != "mock" {
		t.Errorf("controller_model.Source = %q, want mock", got)
	}
	if got := m.Data["serial_number"].(contract.Measurement).Value; got != "SK01234567" {
		t.Errorf("serial_number = %v, want SK01234567", got)
	}
	if got := m.Data["firmware_version"].(contract.Measurement).Value; got != "4.680.00-8446" {
		t.Errorf("firmware_version = %v, want 4.680.00-8446", got)
	}
	if got := m.Data["firmware_package_build"].(contract.Measurement).Value; got != "24.12.0-0017" {
		t.Errorf("firmware_package_build = %v, want 24.12.0-0017", got)
	}
	pds := m.Data["physical_drives"].([]contract.Record)
	if len(pds) != 2 {
		t.Fatalf("mock physical_drives len = %d, want 2", len(pds))
	}
	for i, pd := range pds {
		if got := pd["model"].Value; got != "WD6003FFBX-68K9LN0" {
			t.Errorf("physical_drives[%d].model = %v, want WD6003FFBX-68K9LN0", i, got)
		}
		if got := pd["size"].Value; got != "558.912 GB" {
			t.Errorf("physical_drives[%d].size = %v, want 558.912 GB", i, got)
		}
		if got := pd["state"].Value; got != "Onln" {
			t.Errorf("physical_drives[%d].state = %v, want Onln", i, got)
		}
	}
	if got := pds[0]["slot"].Value; got != "8:0" {
		t.Errorf("physical_drives[0].slot = %v, want 8:0", got)
	}
	if got := pds[1]["slot"].Value; got != "8:1" {
		t.Errorf("physical_drives[1].slot = %v, want 8:1", got)
	}
}

func TestRAIDMissingTool(t *testing.T) {
	m := raidMissingTool()
	if m.Status != contract.ModuleError {
		t.Fatalf("status = %v, want error", m.Status)
	}
	leaf := m.Data["controller_model"].(contract.Measurement)
	if leaf.Status != contract.StatusError {
		t.Errorf("controller_model.Status = %v, want error", leaf.Status)
	}
	if leaf.Detail != "storcli64 未安装" {
		t.Errorf("controller_model.Detail = %q, want storcli64 未安装", leaf.Detail)
	}
}
