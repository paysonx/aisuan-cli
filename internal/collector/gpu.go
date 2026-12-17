package collector

import (
	"context"
	"encoding/csv"
	"regexp"
	"strconv"
	"strings"

	"aisuan/internal/contract"
)

// GPU 采集器。ECC 详情始终随 --gpu 一并采集，不再需要单独的开关。
type GPU struct{}

func (GPU) Name() string            { return "gpu" }
func (GPU) RequiredTools() []string { return []string{"nvidia-smi"} }

// gpuQuery 是 `nvidia-smi --query-gpu` 的查询串，输出 10 列：
// index, name, pci.bus_id, serial, memory.total, power.draw, power.max_limit,
// temperature.gpu, vbios_version, ecc.mode.current。
const gpuQuery = "--query-gpu=index,name,pci.bus_id,serial,memory.total,power.draw,power.max_limit,temperature.gpu,vbios_version,ecc.mode.current"

// parseGPU 解析 `nvidia-smi --query-gpu=... --format=csv,noheader` 输出。
// 主格式（10 列）：index, name, pci.bus_id, serial, memory.total, power.draw,
// power.max_limit, temperature.gpu, vbios_version, ecc.mode.current。
// 兼容旧格式（7 列）：index, name, pci.bus_id, memory.total, power.draw,
// temperature.gpu, ecc.mode.current；以及旧 5 列：
// name, memory.total, power.draw, temperature.gpu, ecc.mode.current，
// 此时 index 取行号、pci_bus_id 为 unknown。
// 每条记录都带 index / pci_bus_id（用于和 `nvidia-smi -q` 的每卡块对应），
// pcie_info 与 image_version 初始为 unknown，由 Collect 用 -q 逐卡补齐。
func parseGPU(csvOut string) *contract.Module {
	trimmed := strings.TrimSpace(csvOut)
	if trimmed == "" || strings.Contains(trimmed, "No devices were found") {
		return &contract.Module{Status: contract.ModuleMissing, Data: map[string]any{"gpus": []contract.Record{}}}
	}

	r := csv.NewReader(strings.NewReader(csvOut))
	r.TrimLeadingSpace = true
	r.FieldsPerRecord = -1 // 列数不固定：新格式 7 列、旧格式 5 列
	rows, err := r.ReadAll()
	if err != nil {
		return &contract.Module{
			Status:   contract.ModuleError,
			Data:     map[string]any{"gpus": []contract.Record{}},
			Warnings: []string{"nvidia-smi csv 解析失败: " + err.Error()},
		}
	}

	gpus := make([]contract.Record, 0, len(rows))
	for i, row := range rows {
		rec := gpuRowRecord(row, i)
		if rec == nil {
			continue
		}
		gpus = append(gpus, rec)
	}
	if len(gpus) == 0 {
		return &contract.Module{Status: contract.ModuleMissing, Data: map[string]any{"gpus": []contract.Record{}}}
	}
	return &contract.Module{Status: contract.ModuleOK, Data: map[string]any{"gpus": gpus}}
}

