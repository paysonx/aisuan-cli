package cli

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"aisuan/internal/contract"
	"aisuan/internal/pdf"
	"aisuan/internal/report"
)

// buildHardwareSections 把采集报告各模块的实测数据整理成 PDF 硬件清单章的表格结构，
// 表头与字段和 CLI 表格保持一致，使终端查询与 PDF 报告展示同一套数据。
func buildHardwareSections(rep *contract.Report) []pdf.HardwareSection {
	if rep == nil {
		return nil
	}
	order := append([]string(nil), report.ModuleOrder...)
	seen := make(map[string]bool, len(order))
	for _, m := range order {
		seen[m] = true
	}
	extras := make([]string, 0)
	for m := range rep.Modules {
		if !seen[m] {
			extras = append(extras, m)
		}
	}
	sort.Strings(extras)
	order = append(order, extras...)

	sections := make([]pdf.HardwareSection, 0, len(order))
	for _, name := range order {
		sec := pdf.HardwareSection{Module: name, Status: "未采集"}
		mod := rep.Modules[name]
		if mod == nil {
			sec.Note = "本次采集未返回该模块数据；诊断明细见异常清单与证据包。"
			sections = append(sections, sec)
			continue
		}
		sec.Status = fmt.Sprintf("%s（%s）", mod.Status.Label(), mod.Status)
		if len(mod.Data) == 0 {
			sec.Note = "该模块未采集到可用数据；诊断明细见异常清单与证据包。"
			sections = append(sections, sec)
			continue
		}
		sec.Intro, sec.Tables = hardwareModuleContent(name, hardwareNormalizeData(mod.Data))
		if len(sec.Tables) == 0 {
			sec.Note = "该模块未提取到可展示的硬件数据；原始明细见证据包。"
		}
		sections = append(sections, sec)
	}
	return sections
}

// hardwareNormalizeData 把 Module.Data 统一成与内存采集结果相同的类型
// （Measurement / Record / []Record）。collect-1/report.json 从磁盘读回时，
// Data 是纯 JSON 通用树（map[string]any），这里按结构与 CLI 渲染兼容的类型对齐。
func hardwareNormalizeData(data map[string]any) map[string]any {
	if data == nil {
		return nil
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return data
	}
	var generic map[string]any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return data
	}
	out := make(map[string]any, len(generic))
	for k, v := range generic {
		out[k] = hardwareNormalizeNode(v)
	}
	return out
}

func hardwareNormalizeNode(v any) any {
	switch t := v.(type) {
	case map[string]any:
		if m, ok := hardwareDecodeMeasurement(t); ok {
			return m
		}
		if len(t) > 0 {
			rec := make(contract.Record, len(t))
			all := true
			for k, mv := range t {
				m, ok := hardwareDecodeMeasurementValue(mv)
				if !ok {
					all = false
					break
				}
				rec[k] = m
			}
			if all {
				return rec
			}
		}
		out := make(map[string]any, len(t))
		for k, sub := range t {
			out[k] = hardwareNormalizeNode(sub)
		}
		return out
	case []any:
		out := make([]any, len(t))
		allRecords := len(t) > 0
		for i, sub := range t {
			out[i] = hardwareNormalizeNode(sub)
			if _, ok := out[i].(contract.Record); !ok {
				allRecords = false
			}
		}
		if allRecords {
			recs := make([]contract.Record, len(out))
			for i := range out {
				recs[i] = out[i].(contract.Record)
			}
			return recs
		}
		return out
	}
	return v
}

func hardwareDecodeMeasurementValue(v any) (contract.Measurement, bool) {
	switch t := v.(type) {
	case contract.Measurement:
		return t, true
	case map[string]any:
		return hardwareDecodeMeasurement(t)
	}
	return contract.Measurement{}, false
}

