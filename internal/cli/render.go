package cli

import (
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"aisuan/internal/contract"
)

var ansiRE = regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]")

// topoColRE 匹配 nvidia-smi topo -m 矩阵中的 GPU/NIC 列名（如 GPU0、NIC1）。
var topoColRE = regexp.MustCompile(`^(?:GPU|NIC)[0-9]+$`)

// renderReport 按模块输出横向列格式的设备表格（每台设备一行）。
func renderReport(w io.Writer, r *contract.Report) {
	names := make([]string, 0, len(r.Modules))
	for name := range r.Modules {
		names = append(names, name)
	}
	sort.Strings(names)

	for i, name := range names {
		if i > 0 {
			fmt.Fprintln(w)
		}
		renderModule(w, name, r.Modules[name])
	}
}

func renderModule(w io.Writer, name string, m *contract.Module) {
	if m == nil {
		writeModuleTitle(w, name, contract.ModuleMissing)
		return
	}
	writeModuleTitle(w, name, m.Status, m)

	if m.Status == contract.ModuleOK || hasOKMeasurement(m.Data) || (name == "network" && m.Status == contract.ModuleMissing) {
		data := m.Data
		if data == nil {
			data = map[string]any{}
		}
		switch name {
		case "cpu":
			renderCPU(w, data)
		case "memory":
			renderMemory(w, data)
		case "disk":
			renderDisk(w, data)
		case "network":
			renderNetwork(w, data)
		case "gpu":
			renderGPU(w, data)
		case "bmc":
			renderBMC(w, data)
		case "raid":
			renderRAID(w, data)
		case "oem":
			renderOEM(w, data)
		case "psu":
			renderPSU(w, data)
		default:
			renderFallback(w, data)
		}
	}
	writeModuleDiagnostics(w, m.Status, m.Data, m.Warnings)
}

// writeModuleDiagnostics combines collector warnings and measurement details.
// In an OK module, optional fields keep their table placeholders, while failed
// reads and GPU command results still carry their diagnostic reasons.
func writeModuleDiagnostics(w io.Writer, status contract.ModuleStatus, data map[string]any, warnings []string) {
	// Raw command measurements are matched by command and detail. Ordinary
	// measurements have no command metadata and use the first matching warning.
	type warningKey struct {
		command, detail string
	}
	matchingWarning := make(map[warningKey]string)
	for _, warning := range warnings {
		command, detail, ok := strings.Cut(warning, " 失败: ")
		if !ok || detail == "" {
			continue
		}
		matchingWarning[warningKey{command, detail}] = warning
		key := warningKey{detail: detail}
		if _, exists := matchingWarning[key]; !exists {
			matchingWarning[key] = warning
		}
		for _, source := range gpuDiagnosticSources {
			if source.command == command {
				// The collector uses this placeholder for unavailable command results.
				placeholder := "未采集 " + command
				matchingWarning[warningKey{command, placeholder}] = warning
				matchingWarning[warningKey{detail: placeholder}] = warning
				break
			}
		}
	}
	seenDetails := make(map[string]bool)
	seenLines := make(map[string]bool)
	writeMeasurement := func(m contract.Measurement, command string) {
		if m.Status == contract.StatusOK || (command == "" && (m.Detail == "" || seenDetails[m.Detail])) {
			return
		}
		detail := m.Detail
		if warning, ok := matchingWarning[warningKey{command, m.Detail}]; ok {
			detail = warning
		} else if command != "" {
			detail = command
			if m.Detail != "" {
				detail += ": " + m.Detail
			}
		}
		if !seenLines[detail] {
			writeDiagnostic(w, m.Status.Label(), diagnosticStyle(m.Status), detail)
			seenDetails[m.Detail] = true
			seenLines[detail] = true
		}
	}
	for _, source := range gpuDiagnosticSources {
		if source.key != "" {
			if m, ok := data[source.key].(contract.Measurement); ok {
				writeMeasurement(m, source.command)
			}
		}
	}
	visitMeasurements(data, func(m contract.Measurement) {
		if status != contract.ModuleOK || m.Status == contract.StatusError {
			writeMeasurement(m, "")
		}
	})
	for _, warning := range warnings {
		if !seenLines[warning] {
			writeDiagnostic(w, "警告", statusWarnStyle, warning)
			seenLines[warning] = true
		}
	}
}