// gpuRowRecord 把一行 csv 组装成一条 GPU 记录；列数不足时返回 nil。
func gpuRowRecord(row []string, rowNum int) contract.Record {
	var index, name, busID, serial, memory, power, maxPower, temperature, vbios, ecc string
	switch {
	case len(row) >= 10:
		index, name, busID, serial, memory, power, maxPower, temperature, vbios, ecc =
			row[0], row[1], row[2], row[3], row[4], row[5], row[6], row[7], row[8], row[9]
	case len(row) >= 7:
		index, name, busID, memory, power, temperature, ecc = row[0], row[1], row[2], row[3], row[4], row[5], row[6]
	case len(row) >= 5:
		// 旧格式没有 index / pci.bus_id 列：index 用行号兜底，pci_bus_id 保持 unknown。
		name, memory, power, temperature, ecc = row[0], row[1], row[2], row[3], row[4]
		index = strconv.Itoa(rowNum)
	default:
		return nil
	}

	return contract.Record{
		"index":                   gpuIndexMeasurement(index),
		"model":                   contract.NewMeasurement(strings.TrimSpace(name), "", "real", contract.StatusOK, ""),
		"pci_bus_id":              gpuBusIDMeasurement(busID),
		"serial":                  gpuTextMeasurement(serial, "nvidia-smi 未返回 serial"),
		"memory":                  contract.NewMeasurement(strings.TrimSpace(memory), "", "real", contract.StatusOK, ""),
		"power":                   contract.NewMeasurement(strings.TrimSpace(power), "", "real", contract.StatusOK, ""),
		"max_power":               gpuTextMeasurement(maxPower, "nvidia-smi 未返回 power.max_limit"),
		"temperature":             contract.NewMeasurement(strings.TrimSpace(temperature), "", "real", contract.StatusOK, ""),
		"vbios_version":           gpuTextMeasurement(vbios, "nvidia-smi 未返回 vbios_version"),
		"ecc_status":              contract.NewMeasurement(normalizeECC(ecc), "", "real", contract.StatusOK, ""),
		"architecture":            contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未采集 nvidia-smi -q"),
		"image_version":           contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未采集 nvidia-smi -q"),
		"pcie_info":               contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未采集 nvidia-smi -q"),
		"pcie_gen_max":            contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未采集 nvidia-smi -q"),
		"pcie_gen_current":        contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未采集 nvidia-smi -q"),
		"pcie_link_width_max":     contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未采集 nvidia-smi -q"),
		"pcie_link_width_current": contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未采集 nvidia-smi -q"),
	}
}

// gpuTextMeasurement 把 nvidia-smi 的文本列转成 Measurement；空值记为 unknown。
func gpuTextMeasurement(s, missingDetail string) contract.Measurement {
	s = strings.TrimSpace(s)
	if s == "" {
		return contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, missingDetail)
	}
	return contract.NewMeasurement(s, "", "real", contract.StatusOK, "")
}

// gpuIndexMeasurement 把 index 列解析成 int Measurement。
func gpuIndexMeasurement(s string) contract.Measurement {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "nvidia-smi 未返回 index")
	}
	return contract.NewMeasurement(n, "", "real", contract.StatusOK, "")
}

// gpuBusIDMeasurement 把 pci.bus_id 列解析成 string Measurement（缺失时 unknown）。
func gpuBusIDMeasurement(s string) contract.Measurement {
	s = strings.TrimSpace(s)
	if s == "" {
		return contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "nvidia-smi 未返回 pci.bus_id")
	}
	return contract.NewMeasurement(s, "", "real", contract.StatusOK, "")
}

// normalizeECC 去掉 nvidia-smi 对 "[N/A]" 这类值加上的方括号。
func normalizeECC(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	return s
}

// gpuQBlock 是 `nvidia-smi -q` 输出中属于单块 GPU 的片段。
type gpuQBlock struct {
	BusID string // 形如 "00000000:01:00.0"；无头行时为空
	Text  string // 该卡的完整 -q 文本（含 "GPU <busid>" 头行）
}

// gpuQHeaderRe 匹配 `nvidia-smi -q` 的每卡头行 "GPU 00000000:01:00.0"
// （domain 可为 4~8 位十六进制，个别版本省略 domain）。
var gpuQHeaderRe = regexp.MustCompile(`^GPU\s+((?:[0-9A-Fa-f]{4,8}:)?[0-9A-Fa-f]{2}:[0-9A-Fa-f]{2}\.[0-9A-Fa-f]+)\s*$`)

