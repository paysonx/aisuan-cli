package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"aisuan/internal/contract"
)

func renderOne(t *testing.T, name string, m *contract.Module) string {
	t.Helper()
	var buf bytes.Buffer
	renderReport(&buf, &contract.Report{Modules: map[string]*contract.Module{name: m}})
	return buf.String()
}

func hasInOrder(t *testing.T, out string, parts ...string) {
	t.Helper()
	start := 0
	for _, p := range parts {
		rel := strings.Index(out[start:], p)
		if rel < 0 {
			t.Errorf("output missing %q after offset %d\n%s", p, start, out)
			return
		}
		start += rel + len(p)
	}
}

func TestRenderCPUHorizontal(t *testing.T) {
	cpu := func(socket string, model contract.Measurement, empty bool) contract.Record {
		if empty {
			return contract.Record{
				"socket":          contract.NewMeasurement(socket, "", "real", contract.StatusOK, ""),
				"model":           contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未安装"),
				"manufacturer":    contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未安装"),
				"family":          contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未安装"),
				"cores":           contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未安装"),
				"threads":         contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未安装"),
				"logical_threads": contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未安装"),
				"core_count":      contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未安装"),
				"core_enabled":    contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未安装"),
				"thread_count":    contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未安装"),
				"thread_enabled":  contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未安装"),
				"max_clock_mhz":   contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未安装"),
				"min_clock_mhz":   contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未安装"),
			}
		}
		return contract.Record{
			"socket":          contract.NewMeasurement(socket, "", "real", contract.StatusOK, ""),
			"model":           model,
			"manufacturer":    contract.NewMeasurement("Advanced Micro Devices, Inc.", "", "real", contract.StatusOK, ""),
			"family":          contract.NewMeasurement("Zen", "", "real", contract.StatusOK, ""),
			"cores":           contract.NewMeasurement(16, "", "real", contract.StatusOK, ""),
			"threads":         contract.NewMeasurement(2, "", "real", contract.StatusOK, ""),
			"logical_threads": contract.NewMeasurement(32, "", "real", contract.StatusOK, ""),
			"core_count":      contract.NewMeasurement(96, "", "real", contract.StatusOK, ""),
			"core_enabled":    contract.NewMeasurement(96, "", "real", contract.StatusOK, ""),
			"thread_count":    contract.NewMeasurement(192, "", "real", contract.StatusOK, ""),
			"thread_enabled":  contract.NewMeasurement(192, "", "real", contract.StatusOK, ""),
			"max_clock_mhz":   contract.NewMeasurement(5752.0, "", "real", contract.StatusOK, ""),
			"min_clock_mhz":   contract.NewMeasurement(600.0, "", "real", contract.StatusOK, ""),
		}
	}
	mod := &contract.Module{
		Status: contract.ModuleOK,
		Data: map[string]any{
			"cpus": []contract.Record{
				cpu("CPU0", contract.NewMeasurement("AMD Ryzen 9 9950X3D 16-Core Processor", "", "real", contract.StatusOK, ""), false),
				cpu("CPU1", contract.Measurement{}, true),
			},
			"model":         contract.NewMeasurement("AMD Ryzen 9 9950X3D 16-Core Processor", "", "real", contract.StatusOK, ""),
			"sockets":       contract.NewMeasurement(2, "", "real", contract.StatusOK, ""),
			"cores":         contract.NewMeasurement(16, "", "real", contract.StatusOK, ""),
			"threads":       contract.NewMeasurement(2, "", "real", contract.StatusOK, ""),
			"total_cores":   contract.NewMeasurement(16, "", "real", contract.StatusOK, ""),
			"total_threads": contract.NewMeasurement(32, "", "real", contract.StatusOK, ""),
			"max_clock_mhz": contract.NewMeasurement(5752.0, "", "real", contract.StatusOK, ""),
			"min_clock_mhz": contract.NewMeasurement(600.0, "", "real", contract.StatusOK, ""),
		},
	}
	out := renderOne(t, "cpu", mod)
	hasInOrder(t, out, "插槽", "处理器型号", "制造商", "家族", "每路核心数", "每路线程数", "核心总数", "启用核心数", "线程总数", "启用线程数", "最高频率 (MHz)", "最低频率 (MHz)")
	hasInOrder(t, out, "CPU0", "AMD Ryzen 9 9950X3D 16-Core Processor", "Advanced Micro Devices, Inc.", "Zen", "16", "2", "96", "96", "192", "192", "5752", "600")
	hasInOrder(t, out, "CPU1", "-", "-", "-", "-", "-", "-", "-", "-", "-", "-")
	hasInOrder(t, out, "总核心数", "16", "总线程数", "32")
	if strings.Contains(out, "base_clock_mhz") {
		t.Errorf("unexpected base_clock_mhz in output:\n%s", out)
	}
}

func TestRenderDiskHumanSize(t *testing.T) {
	mod := &contract.Module{
		Status: contract.ModuleOK,
		Data: map[string]any{
			"disks": []contract.Record{{
				"name":              contract.NewMeasurement("sda", "", "real", contract.StatusOK, ""),
				"model":             contract.NewMeasurement("SSD", "", "real", contract.StatusOK, ""),
				"serial":            contract.NewMeasurement("S7HUNJOX10201103737#", "", "real", contract.StatusOK, ""),
				"capacity":          contract.NewMeasurement(int64(256060514304), "B", "real", contract.StatusOK, ""),
				"interface":         contract.NewMeasurement("sata", "", "real", contract.StatusOK, ""),
				"firmware":          contract.NewMeasurement("01A2", "", "real", contract.StatusOK, ""),
				"power_on_hours":    contract.NewMeasurement(1198, "h", "real", contract.StatusOK, ""),
				"power_cycles":      contract.NewMeasurement(255, "", "real", contract.StatusOK, ""),
				"unsafe_shutdowns":  contract.NewMeasurement(3, "", "real", contract.StatusOK, ""),
				"temperature":       contract.NewMeasurement(32, "C", "real", contract.StatusOK, ""),
				"smart_test_result": contract.NewMeasurement("PASSED", "", "real", contract.StatusOK, ""),
			}},
		},
	}
	out := renderOne(t, "disk", mod)
	hasInOrder(t, out, "设备名", "型号", "序列号", "容量", "传输接口", "固件版本", "通电时间", "通电次数", "不正常关机次数", "温度", "SMART 测试结果")
	if strings.Contains(out, "SMART 错误数") {
		t.Errorf("disk output should not include SMART 错误数:\n%s", out)
	}
	if strings.Contains(out, "SMART 统计") {
		t.Errorf("disk should render one merged table:\n%s", out)
	}
	hasInOrder(t, out, "sda", "SSD", "238.5G", "sata", "01A2", "1198 h", "255", "3", "32 C", "PASSED")
	if !strings.Contains(out, "238.5G") {
		t.Errorf("output missing human size 238.5G:\n%s", out)
	}
}

