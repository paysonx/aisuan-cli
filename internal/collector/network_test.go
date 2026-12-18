package collector

import (
	"context"
	"errors"
	"strings"
	"testing"

	"aisuan/internal/contract"
)

func TestParsePCINetworkDevicesAllVendors(t *testing.T) {
	out := `0000:01:00.0 Ethernet controller [0200]: Mellanox Technologies MT28800 Family [ConnectX-5 Ex] [15b3:1019]
0000:03:00.0 InfiniBand controller [0207]: Mellanox Technologies MT2892 Family [ConnectX-6 Dx] [15b3:101d] (rev 01)
0000:06:00.0 Ethernet controller [0200]: Aquantia Corp. AQC107 NBase-T/IEEE 802.3bz Ethernet Controller [AQtion] [1d6a:07b1] (rev 02)
0000:07:00.0 Ethernet controller [0200]: Realtek Semiconductor Co., Ltd. RTL8126 5GbE Controller [10ec:8126] (rev 01)
0000:00:01.0 PCI bridge [0604]: Advanced Micro Devices, Inc. [AMD] Device [1022:14d8]`
	devs := parsePCINetworkDevices(out)
	if len(devs) != 4 {
		t.Fatalf("device count = %d, want 4: %+v", len(devs), devs)
	}
	if devs[0].Address != "0000:01:00.0" || devs[0].ClassCode != "0200" || devs[0].VendorID != "15b3" || devs[0].DeviceID != "1019" {
		t.Errorf("first device = %+v", devs[0])
	}
	if devs[0].Vendor != "Mellanox Technologies" || devs[0].Model != "MT28800 Family [ConnectX-5 Ex]" {
		t.Errorf("first vendor/model = %q / %q", devs[0].Vendor, devs[0].Model)
	}
	if devs[1].ClassCode != "0207" || !strings.Contains(devs[1].Model, "ConnectX-6 Dx") {
		t.Errorf("infiniband device = %+v", devs[1])
	}
	if devs[2].Address != "0000:06:00.0" || devs[2].Vendor != "Aquantia Corp." || devs[2].Model != "AQC107 NBase-T/IEEE 802.3bz Ethernet Controller [AQtion]" {
		t.Errorf("aquantia device = %+v", devs[2])
	}
	if devs[3].Vendor != "Realtek Semiconductor Co., Ltd." || devs[3].Model != "RTL8126 5GbE Controller" {
		t.Errorf("realtek device = %+v", devs[3])
	}
}

func TestParsePCILinkAndVPD(t *testing.T) {
	section := `0000:06:00.0 Ethernet controller: Aquantia Corp. AQC107
	Capabilities: [b0] Express (v2) Endpoint
		LnkCap:	Port #0, Speed 8GT/s, Width x4, ASPM L1
		LnkSta:	Speed 8GT/s, Width x1 (downgraded)
	Capabilities: [100 v2] Vital Product Data
		[PN] Part number: AQC107-A
		[EC] Engineering changes: 02
		[SN] Serial number: SN12345`
	cap, sta, pn, sn, ec := parsePCILinkAndVPD(section)
	if cap.Status != contract.StatusOK || cap.Value != "Speed 8GT/s, Width x4" {
		t.Errorf("LnkCap = %+v", cap)
	}
	if sta.Status != contract.StatusOK || !strings.Contains(sta.Value.(string), "Width x1") {
		t.Errorf("LnkSta = %+v", sta)
	}
	if pn.Value != "AQC107-A" || sn.Value != "SN12345" || ec.Value != "02" {
		t.Errorf("VPD = %+v / %+v / %+v", pn, sn, ec)
	}
}

func TestParsePCILinkAndVPDMissingIsUnknown(t *testing.T) {
	cap, sta, pn, sn, ec := parsePCILinkAndVPD("")
	for _, m := range []contract.Measurement{cap, sta, pn, sn, ec} {
		if m.Status != contract.StatusUnknown {
			t.Errorf("missing field status = %q, want unknown: %+v", m.Status, m)
		}
		if m.Value != nil {
			t.Errorf("unknown field has value %v", m.Value)
		}
	}
}

func TestParsePermanentMAC(t *testing.T) {
	mac := parsePermanentMAC(readTestdata(t, "ethtool-P-enp6s0.txt"))
	if mac.Status != contract.StatusOK || mac.Value != "48:5f:08:4d:1f:0d" {
		t.Errorf("mac = %+v", mac)
	}
}