// parseGPUQBlocks 把 `nvidia-smi -q` 输出按 "GPU <busid>" 头行切成每卡一块。
// 头行之前的内容（==============NVSMI LOG==============、Timestamp、Attached GPUs 等）忽略。
// 输出里没有头行时返回 nil，调用方应把整段输出当作单卡处理。
func parseGPUQBlocks(qOut string) []gpuQBlock {
	var blocks []gpuQBlock
	var cur *gpuQBlock
	var buf []string
	flush := func() {
		if cur == nil {
			return
		}
		cur.Text = strings.Join(buf, "\n")
		if cur.BusID == "" {
			cur.BusID = fieldValue(cur.Text, "Bus Id")
		}
		blocks = append(blocks, *cur)
		cur = nil
		buf = nil
	}
	for _, line := range strings.Split(qOut, "\n") {
		line = strings.TrimRight(line, "\r")
		if m := gpuQHeaderRe.FindStringSubmatch(line); m != nil {
			flush()
			cur = &gpuQBlock{BusID: strings.TrimSpace(m[1])}
			buf = []string{line}
			continue
		}
		if cur != nil {
			buf = append(buf, line)
		}
	}
	flush()
	return blocks
}

// normalizeGPUBusID 把 bus id 归一化用于比较：去空白、转小写、逐段去掉前导零，
// 因此 "00000000:01:00.0" 与 "0000:01:00.0" 视为同一设备。
func normalizeGPUBusID(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == ':' || r == '.' })
	if len(parts) == 0 {
		return s
	}
	for i, p := range parts {
		t := strings.TrimLeft(p, "0")
		if t == "" {
			t = "0"
		}
		parts[i] = t
	}
	return strings.Join(parts, ":")
}

// gpuBusIDMatch 判断两个 bus id 是否指向同一设备；任一为空视为不匹配。
func gpuBusIDMatch(a, b string) bool {
	if strings.TrimSpace(a) == "" || strings.TrimSpace(b) == "" {
		return false
	}
	return normalizeGPUBusID(a) == normalizeGPUBusID(b)
}

// assignGPUBlocks 把每张卡对应到一块 -q 数据：
// 先按 pci_bus_id 匹配（忽略大小写与 domain 前导零），匹配不到时按位置兜底，
// 同一块数据只会被一张卡认领。返回每张卡对应的块下标，-1 表示没有可用的块。
func assignGPUBlocks(gpus []contract.Record, blocks []gpuQBlock) []int {
	assigned := make([]int, len(gpus))
	for i := range assigned {
		assigned[i] = -1
	}
	used := make([]bool, len(blocks))

	// 第一轮：按 pci_bus_id 精确匹配。
	for i, d := range gpus {
		busID, _ := d["pci_bus_id"].Value.(string)
		for j, b := range blocks {
			if used[j] || !gpuBusIDMatch(busID, b.BusID) {
				continue
			}
			assigned[i], used[j] = j, true
			break
		}
	}
	// 第二轮：位置兜底（bus id 缺失或没匹配上的卡，认领尚未被认领的块）。
	for i := range gpus {
		if assigned[i] >= 0 {
			continue
		}
		if i < len(blocks) && !used[i] {
			assigned[i], used[i] = i, true
			continue
		}
		for j := range blocks {
			if !used[j] {
				assigned[i], used[j] = j, true
				break
			}
		}
	}
	return assigned
}

// applyGPUQBlocks 把每块卡自己的 -q 数据写回对应的 gpu 记录：
// pcie 系列字段取自该卡自己的 PCIe Generation / Link Width 小节；
// image_version 以及缺失的 serial / vbios_version / max_power 也从 -q 补齐。
func applyGPUQBlocks(gpus []contract.Record, blocks []gpuQBlock) {
	assigned := assignGPUBlocks(gpus, blocks)
	for i, d := range gpus {
		j := assigned[i]
		if j < 0 {
			continue
		}
		text := blocks[j].Text
		d["pcie_info"] = parsePCIeInfo(text)
		for k, v := range parsePCIeDetails(text) {
			d[k] = v
		}
		d["image_version"] = qNestedMeasurement(text, "Inforom Version", "Image Version")
		fillMissingFromQ(d, "architecture", "Product Architecture", text)
		fillMissingFromQ(d, "serial", "Serial Number", text)
		fillMissingFromQ(d, "vbios_version", "VBIOS Version", text)
		fillMissingFromQ(d, "max_power", "Max Power Limit", text)
	}
}