func TestRenderNetworkEmptySections(t *testing.T) {
	for _, status := range []contract.ModuleStatus{contract.ModuleOK, contract.ModuleMissing} {
		out := renderOne(t, "network", &contract.Module{Status: status})
		hasInOrder(t, out,
			"基础网卡", "PCI 地址", "厂商", "型号", "网络接口", "永久 MAC", "PCIe 链路",
			"CX 网卡", "设备类型", "序列号", "部件号", "固件 / PXE / UEFI", "RDMA 设备", "下次启动协议")
		if strings.Contains(out, "光模块") || strings.Count(out, "┌") != 2 {
			t.Error("expected two network tables")
		}
	}
	if out := renderOne(t, "network", &contract.Module{Status: contract.ModuleError}); strings.Contains(out, "CX 网卡") {
		t.Fatal("enumeration failure should not render network tables")
	}
}

func TestRenderNetworkCXCards(t *testing.T) {
	m := func(v any) contract.Measurement {
		return contract.NewMeasurement(v, "", "real", contract.StatusOK, "")
	}
	mod := &contract.Module{
		Status: contract.ModuleOK,
		Data: map[string]any{
			"pci_nics": []contract.Record{{
				"pci_address":     m("0000:01:00.0"),
				"device_class":    m("Ethernet controller"),
				"vendor":          m("Mellanox Technologies"),
				"model":           m("MT28800 Family [ConnectX-5 Ex]"),
				"vendor_id":       m("15b3"),
				"device_id":       m("1019"),
				"interface":       m("enp6s0"),
				"rdma_device":     m("mlx5_0"),
				"permanent_mac":   m("48:5f:08:4d:1f:0d"),
				"pcie_link_cap":   m("Speed 32GT/s, Width x16"),
				"pcie_link_sta":   m("Speed 8GT/s (downgraded), Width x1 (downgraded)"),
				"vpd_part_number": m("PN-1"),
				"serial_number":   m("SN-1"),
				"revision":        m("R1"),
			}, {
				"pci_address": m("0001:01:00.0"), "vendor": m("Other Inc."), "model": m("Custom [Rev B]"),
				"device_class": m("InfiniBand controller"), "pcie_link_sta": m("Speed 99GT/s, Width x8"),
			}},
			"cx_cards": []contract.Record{{
				"pci_address":      m("0000:01:00.0"),
				"pci_functions":    m("0000:01:00.0, 0000:01:00.1"),
				"vpd_part_number":  m("PN-1"),
				"serial_number":    m("SN-1"),
				"revision":         m("R1"),
				"device_type":      m("ConnectX-5 Ex"),
				"pci_device_name":  m("/dev/mst/mt_test_pciconf0"),
				"part_number":      m("MCX515A-CCAT"),
				"description":      m("ConnectX-5 Ex EN adapter card"),
				"psid":             m("MT_0000000019"),
				"base_guid":        m("0c42a10300d7e4b8"),
				"base_mac":         m("0c42a103d7e4"),
				"firmware_version": m("16.32.1000"),
				"pxe_version":      m("3.6.0600"),
				"uefi_version":     m("14.22.0000"),
			}},
			"cx_count":          m(1),
			"cx_function_count": m(2),
			"rdma_devices": []contract.Record{{
				"rdma_device": m("mlx5_0"),
				"port_count":  m(2),
				"node_guid":   m("0x0c42a10300d7e4b8"),
			}},
			"rdma_ports": []contract.Record{{
				"rdma_device":    m("mlx5_0"),
				"port":           m("1"),
				"port_guid":      m("0x0c42a10300d7e4b8"),
				"link_layer":     m("Ethernet"),
				"state":          m("Active"),
				"physical_state": m("LinkUp"),
				"speed":          m("400G"),
				"width":          m("4x"),
			}, {
				"rdma_device": m("mlx5_0"),
				"port":        m("2"),
				"speed":       m("200G"),
				"width":       m("2x"),
			}},
			"port_configs": []contract.Record{{
				"pci_address":  m("0000:01:00.0"),
				"link_type_p1": m("IB(1)"),
				"link_type_p2": m("ETH(2)"),
			}},
		},
	}
	before, err := json.Marshal(mod.Data)
	if err != nil {
		t.Fatal(err)
	}
	out := renderOne(t, "network", mod)
	after, err := json.Marshal(mod.Data)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("rendering changed network JSON")
	}
	basic, cx, ok := strings.Cut(out, "CX 网卡")
	if !ok {
		t.Fatal("missing CX 网卡 section")
	}
	hasInOrder(t, basic, "基础网卡", "PCI 地址", "厂商", "型号", "网络接口", "永久 MAC", "PCIe 链路",
		"0000:01:00.0", "Mellanox", "ConnectX-5 Ex", "enp6s0", "48:5f:08:4d:1f:0d", "Gen5 x16 / Gen3 x1 (downgraded)",
		"0001:01:00.0", "Other Inc.", "Custom [Rev B]", "- / Speed 99GT/s, Width x8")
	hasInOrder(t, cx, "PCI 地址", "设备类型", "序列号", "部件号", "固件 / PXE / UEFI", "RDMA 设备", "网络速率", "通道宽度", "下次启动协议",
		"0000:01:00.0", "ConnectX-5 Ex", "SN-1", "MCX515A-CCAT", "16.32.1000 / 3.6.0600 / 14.22.0000", "mlx5_0",
		"端口1: 400G；端口2: 200G", "端口1: 4x；端口2: 2x", "端口1: IB(1) / 端口2: ETH(2)")
	for _, hidden := range []string{"PCI ID", "VPD 部件号", "PSID", "基准 GUID", "基准 MAC", "PCI 设备名称", "ConnectX 网卡统计", "RDMA 端口", "端口协议配置", "光模块", "Mellanox Technologies", "MT28800 Family", "PN-1", "R1", "15b3:1019", "mt_test_pciconf0"} {
		if strings.Contains(out, hidden) {
			t.Errorf("unexpected %q in simplified network display", hidden)
		}
	}
	if strings.Contains(out, "链路速率") || strings.Contains(out, "link_speed") {
		t.Errorf("network output must not contain link_speed:\n%s", out)
	}
}

func TestRenderNetworkCXMultiRDMADevices(t *testing.T) {
	m := func(v any) contract.Measurement {
		return contract.NewMeasurement(v, "", "real", contract.StatusOK, "")
	}
	mod := &contract.Module{
		Status: contract.ModuleOK,
		Data: map[string]any{
			"pci_nics": []contract.Record{{
				"pci_address": m("0000:01:00.0"),
				"rdma_device": m("mlx5_0, mlx5_1"),
			}},
			"cx_cards": []contract.Record{{
				"pci_address":   m("0000:01:00.0"),
				"pci_functions": m("0000:01:00.0, 0000:01:00.1"),
			}},
			"rdma_ports": []contract.Record{
				{"rdma_device": m("mlx5_0"), "port": m("1"), "speed": m("400G"), "width": m("4x")},
				{"rdma_device": m("mlx5_1"), "port": m("1"), "speed": m("200G"), "width": m("2x")},
			},
		},
	}
	out := renderOne(t, "network", mod)
	hasInOrder(t, out, "mlx5_0, mlx5_1", "mlx5_0 端口1: 400G；mlx5_1 端口1: 200G", "mlx5_0 端口1: 4x；mlx5_1 端口1: 2x")
}