// hardwareDecodeMeasurement 识别 {value,unit,source,status,detail} 形状的测量叶子。
func hardwareDecodeMeasurement(m map[string]any) (contract.Measurement, bool) {
	if _, ok := m["status"]; !ok {
		return contract.Measurement{}, false
	}
	meas := contract.Measurement{Value: m["value"]}
	for k, v := range m {
		switch k {
		case "value":
		case "unit":
			s, ok := v.(string)
			if !ok {
				return contract.Measurement{}, false
			}
			meas.Unit = s
		case "source":
			s, ok := v.(string)
			if !ok {
				return contract.Measurement{}, false
			}
			meas.Source = s
		case "status":
			s, ok := v.(string)
			if !ok {
				return contract.Measurement{}, false
			}
			meas.Status = contract.Status(s)
		case "detail":
			s, ok := v.(string)
			if !ok {
				return contract.Measurement{}, false
			}
			meas.Detail = s
		default:
			return contract.Measurement{}, false
		}
	}
	return meas, true
}

// hardwareModuleContent 构建单个模块的说明与表格列表。
func hardwareModuleContent(name string, data map[string]any) (string, []pdf.HardwareTable) {
	switch name {
	case "cpu":
		return "", []pdf.HardwareTable{hardwareCPUTable(data)}
	case "memory":
		return hardwareMemoryIntro(data), []pdf.HardwareTable{hardwareMemoryTable(data)}
	case "disk":
		return fmt.Sprintf("共检测到 %d 块硬盘（含 SATA/SAS 与 NVMe）。", len(dataRecordSlice(data, "disks"))), []pdf.HardwareTable{hardwareDiskTable(data)}
	case "gpu":
		return "", hardwareGPUTables(data)
	case "network":
		return hardwareNetworkIntro(data), hardwareNetworkTables(data)
	case "bmc":
		return "", hardwareBMCTables(data)
	case "raid":
		return "", hardwareRAIDTables(data)
	case "oem":
		return "", []pdf.HardwareTable{hardwareOEMTable(data)}
	case "psu":
		return "", hardwarePSUTables(data)
	default:
		return "", []pdf.HardwareTable{hardwareFallbackTable(data)}
	}
}

func hardwareCPUTable(data map[string]any) pdf.HardwareTable {
	cpus := dataRecordSlice(data, "cpus")
	rows := make([][]string, 0, len(cpus))
	for _, c := range cpus {
		rows = append(rows, []string{
			recordCell(c, "socket"),
			recordCell(c, "model"),
			recordCell(c, "manufacturer"),
			recordCell(c, "family"),
			recordCell(c, "cores"),
			recordCell(c, "threads"),
			recordCell(c, "core_count"),
			recordCell(c, "core_enabled"),
			recordCell(c, "thread_count"),
			recordCell(c, "thread_enabled"),
			recordCell(c, "max_clock_mhz"),
			recordCell(c, "min_clock_mhz"),
		})
	}
	if len(rows) == 0 {
		rows = append(rows, []string{
			"-",
			dataCell(data, "model"),
			"-",
			"-",
			dataCell(data, "cores"),
			dataCell(data, "threads"),
			"-",
			"-",
			"-",
			"-",
			dataCell(data, "max_clock_mhz"),
			dataCell(data, "min_clock_mhz"),
		})
	}
	return pdf.HardwareTable{
		Headers: []string{"插槽", "处理器型号", "制造商", "家族", "每路核心数", "每路线程数", "核心总数", "启用核心数", "线程总数", "启用线程数", "最高频率 (MHz)", "最低频率 (MHz)"},
		Rows:    rows,
		Footers: [][]string{
			{"插槽数", dataCell(data, "sockets")},
			{"总核心数", dataCell(data, "total_cores")},
			{"总线程数", dataCell(data, "total_threads")},
		},
	}
}

// installedDIMMRows 过滤掉空槽位（序列号/料号/类型/容量/厂商全为空），只保留已安装内存。
// 空槽位数量在模块说明中给出，避免表格出现整行“-”。
func installedDIMMRows(dimms []contract.Record) [][]string {
	rows := make([][]string, 0, len(dimms))
	for _, d := range dimms {
		fields := []string{
			recordCell(d, "serial"),
			recordCell(d, "part_number"),
			recordCell(d, "type"),
			recordUnitCell(d, "size"),
			recordCell(d, "configured_speed"),
			recordCell(d, "speed"),
			recordCell(d, "manufacturer"),
		}
		installed := false
		for _, f := range fields {
			if f != "-" && f != "" {
				installed = true
				break
			}
		}
		if !installed {
			continue
		}
		row := append([]string{recordCell(d, "locator")}, fields...)
		row = append(row, strconv.Itoa(len(rows)+1))
		rows = append(rows, row)
	}
	return rows
}

