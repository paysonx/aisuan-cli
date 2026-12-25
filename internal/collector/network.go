package collector

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"aisuan/internal/contract"
)

type Network struct{}

func (Network) Name() string { return "network" }
func (Network) RequiredTools() []string {
	// ethtool、ibstat、mlxfwmanager、mst 和 mlxconfig 按需探测，缺失不阻塞 PCI 枚举。
	return []string{"ip", "lspci"}
}

// OptionalTools 返回按需探测、缺失不阻塞交付的工具名。
func OptionalTools() []string {
	return []string{"ethtool", "ibstat", "mlxfwmanager", "mlxconfig", "mst"}
}

type networkDeps struct {
	run         func(context.Context, string, ...string) (string, error)
	netdevNames func() []string
	netdevAddr  func(string) string
	rdmaNames   func() []string
	rdmaAddr    func(string) string
	isVF        func(string) bool
}

func defaultNetworkDeps() networkDeps {
	return networkDeps{
		run:         run,
		netdevNames: func() []string { return readDirNames("/sys/class/net") },
		netdevAddr:  pciAddrFor,
		rdmaNames:   func() []string { return readDirNames("/sys/class/infiniband") },
		rdmaAddr: func(name string) string {
			target, err := os.Readlink("/sys/class/infiniband/" + name + "/device")
			if err != nil {
				return ""
			}
			return normalizePCIAddr(filepath.Base(target))
		},
		isVF: func(addr string) bool {
			_, err := os.Stat("/sys/bus/pci/devices/" + addr + "/physfn")
			return err == nil
		},
	}
}