func TestRenderNetworkCXMissingDetails(t *testing.T) {
	m := func(v any) contract.Measurement {
		return contract.NewMeasurement(v, "", "real", contract.StatusOK, "")
	}
	mod := &contract.Module{
		Status: contract.ModuleOK,
		Data: map[string]any{
			"cx_cards": []contract.Record{{
				"pci_address":   m("0000:02:00.0"),
				"device_type":   m("ConnectX-7"),
				"serial_number": m("SN-9"),
				"part_number":   m("MCX700"),
			}},
		},
	}
	out := renderOne(t, "network", mod)
	hasInOrder(t, out, "CX 网卡", "PCI 地址", "设备类型", "序列号", "部件号", "固件 / PXE / UEFI", "RDMA 设备", "网络速率", "通道宽度", "下次启动协议",
		"0000:02:00.0", "ConnectX-7", "SN-9", "MCX700")
	if !strings.Contains(out, "MCX700 │ -") || strings.Contains(out, "端口1:") {
		t.Errorf("missing firmware, RDMA, or next-boot placeholders:\n%s", out)
	}
}

func TestNetworkCompactMockPCI(t *testing.T) {
	code, out := runCLI("--network", "--mock", "--no-pager")
	if code != contract.ExitOK {
		t.Fatal(code)
	}
	out = stripANSI(out)
	basic, cx, ok := strings.Cut(out, "CX 网卡")
	if !ok {
		t.Fatal("mock output missing CX 网卡 section")
	}
	hasInOrder(t, basic, "基础网卡", "ConnectX-7", "enp6s0", "Gen3 x4 / Gen3 x1 (downgraded)", "AQC107", "Gen3 x4 / Gen3 x1")
	hasInOrder(t, cx, "网络速率", "通道宽度", "ConnectX-7", "SN-CARD1", "MCX75310AAS-NEAT", "28.42.1000 / 3.6.0600 / 14.22.0000", "mlx5_0",
		"端口1: 400G；端口2: 200G", "端口1: 4x；端口2: 2x", "端口1: IB(1) / 端口2: ETH(2)")
	basicLines := strings.Split(basic, "\n")
	for _, line := range basicLines {
		if visibleWidth(line) > 110 {
			t.Errorf("mock basic network table wider than 110 columns: %s", line)
		}
	}
	cxLines := strings.Split(cx, "\n")
	for _, line := range cxLines {
		if visibleWidth(line) > 200 {
			t.Errorf("mock CX network table wider than 200 columns: %s", line)
		}
	}
}