func TestNetworkRequiredTools(t *testing.T) {
	req := (Network{}).RequiredTools()
	if len(req) != 2 || !contains(req, "ip") || !contains(req, "lspci") {
		t.Fatalf("RequiredTools() = %v, want ip and lspci", req)
	}
}

func TestParseIBStat(t *testing.T) {
	out := `CA 'mlx5_0'
	CA type: MT4123
	Number of ports: 2
	Firmware version: 16.32.1000
	Node GUID: 0x0c42a10300d7e4b8
	Port 1:
		State: Active
		Physical state: LinkUp
		Rate: 100
		Port GUID: 0x0c42a10300d7e4b8
		Link layer: Ethernet
	Port 2:
		State: Down
		Physical state: Disabled
		Rate: 10
		Port GUID: 0x0c42a10300d7e4b9
		Link layer: InfiniBand

CA 'mlx5_1'
	Number of ports: 1
	Node GUID: 0x1111222233334444
	Port 1:
		State: Polling
		Physical state: Polling
		Port GUID: 0x1111222233334445
		Link layer: Ethernet`
	devices, ports := parseIBStat(out)
	if len(devices) != 2 || len(ports) != 3 {
		t.Fatalf("devices/ports = %d/%d, want 2/3", len(devices), len(ports))
	}
	if devices[0]["rdma_device"].Value != "mlx5_0" || devices[0]["port_count"].Value != 2 || devices[0]["node_guid"].Value != "0x0c42a10300d7e4b8" {
		t.Errorf("device[0] = %+v", devices[0])
	}
	if ports[0]["port"].Value != "1" || ports[0]["state"].Value != "Active" || ports[0]["physical_state"].Value != "LinkUp" || ports[0]["port_guid"].Value != "0x0c42a10300d7e4b8" || ports[0]["link_layer"].Value != "Ethernet" {
		t.Errorf("port[0] = %+v", ports[0])
	}
	if ports[2]["rdma_device"].Value != "mlx5_1" || ports[2]["port"].Value != "1" || ports[2]["state"].Value != "Polling" {
		t.Errorf("port[2] = %+v", ports[2])
	}
}

