package collector

import (
	"context"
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

func TestNetworkRequiredTools(t *testing.T) {
	tools := (Network{}).RequiredTools()
	for _, want := range []string{"ip", "lspci", "ethtool"} {
		if !contains(tools, want) {
			t.Errorf("RequiredTools() missing %q: %v", want, tools)
		}
	}
}

func TestParsePCINicsFiltersNonMellanox(t *testing.T) {
	nics := parsePCINics(readTestdata(t, "lspci-mellanox.txt"), nil)

	if len(nics) != 3 {
		t.Fatalf("pci_nics len = %d, want 3 (仅 15b3 厂商)", len(nics))
	}
	for i, n := range nics {
		if v := n["vendor"].Value; v != "Mellanox Technologies" {
			t.Errorf("pci_nics[%d].vendor = %v, want Mellanox Technologies", i, v)
		}
		if m, _ := n["model"].Value.(string); strings.Contains(m, "RTL8125") {
			t.Errorf("pci_nics[%d].model = %q, 非 Mellanox 设备不应出现", i, m)
		}
	}
}

func TestParsePCINicsVendorAndModel(t *testing.T) {
	nics := parsePCINics(readTestdata(t, "lspci-mellanox.txt"), nil)
	if len(nics) != 3 {
		t.Fatalf("pci_nics len = %d, want 3", len(nics))
	}

	if got := nics[0]["vendor"].Value; got != "Mellanox Technologies" {
		t.Errorf("vendor = %v, want Mellanox Technologies", got)
	}
	if got := nics[0]["model"].Value; got != "MT28800 Family [ConnectX-5 Ex]" {
		t.Errorf("model = %v, want MT28800 Family [ConnectX-5 Ex]", got)
	}
	// 带 (rev xx) 后缀的行同样应解析出型号。
	if got := nics[2]["model"].Value; got != "MT2892 Family [ConnectX-6 Dx]" {
		t.Errorf("model[2] = %v, want MT2892 Family [ConnectX-6 Dx]", got)
	}
	for i, n := range nics {
		for _, k := range []string{"pci_address", "model", "vendor", "interface", "link_speed"} {
			if _, ok := n[k]; !ok {
				t.Errorf("pci_nics[%d] 缺少字段 %q", i, k)
			}
		}
	}
}

func TestParsePCINicsAddressNormalization(t *testing.T) {
	nics := parsePCINics(readTestdata(t, "lspci-mellanox.txt"), nil)
	want := []string{"01:00.0", "01:00.1", "03:00.0"}
	if len(nics) != len(want) {
		t.Fatalf("pci_nics len = %d, want %d", len(nics), len(want))
	}
	for i, w := range want {
		if got := nics[i]["pci_address"].Value; got != w {
			t.Errorf("pci_nics[%d].pci_address = %v, want %q", i, got, w)
		}
	}
}

func TestParsePCINicsInterfaceMatch(t *testing.T) {
	ifaces := []contract.Record{
		{
			"name":       contract.NewMeasurement("enp1s0f0", "", "real", contract.StatusOK, ""),
			"link_speed": contract.NewMeasurement("100000Mb/s", "", "real", contract.StatusOK, ""),
		},
		{
			"name":       contract.NewMeasurement("enp3s0", "", "real", contract.StatusOK, ""),
			"link_speed": contract.NewMeasurement("25000Mb/s", "", "real", contract.StatusOK, ""),
		},
	}
	addrOf := func(name string) string {
		switch name {
		case "enp1s0f0":
			return "01:00.0"
		case "enp3s0":
			return "0000:03:00.0"
		}
		return ""
	}

	nics := parsePCINicsWithAddr(readTestdata(t, "lspci-mellanox.txt"), ifaces, addrOf)
	if len(nics) != 3 {
		t.Fatalf("pci_nics len = %d, want 3", len(nics))
	}

	if got := nics[0]["interface"].Value; got != "enp1s0f0" {
		t.Errorf("pci_nics[0].interface = %v, want enp1s0f0", got)
	}
	if got := nics[0]["link_speed"].Value; got != "100000Mb/s" {
		t.Errorf("pci_nics[0].link_speed = %v, want 100000Mb/s", got)
	}

	if got := nics[2]["interface"].Value; got != "enp3s0" {
		t.Errorf("pci_nics[2].interface = %v, want enp3s0", got)
	}
	if got := nics[2]["link_speed"].Value; got != "25000Mb/s" {
		t.Errorf("pci_nics[2].link_speed = %v, want 25000Mb/s", got)
	}

	// 01:00.1 没有对应接口 → unknown。
	if nics[1]["interface"].Status != contract.StatusUnknown {
		t.Errorf("pci_nics[1].interface.Status = %q, want unknown", nics[1]["interface"].Status)
	}
	if nics[1]["link_speed"].Status != contract.StatusUnknown {
		t.Errorf("pci_nics[1].link_speed.Status = %q, want unknown", nics[1]["link_speed"].Status)
	}
	if nics[1]["interface"].Value != nil || nics[1]["link_speed"].Value != nil {
		t.Errorf("unknown 测量值应为空: %+v / %+v", nics[1]["interface"], nics[1]["link_speed"])
	}
}

func TestCountCXCards(t *testing.T) {
	nics := parsePCINics(readTestdata(t, "lspci-mellanox.txt"), nil)
	cards, funcs := countCXCards(nics)
	if cards != 2 {
		t.Errorf("cards = %d, want 2 (01:00.0/01:00.1 属于同一张卡)", cards)
	}
	if funcs != 3 {
		t.Errorf("funcs = %d, want 3", funcs)
	}
}

func TestParsePCINicsEmpty(t *testing.T) {
	for _, in := range []string{"", "   \n  \n"} {
		nics := parsePCINics(in, nil)
		if nics == nil {
			t.Fatalf("parsePCINics(%q) 返回 nil, want 空切片", in)
		}
		if len(nics) != 0 {
			t.Errorf("parsePCINics(%q) len = %d, want 0", in, len(nics))
		}
		cards, funcs := countCXCards(nics)
		if cards != 0 || funcs != 0 {
			t.Errorf("countCXCards(%q) = (%d, %d), want (0, 0)", in, cards, funcs)
		}
	}
}

func TestNetworkMockCXCards(t *testing.T) {
	mod, err := (Network{}).Collect(context.Background(), contract.ModeMock)
	if err != nil {
		t.Fatalf("Collect(mock) err = %v", err)
	}
	if mod.Status != contract.ModuleOK {
		t.Fatalf("mock module status = %q, want ok", mod.Status)
	}

	nics, ok := mod.Data["pci_nics"].([]contract.Record)
	if !ok || len(nics) == 0 {
		t.Fatalf("mock pci_nics = %#v, want 至少一条记录", mod.Data["pci_nics"])
	}
	for i, n := range nics {
		for _, k := range []string{"pci_address", "model", "vendor", "interface", "link_speed"} {
			m, ok := n[k]
			if !ok {
				t.Errorf("mock pci_nics[%d] 缺少字段 %q", i, k)
				continue
			}
			if m.Source != "mock" {
				t.Errorf("mock pci_nics[%d].%s.Source = %q, want mock", i, k, m.Source)
			}
		}
	}

	cx := mod.Data["cx_count"].(contract.Measurement)
	if cx.Source != "mock" || cx.Status != contract.StatusOK {
		t.Errorf("mock cx_count = %+v, want source=mock status=ok", cx)
	}
	if _, ok := cx.Value.(int); !ok {
		t.Errorf("mock cx_count.Value 类型 = %T, want int", cx.Value)
	}
	fc := mod.Data["cx_function_count"].(contract.Measurement)
	if fc.Source != "mock" || fc.Status != contract.StatusOK {
		t.Errorf("mock cx_function_count = %+v, want source=mock status=ok", fc)
	}

	if ifaces, ok := mod.Data["interfaces"].([]contract.Record); !ok || len(ifaces) == 0 {
		t.Errorf("mock interfaces = %#v, want 至少一条记录", mod.Data["interfaces"])
	}
}
