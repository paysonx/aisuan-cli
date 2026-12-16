package cli

import (
	"fmt"
	"io"
	"regexp"
	"sort"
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
		fmt.Fprintf(w, "=== %s === [%s]\n", name, contract.ModuleMissing.Label())
		return
	}
	if m.Status == contract.ModuleOK {
		fmt.Fprintf(w, "=== %s ===\n", name)
	} else {
		fmt.Fprintf(w, "=== %s === [%s]\n", name, m.Status.Label())
	}

	if m.Status == contract.ModuleOK || hasOKMeasurement(m.Data) {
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
		case "motherboard":
			renderMotherboard(w, data)
		case "psu":
			renderPSU(w, data)
		default:
			renderFallback(w, data)
		}
	} else if details := errorDetails(m.Data); len(details) > 0 {
		for _, d := range details {
			fmt.Fprintln(w, d)
		}
	}

	for _, warning := range m.Warnings {
		fmt.Fprintf(w, "warning: %s\n", warning)
	}
}

// errorDetails 收集失败模块数据树中非 ok 叶子的 detail 文本（去重且按遍历顺序稳定）。
func errorDetails(v any) []string {
	seen := make(map[string]bool)
	var out []string
	add := func(m contract.Measurement) {
		if m.Status == contract.StatusOK || m.Detail == "" || seen[m.Detail] {
			return
		}
		seen[m.Detail] = true
		out = append(out, m.Detail)
	}
	var walk func(any)
	walk = func(v any) {
		switch t := v.(type) {
		case contract.Measurement:
			add(t)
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
	return out
}

const headerStyle = "\x1b[1;36m"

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
		fmt.Fprintf(w, " %s%s\x1b[0m%s │", headerStyle, h, strings.Repeat(" ", pad))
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
			recordCell(c, "cores"),
			recordCell(c, "threads"),
			recordCell(c, "max_clock_mhz"),
			recordCell(c, "min_clock_mhz"),
		})
	}
	if len(rows) == 0 {
		rows = append(rows, []string{
			"-",
			dataCell(data, "model"),
			dataCell(data, "cores"),
			dataCell(data, "threads"),
			dataCell(data, "max_clock_mhz"),
			dataCell(data, "min_clock_mhz"),
		})
	}
	writeTable(w,
		[]string{"SOCKET", "MODEL", "CORES", "THREADS", "MAX_MHZ", "MIN_MHZ"},
		rows,
	)
}

func renderMemory(w io.Writer, data map[string]any) {
	dimms := dataRecordSlice(data, "dimms")
	rows := make([][]string, 0, len(dimms))
	for _, d := range dimms {
		rows = append(rows, []string{
			recordCell(d, "slot"),
			recordCell(d, "type"),
			recordUnitCell(d, "capacity"),
			recordCell(d, "speed"),
			recordCell(d, "part_number"),
			recordCell(d, "serial"),
			recordCell(d, "vendor"),
		})
	}
	writeTableWithFooters(w,
		[]string{"SLOT", "TYPE", "CAPACITY", "SPEED", "PART_NUMBER", "SERIAL", "VENDOR"},
		rows,
		[][]string{
			{"个数", dataCell(data, "total_modules")},
			{"总容量", dataUnitCell(data, "total_capacity")},
		},
	)
}

func renderDisk(w io.Writer, data map[string]any) {
	disks := dataRecordSlice(data, "disks")
	rows := make([][]string, 0, len(disks))
	smartRows := make([][]string, 0, len(disks))
	haveSMART := false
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
		})
		for _, k := range []string{"power_on_hours", "temperature", "smart_errors"} {
			if m, ok := d[k]; ok && m.Status == contract.StatusOK {
				haveSMART = true
			}
		}
		smartRows = append(smartRows, []string{
			recordCell(d, "name"),
			recordUnitCell(d, "power_on_hours"),
			recordUnitCell(d, "temperature"),
			recordCell(d, "smart_errors"),
		})
	}
	writeTable(w, []string{"NAME", "MODEL", "SERIAL", "SIZE", "TRAN", "REV"}, rows)
	if haveSMART {
		fmt.Fprintln(w)
		writeTable(w,
			[]string{"NAME", "POWER_ON_HOURS", "TEMPERATURE", "SMART_ERRORS"},
			smartRows,
		)
	}
}