func fakeNetworkDeps() networkDeps {
	nn := `0000:01:00.0 Ethernet controller [0200]: Mellanox Technologies MT28800 Family [ConnectX-5 Ex] [15b3:1019]
0000:01:00.1 Ethernet controller [0200]: Mellanox Technologies MT28800 Family [ConnectX-5 Ex] [15b3:1019]
0000:02:00.0 Ethernet controller [0200]: Mellanox Technologies MT2892 Family [ConnectX-6 Dx] [15b3:101d]
0000:06:00.0 Ethernet controller [0200]: Aquantia Corp. AQC107 NBase-T/IEEE 802.3bz Ethernet Controller [AQtion] [1d6a:07b1]
0000:07:00.0 Ethernet controller [0200]: Realtek Semiconductor Co., Ltd. RTL8126 5GbE Controller [10ec:8126]`
	vv := `0000:01:00.0 Ethernet controller: Mellanox ConnectX-5 Ex
		LnkCap:	Port #0, Speed 8GT/s, Width x8
		LnkSta:	Speed 8GT/s, Width x4
	Capabilities: [100 v2] Vital Product Data
		[PN] Part number: PN-CARD1
		[SN] Serial number: SN-CARD1
		[EC] Engineering changes: R1
0000:01:00.1 Ethernet controller: Mellanox ConnectX-5 Ex
		LnkCap:	Port #0, Speed 8GT/s, Width x8
		LnkSta:	Speed 8GT/s, Width x4
		[PN] Part number: PN-CARD1
		[SN] Serial number: SN-CARD1
		[EC] Engineering changes: R1
0000:02:00.0 Ethernet controller: Mellanox ConnectX-6 Dx
		LnkCap:	Port #0, Speed 16GT/s, Width x16
		LnkSta:	Speed 16GT/s, Width x16
		[PN] Part number: PN-CARD2
		[SN] Serial number: SN-CARD2
		[EC] Engineering changes: R2
0000:06:00.0 Ethernet controller: Aquantia AQC107
		LnkCap:	Port #0, Speed 8GT/s, Width x4
		LnkSta:	Speed 8GT/s, Width x1
0000:07:00.0 Ethernet controller: Realtek RTL8126
		LnkCap:	Port #0, Speed 8GT/s, Width x1
		LnkSta:	Speed 8GT/s, Width x1`
	fw := `Querying Mellanox devices firmware ...

Device #1:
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
  Device Type: ConnectX-5 Ex
  Part Number: MCX515A-CCAT
  Description: ConnectX-5 Ex EN adapter card
  PSID: MT_0000000019
  PCI Device Name: 0000:01:00.1
  Base GUID: 0c42a10300d7e4b8
  Base MAC: 0c42a103d7e4
  Versions:         Current        Available
     FW             16.32.1000     N/A
     PXE            3.6.0600       N/A
     UEFI           14.22.0000     N/A

Device #3:
----------
  Device Type: ConnectX-6 Dx
  Part Number: MCX621102AN-ADAT
  Description: ConnectX-6 Dx EN adapter card
  PSID: MT_0000000459
  PCI Device Name: 0000:02:00.0
  Base GUID: 0c42a10300d7e4c0
  Base MAC: 0c42a103d7e5
  Versions:         Current        Available
     FW             16.32.1000     N/A
     PXE            3.6.0600       N/A
     UEFI           14.22.0000     N/A`
	mst := `MST devices:
0000:01:00.0  /dev/mst/mt4123_pciconf0
0000:01:00.1  /dev/mst/mt4123_pciconf1
0000:02:00.0  /dev/mst/mt4125_pciconf0`
	cfg := `Device #1:
Configurations:                              Default       Current       Next Boot
         LINK_TYPE_P1                        ETH(2)        ETH(2)        IB(1)
         LINK_TYPE_P2                        ETH(2)        ETH(2)        ETH(2)`
	ib := `CA 'mlx5_0'
	Number of ports: 2
	Node GUID: 0x0c42a10300d7e4b8
	Port 1:
		State: Active
		Physical state: LinkUp
		Port GUID: 0x0c42a10300d7e4b8
		Link layer: Ethernet
	Port 2:
		State: Down
		Physical state: Polling
		Port GUID: 0x0c42a10300d7e4b9
		Link layer: Ethernet`

	return networkDeps{
		run: func(ctx context.Context, name string, args ...string) (string, error) {
			switch name {
			case "lspci":
				if len(args) > 0 && args[0] == "-Dnn" {
					return nn, nil
				}
				if len(args) > 0 && args[0] == "-Dvv" {
					return vv, nil
				}
			case "ethtool":
				if len(args) >= 2 && args[0] == "-P" && args[1] == "enp7s0" {
					return "Permanent address: 48:5f:08:4d:1f:0d\n", nil
				}
				return "Permanent address: 00:11:22:33:44:55\n", nil
			case "mlxfwmanager":
				return fw, nil
			case "mst":
				return mst, nil
			case "mlxconfig":
				return cfg, nil
			case "mlxlink":
				if len(args) != 4 || args[0] != "-d" || args[1] != "mlx5_0" || args[2] != "-p" {
					return "", errors.New("unexpected mlxlink args")
				}
				if args[3] == "2" {
					return "Operational Info\nSpeed : 200G\nWidth : 2x\nSupported Info\nSpeed : 100G", nil
				}
				return "Operational Info\nSpeed : 400G\nWidth : 4x\nSupported Info\nSpeed : 100G", nil
			case "ibstat":
				return ib, nil
			}
			return "", errors.New("not found")
		},
		netdevNames: func() []string { return []string{"enp7s0"} },
		netdevAddr: func(name string) string {
			if name == "enp7s0" {
				return "0000:07:00.0"
			}
			return ""
		},
		rdmaNames: func() []string { return []string{"mlx5_0"} },
		rdmaAddr: func(name string) string {
			if name == "mlx5_0" {
				return "0000:01:00.0"
			}
			return ""
		},
		isVF: func(addr string) bool { return addr == "0000:01:00.1" },
	}
}