func readDirNames(path string) []string {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func pciAddrFor(ifname string) string {
	target, err := os.Readlink("/sys/class/net/" + ifname + "/device")
	if err != nil {
		return ""
	}
	return normalizePCIAddr(filepath.Base(target))
}

func emptyNetworkData(detail string) map[string]any {
	return map[string]any{
		"pci_nics":          []contract.Record{},
		"cx_cards":          []contract.Record{},
		"cx_count":          unknownMeasurement(detail),
		"cx_function_count": unknownMeasurement(detail),
		"rdma_devices":      []contract.Record{},
		"rdma_ports":        []contract.Record{},
		"port_configs":      []contract.Record{},
	}
}

func measurementString(m contract.Measurement) string {
	if m.Status != contract.StatusOK || m.Value == nil {
		return ""
	}
	return fmt.Sprint(m.Value)
}

func networkValue(v any) contract.Measurement {
	return contract.NewMeasurement(v, "", "real", contract.StatusOK, "")
}

func networkText(v, missing string) contract.Measurement {
	if v == "" {
		return unknownMeasurement(missing)
	}
	return networkValue(v)
}

func collectPCINICs(ctx context.Context, deps networkDeps, devices []pciNetworkDevice, warn func(string)) ([]contract.Record, map[string]contract.Record) {
	vv, err := deps.run(ctx, "lspci", "-Dvv")
	if err != nil {
		warn("lspci -Dvv 不可用: " + err.Error())
	}
	sections := parsePCISections(vv)
	interfaces := map[string]string{}
	if deps.netdevNames != nil && deps.netdevAddr != nil {
		for _, name := range deps.netdevNames() {
			addr := normalizePCIAddr(deps.netdevAddr(name))
			if addr != "" && interfaces[addr] == "" {
				interfaces[addr] = name
			}
		}
	}
	nics := make([]contract.Record, 0, len(devices))
	byAddr := map[string]contract.Record{}
	for _, dev := range devices {
		name := interfaces[dev.Address]
		mac := unknownMeasurement("未匹配到网络接口")
		if name != "" {
			out, err := deps.run(ctx, "ethtool", "-P", name)
			if err != nil {
				mac = unknownMeasurement("ethtool -P 不可用: " + err.Error())
				warn(mac.Detail)
			} else {
				mac = parsePermanentMAC(out)
			}
		}
		cap, sta, pn, sn, ec := parsePCILinkAndVPD(sections[dev.Address])
		rec := contract.Record{
			"pci_address":     networkValue(dev.Address),
			"vendor_id":       networkValue(dev.VendorID),
			"device_id":       networkValue(dev.DeviceID),
			"device_class":    networkValue(dev.ClassName),
			"vendor":          networkText(dev.Vendor, "无法从 lspci 解析厂商"),
			"model":           networkText(dev.Model, "无法从 lspci 解析型号"),
			"interface":       networkText(name, "未匹配到网络接口"),
			"permanent_mac":   mac,
			"pcie_link_cap":   cap,
			"pcie_link_sta":   sta,
			"vpd_part_number": pn,
			"serial_number":   sn,
			"revision":        ec,
		}
		nics = append(nics, rec)
		byAddr[dev.Address] = rec
	}
	return nics, byAddr
}

func collectNetwork(ctx context.Context, deps networkDeps) (*contract.Module, error) {
	if deps.run == nil {
		return nil, fmt.Errorf("network deps.run is nil")
	}
	nnOut, err := deps.run(ctx, "lspci", "-Dnn")
	if err != nil {
		return nil, fmt.Errorf("lspci -Dnn: %w", err)
	}
	devices := parsePCINetworkDevices(nnOut)
	if len(devices) == 0 {
		return &contract.Module{
			Status: contract.ModuleMissing,
			Data:   emptyNetworkData("未发现网络类 PCI 设备"),
		}, nil
	}

	warnings := []string{}
	warnSet := map[string]bool{}
	addWarning := func(msg string) {
		if msg == "" || warnSet[msg] {
			return
		}
		warnSet[msg] = true
		warnings = append(warnings, msg)
	}

	pciNics, pciByAddr := collectPCINICs(ctx, deps, devices, addWarning)
	var candidates []pciNetworkDevice
	for _, dev := range devices {
		if dev.VendorID != cxVendorID {
			continue
		}
		dev.VF = deps.isVF != nil && deps.isVF(dev.Address)
		if !dev.VF {
			candidates = append(candidates, dev)
		}
	}

	firmware := map[string]cxFirmware{}
	if len(candidates) > 0 {
		out, err := deps.run(ctx, "mlxfwmanager", "--query")
		if err != nil {
			addWarning("mlxfwmanager 不可用: " + err.Error())
		} else {
			firmware = parseMLXFWManager(out)
			if len(firmware) == 0 {
				addWarning("mlxfwmanager 未返回设备信息")
			}
		}
	}

	mst := map[string]string{}
	if len(candidates) > 0 {
		out, err := deps.run(ctx, "mst", "status", "-v")
		if err != nil {
			addWarning("mst 不可用: " + err.Error())
		} else {
			mst = parseMSTDevices(out)
		}
	}

	var cxDevices []pciNetworkDevice
	for _, dev := range candidates {
		if path := mst[dev.Address]; path != "" {
			if f, ok := firmware[path]; ok {
				firmware[dev.Address] = f
			}
		}
		if isConnectXPF(dev, firmware[dev.Address]) {
			cxDevices = append(cxDevices, dev)
		}
	}
	cxCards := groupCXCards(cxDevices, pciByAddr, firmware)

	rdmaPorts := []contract.Record{}
	rdmaDevices := []contract.Record{}
	// 在 PCI 主表复用 rdma_device 作为关联键，不扩充 ibstat 的八项业务字段。
	rdmaByAddr := map[string][]string{}
	if deps.rdmaNames != nil && deps.rdmaAddr != nil {
		for _, name := range deps.rdmaNames() {
			if addr := normalizePCIAddr(deps.rdmaAddr(name)); addr != "" {
				rdmaByAddr[addr] = append(rdmaByAddr[addr], name)
			}
		}
	}
	for addr, rec := range pciByAddr {
		rec["rdma_device"] = networkText(strings.Join(rdmaByAddr[addr], ", "), "未匹配到 RDMA 设备")
	}
	if len(cxDevices) > 0 || len(rdmaByAddr) > 0 {
		out, err := deps.run(ctx, "ibstat")
		if err != nil {
			addWarning("ibstat 不可用: " + err.Error())
		} else {
			rdmaDevices, rdmaPorts = parseIBStat(out)
		}
	}

	cxRDMA := map[string]bool{}
	for _, dev := range cxDevices {
		for _, name := range rdmaByAddr[dev.Address] {
			cxRDMA[name] = true
		}
	}
	for _, port := range rdmaPorts {
		device := measurementString(port["rdma_device"])
		if !cxRDMA[device] {
			continue
		}
		speed := unknownMeasurement("mlxlink 未返回 Speed")
		width := unknownMeasurement("mlxlink 未返回 Width")
		portNum := measurementString(port["port"])
		if portNum == "" {
			speed = unknownMeasurement("mlxlink 未返回端口")
			width = speed
		} else if out, err := deps.run(ctx, "mlxlink", "-d", device, "-p", portNum); err != nil {
			addWarning("mlxlink 不可用: " + err.Error())
			speed = unknownMeasurement("mlxlink 不可用: " + err.Error())
			width = speed
		} else {
			speed, width = parseMLXLinkOperational(out)
		}
		port["speed"] = speed
		port["width"] = width
	}

	portConfigs := []contract.Record{}
	for _, dev := range cxDevices {
		cfg := contract.Record{
			"pci_address": contract.NewMeasurement(dev.Address, "", "real", contract.StatusOK, ""),
		}
		path := mst[dev.Address]
		if path == "" {
			cfg["link_type_p1"] = unknownMeasurement("未找到该设备的 MST 设备")
			cfg["link_type_p2"] = unknownMeasurement("未找到该设备的 MST 设备")
		} else if out, err := deps.run(ctx, "mlxconfig", "-d", path, "q"); err != nil {
			addWarning("mlxconfig 不可用: " + err.Error())
			cfg["link_type_p1"] = unknownMeasurement("mlxconfig 不可用: " + err.Error())
			cfg["link_type_p2"] = unknownMeasurement("mlxconfig 不可用: " + err.Error())
		} else {
			cfg["link_type_p1"], cfg["link_type_p2"] = parseMLXConfig(out)
		}
		portConfigs = append(portConfigs, cfg)
	}

	data := emptyNetworkData("未发现网络类 PCI 设备")
	data["pci_nics"] = pciNics
	data["cx_cards"] = cxCards
	data["cx_count"] = contract.NewMeasurement(len(cxCards), "", "real", contract.StatusOK, "")
	data["cx_function_count"] = contract.NewMeasurement(len(cxDevices), "", "real", contract.StatusOK, "")
	data["rdma_devices"] = rdmaDevices
	data["rdma_ports"] = rdmaPorts
	data["port_configs"] = portConfigs

	return &contract.Module{
		Status:   contract.ModuleOK,
		Data:     data,
		Warnings: warnings,
	}, nil
}

func mockNetworkMeasurement(v any) contract.Measurement {
	if v == nil {
		return contract.NewMeasurement(nil, "", "mock", contract.StatusUnknown, "mock 无此信息")
	}
	return contract.NewMeasurement(v, "", "mock", contract.StatusOK, "")
}

func mockNetworkModule() *contract.Module {
	data := map[string]any{
		"pci_nics": []contract.Record{
			{
				"pci_address":     mockNetworkMeasurement("0000:01:00.0"),
				"device_class":    mockNetworkMeasurement("Ethernet controller"),
				"vendor_id":       mockNetworkMeasurement("15b3"),
				"device_id":       mockNetworkMeasurement("1021"),
				"vendor":          mockNetworkMeasurement("Mellanox Technologies"),
				"model":           mockNetworkMeasurement("MT2910 Family [ConnectX-7]"),
				"interface":       mockNetworkMeasurement("enp6s0"),
				"rdma_device":     mockNetworkMeasurement("mlx5_0"),
				"permanent_mac":   mockNetworkMeasurement("48:5f:08:4d:1f:0d"),
				"pcie_link_cap":   mockNetworkMeasurement("Speed 8GT/s, Width x4"),
				"pcie_link_sta":   mockNetworkMeasurement("Speed 8GT/s, Width x1 (downgraded)"),
				"vpd_part_number": mockNetworkMeasurement("MCX75310AAS-NEAT"),
				"serial_number":   mockNetworkMeasurement("SN-CARD1"),
				"revision":        mockNetworkMeasurement("R1"),
			},
			{
				"pci_address":     mockNetworkMeasurement("0000:06:00.0"),
				"device_class":    mockNetworkMeasurement("Ethernet controller"),
				"vendor_id":       mockNetworkMeasurement("1d6a"),
				"device_id":       mockNetworkMeasurement("07b1"),
				"vendor":          mockNetworkMeasurement("Aquantia Corp."),
				"model":           mockNetworkMeasurement("AQC107 NBase-T/IEEE 802.3bz Ethernet Controller [AQtion]"),
				"interface":       mockNetworkMeasurement(nil),
				"rdma_device":     mockNetworkMeasurement(nil),
				"permanent_mac":   mockNetworkMeasurement(nil),
				"pcie_link_cap":   mockNetworkMeasurement("Speed 8GT/s, Width x4"),
				"pcie_link_sta":   mockNetworkMeasurement("Speed 8GT/s, Width x1"),
				"vpd_part_number": mockNetworkMeasurement(nil),
				"serial_number":   mockNetworkMeasurement(nil),
				"revision":        mockNetworkMeasurement(nil),
			},
		},
		"cx_cards": []contract.Record{
			{
				"pci_address":      mockNetworkMeasurement("0000:01:00.0"),
				"pci_functions":    mockNetworkMeasurement("0000:01:00.0"),
				"vpd_part_number":  mockNetworkMeasurement("MCX75310AAS-NEAT"),
				"serial_number":    mockNetworkMeasurement("SN-CARD1"),
				"revision":         mockNetworkMeasurement("R1"),
				"device_type":      mockNetworkMeasurement("ConnectX-7"),
				"pci_device_name":  mockNetworkMeasurement("/dev/mst/mt4129_pciconf0"),
				"part_number":      mockNetworkMeasurement("MCX75310AAS-NEAT"),
				"description":      mockNetworkMeasurement("ConnectX-7 adapter card"),
				"psid":             mockNetworkMeasurement("MT_0000000019"),
				"base_guid":        mockNetworkMeasurement("0c42a10300d7e4b8"),
				"base_mac":         mockNetworkMeasurement("0c42a103d7e4"),
				"firmware_version": mockNetworkMeasurement("28.42.1000"),
				"pxe_version":      mockNetworkMeasurement("3.6.0600"),
				"uefi_version":     mockNetworkMeasurement("14.22.0000"),
			},
		},
		"cx_count":          mockNetworkMeasurement(1),
		"cx_function_count": mockNetworkMeasurement(1),
		"rdma_devices": []contract.Record{
			{
				"rdma_device": mockNetworkMeasurement("mlx5_0"),
				"port_count":  mockNetworkMeasurement(2),
				"node_guid":   mockNetworkMeasurement("0x0c42a10300d7e4b8"),
			},
		},
		"rdma_ports": []contract.Record{
			{
				"rdma_device":    mockNetworkMeasurement("mlx5_0"),
				"port":           mockNetworkMeasurement("1"),
				"port_guid":      mockNetworkMeasurement("0x0c42a10300d7e4b8"),
				"link_layer":     mockNetworkMeasurement("Ethernet"),
				"state":          mockNetworkMeasurement("Active"),
				"physical_state": mockNetworkMeasurement("LinkUp"),
				"speed":          mockNetworkMeasurement("400G"),
				"width":          mockNetworkMeasurement("4x"),
			},
			{
				"rdma_device":    mockNetworkMeasurement("mlx5_0"),
				"port":           mockNetworkMeasurement("2"),
				"port_guid":      mockNetworkMeasurement("0x0c42a10300d7e4b9"),
				"link_layer":     mockNetworkMeasurement("Ethernet"),
				"state":          mockNetworkMeasurement("Down"),
				"physical_state": mockNetworkMeasurement("Polling"),
				"speed":          mockNetworkMeasurement("200G"),
				"width":          mockNetworkMeasurement("2x"),
			},
		},
		"port_configs": []contract.Record{
			{
				"pci_address":  mockNetworkMeasurement("0000:01:00.0"),
				"link_type_p1": mockNetworkMeasurement("IB(1)"),
				"link_type_p2": mockNetworkMeasurement("ETH(2)"),
			},
		},
	}
	return &contract.Module{Status: contract.ModuleOK, Data: data}
}

func (Network) Collect(ctx context.Context, mode contract.Mode) (*contract.Module, error) {
	if mode == contract.ModeMock {
		return mockNetworkModule(), nil
	}
	return collectNetwork(ctx, defaultNetworkDeps())
}
