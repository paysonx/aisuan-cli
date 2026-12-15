package collector

import (
	"context"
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

	firmware := m.Data["firmware"].(contract.Measurement)
	if got := firmware.Value.(string); got != "24.12.0-0017" {
		t.Errorf("firmware = %q, want 24.12.0-0017", got)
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
	if got := m.Data["health"].(contract.Measurement).Value.(string); got != "healthy" {
		t.Errorf("health = %q, want healthy", got)
	}
}

func TestRAIDMetadata(t *testing.T) {
	var r RAID
	if r.Name() != "raid" {
		t.Errorf("Name() = %q, want raid", r.Name())
	}
	req := r.RequiredTools()
	if len(req) != 1 || req[0] != "storcli" {
		t.Errorf("RequiredTools() = %v, want [storcli]", req)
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
	if leaf.Detail != "storcli 未安装" {
		t.Errorf("controller_model.Detail = %q, want storcli 未安装", leaf.Detail)
	}
}