func hardwareMemoryIntro(data map[string]any) string {
	dimms := dataRecordSlice(data, "dimms")
	installed := len(installedDIMMRows(dimms))
	if len(dimms) == 0 {
		return ""
	}
	return fmt.Sprintf("检测到 %d 个内存槽位，其中 %d 个已安装内存；空槽位未列出。", len(dimms), installed)
}

func hardwareMemoryTable(data map[string]any) pdf.HardwareTable {
	return pdf.HardwareTable{
		Headers: []string{"槽位", "序列号", "物料号", "类型", "容量", "当前频率", "最大频率", "厂商", "计数"},
		Rows:    installedDIMMRows(dataRecordSlice(data, "dimms")),
		Footers: [][]string{
			{"已安装条数", dataCell(data, "total_modules")},
			{"总容量", dataUnitCell(data, "total_capacity")},
		},
	}
}

func hardwareDiskTable(data map[string]any) pdf.HardwareTable {
	disks := dataRecordSlice(data, "disks")
	rows := make([][]string, 0, len(disks))
	for _, d := range disks {
		var capacity contract.Measurement
		if m, ok := d["capacity"]; ok {
			capacity = m
		}
		rows = append(rows, []string{
			recordCell(d, "name"),
			recordCell(d, "model"),
			recordCell(d, "serial"),
			humanBytes(capacity),
			recordCell(d, "interface"),
			recordCell(d, "firmware"),
			recordUnitCell(d, "power_on_hours"),
			recordCell(d, "power_cycles"),
			recordCell(d, "unsafe_shutdowns"),
			recordUnitCell(d, "temperature"),
			recordCell(d, "smart_test_result"),
		})
	}
	return pdf.HardwareTable{
		Headers: []string{"设备名", "型号", "序列号", "容量", "传输接口", "固件版本", "通电时间", "通电次数", "不正常关机次数", "温度", "SMART 测试结果"},
		Rows:    rows,
	}
}

func hardwareGPUTables(data map[string]any) []pdf.HardwareTable {
	gpus := dataRecordSlice(data, "gpus")
	if len(gpus) == 0 {
		return nil
	}
	var tables []pdf.HardwareTable

	rows := make([][]string, 0, len(gpus))
	for _, g := range gpus {
		rows = append(rows, []string{
			recordCell(g, "index"),
			shortPCIBusID(recordCell(g, "pci_bus_id")),
			recordCell(g, "model"),
			recordCell(g, "architecture"),
			recordCell(g, "serial"),
			recordCell(g, "memory"),
			recordCell(g, "power"),
			recordCell(g, "current_power_limit"),
			recordCell(g, "temperature"),
			pcieLinkCell(g, "pcie_gen_max", "pcie_link_width_max"),
			pcieLinkCell(g, "pcie_gen_current", "pcie_link_width_current"),
			recordCell(g, "ecc_status"),
			recordCell(g, "vbios_version"),
			recordCell(g, "image_version"),
		})
	}
	tables = append(tables, pdf.HardwareTable{
		Title:   "GPU 基本信息",
		Headers: []string{"GPU ID", "Bus ID", "型号", "架构", "序列号", "显存", "当前功耗", "当前最大功耗", "温度 (°C)", "PCIe 最大", "PCIe 当前", "ECC", "VBIOS 版本", "镜像版本"},
		Rows:    rows,
	})

	// ECC 明细表只在存在有效 ECC 数据（非 N/A）时输出，避免整表无信息量。
	if eccDataPresent(gpus) {
		headers := []string{"ECC 参数"}
		for i, g := range gpus {
			idx := recordCell(g, "index")
			if idx == "" || idx == "-" {
				idx = fmt.Sprintf("%d", i)
			}
			header := "GPU" + idx
			if bus := recordCell(g, "pci_bus_id"); bus != "" && bus != "-" {
				header += " " + shortPCIBusID(bus)
			}
			headers = append(headers, header)
		}
		eccRows := make([][]string, 0, len(eccTreeRows))
		for _, tr := range eccTreeRows {
			row := make([]string, len(headers))
			row[0] = strings.Repeat("  ", tr.indent) + tr.label
			if tr.key != "" {
				for i, g := range gpus {
					row[i+1] = recordCell(g, tr.key)
				}
			}
			eccRows = append(eccRows, row)
		}
		tables = append(tables, pdf.HardwareTable{
			Title:   "ECC 错误统计",
			Headers: headers,
			Rows:    eccRows,
		})
	}

	// 拓扑/P2P 矩阵仅对多卡机器输出；单卡时矩阵只有自身一格，没有信息量。
	if len(gpus) > 1 {
		if topo := hardwareTopoTable(data); topo != nil {
			tables = append(tables, *topo)
		}
		if raw := rawMeasurementText(data, "p2p_pcie"); raw != "" {
			tables = append(tables, pdf.HardwareTable{Title: "PCIe P2P 通信矩阵（nvidia-smi topo -p2p p）", Raw: raw})
		}
		if raw := rawMeasurementText(data, "p2p_nvlink"); raw != "" {
			tables = append(tables, pdf.HardwareTable{Title: "NVLink P2P 通信矩阵（nvidia-smi topo -p2p n）", Raw: raw})
		}
	}
	if raw := rawMeasurementText(data, "nvlink_status"); raw != "" {
		tables = append(tables, pdf.HardwareTable{Title: "NVLink 链路状态（nvidia-smi nvlink --status）", Raw: raw})
	}
	return tables
}