func renderNetwork(w io.Writer, data map[string]any) {
	ifaces := dataRecordSlice(data, "interfaces")
	rows := make([][]string, 0, len(ifaces))
	for _, d := range ifaces {
		rows = append(rows, []string{
			recordCell(d, "name"),
			recordCell(d, "link_speed"),
			recordCell(d, "serial"),
			recordCell(d, "pcie_bandwidth"),
			recordCell(d, "pcie_speed"),
		})
	}
	writeTable(w, []string{"NAME", "LINK_SPEED", "SERIAL", "PCIE_BANDWIDTH", "PCIE_SPEED"}, rows)

	fmt.Fprintln(w)
	writeTable(w,
		[]string{"CX_COUNT", "CX_FUNCTION_COUNT"},
		[][]string{{dataCell(data, "cx_count"), dataCell(data, "cx_function_count")}},
	)

	nics := dataRecordSlice(data, "pci_nics")
	if len(nics) > 0 {
		fmt.Fprintln(w)
		nrows := make([][]string, 0, len(nics))
		for _, n := range nics {
			nrows = append(nrows, []string{
				shortPCIBusID(recordCell(n, "pci_address")),
				recordCell(n, "model"),
				recordCell(n, "vendor"),
				recordCell(n, "interface"),
				recordCell(n, "link_speed"),
			})
		}
		writeTable(w, []string{"PCI_ADDRESS", "MODEL", "VENDOR", "INTERFACE", "LINK_SPEED"}, nrows)
	}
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
		fmt.Fprintln(w, "$ nvidia-smi nvlink --status")
		renderRawMeasurement(w, data, "nvlink_status")
	case "topo":
		fmt.Fprintln(w, "$ nvidia-smi topo -m")
		renderTopology(w, data)
	case "p2p":
		renderGPUP2P(w, data)
	}
}

func renderGPUInfo(w io.Writer, gpus []contract.Record) {
	fmt.Fprintln(w, "$ nvidia-smi --query-gpu=index,name,pci.bus_id,serial,memory.total,power.draw,power.max_limit,temperature.gpu,vbios_version,ecc.mode.current --format=csv,noheader")
	rows := make([][]string, 0, len(gpus))
	for _, g := range gpus {
		rows = append(rows, []string{
			recordCell(g, "index"),
			recordCell(g, "model"),
			recordCell(g, "serial"),
			shortPCIBusID(recordCell(g, "pci_bus_id")),
			recordCell(g, "memory"),
			recordCell(g, "power"),
			recordCell(g, "max_power"),
			recordCell(g, "temperature"),
			recordCell(g, "vbios_version"),
			recordCell(g, "image_version"),
			recordCell(g, "ecc_status"),
		})
	}
	writeTable(w, []string{"IDX", "NAME", "SERIAL", "PCI", "MEM", "PWR", "MAX_PWR", "TEMP", "VBIOS", "IMAGE", "ECC"}, rows)

	fmt.Fprintln(w)
	fmt.Fprintln(w, "$ nvidia-smi -q")
	qRows := make([][]string, 0, len(gpus))
	for _, g := range gpus {
		qRows = append(qRows, []string{
			recordCell(g, "index"),
			recordCell(g, "pcie_gen_max"),
			recordCell(g, "pcie_gen_current"),
			recordCell(g, "pcie_link_width_max"),
			recordCell(g, "pcie_link_width_current"),
		})
	}
	writeTable(w, []string{"IDX", "PCIE_GEN_MAX", "PCIE_GEN_CUR", "LINK_WIDTH_MAX", "LINK_WIDTH_CUR"}, qRows)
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
	fmt.Fprintln(w, "$ nvidia-smi -q -d ECC")
	renderECC(w, gpus)
}

func renderGPUTopo(w io.Writer, data map[string]any) {
	fmt.Fprintln(w, "$ nvidia-smi topo -m")
	renderTopology(w, data)
}

func renderGPUNVLink(w io.Writer, data map[string]any) {
	fmt.Fprintln(w, "$ nvidia-smi nvlink --status")
	renderRawMeasurement(w, data, "nvlink_status")
}

func renderGPUP2P(w io.Writer, data map[string]any) {
	fmt.Fprintln(w, "$ nvidia-smi topo -p2p p")
	renderRawMeasurement(w, data, "p2p_pcie")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "$ nvidia-smi topo -p2p n")
	renderRawMeasurement(w, data, "p2p_nvlink")
}

// renderRawMeasurement 输出命令的原始文本；非 ok 状态显示状态标签与原因。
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
	if m.Status != contract.StatusOK {
		label := m.Status.Label()
		if strings.TrimSpace(m.Detail) != "" {
			fmt.Fprintf(w, "[%s] %s\n", label, m.Detail)
		} else {
			fmt.Fprintf(w, "[%s]\n", label)
		}
		return
	}
	fmt.Fprintln(w, "-")
}

func renderGPU(w io.Writer, data map[string]any) {
	gpus := dataRecordSlice(data, "gpus")
	if len(gpus) == 0 {
		return
	}

	renderGPUInfo(w, gpus)

	fmt.Fprintln(w)
	renderGPUECC(w, gpus)

	fmt.Fprintln(w)
	renderGPUTopo(w, data)

	fmt.Fprintln(w)
	renderGPUNVLink(w, data)

	fmt.Fprintln(w)
	renderGPUP2P(w, data)
}

// eccTreeRow 描述 `nvidia-smi -q -d ECC` 固定参数树中的一行。
// key 为空表示分组标题行（不填值）。
type eccTreeRow struct {
	label  string
	key    string
	indent int
}

