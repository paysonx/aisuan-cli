package collector

import (
	"strings"
	"testing"

	"aisuan/internal/contract"
)

func TestParseNetwork(t *testing.T) {
	mod := parseNetwork(readTestdata(t, "ip-link.json"))

	if mod.Status != contract.ModuleOK {
		t.Fatalf("module status = %q, want ok", mod.Status)
	}
	ifaces := mod.Data["interfaces"].([]contract.Record)
	if len(ifaces) != 1 {
		t.Fatalf("interfaces len = %d, want 1", len(ifaces))
	}
	if ifaces[0]["name"].Value != "enp6s0" {
		t.Errorf("interfaces[0].name = %v, want enp6s0", ifaces[0]["name"].Value)
	}
}

func TestParseNetworkFiltersVirtual(t *testing.T) {
	in := `[
		{"ifname":"lo","link_type":"loopback"},
		{"ifname":"enp6s0","link_type":"ether","address":"48:5f:08:4d:1f:0d"},
		{"ifname":"veth0","link_type":"ether","linkinfo":{"info_kind":"veth"}}
	]`
	mod := parseNetwork(in)

	if mod.Status != contract.ModuleOK {
		t.Fatalf("module status = %q, want ok", mod.Status)
	}
	ifaces := mod.Data["interfaces"].([]contract.Record)
	if len(ifaces) != 1 {
		t.Fatalf("interfaces len = %d, want 1 (only enp6s0)", len(ifaces))
	}
	if ifaces[0]["name"].Value != "enp6s0" {
		t.Errorf("interfaces[0].name = %v, want enp6s0", ifaces[0]["name"].Value)
	}
}

func TestParseNetworkOnlyLoopback(t *testing.T) {
	mod := parseNetwork(`[{"ifname":"lo","link_type":"loopback"}]`)

	if mod.Status != contract.ModuleMissing {
		t.Fatalf("module status = %q, want missing", mod.Status)
	}
	ifaces := mod.Data["interfaces"].([]contract.Record)
	if len(ifaces) != 0 {
		t.Fatalf("interfaces len = %d, want 0", len(ifaces))
	}
}

func TestParseEthtoolSpeed(t *testing.T) {
	speed := parseEthtoolSpeed(readTestdata(t, "ethtool-enp6s0.txt"))
	if speed.Status != contract.StatusOK {
		t.Fatalf("speed status = %q, want ok", speed.Status)
	}
	if speed.Value != "1000Mb/s" {
		t.Errorf("speed.Value = %v, want 1000Mb/s", speed.Value)
	}
}

func TestParsePermanentMAC(t *testing.T) {
	mac := parsePermanentMAC(readTestdata(t, "ethtool-P-enp6s0.txt"))
	if mac.Status != contract.StatusOK {
		t.Fatalf("mac status = %q, want ok", mac.Status)
	}
	if mac.Value != "48:5f:08:4d:1f:0d" {
		t.Errorf("mac.Value = %v, want 48:5f:08:4d:1f:0d", mac.Value)
	}
}

func TestParsePCILink(t *testing.T) {
	bandwidth, speed := parsePCILink(readTestdata(t, "lspci.txt"), "06:00.0")

	if bandwidth.Status != contract.StatusOK {
		t.Fatalf("bandwidth status = %q, want ok", bandwidth.Status)
	}
	if !strings.Contains(bandwidth.Value.(string), "Width x4") {
		t.Errorf("bandwidth.Value = %v, want Width x4", bandwidth.Value)
	}
	if speed.Status != contract.StatusOK {
		t.Fatalf("speed status = %q, want ok", speed.Status)
	}
	if !strings.Contains(speed.Value.(string), "Width x1") {
		t.Errorf("speed.Value = %v, want Width x1", speed.Value)
	}
}