func TestCollectNetworkUsesPCIFirstIndex(t *testing.T) {
	mod, err := collectNetwork(context.Background(), fakeNetworkDeps())
	if err != nil {
		t.Fatalf("collectNetwork() err = %v", err)
	}
	if mod.Status != contract.ModuleOK {
		t.Fatalf("status = %q, want ok", mod.Status)
	}
	nics := mod.Data["pci_nics"].([]contract.Record)
	if len(nics) != 5 {
		t.Fatalf("pci_nics len = %d, want 5", len(nics))
	}
	byAddr := map[string]contract.Record{}
	for _, n := range nics {
		byAddr[n["pci_address"].Value.(string)] = n
	}
	if byAddr["0000:06:00.0"]["interface"].Status != contract.StatusUnknown {
		t.Errorf("Aquantia interface should be unknown: %+v", byAddr["0000:06:00.0"]["interface"])
	}
	if byAddr["0000:06:00.0"]["model"].Value != "AQC107 NBase-T/IEEE 802.3bz Ethernet Controller [AQtion]" {
		t.Errorf("Aquantia model = %v", byAddr["0000:06:00.0"]["model"].Value)
	}
	if byAddr["0000:07:00.0"]["interface"].Value != "enp7s0" {
		t.Errorf("Realtek interface = %+v", byAddr["0000:07:00.0"]["interface"])
	}
	if byAddr["0000:07:00.0"]["permanent_mac"].Value != "48:5f:08:4d:1f:0d" {
		t.Errorf("Realtek permanent mac = %+v", byAddr["0000:07:00.0"]["permanent_mac"])
	}
	if byAddr["0000:01:00.0"]["rdma_device"].Value != "mlx5_0" || byAddr["0000:07:00.0"]["rdma_device"].Status != contract.StatusUnknown {
		t.Error("PCI records must reference only the RDMA device at the same BDF")
	}
	if byAddr["0000:01:00.0"]["serial_number"].Value != "SN-CARD1" {
		t.Errorf("VPD serial = %+v", byAddr["0000:01:00.0"]["serial_number"])
	}
	if _, ok := byAddr["0000:01:00.0"]["link_speed"]; ok {
		t.Errorf("link_speed must not be collected")
	}
	cxCount, ok := mod.Data["cx_count"].(contract.Measurement)
	if !ok {
		t.Fatalf("cx_count type = %T", mod.Data["cx_count"])
	}
	cxFuncs, ok := mod.Data["cx_function_count"].(contract.Measurement)
	if !ok {
		t.Fatalf("cx_function_count type = %T", mod.Data["cx_function_count"])
	}
	if cxCount.Value != 2 || cxFuncs.Value != 2 {
		t.Errorf("cx counts = %v/%v, want 2/2", cxCount.Value, cxFuncs.Value)
	}
	cards := mod.Data["cx_cards"].([]contract.Record)
	if len(cards) != 2 {
		t.Fatalf("cx_cards len = %d, want 2", len(cards))
	}
	if cards[0]["firmware_version"].Value != "16.32.1000" || cards[0]["psid"].Value != "MT_0000000019" {
		t.Errorf("card[0] firmware = %+v", cards[0])
	}
	cfgs := mod.Data["port_configs"].([]contract.Record)
	if len(cfgs) == 0 || cfgs[0]["link_type_p1"].Value != "IB(1)" {
		t.Errorf("port_configs = %+v", cfgs)
	}
	if _, ok := mod.Data["optics"]; ok {
		t.Fatal("unexpected optics")
	}
	rdmaPorts := mod.Data["rdma_ports"].([]contract.Record)
	if len(rdmaPorts) != 2 || rdmaPorts[1]["state"].Value != "Down" {
		t.Errorf("rdma_ports = %+v", rdmaPorts)
	}
	if rdmaPorts[0]["speed"].Value != "400G" || rdmaPorts[0]["width"].Value != "4x" {
		t.Errorf("port 1 speed/width = %+v / %+v", rdmaPorts[0]["speed"], rdmaPorts[0]["width"])
	}
	if rdmaPorts[1]["speed"].Value != "200G" || rdmaPorts[1]["width"].Value != "2x" {
		t.Errorf("port 2 speed/width = %+v / %+v", rdmaPorts[1]["speed"], rdmaPorts[1]["width"])
	}
}