// eccDataPresent 判断 GPU 记录中是否存在真实 ECC 数据（而非 N/A 占位）。
func eccDataPresent(gpus []contract.Record) bool {
	for _, g := range gpus {
		for _, tr := range eccTreeRows {
			if tr.key == "" {
				continue
			}
			v := recordCell(g, tr.key)
			if v != "-" && v != "N/A" && v != "No" && v != "Disabled" && v != "" {
				return true
			}
		}
	}
	return false
}

// rawMeasurementText 读取成功的原始命令输出（去 ANSI、去尾部空行）；不可用返回空串。
func rawMeasurementText(data map[string]any, key string) string {
	m, ok := data[key].(contract.Measurement)
	if !ok || m.Status != contract.StatusOK || m.Value == nil {
		return ""
	}
	text := strings.TrimRight(stripANSI(fmt.Sprintf("%v", m.Value)), "\n")
	if strings.TrimSpace(text) == "" {
		return ""
	}
	return text
}

// hardwareTopoTable 解析 nvidia-smi topo -m 输出为“设备 × GPU/NIC 列”矩阵表。
func hardwareTopoTable(data map[string]any) *pdf.HardwareTable {
	var raw string
	if m, ok := data["nvlink_topology"].(contract.Measurement); ok &&
		m.Status == contract.StatusOK && m.Value != nil {
		raw, _ = m.Value.(string)
	}
	raw = strings.TrimRight(stripANSI(raw), "\n")
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	lines := strings.Split(raw, "\n")
	headerIdx := -1
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		if strings.HasPrefix(t, "Legend") {
			break
		}
		if strings.Contains(t, "GPU0") && strings.Contains(line, "\t") {
			headerIdx = i
			break
		}
	}
	if headerIdx < 0 {
		return &pdf.HardwareTable{Title: "GPU 互联拓扑（nvidia-smi topo -m）", Raw: raw}
	}
	headerCells := strings.Split(lines[headerIdx], "\t")
	if len(headerCells) > 0 && strings.TrimSpace(headerCells[0]) != "" {
		headerCells = append([]string{""}, headerCells...)
	}
	var keep []int
	headers := []string{"设备"}
	for i, h := range headerCells {
		h = strings.TrimSpace(h)
		if topoColRE.MatchString(h) {
			keep = append(keep, i)
			headers = append(headers, h)
		}
	}
	var rows [][]string
	for i := headerIdx + 1; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if t == "" {
			continue
		}
		if strings.HasPrefix(t, "Legend") {
			break
		}
		cells := strings.Split(lines[i], "\t")
		label := strings.TrimSpace(cells[0])
		if !topoColRE.MatchString(label) || !strings.HasPrefix(label, "GPU") {
			continue
		}
		row := []string{label}
		for _, idx := range keep {
			if idx < len(cells) {
				row = append(row, strings.TrimSpace(cells[idx]))
			} else {
				row = append(row, "")
			}
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 || len(keep) == 0 {
		return &pdf.HardwareTable{Title: "GPU 互联拓扑（nvidia-smi topo -m）", Raw: raw}
	}
	return &pdf.HardwareTable{Title: "GPU 互联拓扑（nvidia-smi topo -m）", Headers: headers, Rows: rows}
}

