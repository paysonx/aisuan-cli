package collector

import (
	"strings"
	"testing"

	"aisuan/internal/contract"
)

func TestParseMLXFWManager(t *testing.T) {
	out := `Device #1:
----------
  Device Type: ConnectX-5 Ex
  Part Number: MCX515A-CCAT
  Description: ConnectX-5 Ex EN adapter card
  PSID: MT_0000000019
  PCI Device Name: 0000:01:00.0
  Base GUID: 0c42a10300d7e4b8
  Base MAC: 0c42a103d7e4
  Versions:         Current        Available
     FW             16.32.1000     N/A
     PXE            3.6.0600       N/A
     UEFI           14.22.0000     N/A

Device #2:
----------
  Device Type: ConnectX-6 Dx
  Part Number: MCX621102AN-ADAT
  Description: ConnectX-6 Dx EN adapter card
  PSID: MT_0000000459
  PCI Device Name: 03:00.0
  Base GUID: 0c42a10300d7e4c0
  Base MAC: 0c42a103d7e5
  Versions:         Current        Available
     FW             16.32.1000     16.33.0000
     PXE            N/A            N/A
     UEFI           N/A            N/A`
	got := parseMLXFWManager(out)
	if len(got) != 2 {
		t.Fatalf("parsed devices = %d, want 2: %+v", len(got), got)
	}
	first, ok := got["0000:01:00.0"]
	if !ok {
		t.Fatalf("missing full BDF key: %+v", got)
	}
	if first.DeviceType != "ConnectX-5 Ex" || first.PartNumber != "MCX515A-CCAT" || first.PSID != "MT_0000000019" || first.BaseGUID != "0c42a10300d7e4b8" || first.BaseMAC != "0c42a103d7e4" {
		t.Errorf("first = %+v", first)
	}
	if first.FirmwareVersion != "16.32.1000" || first.PXEVersion != "3.6.0600" || first.UEFIVersion != "14.22.0000" {
		t.Errorf("first versions = %+v", first)
	}
	second := got["0000:03:00.0"]
	if second.FirmwareVersion != "16.32.1000" || second.PXEVersion != "N/A" {
		t.Errorf("second versions = %+v", second)
	}
}

func TestParseMLXConfigUsesNextBoot(t *testing.T) {
	out := `Configurations:                              Default       Current       Next Boot
         LINK_TYPE_P1                        ETH(2)        ETH(2)        IB(1)
         LINK_TYPE_P2                        IB(1)         ETH(2)        ETH(2)`
	p1, p2 := parseMLXConfig(out)
	if p1.Status != contract.StatusOK || p1.Value != "IB(1)" {
		t.Errorf("p1 = %+v, want IB(1) from Next Boot", p1)
	}
	if p2.Status != contract.StatusOK || p2.Value != "ETH(2)" {
		t.Errorf("p2 = %+v, want ETH(2) from Next Boot", p2)
	}
}

func TestParseMLXLinkModuleOnlyStaticFields(t *testing.T) {
	out := `{"Module Info":{"Identifier":"QSFP28","Compliance":"100GbE","Cable Type":"Optical","Vendor Name":"Mellanox","Vendor Part Number":"MOD-PN","Vendor Serial Number":"MOD-SN","Rev":"A1","Wavelength [nm]":"1310","Transfer Distance [m]":"10","Temperature [C]":"40","Module State":"Online"}}`
	got := parseMLXLinkModule(out)
	want := map[string]string{
		"module_type":          "QSFP28",
		"compliance":           "100GbE",
		"cable_type":           "Optical",
		"vendor_name":          "Mellanox",
		"module_part_number":   "MOD-PN",
		"module_serial_number": "MOD-SN",
		"revision":             "A1",
		"wavelength_nm":        "1310",
		"transfer_distance_m":  "10",
	}
	if len(got) != 9 {
		t.Fatalf("field count = %d, want 9: %+v", len(got), got)
	}
	for k, v := range want {
		m, ok := got[k]
		if !ok || m.Status != contract.StatusOK || m.Value != v {
			t.Errorf("%s = %+v, want %q", k, m, v)
		}
	}
	for _, bad := range []string{"temperature", "module_state"} {
		if _, ok := got[bad]; ok {
			t.Errorf("diagnostic field %q must not be parsed", bad)
		}
	}
}

func TestParseMLXLinkModuleInvalidJSON(t *testing.T) {
	got := parseMLXLinkModule("not json")
	if len(got) != 9 {
		t.Fatalf("invalid JSON should still return 9 unknown fields: %+v", got)
	}
	for k, m := range got {
		if m.Status != contract.StatusUnknown || m.Value != nil {
			t.Errorf("%s = %+v, want unknown", k, m)
		}
	}
}

func TestParseMSTDevices(t *testing.T) {
	out := `MST modules:
------------
    MST PCI configuration space -> /dev/mst/mt4123_pciconf0
PCI devices:
------------
0000:01:00.0  /dev/mst/mt4123_pciconf0
03:00.0       /dev/mst/mt4125_pciconf0`
	got := parseMSTDevices(out)
	if len(got) != 2 {
		t.Fatalf("mst map = %+v, want 2", got)
	}
	if got["0000:01:00.0"] != "/dev/mst/mt4123_pciconf0" || got["0000:03:00.0"] != "/dev/mst/mt4125_pciconf0" {
		t.Errorf("mst map = %+v", got)
	}
}

func TestParseMLXConfigMissing(t *testing.T) {
	p1, p2 := parseMLXConfig("no link type here")
	if p1.Status != contract.StatusUnknown || p2.Status != contract.StatusUnknown {
		t.Errorf("missing config = %+v / %+v, want unknown", p1, p2)
	}
	if strings.Contains(p1.Detail, "LINK") == false {
		t.Errorf("missing detail = %q", p1.Detail)
	}
}

func TestParseMLXConfigDoesNotGuessCurrent(t *testing.T) {
	for _, out := range []string{"Configurations: Default Current\n LINK_TYPE_P1 ETH(2) IB(1)", "Configurations: Default Current Next Boot\n LINK_TYPE_P1 ETH(2) IB(1)"} {
		if p1, _ := parseMLXConfig(out); p1.Status != contract.StatusUnknown {
			t.Errorf("missing Next Boot: %+v", p1)
		}
	}
	if p1, _ := parseMLXConfig("Configurations: Next Boot\n * LINK_TYPE_P1 ETH(2)"); p1.Value != "ETH(2)" {
		t.Errorf("single column: %+v", p1)
	}
}

func TestParseMLXLinkModuleIsolatesModuleAssets(t *testing.T) {
	out := `{"result":{"output":[{"Device Info":{"Serial Number":"CARD-SN","Part Number":"CARD-PN"}},{"Module Info":{"Identifier":"OSFP","Wavelength [nm]":850}}]}}`
	got := parseMLXLinkModule(out)
	if got["module_type"].Value != "OSFP" || got["wavelength_nm"].Value != "850" || got["module_serial_number"].Value != nil || got["module_part_number"].Value != nil {
		t.Errorf("module info: %+v", got)
	}
	if got := parseMLXLinkModule(`{"Device Info":{"Serial Number":"CARD-SN"}}`); got["module_serial_number"].Value != nil {
		t.Error("board serial leaked into module assets")
	}
}