func TestRenderGPUTablesAndTopology(t *testing.T) {
	g0 := contract.Record{
		"index":                                  contract.NewMeasurement(0, "", "real", contract.StatusOK, ""),
		"model":                                  contract.NewMeasurement("NVIDIA GeForce RTX 5060 Ti", "", "real", contract.StatusOK, ""),
		"pci_bus_id":                             contract.NewMeasurement("00000000:01:00.0", "", "real", contract.StatusOK, ""),
		"memory":                                 contract.NewMeasurement("16311 MiB", "", "real", contract.StatusOK, ""),
		"power":                                  contract.NewMeasurement("21.81 W", "", "real", contract.StatusOK, ""),
		"temperature":                            contract.NewMeasurement("30.78", "", "real", contract.StatusOK, ""),
		"serial":                                 contract.NewMeasurement("0", "", "real", contract.StatusOK, ""),
		"current_power_limit":                    contract.NewMeasurement("180.00 W", "", "real", contract.StatusOK, ""),
		"vbios_version":                          contract.NewMeasurement("98.06.4E.40.88", "", "real", contract.StatusOK, ""),
		"image_version":                          contract.NewMeasurement("G005.0000.98.01", "", "real", contract.StatusOK, ""),
		"ecc_status":                             contract.NewMeasurement("N/A", "", "real", contract.StatusOK, ""),
		"pcie_info":                              contract.NewMeasurement("Gen 5, Width 8x", "", "real", contract.StatusOK, ""),
		"pcie_gen_max":                           contract.NewMeasurement("5", "", "real", contract.StatusOK, ""),
		"pcie_gen_current":                       contract.NewMeasurement("5", "", "real", contract.StatusOK, ""),
		"pcie_link_width_max":                    contract.NewMeasurement("8x", "", "real", contract.StatusOK, ""),
		"pcie_link_width_current":                contract.NewMeasurement("8x", "", "real", contract.StatusOK, ""),
		"ecc_mode_current":                       contract.NewMeasurement("Enabled", "", "real", contract.StatusOK, ""),
		"ecc_mode_pending":                       contract.NewMeasurement("Enabled", "", "real", contract.StatusOK, ""),
		"ecc_volatile_sram_correctable":          contract.NewMeasurement("0", "", "real", contract.StatusOK, ""),
		"ecc_volatile_sram_uncorrectable_parity": contract.NewMeasurement("0", "", "real", contract.StatusOK, ""),
		"ecc_volatile_sram_uncorrectable_sec_ded":    contract.NewMeasurement("0", "", "real", contract.StatusOK, ""),
		"ecc_volatile_dram_correctable":              contract.NewMeasurement("2", "", "real", contract.StatusOK, ""),
		"ecc_volatile_dram_uncorrectable":            contract.NewMeasurement("0", "", "real", contract.StatusOK, ""),
		"ecc_aggregate_sram_correctable":             contract.NewMeasurement("0", "", "real", contract.StatusOK, ""),
		"ecc_aggregate_sram_uncorrectable_parity":    contract.NewMeasurement("0", "", "real", contract.StatusOK, ""),
		"ecc_aggregate_sram_uncorrectable_sec_ded":   contract.NewMeasurement("0", "", "real", contract.StatusOK, ""),
		"ecc_aggregate_dram_correctable":             contract.NewMeasurement("7", "", "real", contract.StatusOK, ""),
		"ecc_aggregate_dram_uncorrectable":           contract.NewMeasurement("1", "", "real", contract.StatusOK, ""),
		"ecc_aggregate_sram_threshold_exceeded":      contract.NewMeasurement("No", "", "real", contract.StatusOK, ""),
		"ecc_aggregate_sram_sources_l2":              contract.NewMeasurement("1", "", "real", contract.StatusOK, ""),
		"ecc_aggregate_sram_sources_sm":              contract.NewMeasurement("2", "", "real", contract.StatusOK, ""),
		"ecc_aggregate_sram_sources_microcontroller": contract.NewMeasurement("0", "", "real", contract.StatusOK, ""),
		"ecc_aggregate_sram_sources_pcie":            contract.NewMeasurement("0", "", "real", contract.StatusOK, ""),
		"ecc_aggregate_sram_sources_other":           contract.NewMeasurement("3", "", "real", contract.StatusOK, ""),
		"ecc_channel_repair_pending":                 contract.NewMeasurement("No", "", "real", contract.StatusOK, ""),
		"ecc_tpc_repair_pending":                     contract.NewMeasurement("No", "", "real", contract.StatusOK, ""),
		"ecc_unrepairable_memory":                    contract.NewMeasurement("No", "", "real", contract.StatusOK, ""),
	}
	g1 := contract.Record{
		"index":                            contract.NewMeasurement(1, "", "real", contract.StatusOK, ""),
		"model":                            contract.NewMeasurement("NVIDIA GeForce RTX 5060 Ti", "", "real", contract.StatusOK, ""),
		"pci_bus_id":                       contract.NewMeasurement("00000000:02:00.0", "", "real", contract.StatusOK, ""),
		"memory":                           contract.NewMeasurement("16311 MiB", "", "real", contract.StatusOK, ""),
		"power":                            contract.NewMeasurement("20.00 W", "", "real", contract.StatusOK, ""),
		"temperature":                      contract.NewMeasurement("31.00", "", "real", contract.StatusOK, ""),
		"serial":                           contract.NewMeasurement("1", "", "real", contract.StatusOK, ""),
		"current_power_limit":              contract.NewMeasurement("250.00 W", "", "real", contract.StatusOK, ""),
		"vbios_version":                    contract.NewMeasurement("98.06.4E.40.89", "", "real", contract.StatusOK, ""),
		"image_version":                    contract.NewMeasurement("G005.0000.98.02", "", "real", contract.StatusOK, ""),
		"ecc_status":                       contract.NewMeasurement("N/A", "", "real", contract.StatusOK, ""),
		"pcie_info":                        contract.NewMeasurement("Gen 4, Width 16x", "", "real", contract.StatusOK, ""),
		"pcie_gen_max":                     contract.NewMeasurement("5", "", "real", contract.StatusOK, ""),
		"pcie_gen_current":                 contract.NewMeasurement("4", "", "real", contract.StatusOK, ""),
		"pcie_link_width_max":              contract.NewMeasurement("16x", "", "real", contract.StatusOK, ""),
		"pcie_link_width_current":          contract.NewMeasurement("16x", "", "real", contract.StatusOK, ""),
		"ecc_mode_current":                 contract.NewMeasurement("Enabled", "", "real", contract.StatusOK, ""),
		"ecc_mode_pending":                 contract.NewMeasurement("Enabled", "", "real", contract.StatusOK, ""),
		"ecc_volatile_dram_correctable":    contract.NewMeasurement("0", "", "real", contract.StatusOK, ""),
		"ecc_volatile_dram_uncorrectable":  contract.NewMeasurement("0", "", "real", contract.StatusOK, ""),
		"ecc_aggregate_dram_correctable":   contract.NewMeasurement("0", "", "real", contract.StatusOK, ""),
		"ecc_aggregate_dram_uncorrectable": contract.NewMeasurement("0", "", "real", contract.StatusOK, ""),
	}
	topo := "\x1b[4m\tGPU0\tGPU1\tNIC0\tCPU Affinity\tGPU NUMA ID\x1b[0m\n" +
		"GPU0\t X \t NV4 \t PIX \t 0-31 \t N/A\n" +
		"GPU1\t NV4 \t X \t PIX \t 32-63 \t N/A\n\n" +
		"Legend:\n  X = Self\n"
	mod := &contract.Module{
		Status: contract.ModuleOK,
		Data: map[string]any{
			"gpus":            []contract.Record{g0, g1},
			"nvlink_topology": contract.NewMeasurement(topo, "", "real", contract.StatusOK, ""),
		},
	}
	out := renderOne(t, "gpu", mod)
	for _, want := range []string{
		"$ nvidia-smi --query-gpu=index,name,pci.bus_id,serial,memory.total,power.draw,power.limit,temperature.gpu,vbios_version,ecc.mode.current --format=csv,noheader",
		"$ nvidia-smi -q",
		"$ nvidia-smi -q -d ECC",
		"$ nvidia-smi topo -m",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("gpu output missing command %q:\n%s", want, out)
		}
	}
	hasInOrder(t, out, "── GPU 基本信息 ──", "$ nvidia-smi --query-gpu=", "$ nvidia-smi -q")
	hasInOrder(t, out, "GPU ID", "Bus ID", "型号", "架构", "序列号", "显存", "当前功耗", "当前最大功耗", "温度 (°C)", "PCIe 最大", "PCIe 当前", "ECC", "VBIOS 版本", "镜像版本")
	hasInOrder(t, out, "Gen 5 x8", "Gen 5 x16", "Gen 4 x16")
	for _, old := range []string{"── PCIe 链路信息 ──", "PCIe 最高代际", "链路最大宽度"} {
		if strings.Contains(out, old) {
			t.Errorf("gpu info should merge the PCIe table into one table, found %q:\n%s", old, out)
		}
	}
	hasInOrder(t, out, "ECC 参数", "GPU0 01:00.0", "GPU1 02:00.0")
	for _, want := range []string{"180.00 W", "250.00 W", "98.06.4E.40.88", "98.06.4E.40.89",
		"G005.0000.98.01", "G005.0000.98.02"} {
		if !strings.Contains(out, want) {
			t.Errorf("gpu info output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "00000000:") {
		t.Errorf("PCI display should trim all-zero domain prefix:\n%s", out)
	}
	hasInOrder(t, out,
		"ECC 模式", "当前模式", "待生效模式",
		"ECC 错误",
		"本次运行（Volatile）",
		"SRAM 可纠正错误", "SRAM 不可纠正错误（Parity）", "SRAM 不可纠正错误（SEC-DED）",
		"DRAM 可纠正错误", "DRAM 不可纠正错误",
		"累计（Aggregate）",
		"SRAM 可纠正错误", "SRAM 不可纠正错误（Parity）", "SRAM 不可纠正错误（SEC-DED）",
		"DRAM 可纠正错误", "DRAM 不可纠正错误", "SRAM 错误超过阈值",
		"累计不可纠正 SRAM 错误来源（Aggregate）",
		"SRAM L2", "SRAM SM", "SRAM 微控制器", "SRAM PCIe", "SRAM 其他",
		"待修复通道", "待修复 TPC", "不可修复显存")
	for _, old := range []string{"V_DRAM_CORR", "A_DRAM_CORR", "SRAM_THRESH", "CH_REPAIR"} {
		if strings.Contains(out, old) {
			t.Errorf("ECC output should use the tree table, not old header %q:\n%s", old, out)
		}
	}
	if strings.Contains(out, "CPU Affinity") {
		t.Errorf("topology table should drop CPU Affinity column:\n%s", out)
	}
	if strings.Contains(out, "GPU NUMA ID") {
		t.Errorf("topology table should drop GPU NUMA ID column:\n%s", out)
	}
	if strings.Contains(out, "\x1b[4m") {
		t.Errorf("topology output still has raw ANSI underline escapes:\n%s", out)
	}
	if !strings.Contains(out, "GPU0") || !strings.Contains(out, "GPU1") || !strings.Contains(out, "NIC0") {
		t.Errorf("topology table missing GPU/NIC labels:\n%s", out)
	}
	if strings.Contains(out, "Gen 5, Width 8x") || strings.Contains(out, "Gen 4, Width 16x") {
		t.Errorf("legacy combined pcie_info should not be rendered in the split table:\n%s", out)
	}
}

func gpuSectionTestData() map[string]any {
	g0 := contract.Record{
		"index":                   contract.NewMeasurement(0, "", "real", contract.StatusOK, ""),
		"model":                   contract.NewMeasurement("Mock GPU", "", "real", contract.StatusOK, ""),
		"pci_bus_id":              contract.NewMeasurement("00000000:01:00.0", "", "real", contract.StatusOK, ""),
		"memory":                  contract.NewMeasurement("16311 MiB", "", "real", contract.StatusOK, ""),
		"power":                   contract.NewMeasurement("21.81 W", "", "real", contract.StatusOK, ""),
		"temperature":             contract.NewMeasurement("30.78", "", "real", contract.StatusOK, ""),
		"serial":                  contract.NewMeasurement("0", "", "real", contract.StatusOK, ""),
		"current_power_limit":     contract.NewMeasurement("180.00 W", "", "real", contract.StatusOK, ""),
		"vbios_version":           contract.NewMeasurement("98.06.4E.40.88", "", "real", contract.StatusOK, ""),
		"image_version":           contract.NewMeasurement("G005.0000.98.01", "", "real", contract.StatusOK, ""),
		"ecc_status":              contract.NewMeasurement("N/A", "", "real", contract.StatusOK, ""),
		"pcie_info":               contract.NewMeasurement("Gen 5, Width 8x", "", "real", contract.StatusOK, ""),
		"pcie_gen_max":            contract.NewMeasurement("5", "", "real", contract.StatusOK, ""),
		"pcie_gen_current":        contract.NewMeasurement("5", "", "real", contract.StatusOK, ""),
		"pcie_link_width_max":     contract.NewMeasurement("8x", "", "real", contract.StatusOK, ""),
		"pcie_link_width_current": contract.NewMeasurement("8x", "", "real", contract.StatusOK, ""),
		"ecc_mode_current":        contract.NewMeasurement("Enabled", "", "real", contract.StatusOK, ""),
	}
	return map[string]any{
		"gpus": []contract.Record{g0},
		"nvlink_topology": contract.NewMeasurement(
			"\tGPU0\nGPU0\t X \n\nLegend:\n  X = Self\n", "", "real", contract.StatusOK, ""),
		"nvlink_status": contract.NewMeasurement(
			"GPU 00000000:01:00.0\n\t Link 0: 26.562 GB/s", "", "real", contract.StatusOK, ""),
		"p2p_pcie":   contract.NewMeasurement("\tGPU0\nGPU0\t X \n", "", "real", contract.StatusOK, ""),
		"p2p_nvlink": contract.NewMeasurement("\tGPU0\nGPU0\t X \n", "", "real", contract.StatusOK, ""),
	}
}

func TestRenderGPUSections(t *testing.T) {
	data := gpuSectionTestData()
	cases := []struct {
		section string
		want    []string
		forbid  []string
	}{
		{
			section: "info",
			want:    []string{"$ nvidia-smi --query-gpu=", "$ nvidia-smi -q", "GPU ID", "Bus ID", "序列号", "PCIe 最大", "PCIe 当前", "VBIOS 版本", "镜像版本", "Gen 5 x8"},
			forbid:  []string{"$ nvidia-smi -q -d ECC", "$ nvidia-smi nvlink --status", "$ nvidia-smi topo -m", "── PCIe 链路信息 ──"},
		},
		{
			section: "ecc",
			want:    []string{"$ nvidia-smi -q -d ECC", "ECC 参数", "ECC 模式"},
			forbid:  []string{"$ nvidia-smi --query-gpu=", "$ nvidia-smi topo -m"},
		},
		{
			section: "nvlink",
			want:    []string{"$ nvidia-smi nvlink --status", "Link 0: 26.562 GB/s"},
			forbid:  []string{"$ nvidia-smi -q -d ECC", "$ nvidia-smi topo -m"},
		},
		{
			section: "topo",
			want:    []string{"$ nvidia-smi topo -m", "GPU0"},
			forbid:  []string{"$ nvidia-smi nvlink --status", "$ nvidia-smi -q -d ECC"},
		},
		{
			section: "p2p",
			want:    []string{"$ nvidia-smi topo -p2p p", "$ nvidia-smi topo -p2p n", "GPU0"},
			forbid:  []string{"$ nvidia-smi nvlink --status", "$ nvidia-smi -q -d ECC"},
		},
	}
	for _, c := range cases {
		var buf bytes.Buffer
		renderGPUSection(&buf, c.section, data)
		out := buf.String()
		for _, w := range c.want {
			if !strings.Contains(out, w) {
				t.Errorf("section %q output missing %q:\n%s", c.section, w, out)
			}
		}
		for _, f := range c.forbid {
			if strings.Contains(out, f) {
				t.Errorf("section %q output should not contain %q:\n%s", c.section, f, out)
			}
		}
	}
}

func TestRenderGPUSectionUnsupportedShowsLabelAndDetail(t *testing.T) {
	data := gpuSectionTestData()
	data["nvlink_status"] = contract.NewMeasurement(
		nil, "", "real", contract.StatusUnsupported, "Device does not have or support Nvlink")
	var buf bytes.Buffer
	renderGPUModuleSection(&buf, &contract.Module{Status: contract.ModuleOK, Data: data}, "nvlink")
	out := buf.String()
	for _, want := range []string{"$ nvidia-smi nvlink --status", "不支持", "Device does not have or support Nvlink"} {
		if !strings.Contains(out, want) {
			t.Errorf("unsupported nvlink output missing %q:\n%s", want, out)
		}
	}
}

func TestRenderGPUAllIncludesNewSections(t *testing.T) {
	mod := &contract.Module{Status: contract.ModuleOK, Data: gpuSectionTestData()}
	out := renderOne(t, "gpu", mod)
	hasInOrder(t, out,
		"$ nvidia-smi --query-gpu=",
		"$ nvidia-smi -q",
		"$ nvidia-smi -q -d ECC",
		"$ nvidia-smi topo -m",
		"$ nvidia-smi nvlink --status",
		"$ nvidia-smi topo -p2p p",
		"$ nvidia-smi topo -p2p n")
}

func TestRenderGPUECCWithoutFieldsShowsDashes(t *testing.T) {
	mod := &contract.Module{
		Status: contract.ModuleOK,
		Data: map[string]any{
			"gpus": []contract.Record{{
				"index":       contract.NewMeasurement(0, "", "real", contract.StatusOK, ""),
				"model":       contract.NewMeasurement("Mock GPU", "", "real", contract.StatusOK, ""),
				"pci_bus_id":  contract.NewMeasurement("00000000:01:00.0", "", "real", contract.StatusOK, ""),
				"memory":      contract.NewMeasurement("16311 MiB", "", "real", contract.StatusOK, ""),
				"power":       contract.NewMeasurement("21.81 W", "", "real", contract.StatusOK, ""),
				"temperature": contract.NewMeasurement("30.78", "", "real", contract.StatusOK, ""),
				"ecc_status":  contract.NewMeasurement("N/A", "", "real", contract.StatusOK, ""),
				"pcie_info":   contract.NewMeasurement("Gen 5, Width 8x", "", "real", contract.StatusOK, ""),
			}},
		},
	}
	out := renderOne(t, "gpu", mod)
	if !strings.Contains(out, "$ nvidia-smi -q -d ECC") {
		t.Errorf("--gpu output should always show the ECC table command:\n%s", out)
	}
	hasInOrder(t, out,
		"$ nvidia-smi -q -d ECC",
		"ECC 参数", "GPU0 01:00.0",
		"ECC 模式", "当前模式", "待生效模式",
		"ECC 错误", "本次运行（Volatile）",
		"累计不可纠正 SRAM 错误来源（Aggregate）", "SRAM L2", "SRAM SM",
		"待修复通道", "待修复 TPC", "不可修复显存")
}

func TestRenderMemoryTotalsInSameTable(t *testing.T) {
	mod := &contract.Module{
		Status: contract.ModuleOK,
		Data: map[string]any{
			"dimms": []contract.Record{{
				"locator": contract.NewMeasurement("DIMMA1", "", "real", contract.StatusOK, ""),
				"type":    contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未安装"),
				"size":    contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未安装"),
			}},
			"total_modules":  contract.NewMeasurement(2, "", "real", contract.StatusOK, ""),
			"total_capacity": contract.NewMeasurement(96.0, "GB", "real", contract.StatusOK, ""),
		},
	}
	out := renderOne(t, "memory", mod)
	if got := strings.Count(out, "┌"); got != 1 {
		t.Errorf("memory should render a single table, got %d:\n%s", got, out)
	}
	hasInOrder(t, out, "DIMMA1", "已安装条数", "2", "总容量", "96 GB")
	if strings.Contains(out, "TOTAL_MODULES") || strings.Contains(out, "TOTAL_CAPACITY") {
		t.Errorf("total labels should be 已安装条数/总容量:\n%s", out)
	}
	if strings.Count(out, "├") != 2 {
		t.Errorf("expected a separator line before footer rows:\n%s", out)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	wantWidth := 0
	for i, line := range lines {
		if !strings.HasPrefix(line, "┌") && !strings.HasPrefix(line, "├") && !strings.HasPrefix(line, "└") && !strings.HasPrefix(line, "│") {
			continue
		}
		if wantWidth == 0 {
			wantWidth = visibleWidth(line)
		}
		if got := visibleWidth(line); got != wantWidth {
			t.Errorf("line %d visible width = %d, want %d:\n%s", i, got, wantWidth, out)
		}
	}
}

func TestRenderMemoryColumnsAndReadings(t *testing.T) {
	mod := &contract.Module{
		Status: contract.ModuleOK,
		Data: map[string]any{
			"dimms": []contract.Record{
				{
					"locator":          contract.NewMeasurement("DIMMA1", "", "real", contract.StatusOK, ""),
					"serial":           contract.NewMeasurement("SN1", "", "real", contract.StatusOK, ""),
					"part_number":      contract.NewMeasurement("PN1", "", "real", contract.StatusOK, ""),
					"type":             contract.NewMeasurement("DDR5", "", "real", contract.StatusOK, ""),
					"size":             contract.NewMeasurement("48", "GB", "real", contract.StatusOK, ""),
					"configured_speed": contract.NewMeasurement("4800 MT/s", "", "real", contract.StatusOK, ""),
					"speed":            contract.NewMeasurement("5600 MT/s", "", "real", contract.StatusOK, ""),
					"manufacturer":     contract.NewMeasurement("Unknown", "", "real", contract.StatusOK, ""),
				},
				{
					"locator":          contract.NewMeasurement("DIMMB1", "", "real", contract.StatusOK, ""),
					"serial":           contract.NewMeasurement("SN2", "", "real", contract.StatusOK, ""),
					"part_number":      contract.NewMeasurement("PN2", "", "real", contract.StatusOK, ""),
					"type":             contract.NewMeasurement("DDR5", "", "real", contract.StatusOK, ""),
					"size":             contract.NewMeasurement("48", "GB", "real", contract.StatusOK, ""),
					"configured_speed": contract.NewMeasurement("4800 MT/s", "", "real", contract.StatusOK, ""),
					"speed":            contract.NewMeasurement("5600 MT/s", "", "real", contract.StatusOK, ""),
					"manufacturer":     contract.NewMeasurement("Unknown", "", "real", contract.StatusOK, ""),
				},
			},
		},
	}
	out := renderOne(t, "memory", mod)
	hasInOrder(t, out, "槽位", "序列号", "物料号", "类型", "容量", "当前频率", "最大频率", "厂商", "计数")
	hasInOrder(t, out, "DIMMA1", "SN1", "PN1", "DDR5", "48 GB", "4800 MT/s", "5600 MT/s", "Unknown", "1", "DIMMB1", "SN2", "PN2", "2")
	for _, old := range []string{"插槽", "部件编号", "速率"} {
		if strings.Contains(out, old) {
			t.Errorf("memory output should not contain old header %q:\n%s", old, out)
		}
	}
	if strings.Contains(out, "\x1b[33m未知\x1b[0m") {
		t.Errorf("memory vendor should show raw value without mapping:\n%s", out)
	}
}

func TestWriteTableBoxStyle(t *testing.T) {
	var buf bytes.Buffer
	writeTable(&buf, []string{"SLOT", "TYPE"}, [][]string{
		{"DIMMA1", "-"},
		{"DIMMA2", "DDR5"},
	})
	out := buf.String()
	for _, want := range []string{
		"┌", "┬", "┐", "├", "┼", "┤", "└", "┴", "┘", "│",
		headerStyle + "SLOT\x1b[0m", headerStyle + "TYPE\x1b[0m",
		"DIMMA1", "DIMMA2", "DDR5",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("table output missing %q:\n%s", want, out)
		}
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	wantWidth := visibleWidth(lines[0])
	for i, line := range lines {
		if got := visibleWidth(line); got != wantWidth {
			t.Errorf("line %d visible width = %d, want %d:\n%s", i, got, wantWidth, out)
		}
	}
}

func TestRenderModuleErrorDetail(t *testing.T) {
	errLeaf := contract.NewMeasurement(nil, "", "real", contract.StatusError, "ipmitool 未安装")
	mod := &contract.Module{
		Status: contract.ModuleError,
		Data: map[string]any{
			"controller": errLeaf,
			"firmware":   errLeaf,
		},
	}
	out := renderOne(t, "bmc", mod)
	if !strings.Contains(stripANSI(out), "══════ 带外管理信息（BMC）══════ [失败]") {
		t.Errorf("missing failure header:\n%s", out)
	}
	if !strings.Contains(out, "ipmitool 未安装") {
		t.Errorf("failure reason should be shown:\n%s", out)
	}
	if strings.Count(out, "ipmitool 未安装") != 1 {
		t.Errorf("duplicate failure details should be de-duplicated:\n%s", out)
	}
}

func TestRenderPSU(t *testing.T) {
	mod := &contract.Module{
		Status: contract.ModuleOK,
		Data: map[string]any{
			"psus": []contract.Record{{
				"location":           contract.NewMeasurement("PSU1", "", "real", contract.StatusOK, ""),
				"name":               contract.NewMeasurement("CRPS2700D2", "", "real", contract.StatusOK, ""),
				"manufacturer":       contract.NewMeasurement("Great Wall", "", "real", contract.StatusOK, ""),
				"serial_number":      contract.NewMeasurement("Q0Q84073518", "", "real", contract.StatusOK, ""),
				"revision":           contract.NewMeasurement("1", "", "real", contract.StatusOK, ""),
				"type":               contract.NewMeasurement("Switching", "", "real", contract.StatusOK, ""),
				"max_power_capacity": contract.NewMeasurement("2700 W", "", "real", contract.StatusOK, ""),
				"status":             contract.NewMeasurement("Present, OK", "", "real", contract.StatusOK, ""),
				"plugged":            contract.NewMeasurement("Yes", "", "real", contract.StatusOK, ""),
				"hot_replaceable":    contract.NewMeasurement("Yes", "", "real", contract.StatusOK, ""),
			}},
		},
	}
	out := renderOne(t, "psu", mod)
	for _, want := range []string{
		"位置", "名称", "制造商", "序列号", "修订版本", "类型",
		"最大功率", "状态", "已接入", "热插拔",
		"PSU1", "CRPS2700D2", "Great Wall", "2700 W", "在位，正常",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("psu output missing %q:\n%s", want, out)
		}
	}
}

func TestRenderBMCRawSections(t *testing.T) {
	mod := &contract.Module{
		Status: contract.ModuleOK,
		Data: map[string]any{
			"controller": contract.NewMeasurement("Supermicro X11DPH-T", "", "real", contract.StatusOK, ""),
			"firmware":   contract.NewMeasurement("1.23", "", "real", contract.StatusOK, ""),
			"sensors": contract.NewMeasurement("CPU1 Temp | 04h | ok | 3.1 | 42 degrees C\n"+
				"PS1 Status | 2Ch | ok | 10.1 | Presence detected", "", "real", contract.StatusOK, ""),
			"sel_log": contract.NewMeasurement("1 | 12/16/2026 | Power Unit #0 | Asserted", "", "real", contract.StatusOK, ""),
			"fru":     contract.NewMeasurement("Board Product : X11DPH-T", "", "real", contract.StatusOK, ""),
		},
	}
	out := renderOne(t, "bmc", mod)
	for _, want := range []string{
		"控制器", "固件版本",
		"── 传感器 ──", "CPU1 Temp", "PS1 Status",
		"── 系统事件日志（SEL） ──", "Power Unit #0",
		"── 现场可更换单元（FRU） ──", "Board Product",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("bmc output missing %q:\n%s", want, out)
		}
	}
}