// fillMissingFromQ 仅在字段缺失或为 unknown 时用 -q 中的同名键补齐。
func fillMissingFromQ(d contract.Record, key, qKey, qOut string) {
	if m, ok := d[key]; ok && m.Status == contract.StatusOK {
		return
	}
	if v := fieldValue(qOut, qKey); v != "" {
		d[key] = contract.NewMeasurement(v, "", "real", contract.StatusOK, "")
	}
}

// qNestedMeasurement 从 `nvidia-smi -q` 指定小节提取一个字段。
func qNestedMeasurement(qOut, section, key string) contract.Measurement {
	v := nestedValue(qOut, section, key)
	if v == "" {
		return contract.NewMeasurement(nil, "", "real", contract.StatusUnknown,
			"nvidia-smi -q 缺少 "+section+"/"+key)
	}
	return contract.NewMeasurement(v, "", "real", contract.StatusOK, "")
}

// parsePCIeDetails 提取 PCIe 代数与链路宽度的最大/当前值（分开展示用）。
func parsePCIeDetails(qOut string) contract.Record {
	return contract.Record{
		"pcie_gen_max":            qNestedMeasurement(qOut, "PCIe Generation", "Max"),
		"pcie_gen_current":        qNestedMeasurement(qOut, "PCIe Generation", "Current"),
		"pcie_link_width_max":     qNestedMeasurement(qOut, "Link Width", "Max"),
		"pcie_link_width_current": qNestedMeasurement(qOut, "Link Width", "Current"),
	}
}

// gpuECCKeys 是 ECC 详情表与 mock 使用的全部扁平字段。
var gpuECCKeys = []string{
	"ecc_mode_current", "ecc_mode_pending",
	"ecc_volatile_sram_correctable", "ecc_volatile_sram_uncorrectable_parity",
	"ecc_volatile_sram_uncorrectable_sec_ded", "ecc_volatile_dram_correctable",
	"ecc_volatile_dram_uncorrectable", "ecc_aggregate_sram_correctable",
	"ecc_aggregate_sram_uncorrectable_parity", "ecc_aggregate_sram_uncorrectable_sec_ded",
	"ecc_aggregate_dram_correctable", "ecc_aggregate_dram_uncorrectable",
	"ecc_aggregate_sram_threshold_exceeded",
	"ecc_aggregate_sram_sources_l2", "ecc_aggregate_sram_sources_sm",
	"ecc_aggregate_sram_sources_microcontroller", "ecc_aggregate_sram_sources_pcie",
	"ecc_aggregate_sram_sources_other",
	"ecc_channel_repair_pending", "ecc_tpc_repair_pending", "ecc_unrepairable_memory",
}

// applyGPUECCBlocks 把 `nvidia-smi -q -d ECC` 的每卡块解析并写回对应 gpu 记录。
func applyGPUECCBlocks(gpus []contract.Record, blocks []gpuQBlock) {
	const noBlock = "未匹配到该卡的 nvidia-smi -q -d ECC 数据"
	assigned := assignGPUBlocks(gpus, blocks)
	for i, d := range gpus {
		j := assigned[i]
		if j < 0 {
			for _, k := range gpuECCKeys {
				d[k] = contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, noBlock)
			}
			continue
		}
		for k, v := range parseECCBlock(blocks[j].Text) {
			d[k] = v
		}
	}
}

// eccMeasurement 把 ECC 文本值转成 Measurement；缺失字段记为 unknown。
func eccMeasurement(v string) contract.Measurement {
	v = strings.TrimSpace(v)
	if v == "" {
		return contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "nvidia-smi -q -d ECC 缺少字段")
	}
	return contract.NewMeasurement(v, "", "real", contract.StatusOK, "")
}

