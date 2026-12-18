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

func TestParseMLXLinkOperational(t *testing.T) {
	out := `Operational Info
----------------
State                             : Active
Physical state                    : ETH_AN_FSM_ENABLE
Speed                             : 400G
Width                             : 4x

Supported Info
--------------
Speed                             : 100G
Width                             : 1x

Troubleshooting Info
--------------------
Recommendation                    : No issue was observed`
	speed, width := parseMLXLinkOperational(out)
	if speed.Status != contract.StatusOK || speed.Value != "400G" {
		t.Errorf("speed = %+v, want 400G", speed)
	}
	if width.Status != contract.StatusOK || width.Value != "4x" {
		t.Errorf("width = %+v, want 4x", width)
	}
}

func TestParseMLXLinkOperationalMissing(t *testing.T) {
	speed, width := parseMLXLinkOperational("Supported Info\nSpeed: 100G\nNo operational section")
	for name, m := range map[string]contract.Measurement{"speed": speed, "width": width} {
		if m.Status != contract.StatusUnknown || m.Value != nil {
			t.Errorf("%s = %+v, want unknown", name, m)
		}
	}
}

func TestParseMLXLinkOperationalStopsAtNextSection(t *testing.T) {
	out := `Operational Info
----------------
State                             : Active
Speed                             : 400G
Width                             : 4x

Module Info
-----------
Speed                             : 100G
Width                             : 1x`
	speed, width := parseMLXLinkOperational(out)
	if speed.Value != "400G" || width.Value != "4x" {
		t.Errorf("next section overwrote operational values: speed=%+v width=%+v", speed, width)
	}
	missing := `Operational Info
----------------
State                             : Active

Module Info
-----------
Speed                             : 100G
Width                             : 1x`
	speed, width = parseMLXLinkOperational(missing)
	if speed.Status != contract.StatusUnknown || width.Status != contract.StatusUnknown {
		t.Errorf("next section filled missing values: speed=%+v width=%+v", speed, width)
	}
}