func TestRenderToolsAndFallbackHeaders(t *testing.T) {
	var tools bytes.Buffer
	renderToolchain(&tools, map[string]contract.ToolInfo{"test-tool": {Present: true, Version: "v1.2"}})
	hasInOrder(t, tools.String(), "工具探测", "工具", "是否可用", "版本", "test-tool", "可用", "v1.2")

	m := &contract.Module{Status: contract.ModuleOK, Data: map[string]any{"vendor_key": "Vendor value"}}
	hasInOrder(t, renderOne(t, "custom", m), "══════ custom══════", "字段", "值", "vendor_key", "Vendor value")
}

func TestDisplayStatus(t *testing.T) {
	code, out := runCLI("--mock", "--all", "--no-pager")
	if code != contract.ExitOK {
		t.Fatalf("--all exit = %d: %s", code, out)
	}
	hasInOrder(t, stripANSI(out), "│ Optl ", "│ Onln ", "│ Onln ")
	for _, want := range []string{"│ Enabled ", "\x1b[32m在位，正常\x1b[0m"} {
		if !strings.Contains(out, want) {
			t.Errorf("mock output missing styled status %q", want)
		}
	}

	var tools bytes.Buffer
	renderToolchain(&tools, map[string]contract.ToolInfo{
		"missing-tool": {},
		"present-tool": {Present: true, Version: "Enabled"},
	})
	hasInOrder(t, tools.String(), "missing-tool", "\x1b[33m缺失\x1b[0m", "present-tool", "\x1b[32m可用\x1b[0m", "Enabled")
}