func TestCollectNetworkSkipsMLXLinkForNonCXPorts(t *testing.T) {
	deps := networkDeps{
		run: func(ctx context.Context, name string, args ...string) (string, error) {
			switch {
			case name == "lspci" && len(args) > 0 && args[0] == "-Dnn":
				return "0000:06:00.0 Ethernet controller [0200]: Aquantia Corp. AQC107 NBase-T/IEEE 802.3bz Ethernet Controller [AQtion] [1d6a:07b1]", nil
			case name == "lspci":
				return "", nil
			case name == "ibstat":
				return "CA 'mlx5_0'\n Number of ports: 1\n Port 1:\n State: Active\n Port GUID: 0x1234\n Link layer: Ethernet", nil
			case name == "mlxlink":
				t.Fatalf("unexpected mlxlink call: %v", args)
			}
			return "", errors.New("not found")
		},
		netdevNames: func() []string { return nil },
		rdmaNames:   func() []string { return []string{"mlx5_0"} },
		rdmaAddr:    func(string) string { return "0000:06:00.0" },
	}
	mod, err := collectNetwork(context.Background(), deps)
	if err != nil || mod.Status != contract.ModuleOK {
		t.Fatalf("collectNetwork: mod=%+v err=%v", mod, err)
	}
	ports := mod.Data["rdma_ports"].([]contract.Record)
	if len(ports) != 1 || ports[0]["state"].Value != "Active" {
		t.Fatalf("ports = %+v", ports)
	}
	if _, ok := ports[0]["speed"]; ok {
		t.Errorf("non-CX port should not have speed: %+v", ports[0])
	}
}

func TestCollectNetworkMLXLinkFailureKeepsPorts(t *testing.T) {
	deps := fakeNetworkDeps()
	base := deps.run
	deps.run = func(ctx context.Context, name string, args ...string) (string, error) {
		if name == "mlxlink" {
			return "", errors.New("mlxlink unavailable")
		}
		return base(ctx, name, args...)
	}
	mod, err := collectNetwork(context.Background(), deps)
	if err != nil || mod.Status != contract.ModuleOK {
		t.Fatalf("collectNetwork: mod=%+v err=%v", mod, err)
	}
	ports := mod.Data["rdma_ports"].([]contract.Record)
	if len(ports) != 2 || ports[0]["state"].Value != "Active" {
		t.Fatalf("ports = %+v", ports)
	}
	for i, p := range ports {
		for _, key := range []string{"speed", "width"} {
			m := p[key]
			if m.Status != contract.StatusUnknown || m.Value != nil {
				t.Errorf("port %d %s = %+v, want unknown", i, key, m)
			}
		}
	}
	if !strings.Contains(strings.Join(mod.Warnings, " "), "mlxlink") {
		t.Errorf("warnings = %v, want mlxlink", mod.Warnings)
	}
}

func TestCollectNetworkLspciFailureIsError(t *testing.T) {
	deps := fakeNetworkDeps()
	deps.run = func(ctx context.Context, name string, args ...string) (string, error) {
		if name == "lspci" {
			return "", errors.New("lspci: permission denied")
		}
		return "", nil
	}
	_, err := collectNetwork(context.Background(), deps)
	if err == nil {
		t.Fatal("collectNetwork() err = nil, want error")
	}
}

func TestCollectNetworkNoDevicesIsMissing(t *testing.T) {
	deps := fakeNetworkDeps()
	deps.run = func(ctx context.Context, name string, args ...string) (string, error) {
		if name == "lspci" {
			return "", nil
		}
		return "", nil
	}
	mod, err := collectNetwork(context.Background(), deps)
	if err != nil {
		t.Fatalf("collectNetwork() err = %v", err)
	}
	if mod.Status != contract.ModuleMissing {
		t.Fatalf("status = %q, want missing", mod.Status)
	}
	if _, ok := mod.Data["optics"]; ok {
		t.Fatal("unexpected optics")
	}
	if cxCount, ok := mod.Data["cx_count"].(contract.Measurement); !ok || cxCount.Status != contract.StatusUnknown {
		t.Errorf("missing cx_count = %+v", mod.Data["cx_count"])
	}
}

func TestNetworkOptionalToolsFailButPCISucceeds(t *testing.T) {
	deps := fakeNetworkDeps()
	deps.rdmaNames = func() []string { return nil }
	deps.netdevNames = func() []string { return nil }
	deps.run = func(ctx context.Context, name string, args ...string) (string, error) {
		if name == "lspci" && len(args) > 0 && args[0] == "-Dnn" {
			return "0000:01:00.0 Ethernet controller [0200]: Mellanox Technologies MT28800 Family [ConnectX-5 Ex] [15b3:1019]", nil
		}
		if name == "lspci" {
			return "", nil
		}
		return "", errors.New("tool missing")
	}
	mod, err := collectNetwork(context.Background(), deps)
	if err != nil {
		t.Fatalf("collectNetwork() err = %v", err)
	}
	if mod.Status != contract.ModuleOK {
		t.Fatalf("status = %q, want ok", mod.Status)
	}
	if len(mod.Warnings) == 0 {
		t.Errorf("expected optional tool warnings")
	}
	cards := mod.Data["cx_cards"].([]contract.Record)
	if len(cards) != 1 || cards[0]["firmware_version"].Status != contract.StatusUnknown {
		t.Errorf("cx_cards = %+v", cards)
	}
}