// visitMeasurements visits measurement leaves in deterministic order.
func visitMeasurements(v any, visit func(contract.Measurement)) {
	var walk func(any)
	walk = func(v any) {
		switch t := v.(type) {
		case contract.Measurement:
			visit(t)
		case contract.Record:
			keys := make([]string, 0, len(t))
			for k := range t {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				walk(t[k])
			}
		case map[string]any:
			keys := make([]string, 0, len(t))
			for k := range t {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				walk(t[k])
			}
		case []contract.Record:
			for _, r := range t {
				walk(r)
			}
		case []contract.Measurement:
			for _, m := range t {
				walk(m)
			}
		case map[string][]contract.Record:
			keys := make([]string, 0, len(t))
			for k := range t {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				walk(t[k])
			}
		}
	}
	walk(v)
}

// writeTable 输出 Unicode 细线边框表格（列宽按内容自动计算，表头加粗高亮）。
func writeTable(w io.Writer, headers []string, rows [][]string) {
	writeTableWithFooters(w, headers, rows, nil)
}

// writeTableWithFooters 在普通表格末尾追加若干“两列占满”的汇总行。
// footers 每行必须为 {标签, 值}：标签占第一列宽度，值独占其后的全部空白；
// 汇总区与正文之间用带分隔符的横线隔开。
func writeTableWithFooters(w io.Writer, headers []string, rows [][]string, footers [][]string) {
	widths := make([]int, len(headers))
	for i, h := range headers {
		widths[i] = visibleWidth(h)
	}
	normalized := make([][]string, len(rows))
	for r, row := range rows {
		cells := make([]string, len(headers))
		for i := range headers {
			if i < len(row) {
				cells[i] = row[i]
			}
			if n := visibleWidth(cells[i]); n > widths[i] {
				widths[i] = n
			}
		}
		normalized[r] = cells
	}

	if len(footers) > 0 {
		for _, f := range footers {
			if len(f) > 0 {
				if n := visibleWidth(f[0]); n > widths[0] {
					widths[0] = n
				}
			}
		}
		if len(widths) > 1 {
			maxVal := 0
			for _, f := range footers {
				if len(f) > 1 {
					if n := visibleWidth(f[1]); n > maxVal {
						maxVal = n
					}
				}
			}
			if vw := footerValueWidth(widths); maxVal > vw {
				widths[len(widths)-1] += maxVal - vw
			}
		}
	}

	border := func(left, mid, right string) {
		var b strings.Builder
		b.WriteString(left)
		for i, cw := range widths {
			if i > 0 {
				b.WriteString(mid)
			}
			b.WriteString(strings.Repeat("─", cw+2))
		}
		b.WriteString(right)
		fmt.Fprintln(w, b.String())
	}

	border("┌", "┬", "┐")
	fmt.Fprint(w, "│")
	for i, h := range headers {
		pad := widths[i] - visibleWidth(h)
		fmt.Fprintf(w, " %s%s%s%s │", headerStyle, h, resetStyle, strings.Repeat(" ", pad))
	}
	fmt.Fprintln(w)
	border("├", "┼", "┤")
	for _, cells := range normalized {
		fmt.Fprint(w, "│")
		for i, c := range cells {
			pad := widths[i] - visibleWidth(c)
			fmt.Fprintf(w, " %s%s │", c, strings.Repeat(" ", pad))
		}
		fmt.Fprintln(w)
	}

	if len(footers) == 0 {
		border("└", "┴", "┘")
		return
	}

	// 汇总区上方的分隔线：第一列边界保留竖线（┼），其余列边界向下不再有竖线（┴）。
	if len(widths) == 1 {
		border("├", "─", "┤")
	} else {
		var b strings.Builder
		b.WriteString("├")
		b.WriteString(strings.Repeat("─", widths[0]+2))
		b.WriteString("┼")
		for i := 1; i < len(widths); i++ {
			if i > 1 {
				b.WriteString("┴")
			}
			b.WriteString(strings.Repeat("─", widths[i]+2))
		}
		b.WriteString("┤")
		fmt.Fprintln(w, b.String())
	}

	vw := 0
	if len(widths) > 1 {
		vw = footerValueWidth(widths)
	}
	for _, f := range footers {
		label, val := "", ""
		if len(f) > 0 {
			label = f[0]
		}
		if len(f) > 1 {
			val = f[1]
		}
		fmt.Fprintf(w, "│ %s%s │", label, strings.Repeat(" ", widths[0]-visibleWidth(label)))
		if len(widths) > 1 {
			fmt.Fprintf(w, " %s%s │", val, strings.Repeat(" ", vw-visibleWidth(val)))
		}
		fmt.Fprintln(w)
	}

	var b strings.Builder
	b.WriteString("└")
	total := 0
	for i, cw := range widths {
		if i > 0 {
			total++
		}
		total += cw + 2
	}
	b.WriteString(strings.Repeat("─", total))
	b.WriteString("┘")
	fmt.Fprintln(w, b.String())
}