func TestRenderRAIDBasicInfoColumns(t *testing.T) {
	data := map[string]any{
		"controller_model":       contract.NewMeasurement("RAID Controller", "", "real", contract.StatusOK, ""),
		"serial_number":          contract.NewMeasurement("SN123", "", "real", contract.StatusOK, ""),
		"firmware_version":       contract.NewMeasurement("1.2.3", "", "real", contract.StatusOK, ""),
		"firmware_package_build": contract.NewMeasurement("4.5.6", "", "real", contract.StatusOK, ""),
		"raid_level":             contract.NewMeasurement("RAID1", "", "real", contract.StatusOK, ""),
		"controller_status":      contract.NewMeasurement("Optimal", "", "real", contract.StatusOK, ""),
	}
	out := stripANSI(renderOne(t, "raid", &contract.Module{Status: contract.ModuleOK, Data: data}))
	hasInOrder(t, out, "控制器型号", "序列号", "固件版本", "固件打包构建", "RAID 级别")
	if strings.Contains(out, "健康状态") || strings.Contains(out, "Optimal") {
		t.Errorf("basic info should not show controller health column:\n%s", out)
	}
}

func TestStatusIsolation(t *testing.T) {
	value := func(v any) contract.Measurement {
		return contract.NewMeasurement(v, "", "mock", contract.StatusOK, "")
	}
	data := gpuSectionTestData()
	gpu := data["gpus"].([]contract.Record)[0]
	gpu["serial"] = value("Enabled")
	gpu["ecc_status"] = value("Enabled")
	gpu["ecc_mode_current"] = value("Enabled")
	gpu["ecc_mode_pending"] = value("Disabled")
	gpu["ecc_channel_repair_pending"] = value("No")
	gpu["ecc_volatile_dram_correctable"] = value(0)
	out := renderOne(t, "gpu", &contract.Module{Status: contract.ModuleOK, Data: data})
	hasInOrder(t, out, "│ Enabled ", "│ Enabled ", "当前模式", "│ Enabled ", "待生效模式", "│ Disabled ")
	for _, forbidden := range []string{"已启用", "已禁用"} {
		if strings.Contains(out, forbidden) {
			t.Errorf("ECC values should not be translated to %q:\n%s", forbidden, out)
		}
	}
	for label, want := range map[string]string{"DRAM 可纠正错误": "│ 0 ", "待修复通道": "│ No "} {
		line := ""
		for _, candidate := range strings.Split(out, "\n") {
			if strings.Contains(candidate, label) {
				line = candidate
				break
			}
		}
		if !strings.Contains(line, want) {
			t.Errorf("%s should contain unstyled cell %q: %s", label, want, line)
		}
	}

	raid := map[string]any{
		"logical_drives":  []contract.Record{{"state": value("X123"), "name": value("Optl")}},
		"physical_drives": []contract.Record{{"state": value("Offln"), "model": value("Onln")}},
	}
	out = renderOne(t, "raid", &contract.Module{Status: contract.ModuleOK, Data: raid})
	hasInOrder(t, out, "│ X123 ", "│ Optl ", "│ Offln ", "│ Onln ")

	memory := map[string]any{"dimms": []contract.Record{
		{"locator": value("DIMM1"), "serial": value("Unknown"), "manufacturer": value("Unknown")},
		{"locator": value("DIMM2"), "manufacturer": value("Unknown Electronics")},
		{"locator": value("DIMM3"), "manufacturer": contract.NewMeasurement(nil, "", "mock", contract.StatusUnknown, "未安装")},
	}}
	out = renderOne(t, "memory", &contract.Module{Status: contract.ModuleOK, Data: memory})
	hasInOrder(t, out, "DIMM1", "│ Unknown ", "│ Unknown ", "DIMM2", "│ Unknown Electronics ", "DIMM3", "│ - ")
	if strings.Contains(out, "\x1b[33m未知\x1b[0m") {
		t.Errorf("memory vendor should not be mapped to 未知:\n%s", out)
	}
}