func TestNetworkMockCoversFiveSectionsData(t *testing.T) {
	mod, err := (Network{}).Collect(context.Background(), contract.ModeMock)
	if err != nil || mod.Status != contract.ModuleOK {
		t.Fatalf("mock = %+v, err=%v", mod, err)
	}
	if _, ok := mod.Data["optics"]; ok {
		t.Fatal("unexpected optics")
	}
	for _, key := range []string{"pci_nics", "cx_cards", "cx_count", "cx_function_count", "rdma_devices", "rdma_ports", "port_configs"} {
		if _, ok := mod.Data[key]; !ok {
			t.Errorf("mock data missing %q", key)
		}
	}
	for _, n := range mod.Data["pci_nics"].([]contract.Record) {
		if _, ok := n["link_speed"]; ok {
			t.Errorf("mock pci_nics still has link_speed: %+v", n)
		}
	}
}

func TestNetworkCX78OfflineInventory(t *testing.T) {
	const nn = `0000:21:00.0 Ethernet controller [0200]: Mellanox Technologies MT2910 Family [ConnectX-7] [15b3:1021]
0000:21:00.1 Ethernet controller [0200]: Mellanox Technologies MT2910 Family [ConnectX-7] [15b3:1021]
0001:21:00.0 InfiniBand controller [0207]: Mellanox Technologies Device [15b3:1023]
0000:31:00.0 Ethernet controller [0200]: Mellanox Technologies Device [15b3:a2dc]
0000:32:00.0 Ethernet controller [0200]: Mellanox Technologies Device [15b3:1022]
0000:33:00.0 Ethernet controller [0200]: Mellanox Technologies Device [15b3:ffff]
0000:34:00.0 PCI bridge [0604]: Mellanox Technologies Device [15b3:1976]`
	const vv = `0000:21:00.0 Ethernet controller: Mellanox
	[SN] Serial number: SN7
0001:21:00.0 InfiniBand controller: Mellanox
	[SN] Serial number: SN8`
	const fw = `Device #1:
 Device Type: ConnectX8
 PCI Device Name: /dev/mst/mt4131_pciconf0
 Base GUID: N/A
 Versions: Current Available
 FW 40.1 40.9
Device #2:
 Device Type: ConnectX7
 PCI Device Name: 21:00.1
 Base GUID: N/A
 Versions: Current Available
 FW 28.1 28.9
Device #3:
 Device Type: BlueField3
 PCI Device Name: 33:00.0`
	const mst = `ConnectX8 /dev/mst/mt4131_pciconf0 0001:21:00.0 mlx5_8
ConnectX7 /dev/mst/mt4129_pciconf0 21:00.0 mlx5_7
ConnectX7 /dev/mst/mt4129_pciconf0.1 21:00.1 mlx5_9`
	deps := networkDeps{run: func(_ context.Context, name string, args ...string) (string, error) {
		cmd := name + " " + strings.Join(args, " ")
		switch cmd {
		case "lspci -Dnn":
			return nn, nil
		case "lspci -Dvv":
			return vv, nil
		case "mlxfwmanager --query":
			return fw, nil
		case "mst status -v":
			return mst, nil
		case "ibstat ":
			return "CA 'mlx5_8'\n Number of ports: 2\n Port 1:\n State: Down\n Port 2:\n Physical state: Polling", nil
		case "mlxlink -d mlx5_8 -p 1":
			return "Operational Info\nSpeed : 400G\nWidth : 4x\nSupported Info", nil
		case "mlxlink -d mlx5_8 -p 2":
			return "Operational Info\nSpeed : 200G\nWidth : 2x\nSupported Info", nil
		}
		if name == "mlxconfig" && len(args) == 3 && args[0] == "-d" && args[2] == "q" {
			return "Configurations: Next Boot\n LINK_TYPE_P1 IB(1)", nil
		}
		t.Fatalf("unexpected command %q", cmd)
		return "", nil
	}, rdmaNames: func() []string { return []string{"mlx5_8"} }, rdmaAddr: func(string) string { return "0001:21:00.0" }}
	mod, err := collectNetwork(context.Background(), deps)
	if err != nil || mod.Status != contract.ModuleOK {
		t.Fatalf("inventory: %v, %v", mod, err)
	}
	if len(mod.Warnings) > 0 {
		t.Errorf("unexpected warnings: %v", mod.Warnings)
	}
	if len(mod.Data["pci_nics"].([]contract.Record)) != 6 || mod.Data["cx_count"].(contract.Measurement).Value != 2 || mod.Data["cx_function_count"].(contract.Measurement).Value != 3 {
		t.Fatalf("counts: %v / %v", mod.Data["cx_count"], mod.Data["cx_function_count"])
	}
	cards := mod.Data["cx_cards"].([]contract.Record)
	if cards[0]["pci_functions"].Value != "0000:21:00.0, 0000:21:00.1" || cards[0]["serial_number"].Value != "SN7" || cards[0]["firmware_version"].Value != "28.1" {
		t.Errorf("CX7: %+v", cards[0])
	}
	if cards[1]["pci_device_name"].Value != "/dev/mst/mt4131_pciconf0" || cards[1]["firmware_version"].Value != "40.1" || cards[1]["serial_number"].Value != "SN8" {
		t.Errorf("CX8: %+v", cards[1])
	}
	if _, ok := mod.Data["optics"]; ok {
		t.Fatal("unexpected optics")
	}
	if cards[0]["base_guid"].Status != contract.StatusUnknown || cards[1]["base_guid"].Value != nil {
		t.Error("N/A is not a GUID")
	}
	ports := mod.Data["rdma_ports"].([]contract.Record)
	if len(ports) != 2 || ports[1]["speed"].Value != "200G" || ports[1]["width"].Value != "2x" {
		t.Errorf("CX8 ports = %+v", ports)
	}
}