// footerValueWidth 计算汇总行第二列（值列）可用的字符宽度。
func footerValueWidth(widths []int) int {
	if len(widths) < 2 {
		return 0
	}
	vw := 0
	for i := 1; i < len(widths); i++ {
		if i > 1 {
			vw++
		}
		vw += widths[i] + 2
	}
	return vw - 2
}

// visibleWidth 计算字符串在终端中的显示宽度（忽略 ANSI 转义序列，CJK 宽字符计 2）。
func visibleWidth(s string) int {
	s = ansiRE.ReplaceAllString(s, "")
	w := 0
	for _, r := range s {
		w += runeWidth(r)
	}
	return w
}

// runeWidth 返回单个 rune 的终端显示宽度。
func runeWidth(r rune) int {
	switch {
	case r < 0x20 || r == 0x7f:
		return 0
	case r >= 0x1100 && (r <= 0x115f ||
		r == 0x2329 || r == 0x232a ||
		(r >= 0x2e80 && r <= 0xa4cf && r != 0x303f) ||
		(r >= 0xac00 && r <= 0xd7a3) ||
		(r >= 0xf900 && r <= 0xfaff) ||
		(r >= 0xfe10 && r <= 0xfe19) ||
		(r >= 0xfe30 && r <= 0xfe6f) ||
		(r >= 0xff00 && r <= 0xff60) ||
		(r >= 0xffe0 && r <= 0xffe6) ||
		(r >= 0x1f300 && r <= 0x1faff) ||
		(r >= 0x20000 && r <= 0x3fffd)):
		return 2
	}
	return 1
}

// cell 把 Measurement 渲染为单元格文本；非 ok 值显示 "-"。
func cell(m contract.Measurement) string {
	if m.Status != contract.StatusOK || m.Value == nil {
		return "-"
	}
	return fmt.Sprintf("%v", m.Value)
}

// unitCell 在单元格值后附带单位。
func unitCell(m contract.Measurement) string {
	if m.Status != contract.StatusOK || m.Value == nil {
		return "-"
	}
	v := fmt.Sprintf("%v", m.Value)
	if m.Unit != "" {
		return v + " " + m.Unit
	}
	return v
}

func dataCell(data map[string]any, key string) string {
	if m, ok := data[key].(contract.Measurement); ok {
		return cell(m)
	}
	return "-"
}

func dataUnitCell(data map[string]any, key string) string {
	if m, ok := data[key].(contract.Measurement); ok {
		return unitCell(m)
	}
	return "-"
}

func recordCell(rec contract.Record, key string) string {
	if m, ok := rec[key]; ok {
		return cell(m)
	}
	return "-"
}

func recordUnitCell(rec contract.Record, key string) string {
	if m, ok := rec[key]; ok {
		return unitCell(m)
	}
	return "-"
}

func dataRecordSlice(data map[string]any, key string) []contract.Record {
	if s, ok := data[key].([]contract.Record); ok {
		return s
	}
	return nil
}

// humanBytes 把字节数渲染为 1024 进制的人类可读尺寸（如 238.5G、3.7T）。
func humanBytes(m contract.Measurement) string {
	if m.Status != contract.StatusOK || m.Value == nil {
		return "-"
	}
	var n float64
	switch t := m.Value.(type) {
	case int64:
		n = float64(t)
	case int:
		n = float64(t)
	case float64:
		n = t
	default:
		return "-"
	}
	if n <= 0 {
		return "-"
	}
	units := []string{"B", "K", "M", "G", "T", "P", "E"}
	i := 0
	for n >= 1024 && i < len(units)-1 {
		n /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%.0f%s", n, units[i])
	}
	return fmt.Sprintf("%.1f%s", n, units[i])
}