func TestModuleWarnings(t *testing.T) {
	failed := contract.NewMeasurement(nil, "", "real", contract.StatusError, "original error: Optl")
	mod := &contract.Module{
		Status: contract.ModulePartial,
		Data: map[string]any{
			"controller": contract.NewMeasurement("Raw BMC", "", "real", contract.StatusOK, ""),
			"firmware":   failed,
			"fru":        failed,
		},
		Warnings: []string{"original warning: Enabled", "original warning: Enabled", "original error: Optl"},
	}
	out := renderOne(t, "bmc", mod)
	hasInOrder(t, out, "\x1b[33m[部分]\x1b[0m", "Raw BMC", "\x1b[31m[读取失败]\x1b[0m original error: Optl", "\x1b[33m[警告]\x1b[0m original warning: Enabled")
	for _, reason := range []string{"original error: Optl", "original warning: Enabled"} {
		if count := strings.Count(out, reason); count != 1 {
			t.Errorf("reason %q appeared %d times:\n%s", reason, count, out)
		}
	}

	for _, c := range []struct {
		status contract.ModuleStatus
		label  string
	}{
		{contract.ModuleMissing, "\x1b[33m[缺失]\x1b[0m"},
		{contract.ModuleError, "\x1b[31m[失败]\x1b[0m"},
	} {
		out = renderOne(t, "bmc", &contract.Module{Status: c.status, Warnings: []string{"original reason"}})
		hasInOrder(t, out, c.label, "original reason")
	}
}