// smiKeyValue 拆分 "Key : Value" 形式的行。
func smiKeyValue(line string) (key, value string, ok bool) {
	i := strings.Index(line, ":")
	if i < 0 {
		return "", "", false
	}
	key = strings.TrimSpace(line[:i])
	if key == "" {
		return "", "", false
	}
	return key, strings.TrimSpace(line[i+1:]), true
}

// leadingSpaces 返回行首空格数，用于识别 nvidia-smi 输出的缩进层级。
func leadingSpaces(s string) int {
	n := 0
	for _, r := range s {
		if r != ' ' {
			break
		}
		n++
	}
	return n
}

// eccErrKey 把 "Volatile/Aggregate" 下的错误名称映射为扁平字段名。
func eccErrKey(scope, name string) string {
	var prefix string
	switch scope {
	case "Volatile":
		prefix = "ecc_volatile_"
	case "Aggregate":
		prefix = "ecc_aggregate_"
	case "Aggregate Uncorrectable SRAM Sources":
		switch name {
		case "SRAM L2":
			return "ecc_aggregate_sram_sources_l2"
		case "SRAM SM":
			return "ecc_aggregate_sram_sources_sm"
		case "SRAM Microcontroller":
			return "ecc_aggregate_sram_sources_microcontroller"
		case "SRAM PCIE":
			return "ecc_aggregate_sram_sources_pcie"
		case "SRAM Other":
			return "ecc_aggregate_sram_sources_other"
		}
		return ""
	default:
		return ""
	}
	switch name {
	case "SRAM Correctable":
		return prefix + "sram_correctable"
	case "SRAM Uncorrectable Parity":
		return prefix + "sram_uncorrectable_parity"
	case "SRAM Uncorrectable SEC-DED":
		return prefix + "sram_uncorrectable_sec_ded"
	case "DRAM Correctable":
		return prefix + "dram_correctable"
	case "DRAM Uncorrectable":
		return prefix + "dram_uncorrectable"
	case "SRAM Threshold Exceeded":
		if scope == "Aggregate" {
			return prefix + "sram_threshold_exceeded"
		}
	}
	return ""
}

// parseECCBlock 解析单个 GPU 块的 `nvidia-smi -q -d ECC` 输出，返回扁平 ECC 字段。
func parseECCBlock(out string) contract.Record {
	rec := contract.Record{}
	lines := strings.Split(out, "\n")
	for i, raw := range lines {
		line := strings.TrimRight(raw, "\r")
		t := strings.TrimSpace(line)
		base := leadingSpaces(line)

		if t == "ECC Mode" {
			for _, l := range lines[i+1:] {
				l = strings.TrimRight(l, "\r")
				lt := strings.TrimSpace(l)
				if lt == "" {
					continue
				}
				if leadingSpaces(l) <= base {
					break
				}
				k, v, ok := smiKeyValue(lt)
				if !ok {
					continue
				}
				switch k {
				case "Current":
					rec["ecc_mode_current"] = eccMeasurement(v)
				case "Pending":
					rec["ecc_mode_pending"] = eccMeasurement(v)
				}
			}
			continue
		}

		if t == "ECC Errors" {
			scope := ""
			for _, l := range lines[i+1:] {
				l = strings.TrimRight(l, "\r")
				lt := strings.TrimSpace(l)
				if lt == "" {
					continue
				}
				ind := leadingSpaces(l)
				if ind <= base {
					break
				}
				k, v, ok := smiKeyValue(lt)
				if ok {
					if ind <= base+4 {
						switch k {
						case "Channel Repair Pending":
							rec["ecc_channel_repair_pending"] = eccMeasurement(v)
						case "TPC Repair Pending":
							rec["ecc_tpc_repair_pending"] = eccMeasurement(v)
						case "Unrepairable Memory":
							rec["ecc_unrepairable_memory"] = eccMeasurement(v)
						}
					} else if key := eccErrKey(scope, k); key != "" {
						rec[key] = eccMeasurement(v)
					}
					continue
				}
				if ind == base+4 {
					scope = lt
				}
			}
		}
	}
	for _, k := range gpuECCKeys {
		if _, ok := rec[k]; !ok {
			rec[k] = eccMeasurement("")
		}
	}
	return rec
}