func renderCPU(w io.Writer, data map[string]any) {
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
	writeTableWithFooters(w,
		[]string{"插槽", "处理器型号", "制造商", "家族", "每路核心数", "每路线程数", "核心总数", "启用核心数", "线程总数", "启用线程数", "最高频率 (MHz)", "最低频率 (MHz)"},
		rows,
		[][]string{
			{"插槽数", dataCell(data, "sockets")},
			{"总核心数", dataCell(data, "total_cores")},
			{"总线程数", dataCell(data, "total_threads")},
		},
	)
}

func renderMemory(w io.Writer, data map[string]any) {
	dimms := dataRecordSlice(data, "dimms")
	rows := make([][]string, 0, len(dimms))
	for i, d := range dimms {
		rows = append(rows, []string{
			recordCell(d, "locator"),
			recordCell(d, "serial"),
			recordCell(d, "part_number"),
			recordCell(d, "type"),
			recordUnitCell(d, "size"),
			recordCell(d, "configured_speed"),
			recordCell(d, "speed"),
			recordCell(d, "manufacturer"),
			strconv.Itoa(i + 1),
		})
	}
	writeTableWithFooters(w,
		[]string{"槽位", "序列号", "物料号", "类型", "容量", "当前频率", "最大频率", "厂商", "计数"},
		rows,
		[][]string{
			{"已安装条数", dataCell(data, "total_modules")},
			{"总容量", dataUnitCell(data, "total_capacity")},
		},
	)
}

func renderDisk(w io.Writer, data map[string]any) {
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
	writeTable(w,
		[]string{"设备名", "型号", "序列号", "容量", "传输接口", "固件版本", "通电时间", "通电次数", "不正常关机次数", "温度", "SMART 测试结果"},
		rows,
	)
}

func renderNetwork(w io.Writer, data map[string]any) {
	writeSection(w, "基础网卡")
	renderNetworkBasic(w, dataRecordSlice(data, "pci_nics"))
	fmt.Fprintln(w)
	writeSection(w, "CX 网卡")
	renderNetworkCX(w, data)
}

var nicVendorNames = map[string]string{
	"Mellanox Technologies": "Mellanox", "NVIDIA Corporation": "NVIDIA",
	"Aquantia Corp.": "Aquantia", "Realtek Semiconductor Co., Ltd.": "Realtek",
	"Intel Corporation": "Intel", "Broadcom Inc.": "Broadcom", "Advanced Micro Devices, Inc.": "AMD",
}

var (
	cxModelRE = regexp.MustCompile(`^MT\d+ Family \[(ConnectX-[^\]]+)\]$`)
	aqModelRE = regexp.MustCompile(`^(?:AQtion )?(AQC\d+[A-Za-z0-9-]*) NBase-T/IEEE .+ Ethernet Controller(?: \[.+\])?$`)
	nicLinkRE = regexp.MustCompile(`^Speed\s+([\d.]+)GT/s(?:\s+\((?:ok|downgraded)\))?,\s*Width\s+(x\d+)(?:\s+\((?:ok|downgraded)\))?$`)
)

func compactNICModel(model string) string {
	for _, re := range []*regexp.Regexp{cxModelRE, aqModelRE} {
		if m := re.FindStringSubmatch(model); m != nil {
			return m[1]
		}
	}
	return model
}

var pcieGeneration = map[string]string{
	"2.5": "Gen1", "5": "Gen2", "8": "Gen3", "16": "Gen4", "32": "Gen5", "64": "Gen6", "128": "Gen7",
}

// 只缩写可识别的 lspci 输出。速率和宽度任一降级都保留标识。
func compactNICLink(raw string) string {
	m := nicLinkRE.FindStringSubmatch(raw)
	if m == nil || pcieGeneration[m[1]] == "" {
		return raw
	}
	link := pcieGeneration[m[1]] + " " + m[2]
	if strings.Contains(raw, "(downgraded)") {
		link += " (downgraded)"
	}
	return link
}

func compactNICLinkPair(capRaw, staRaw string) string {
	cap, sta := compactNICLink(capRaw), compactNICLink(staRaw)
	if cap == "-" && sta == "-" {
		return "-"
	}
	if cap == "-" {
		return "- / " + sta
	}
	if sta == "-" {
		return cap + " / -"
	}
	return cap + " / " + sta
}