var eccTreeRows = []eccTreeRow{
	{"ECC Mode", "", 0},
	{"Current", "ecc_mode_current", 1},
	{"Pending", "ecc_mode_pending", 1},
	{"ECC Errors", "", 0},
	{"Volatile", "", 1},
	{"SRAM Correctable", "ecc_volatile_sram_correctable", 2},
	{"SRAM Uncorrectable Parity", "ecc_volatile_sram_uncorrectable_parity", 2},
	{"SRAM Uncorrectable SEC-DED", "ecc_volatile_sram_uncorrectable_sec_ded", 2},
	{"DRAM Correctable", "ecc_volatile_dram_correctable", 2},
	{"DRAM Uncorrectable", "ecc_volatile_dram_uncorrectable", 2},
	{"Aggregate", "", 1},
	{"SRAM Correctable", "ecc_aggregate_sram_correctable", 2},
	{"SRAM Uncorrectable Parity", "ecc_aggregate_sram_uncorrectable_parity", 2},
	{"SRAM Uncorrectable SEC-DED", "ecc_aggregate_sram_uncorrectable_sec_ded", 2},
	{"DRAM Correctable", "ecc_aggregate_dram_correctable", 2},
	{"DRAM Uncorrectable", "ecc_aggregate_dram_uncorrectable", 2},
	{"SRAM Threshold Exceeded", "ecc_aggregate_sram_threshold_exceeded", 2},
	{"Aggregate Uncorrectable SRAM Sources", "", 1},
	{"SRAM L2", "ecc_aggregate_sram_sources_l2", 2},
	{"SRAM SM", "ecc_aggregate_sram_sources_sm", 2},
	{"SRAM Microcontroller", "ecc_aggregate_sram_sources_microcontroller", 2},
	{"SRAM PCIE", "ecc_aggregate_sram_sources_pcie", 2},
	{"SRAM Other", "ecc_aggregate_sram_sources_other", 2},
	{"Channel Repair Pending", "ecc_channel_repair_pending", 1},
	{"TPC Repair Pending", "ecc_tpc_repair_pending", 1},
	{"Unrepairable Memory", "ecc_unrepairable_memory", 1},
}

// renderECC 输出嵌套 ECC 参数树表格：行是固定参数层级，列是每张 GPU。
func renderECC(w io.Writer, gpus []contract.Record) {
	headers := []string{"ECC PARAMETER"}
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
	headers := []string{"GPU"}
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
	writeTable(w,
		[]string{"CONTROLLER", "FIRMWARE"},
		[][]string{{dataCell(data, "controller"), dataCell(data, "firmware")}},
	)

	for _, sec := range []struct {
		key, title string
	}{
		{"sensors", "sensors"},
		{"sel_log", "sel_log"},
		{"fru", "fru"},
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
		fmt.Fprintf(w, "[%s]\n", sec.title)
		fmt.Fprintln(w, text)
	}
}

func renderRAID(w io.Writer, data map[string]any) {
	writeTable(w,
		[]string{"CONTROLLER_MODEL", "FIRMWARE", "RAID_LEVEL", "HEALTH"},
		[][]string{{
			dataCell(data, "controller_model"),
			dataCell(data, "firmware"),
			dataCell(data, "raid_level"),
			dataCell(data, "health"),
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
		writeTable(w, []string{"VD_ID", "RAID_LEVEL", "STATE", "SIZE", "NAME"}, rows)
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
		writeTable(w, []string{"SLOT", "STATE", "SIZE", "MODEL"}, rows)
	}
}

func renderMotherboard(w io.Writer, data map[string]any) {
	writeTable(w,
		[]string{"SERIAL", "VENDOR", "BIOS_VERSION"},
		[][]string{{
			dataCell(data, "serial"),
			dataCell(data, "vendor"),
			dataCell(data, "bios_version"),
		}},
	)
}

func renderPSU(w io.Writer, data map[string]any) {
	psus := dataRecordSlice(data, "psus")
	rows := make([][]string, 0, len(psus))
	for _, p := range psus {
		rows = append(rows, []string{
			recordCell(p, "slot"),
			recordCell(p, "name"),
			recordCell(p, "manufacturer"),
			recordCell(p, "serial"),
			recordCell(p, "revision"),
			recordCell(p, "type"),
			recordCell(p, "max_power"),
			recordCell(p, "status"),
			recordCell(p, "plugged"),
			recordCell(p, "hot_replaceable"),
		})
	}
	writeTable(w,
		[]string{"SLOT", "NAME", "MANUFACTURER", "SERIAL", "REVISION", "TYPE", "MAX_POWER", "STATUS", "PLUGGED", "HOT_REPLACEABLE"},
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
	writeTable(w, []string{"FIELD", "VALUE"}, rows)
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
		rows = append(rows, []string{name, present, info.Version})
	}
	writeTable(w, []string{"TOOL", "PRESENT", "VERSION"}, rows)
}