// parsePCIeInfo 从 `nvidia-smi -q` 提取 PCIe 代数与链路宽度，组合为 "Gen 5, Width 8x"。
func parsePCIeInfo(qOut string) contract.Measurement {
	gen := nestedValue(qOut, "PCIe Generation", "Current")
	width := nestedValue(qOut, "Link Width", "Current")
	if gen == "" || width == "" {
		return contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "nvidia-smi -q 缺少 PCIe 信息")
	}
	return contract.NewMeasurement("Gen "+gen+", Width "+width, "", "real", contract.StatusOK, "")
}

// nestedValue 在 section 小节内提取第一个 key 的值（用于 "Current" 这类重复键名）。
func nestedValue(out, section, key string) string {
	lines := strings.Split(out, "\n")
	in := false
	for _, line := range lines {
		if !in {
			if strings.TrimSpace(line) == section {
				in = true
			}
			continue
		}
		if v := fieldValue(line, key); v != "" {
			return v
		}
	}
	return ""
}

// Collect 采集 GPU 信息（mock 模式返回固定样例）。
func (g GPU) Collect(ctx context.Context, mode contract.Mode) (*contract.Module, error) {
	if mode == contract.ModeMock {
		return g.mockModule(), nil
	}

	out, err := run(ctx, "nvidia-smi", gpuQuery, "--format=csv,noheader")
	if err != nil {
		if strings.Contains(err.Error(), "No devices were found") {
			return &contract.Module{Status: contract.ModuleMissing, Data: map[string]any{"gpus": []contract.Record{}}}, nil
		}
		return nil, err
	}

	m := parseGPU(out)
	if m.Status == contract.ModuleMissing {
		return m, nil
	}
	gpus, _ := m.Data["gpus"].([]contract.Record)

	// 用 -q 逐卡补充 pcie_info：
	// 按 pci_bus_id 把每块卡自己的 -q 片段对回自己的记录，不把第一块卡的数据套给所有卡。
	if qOut, qErr := run(ctx, "nvidia-smi", "-q"); qErr == nil {
		blocks := parseGPUQBlocks(qOut)
		if len(blocks) == 0 {
			blocks = []gpuQBlock{{Text: qOut}} // 没有 "GPU <busid>" 头行时，整段当作单卡
		}
		applyGPUQBlocks(gpus, blocks)
	} else {
		m.Warnings = append(m.Warnings, "nvidia-smi -q 失败: "+qErr.Error())
	}

	// ECC 详情始终随 --gpu 采集：`nvidia-smi -q -d ECC`。
	if eccOut, eErr := run(ctx, "nvidia-smi", "-q", "-d", "ECC"); eErr == nil {
		blocks := parseGPUQBlocks(eccOut)
		if len(blocks) == 0 {
			blocks = []gpuQBlock{{Text: eccOut}}
		}
		applyGPUECCBlocks(gpus, blocks)
	} else {
		m.Warnings = append(m.Warnings, "nvidia-smi -q -d ECC 失败: "+eErr.Error())
		for _, d := range gpus {
			for _, k := range gpuECCKeys {
				d[k] = contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未采集 nvidia-smi -q -d ECC")
			}
		}
	}

	// topo -m 是整机拓扑，存模块级 nvlink_topology（不再放进每张卡）。
	if topoOut, tErr := run(ctx, "nvidia-smi", "topo", "-m"); tErr == nil {
		m.Data["nvlink_topology"] = contract.NewMeasurement(strings.TrimSpace(topoOut), "", "real", contract.StatusOK, "")
	} else {
		m.Warnings = append(m.Warnings, "nvidia-smi topo -m 失败: "+tErr.Error())
		m.Data["nvlink_topology"] = contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未采集 nvidia-smi topo -m")
	}

	// 以下三条为只读补充命令：保留原始输出文本，并显式区分 ok/unsupported/unknown。
	nvOut, nvErr := run(ctx, "nvidia-smi", "nvlink", "--status")
	nvMeasure := rawCommandMeasurement("nvidia-smi nvlink --status", nvOut, nvErr, "real")
	m.Data["nvlink_status"] = nvMeasure
	if nvMeasure.Status == contract.StatusUnknown {
		m.Warnings = append(m.Warnings, "nvidia-smi nvlink --status 失败: "+nvMeasure.Detail)
	}

	pOut, pErr := run(ctx, "nvidia-smi", "topo", "-p2p", "p")
	pMeasure := rawCommandMeasurement("nvidia-smi topo -p2p p", pOut, pErr, "real")
	m.Data["p2p_pcie"] = pMeasure
	if pMeasure.Status == contract.StatusUnknown {
		m.Warnings = append(m.Warnings, "nvidia-smi topo -p2p p 失败: "+pMeasure.Detail)
	}

	nOut, nErr := run(ctx, "nvidia-smi", "topo", "-p2p", "n")
	nMeasure := rawCommandMeasurement("nvidia-smi topo -p2p n", nOut, nErr, "real")
	m.Data["p2p_nvlink"] = nMeasure
	if nMeasure.Status == contract.StatusUnknown {
		m.Warnings = append(m.Warnings, "nvidia-smi topo -p2p n 失败: "+nMeasure.Detail)
	}

	return m, nil
}