func renderNetworkBasic(w io.Writer, nics []contract.Record) {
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
	writeTable(w, []string{"PCI 地址", "厂商", "型号", "网络接口", "永久 MAC", "PCIe 链路"}, rows)
}

func cxFunctions(card contract.Record, addr string) []string {
	raw := recordCell(card, "pci_functions")
	funcs := make([]string, 0)
	seen := make(map[string]bool)
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || s == "-" || seen[s] {
			return
		}
		seen[s] = true
		funcs = append(funcs, s)
	}
	if raw != "-" {
		for _, part := range strings.Split(raw, ",") {
			add(part)
		}
	}
	add(addr)
	return funcs
}

func networkCXFirmware(card contract.Record) string {
	all := []string{recordCell(card, "firmware_version"), recordCell(card, "pxe_version"), recordCell(card, "uefi_version")}
	if all[0] == "-" && all[1] == "-" && all[2] == "-" {
		return "-"
	}
	return strings.Join(all, " / ")
}

func networkCXRDMADevices(funcs []string, byAddr map[string]string) []string {
	var devices []string
	seen := make(map[string]bool)
	for _, fn := range funcs {
		for _, raw := range strings.Split(byAddr[fn], ",") {
			dev := strings.TrimSpace(raw)
			if dev == "" || dev == "-" || seen[dev] {
				continue
			}
			seen[dev] = true
			devices = append(devices, dev)
		}
	}
	return devices
}

func networkCXRDMA(funcs []string, byAddr map[string]string) string {
	devices := networkCXRDMADevices(funcs, byAddr)
	if len(devices) == 0 {
		return "-"
	}
	return strings.Join(devices, ", ")
}

func networkCXPortMetric(devices []string, ports []contract.Record, field string) string {
	if len(devices) == 0 {
		return "-"
	}
	deviceSet := make(map[string]bool, len(devices))
	for _, dev := range devices {
		deviceSet[dev] = true
	}
	type item struct {
		device string
		port   string
		value  string
	}
	var items []item
	for _, rec := range ports {
		device := recordCell(rec, "rdma_device")
		if !deviceSet[device] {
			continue
		}
		port := recordCell(rec, "port")
		if port == "-" {
			continue
		}
		items = append(items, item{device: device, port: port, value: recordCell(rec, field)})
	}
	if len(items) == 0 {
		return "-"
	}
	if len(items) == 1 {
		return items[0].value
	}
	parts := make([]string, len(items))
	for i, it := range items {
		label := "端口" + it.port
		if len(devices) > 1 {
			label = it.device + " " + label
		}
		parts[i] = label + ": " + it.value
	}
	return strings.Join(parts, "；")
}

func networkCXNextBoot(funcs []string, configs []contract.Record) string {
	funcSet := make(map[string]bool, len(funcs))
	for _, fn := range funcs {
		funcSet[fn] = true
	}
	var matched []contract.Record
	for _, cfg := range configs {
		if funcSet[recordCell(cfg, "pci_address")] {
			matched = append(matched, cfg)
		}
	}
	if len(matched) == 0 {
		return "-"
	}
	format := func(cfg contract.Record) string {
		p1, p2 := recordCell(cfg, "link_type_p1"), recordCell(cfg, "link_type_p2")
		if p1 == "-" && p2 == "-" {
			return "-"
		}
		return "端口1: " + p1 + " / 端口2: " + p2
	}
	if len(matched) == 1 {
		return format(matched[0])
	}
	parts := make([]string, len(matched))
	for i, cfg := range matched {
		parts[i] = recordCell(cfg, "pci_address") + " " + format(cfg)
	}
	return strings.Join(parts, "; ")
}