func hardwareNetworkIntro(data map[string]any) string {
	nics := dataRecordSlice(data, "pci_nics")
	cards := dataRecordSlice(data, "cx_cards")
	if len(cards) == 0 {
		return fmt.Sprintf("基础网卡 %d 张；未检测到 CX 智能网卡。", len(nics))
	}
	return fmt.Sprintf("基础网卡 %d 张，CX 智能网卡 %d 张。", len(nics), len(cards))
}

func hardwareNetworkTables(data map[string]any) []pdf.HardwareTable {
	var tables []pdf.HardwareTable
	nics := dataRecordSlice(data, "pci_nics")
	if len(nics) > 0 {
		rows := make([][]string, len(nics))
		for i, nic := range nics {
			vendor := recordCell(nic, "vendor")
			if short, ok := nicVendorNames[vendor]; ok {
				vendor = short
			}
			rows[i] = []string{
				recordCell(nic, "pci_address"),
				vendor,
				compactNICModel(recordCell(nic, "model")),
				recordCell(nic, "interface"),
				recordCell(nic, "permanent_mac"),
				compactNICLinkPair(recordCell(nic, "pcie_link_cap"), recordCell(nic, "pcie_link_sta")),
			}
		}
		tables = append(tables, pdf.HardwareTable{
			Title:   "基础网卡",
			Headers: []string{"PCI 地址", "厂商", "型号", "网络接口", "永久 MAC", "PCIe 链路"},
			Rows:    rows,
		})
	}

	cards := dataRecordSlice(data, "cx_cards")
	if len(cards) > 0 {
		rdmaByAddr := make(map[string]string)
		for _, nic := range nics {
			addr, dev := recordCell(nic, "pci_address"), recordCell(nic, "rdma_device")
			if addr != "-" && dev != "-" {
				rdmaByAddr[addr] = dev
			}
		}
		configs := dataRecordSlice(data, "port_configs")
		ports := dataRecordSlice(data, "rdma_ports")
		rows := make([][]string, len(cards))
		for i, card := range cards {
			addr := recordCell(card, "pci_address")
			funcs := cxFunctions(card, addr)
			devices := networkCXRDMADevices(funcs, rdmaByAddr)
			rdmaCell := "-"
			if len(devices) > 0 {
				rdmaCell = strings.Join(devices, ", ")
			}
			rows[i] = []string{
				addr,
				recordCell(card, "device_type"),
				recordCell(card, "serial_number"),
				recordCell(card, "part_number"),
				networkCXFirmware(card),
				rdmaCell,
				networkCXPortMetric(devices, ports, "speed"),
				networkCXPortMetric(devices, ports, "width"),
				networkCXNextBoot(funcs, configs),
			}
		}
		tables = append(tables, pdf.HardwareTable{
			Title:   "CX 网卡",
			Headers: []string{"PCI 地址", "设备类型", "序列号", "部件号", "固件 / PXE / UEFI", "RDMA 设备", "网络速率", "通道宽度", "下次启动协议"},
			Rows:    rows,
		})
	}
	return tables
}

func hasAnyKey(data map[string]any, keys ...string) bool {
	for _, k := range keys {
		if _, ok := data[k]; ok {
			return true
		}
	}
	return false
}

func hardwareBMCTables(data map[string]any) []pdf.HardwareTable {
	var tables []pdf.HardwareTable
	if hasAnyKey(data, "controller", "firmware") {
		tables = append(tables, pdf.HardwareTable{
			Title:   "基本信息",
			Headers: []string{"控制器", "固件版本"},
			Rows:    [][]string{{dataCell(data, "controller"), dataCell(data, "firmware")}},
		})
	}
	for _, sec := range []struct{ key, title string }{
		{"sensors", "传感器（ipmitool sensor）"},
		{"sel_log", "系统事件日志（SEL）"},
		{"fru", "现场可更换单元（FRU）"},
	} {
		if raw := rawMeasurementText(data, sec.key); raw != "" {
			tables = append(tables, pdf.HardwareTable{Title: sec.title, Raw: raw})
		}
	}
	return tables
}