// rawCommandMeasurement 把一条只读 nvidia-smi 命令的输出包装成 Measurement：
// 成功且非空 -> ok（Value 为去掉首尾空白的原始输出）；识别到不支持 -> unsupported；
// 命令失败/空输出 -> unknown，Detail 保留原因或原始提示。
func rawCommandMeasurement(command, out string, err error, source string) contract.Measurement {
	if err != nil {
		msg := strings.TrimSpace(err.Error())
		lower := strings.ToLower(msg)
		switch {
		case strings.Contains(lower, "does not have or support nvlink"),
			strings.Contains(lower, "not supported"),
			strings.Contains(lower, "unsupported"):
			return contract.NewMeasurement(nil, "", source, contract.StatusUnsupported, msg)
		case strings.Contains(lower, "no devices were found"):
			return contract.NewMeasurement(nil, "", source, contract.StatusNoDevice, msg)
		default:
			return contract.NewMeasurement(nil, "", source, contract.StatusUnknown, msg)
		}
	}
	trimmed := strings.TrimSpace(out)
	if strings.Contains(strings.ToLower(trimmed), "does not have or support nvlink") {
		return contract.NewMeasurement(nil, "", source, contract.StatusUnsupported, trimmed)
	}
	if trimmed == "" {
		return contract.NewMeasurement(nil, "", source, contract.StatusUnknown, command+" 无输出")
	}
	return contract.NewMeasurement(trimmed, "", source, contract.StatusOK, "")
}

// mockGPUTopology 是 mock 模式下模块级 nvlink_topology 的样例文本，
// 形状与 `nvidia-smi topo -m` 一致：表头行 + 每卡一行 + Legend 段。
const mockGPUTopology = "\tGPU0\tCPU Affinity\tNUMA Affinity\tGPU NUMA ID\n" +
	"GPU0\t X \t0-31\t0\tN/A\n" +
	"\n" +
	"Legend:\n" +
	"\n" +
	"  X    = Self\n" +
	"  SYS  = Connection traversing PCIe as well as the SMP interconnect between NUMA nodes\n" +
	"  PHB  = Connection traversing PCIe as well as a PCIe Host Bridge (typically the CPU)\n" +
	"  PIX  = Connection traversing at most a single PCIe bridge\n" +
	"  NV#  = Connection traversing a bonded set of # NVLinks"