func renderNetworkCX(w io.Writer, data map[string]any) {
	cards := dataRecordSlice(data, "cx_cards")
	rdmaByAddr := make(map[string]string)
	for _, nic := range dataRecordSlice(data, "pci_nics") {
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
	writeTable(w, []string{"PCI 地址", "设备类型", "序列号", "部件号", "固件 / PXE / UEFI", "RDMA 设备", "网络速率", "通道宽度", "下次启动协议"}, rows)
}

// renderGPUSection 只输出 GPU 的某一个数据分区（info|nvlink|topo|p2p|ecc）。
func renderGPUSection(w io.Writer, section string, data map[string]any) {
	gpus := dataRecordSlice(data, "gpus")
	switch section {
	case "info":
		renderGPUInfo(w, gpus)
	case "ecc":
		renderGPUECC(w, gpus)
	case "nvlink":
		renderGPUNVLink(w, data)
	case "topo":
		renderGPUTopo(w, data)
	case "p2p":
		renderGPUP2P(w, data)
	}
}

// renderGPUInfo 把 query-gpu 的基础信息与 nvidia-smi -q 的 PCIe 链路信息合并成一张表：
// 每张 GPU 一行，两条采集命令都列在表格上方。
func renderGPUInfo(w io.Writer, gpus []contract.Record) {
	writeGPUSection(w, "GPU 基本信息",
		"nvidia-smi --query-gpu=index,name,pci.bus_id,serial,memory.total,power.draw,power.limit,temperature.gpu,vbios_version,ecc.mode.current --format=csv,noheader",
		"nvidia-smi -q")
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
	writeTable(w, []string{"GPU ID", "Bus ID", "型号", "架构", "序列号", "显存", "当前功耗", "当前最大功耗", "温度 (°C)", "PCIe 最大", "PCIe 当前", "ECC", "VBIOS 版本", "镜像版本"}, rows)
}

// pcieLinkCell 把 PCIe 代际与链路宽度合并成一格（如 "Gen 5 x8"）；任一字段缺失时显示 "-"。
func pcieLinkCell(rec contract.Record, genKey, widthKey string) string {
	gen, width := recordCell(rec, genKey), recordCell(rec, widthKey)
	if gen == "-" || width == "-" {
		return "-"
	}
	return "Gen " + gen + " x" + strings.TrimSuffix(width, "x")
}

// shortPCIBusID 去掉 PCI 地址中全 0 的 domain 前缀（如 00000000:01:00.0 -> 01:00.0）。
func shortPCIBusID(s string) string {
	if s == "" || s == "-" {
		return s
	}
	i := strings.IndexByte(s, ':')
	if i < 4 || i > len(s)-1 {
		return s
	}
	if strings.Trim(s[:i], "0") != "" {
		return s
	}
	return s[i+1:]
}

func renderGPUECC(w io.Writer, gpus []contract.Record) {
	writeGPUSection(w, "ECC 错误统计", "nvidia-smi -q -d ECC")
	renderECC(w, gpus)
}

func renderGPUTopo(w io.Writer, data map[string]any) {
	writeGPUSection(w, "GPU 互联拓扑", "nvidia-smi topo -m")
	renderTopology(w, data)
}

func renderGPUNVLink(w io.Writer, data map[string]any) {
	writeGPUSection(w, "NVLink 链路状态", "nvidia-smi nvlink --status")
	renderRawMeasurement(w, data, "nvlink_status")
}

func renderGPUP2P(w io.Writer, data map[string]any) {
	writeGPUSection(w, "PCIe P2P 通信矩阵", "nvidia-smi topo -p2p p")
	renderRawMeasurement(w, data, "p2p_pcie")
	fmt.Fprintln(w)
	writeGPUSection(w, "NVLink P2P 通信矩阵", "nvidia-smi topo -p2p n")
	renderRawMeasurement(w, data, "p2p_nvlink")
}

// renderRawMeasurement 输出成功命令的原始文本；失败原因由模块统一输出。
func renderRawMeasurement(w io.Writer, data map[string]any, key string) {
	m, ok := data[key].(contract.Measurement)
	if !ok {
		fmt.Fprintln(w, "-")
		return
	}
	if m.Status == contract.StatusOK && m.Value != nil {
		text := strings.TrimRight(stripANSI(fmt.Sprintf("%v", m.Value)), "\n")
		if strings.TrimSpace(text) == "" {
			fmt.Fprintln(w, "-")
			return
		}
		fmt.Fprintln(w, text)
		return
	}
	fmt.Fprintln(w, "-")
}

func renderGPU(w io.Writer, data map[string]any) {
	gpus := dataRecordSlice(data, "gpus")
	if len(gpus) == 0 {
		return
	}

	for i, section := range []string{"info", "ecc", "topo", "nvlink", "p2p"} {
		if i > 0 {
			fmt.Fprintln(w)
		}
		renderGPUSection(w, section, data)
	}
}

// eccTreeRow 描述 `nvidia-smi -q -d ECC` 固定参数树中的一行。
// key 为空表示分组标题行（不填值）。
type eccTreeRow struct {
	label  string
	key    string
	indent int
}

var eccTreeRows = []eccTreeRow{
	{"ECC 模式", "", 0},
	{"当前模式", "ecc_mode_current", 1},
	{"待生效模式", "ecc_mode_pending", 1},
	{"ECC 错误", "", 0},
	{"本次运行（Volatile）", "", 1},
	{"SRAM 可纠正错误", "ecc_volatile_sram_correctable", 2},
	{"SRAM 不可纠正错误（Parity）", "ecc_volatile_sram_uncorrectable_parity", 2},
	{"SRAM 不可纠正错误（SEC-DED）", "ecc_volatile_sram_uncorrectable_sec_ded", 2},
	{"DRAM 可纠正错误", "ecc_volatile_dram_correctable", 2},
	{"DRAM 不可纠正错误", "ecc_volatile_dram_uncorrectable", 2},
	{"累计（Aggregate）", "", 1},
	{"SRAM 可纠正错误", "ecc_aggregate_sram_correctable", 2},
	{"SRAM 不可纠正错误（Parity）", "ecc_aggregate_sram_uncorrectable_parity", 2},
	{"SRAM 不可纠正错误（SEC-DED）", "ecc_aggregate_sram_uncorrectable_sec_ded", 2},
	{"DRAM 可纠正错误", "ecc_aggregate_dram_correctable", 2},
	{"DRAM 不可纠正错误", "ecc_aggregate_dram_uncorrectable", 2},
	{"SRAM 错误超过阈值", "ecc_aggregate_sram_threshold_exceeded", 2},
	{"累计不可纠正 SRAM 错误来源（Aggregate）", "", 1},
	{"SRAM L2", "ecc_aggregate_sram_sources_l2", 2},
	{"SRAM SM", "ecc_aggregate_sram_sources_sm", 2},
	{"SRAM 微控制器", "ecc_aggregate_sram_sources_microcontroller", 2},
	{"SRAM PCIe", "ecc_aggregate_sram_sources_pcie", 2},
	{"SRAM 其他", "ecc_aggregate_sram_sources_other", 2},
	{"待修复通道", "ecc_channel_repair_pending", 1},
	{"待修复 TPC", "ecc_tpc_repair_pending", 1},
	{"不可修复显存", "ecc_unrepairable_memory", 1},
}

// eccListTableRows 构造 `aisuan gpu ecc` 的 ECC 查询列表（表头 + 行）：
// 每行是 eccTreeRows 中的一个 ECC 参数（保留分组与缩进层级），每列是一张 GPU。
func eccListTableRows(gpus []contract.Record) ([]string, [][]string) {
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

	rows := make([][]string, 0, len(eccTreeRows))
	for _, tr := range eccTreeRows {
		row := make([]string, len(headers))
		row[0] = strings.Repeat("  ", tr.indent) + tr.label
		if tr.key != "" {
			for i, g := range gpus {
				row[i+1] = recordCell(g, tr.key)
			}
		}
		rows = append(rows, row)
	}
	return headers, rows
}

// renderECC 输出 ECC 查询列表表格：行是固定 ECC 参数层级，列是每张 GPU。
func renderECC(w io.Writer, gpus []contract.Record) {
	headers, rows := eccListTableRows(gpus)
	writeTable(w, headers, rows)
}

func renderTopology(w io.Writer, data map[string]any) {
	var raw string
	if m, ok := data["nvlink_topology"].(contract.Measurement); ok &&
		m.Status == contract.StatusOK && m.Value != nil {
		raw, _ = m.Value.(string)
	}
	raw = strings.TrimRight(stripANSI(raw), "\n")
	if strings.TrimSpace(raw) == "" {
		fmt.Fprintln(w, "-")
		return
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
		fmt.Fprintln(w, raw)
		return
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
	if len(rows) == 0 {
		fmt.Fprintln(w, raw)
		return
	}
	writeTable(w, headers, rows)
}

func stripANSI(s string) string {
	return ansiRE.ReplaceAllString(s, "")
}

func renderBMC(w io.Writer, data map[string]any) {
	writeSection(w, "基本信息")
	writeTable(w,
		[]string{"控制器", "固件版本"},
		[][]string{{dataCell(data, "controller"), dataCell(data, "firmware")}},
	)

	for _, sec := range []struct {
		key, title string
	}{
		{"sensors", "传感器"},
		{"sel_log", "系统事件日志（SEL）"},
		{"fru", "现场可更换单元（FRU）"},
	} {
		m, ok := data[sec.key].(contract.Measurement)
		if !ok || m.Status != contract.StatusOK || m.Value == nil {
			continue
		}
		text := strings.TrimRight(fmt.Sprintf("%v", m.Value), "\n")
		if strings.TrimSpace(text) == "" {
			continue
		}
		fmt.Fprintln(w)
		writeSection(w, sec.title)
		fmt.Fprintln(w, text)
	}
}

func renderRAID(w io.Writer, data map[string]any) {
	writeSection(w, "基本信息")
	writeTable(w,
		[]string{"控制器型号", "序列号", "固件版本", "固件打包构建", "RAID 级别"},
		[][]string{{
			dataCell(data, "controller_model"),
			dataCell(data, "serial_number"),
			dataCell(data, "firmware_version"),
			dataCell(data, "firmware_package_build"),
			dataCell(data, "raid_level"),
		}},
	)

	vds := dataRecordSlice(data, "logical_drives")
	if len(vds) > 0 {
		fmt.Fprintln(w)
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
		writeSection(w, "逻辑盘")
		writeTable(w, []string{"逻辑盘编号", "RAID 级别", "状态", "容量", "名称"}, rows)
	}

	pds := dataRecordSlice(data, "physical_drives")
	if len(pds) > 0 {
		fmt.Fprintln(w)
		rows := make([][]string, 0, len(pds))
		for _, p := range pds {
			rows = append(rows, []string{
				recordCell(p, "slot"),
				recordCell(p, "state"),
				recordCell(p, "size"),
				recordCell(p, "model"),
			})
		}
		writeSection(w, "物理盘")
		writeTable(w, []string{"插槽", "状态", "容量", "型号"}, rows)
	}
}

// renderOEM 以纵向“字段/值”两列表格输出 OEM 信息，避免多列长值在窄终端折行。
func renderOEM(w io.Writer, data map[string]any) {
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
	writeTable(w, []string{"字段", "值"}, rows)
}

func renderPSU(w io.Writer, data map[string]any) {
	psus := dataRecordSlice(data, "psus")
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
	writeTable(w,
		[]string{"位置", "名称", "制造商", "序列号", "修订版本", "类型", "最大功率", "状态", "已接入", "热插拔"},
		rows,
	)
}

// renderFallback 用于未知模块：退化为逐叶子两列表格。
func renderFallback(w io.Writer, data map[string]any) {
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
	writeTable(w, []string{"字段", "值"}, rows)
}

// hasOKMeasurement 判断数据树中是否至少存在一个 StatusOK 的叶子。
func hasOKMeasurement(v any) bool {
	switch t := v.(type) {
	case contract.Measurement:
		return t.Status == contract.StatusOK
	case contract.Record:
		for _, m := range t {
			if hasOKMeasurement(m) {
				return true
			}
		}
	case map[string]any:
		for _, sub := range t {
			if hasOKMeasurement(sub) {
				return true
			}
		}
	case []contract.Record:
		for _, r := range t {
			if hasOKMeasurement(r) {
				return true
			}
		}
	case []contract.Measurement:
		for _, m := range t {
			if m.Status == contract.StatusOK {
				return true
			}
		}
	case map[string][]contract.Record:
		for _, recs := range t {
			if hasOKMeasurement(recs) {
				return true
			}
		}
	}
	return false
}

// renderToolchain 输出 check-tools 的工具探测表。
func renderToolchain(w io.Writer, tools map[string]contract.ToolInfo) {
	names := make([]string, 0, len(tools))
	for name := range tools {
		names = append(names, name)
	}
	sort.Strings(names)

	rows := make([][]string, 0, len(names))
	for _, name := range names {
		info := tools[name]
		present := "no"
		if info.Present {
			present = "yes"
		}
		rows = append(rows, []string{name, displayStatus("tool_present", present), info.Version})
	}
	writeSection(w, "工具探测")
	writeTable(w, []string{"工具", "是否可用", "版本"}, rows)
}