func TestBMCMissingIPMIToolWording(t *testing.T) {
	mod := &contract.Module{
		Status:   contract.ModuleMissing,
		Warnings: []string{"缺少 ipmitool：未安装 ipmitool，无法采集 BMC 信息"},
		Data: map[string]any{
			"controller": contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "缺少 ipmitool，无法采集 BMC 信息"),
		},
	}
	out := renderOne(t, "bmc", mod)
	hasInOrder(t, out, "\x1b[33m[缺失（缺少 ipmitool）]\x1b[0m", "缺少 ipmitool：未安装 ipmitool，无法采集 BMC 信息")
}

func TestDisplayStatusMappings(t *testing.T) {
	for _, tc := range []struct {
		field, value, want string
	}{
		{"psu_status", "Not Present", "\x1b[33m不在位\x1b[0m"},
		{"psu_status", "Present, Critical", "\x1b[31m在位，严重故障\x1b[0m"},
		{"psu_status", "Present, Non-critical", "\x1b[33m在位，非严重告警\x1b[0m"},
	} {
		if got := displayStatus(tc.field, tc.value); got != tc.want {
			t.Errorf("displayStatus(%q, %q) = %q, want %q", tc.field, tc.value, got, tc.want)
		}
	}
}

func TestGPUCommandDiagnosticsWithSharedDetail(t *testing.T) {
	for _, tc := range []struct {
		name      string
		detail    string
		status    contract.Status
		warnings  []string
		wantLines []string
	}{
		{
			name:   "multiple commands fail",
			detail: "GPU driver unavailable",
			status: contract.StatusUnknown,
			warnings: []string{
				"nvidia-smi -q 失败: GPU driver unavailable",
				"nvidia-smi -q -d ECC 失败: GPU driver unavailable",
				"nvidia-smi topo -m 失败: GPU driver unavailable",
				"nvidia-smi nvlink --status 失败: GPU driver unavailable",
				"nvidia-smi topo -p2p p 失败: GPU driver unavailable",
				"nvidia-smi topo -p2p n 失败: GPU driver unavailable",
			},
			wantLines: []string{
				"[未知] nvidia-smi topo -m 失败: GPU driver unavailable",
				"[未知] nvidia-smi nvlink --status 失败: GPU driver unavailable",
				"[未知] nvidia-smi topo -p2p p 失败: GPU driver unavailable",
				"[未知] nvidia-smi topo -p2p n 失败: GPU driver unavailable",
				"[警告] nvidia-smi -q 失败: GPU driver unavailable",
				"[警告] nvidia-smi -q -d ECC 失败: GPU driver unavailable",
			},
		},
		{
			name:   "raw measurements have no warning",
			detail: "Operation not supported",
			status: contract.StatusUnsupported,
			warnings: []string{
				"nvidia-smi -q 失败: Operation not supported",
				"nvidia-smi topo -m 失败: Operation not supported",
			},
			wantLines: []string{
				"[未知] nvidia-smi topo -m 失败: Operation not supported",
				"[不支持] nvidia-smi nvlink --status: Operation not supported",
				"[不支持] nvidia-smi topo -p2p p: Operation not supported",
				"[不支持] nvidia-smi topo -p2p n: Operation not supported",
				"[警告] nvidia-smi -q 失败: Operation not supported",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			measurement := contract.NewMeasurement(nil, "", "real", tc.status, tc.detail)
			module := &contract.Module{
				Status: contract.ModulePartial,
				Data: map[string]any{
					"nvlink_topology": contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未采集 nvidia-smi topo -m"),
					"nvlink_status":   measurement,
					"p2p_pcie":        measurement,
					"p2p_nvlink":      measurement,
				},
				Warnings: tc.warnings,
			}
			out := stripANSI(renderOne(t, "gpu", module))
			_, diagnostics, _ := strings.Cut(strings.TrimSpace(out), "\n")
			if want := strings.Join(tc.wantLines, "\n"); diagnostics != want {
				t.Errorf("GPU diagnostics:\n%s\nwant:\n%s", diagnostics, want)
			}
		})
	}
}

func TestRenderOEMTable(t *testing.T) {
	mod := &contract.Module{
		Status: contract.ModuleOK,
		Data: map[string]any{
			"server_name":       contract.NewMeasurement("PowerEdge R750", "", "real", contract.StatusOK, ""),
			"serial":            contract.NewMeasurement("ABC123", "", "real", contract.StatusOK, ""),
			"server_version":    contract.NewMeasurement("1.0", "", "real", contract.StatusOK, ""),
			"server_vendor":     contract.NewMeasurement("Dell Inc.", "", "real", contract.StatusOK, ""),
			"bios_version":      contract.NewMeasurement("2.5.0", "", "real", contract.StatusOK, ""),
			"bios_vendor":       contract.NewMeasurement("Dell Inc.", "", "real", contract.StatusOK, ""),
			"bios_release_date": contract.NewMeasurement("2026-01-01", "", "real", contract.StatusOK, ""),
			"board_model":       contract.NewMeasurement("0ABC", "", "real", contract.StatusOK, ""),
			"board_version":     contract.NewMeasurement("A01", "", "real", contract.StatusOK, ""),
			"board_serial":      contract.NewMeasurement("BOARD123", "", "real", contract.StatusOK, ""),
		},
	}
	out := renderOne(t, "oem", mod)
	hasInOrder(t, out,
		"字段", "值",
		"服务器名称", "PowerEdge R750",
		"唯一序列号", "ABC123",
		"服务器版本", "1.0",
		"服务器厂商", "Dell Inc.",
		"BIOS 版本", "2.5.0",
		"BIOS 厂商", "Dell Inc.",
		"发布日期", "2026-01-01",
		"主板型号", "0ABC",
		"主板版本", "A01",
		"主板序列号", "BOARD123",
	)
	if strings.Contains(out, "UUID") {
		t.Errorf("OEM output should not contain UUID:\n%s", out)
	}
	// 纵向两列表格：每行只包含一个字段名及其值。
	for _, line := range strings.Split(stripANSI(out), "\n") {
		if strings.Contains(line, "服务器名称") && strings.Contains(line, "唯一序列号") {
			t.Errorf("OEM fields should be on separate rows: %s", line)
		}
	}
}