// mockGPUNVLinkStatus 是 `nvidia-smi nvlink --status` 的样例输出。
const mockGPUNVLinkStatus = "GPU 00000000:01:00.0\n" +
	"\t Link 0: 26.562 GB/s\n" +
	"\t Link 1: 26.562 GB/s"

// mockGPUP2PPCIe 是 `nvidia-smi topo -p2p p` 的样例矩阵。
const mockGPUP2PPCIe = "\tGPU0\n" +
	"GPU0\t X \n" +
	"\n" +
	"Legend:\n" +
	"  X    = Self"

// mockGPUP2PNVLink 是 `nvidia-smi topo -p2p n` 的样例矩阵。
const mockGPUP2PNVLink = "\tGPU0\n" +
	"GPU0\t X \n" +
	"\n" +
	"Legend:\n" +
	"  X    = Self"

// mockModule 返回固定的 GPU 样例。
func (g GPU) mockModule() *contract.Module {
	rec := contract.Record{
		"index":                   contract.NewMeasurement(0, "", "mock", contract.StatusOK, ""),
		"model":                   contract.NewMeasurement("Mock GPU Model", "", "mock", contract.StatusOK, ""),
		"architecture":            contract.NewMeasurement("Blackwell", "", "mock", contract.StatusOK, ""),
		"pci_bus_id":              contract.NewMeasurement("00000000:01:00.0", "", "mock", contract.StatusOK, ""),
		"serial":                  contract.NewMeasurement("MOCK-SERIAL-0", "", "mock", contract.StatusOK, ""),
		"memory":                  contract.NewMeasurement("16311 MiB", "", "mock", contract.StatusOK, ""),
		"power":                   contract.NewMeasurement("21.81 W", "", "mock", contract.StatusOK, ""),
		"max_power":               contract.NewMeasurement("250.00 W", "", "mock", contract.StatusOK, ""),
		"temperature":             contract.NewMeasurement("30.78", "", "mock", contract.StatusOK, ""),
		"vbios_version":           contract.NewMeasurement("98.06.4E.40.88", "", "mock", contract.StatusOK, ""),
		"ecc_status":              contract.NewMeasurement("Enabled", "", "mock", contract.StatusOK, ""),
		"image_version":           contract.NewMeasurement("G005.0000.98.01", "", "mock", contract.StatusOK, ""),
		"pcie_info":               contract.NewMeasurement("Gen 4, Width 16x", "", "mock", contract.StatusOK, ""),
		"pcie_gen_max":            contract.NewMeasurement("4", "", "mock", contract.StatusOK, ""),
		"pcie_gen_current":        contract.NewMeasurement("4", "", "mock", contract.StatusOK, ""),
		"pcie_link_width_max":     contract.NewMeasurement("16x", "", "mock", contract.StatusOK, ""),
		"pcie_link_width_current": contract.NewMeasurement("16x", "", "mock", contract.StatusOK, ""),
	}
	for _, k := range gpuECCKeys {
		val := "0"
		switch k {
		case "ecc_mode_current", "ecc_mode_pending":
			val = "Enabled"
		case "ecc_aggregate_sram_threshold_exceeded",
			"ecc_channel_repair_pending", "ecc_tpc_repair_pending", "ecc_unrepairable_memory":
			val = "No"
		}
		rec[k] = contract.NewMeasurement(val, "", "mock", contract.StatusOK, "")
	}
	return &contract.Module{
		Status: contract.ModuleOK,
		Data: map[string]any{
			"gpus":            []contract.Record{rec},
			"nvlink_topology": contract.NewMeasurement(mockGPUTopology, "", "mock", contract.StatusOK, ""),
			"nvlink_status":   contract.NewMeasurement(mockGPUNVLinkStatus, "", "mock", contract.StatusOK, ""),
			"p2p_pcie":        contract.NewMeasurement(mockGPUP2PPCIe, "", "mock", contract.StatusOK, ""),
			"p2p_nvlink":      contract.NewMeasurement(mockGPUP2PNVLink, "", "mock", contract.StatusOK, ""),
		},
	}
}