func hardwareRAIDTables(data map[string]any) []pdf.HardwareTable {
	var tables []pdf.HardwareTable
	if hasAnyKey(data, "controller_model", "serial_number", "firmware_version", "firmware_package_build", "raid_level") {
		tables = append(tables, pdf.HardwareTable{
			Title:   "基本信息",
			Headers: []string{"控制器型号", "序列号", "固件版本", "固件打包构建", "RAID 级别"},
			Rows: [][]string{{
				dataCell(data, "controller_model"),
				dataCell(data, "serial_number"),
				dataCell(data, "firmware_version"),
				dataCell(data, "firmware_package_build"),
				dataCell(data, "raid_level"),
			}},
		})
	}
	vds := dataRecordSlice(data, "logical_drives")
	if len(vds) > 0 {
		rows := make([][]string, 0, len(vds))
		for _, v := range vds {
			rows = append(rows, []string{
				recordCell(v, "vd_id"),
				recordCell(v, "raid_level"),
				recordCell(v, "state"),
				recordCell(v, "size"),
				recordCell(v, "name"),
			})
		}
		tables = append(tables, pdf.HardwareTable{
			Title:   "逻辑盘",
			Headers: []string{"逻辑盘编号", "RAID 级别", "状态", "容量", "名称"},
			Rows:    rows,
		})
	}
	pds := dataRecordSlice(data, "physical_drives")
	if len(pds) > 0 {
		rows := make([][]string, 0, len(pds))
		for _, p := range pds {
			rows = append(rows, []string{
				recordCell(p, "slot"),
				recordCell(p, "state"),
				recordCell(p, "size"),
				recordCell(p, "model"),
			})
		}
		tables = append(tables, pdf.HardwareTable{
			Title:   "物理盘",
			Headers: []string{"插槽", "状态", "容量", "型号"},
			Rows:    rows,
		})
	}
	return tables
}

func hardwareOEMTable(data map[string]any) pdf.HardwareTable {
	fields := []struct{ label, key string }{
		{"服务器名称", "server_name"},
		{"唯一序列号", "serial"},
		{"服务器版本", "server_version"},
		{"服务器厂商", "server_vendor"},
		{"BIOS 版本", "bios_version"},
		{"BIOS 厂商", "bios_vendor"},
		{"发布日期", "bios_release_date"},
		{"主板型号", "board_model"},
		{"主板版本", "board_version"},
		{"主板序列号", "board_serial"},
	}
	rows := make([][]string, 0, len(fields))
	for _, f := range fields {
		rows = append(rows, []string{f.label, dataCell(data, f.key)})
	}
	return pdf.HardwareTable{
		Headers: []string{"字段", "值"},
		Rows:    rows,
	}
}

func hardwarePSUTables(data map[string]any) []pdf.HardwareTable {
	psus := dataRecordSlice(data, "psus")
	if len(psus) == 0 {
		return nil
	}
	rows := make([][]string, 0, len(psus))
	for _, p := range psus {
		rows = append(rows, []string{
			recordCell(p, "location"),
			recordCell(p, "name"),
			recordCell(p, "manufacturer"),
			recordCell(p, "serial_number"),
			recordCell(p, "revision"),
			recordCell(p, "type"),
			recordCell(p, "max_power_capacity"),
			displayStatus("psu_status", recordCell(p, "status")),
			displayStatus("psu_plugged", recordCell(p, "plugged")),
			displayStatus("psu_hot_replaceable", recordCell(p, "hot_replaceable")),
		})
	}
	return []pdf.HardwareTable{{
		Headers: []string{"位置", "名称", "制造商", "序列号", "修订版本", "类型", "最大功率", "状态", "已接入", "热插拔"},
		Rows:    rows,
	}}
}

// hardwareFallbackTable 用于未知模块：按 key 排序输出字段/值表。
func hardwareFallbackTable(data map[string]any) pdf.HardwareTable {
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	rows := make([][]string, 0, len(keys))
	for _, k := range keys {
		if m, ok := data[k].(contract.Measurement); ok {
			rows = append(rows, []string{k, cell(m)})
		} else {
			rows = append(rows, []string{k, fmt.Sprintf("%v", data[k])})
		}
	}
	return pdf.HardwareTable{Headers: []string{"字段", "值"}, Rows: rows}
}