func TestNetworkSocketDirectAndMissingMAC(t *testing.T) {
	deps := fakeNetworkDeps()
	base := deps.run
	deps.isVF = nil
	deps.run = func(ctx context.Context, name string, args ...string) (string, error) {
		if name == "ethtool" || name == "mlxfwmanager" {
			return "", errors.New("not installed")
		}
		out, err := base(ctx, name, args...)
		return strings.ReplaceAll(out, "SN-CARD2", "SN-CARD1"), err
	}
	mod, err := collectNetwork(context.Background(), deps)
	if err != nil || mod.Status != contract.ModuleOK || mod.Data["cx_count"].(contract.Measurement).Value != 1 || mod.Data["cx_function_count"].(contract.Measurement).Value != 3 {
		t.Fatalf("Socket Direct: %v %v", mod, err)
	}
	if !strings.Contains(strings.Join(mod.Warnings, " "), "ethtool") {
		t.Errorf("missing ethtool warning: %v", mod.Warnings)
	}
}

func TestParseIBStatEmptyFieldsAreNotPorts(t *testing.T) {
	devs, ports := parseIBStat("CA 'mlx5_1'\n Node GUID:\n Port 1:\n Port GUID:\n State: Down\n Physical state: Polling")
	if len(devs) != 1 || len(ports) != 1 || devs[0]["node_guid"].Status != contract.StatusUnknown || ports[0]["port_guid"].Status != contract.StatusUnknown || ports[0]["physical_state"].Value != "Polling" {
		t.Errorf("empty GUID: devices=%v, ports=%v", devs, ports)
	}
}

func TestNetworkInvalidPermanentMAC(t *testing.T) {
	for _, v := range []string{"not set", "00:00:00:00:00:00", "01:02:03", "N/A"} {
		if got := parsePermanentMAC("Permanent address: " + v); got.Status != contract.StatusUnknown || got.Value != nil {
			t.Errorf("MAC %q: %v", v, got)
		}
	}
}

func TestNetworkDistinctGUIDsWithRepeatedVPD(t *testing.T) {
	deps := fakeNetworkDeps()
	base := deps.run
	deps.run = func(ctx context.Context, name string, args ...string) (string, error) {
		out, err := base(ctx, name, args...)
		return strings.ReplaceAll(out, "SN-CARD2", "SN-CARD1"), err
	}
	mod, err := collectNetwork(context.Background(), deps)
	if err != nil {
		t.Fatal(err)
	}
	if got := mod.Data["cx_count"].(contract.Measurement).Value; got != 2 {
		t.Errorf("cards = %v, want 2", got)
	}
}
