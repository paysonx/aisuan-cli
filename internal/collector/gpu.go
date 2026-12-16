package collector

import (
	"context"
	"encoding/csv"
	"regexp"
	"strconv"
	"strings"

	"aisuan/internal/contract"
)

// GPU 采集器。ecc 字段由 CLI 通过 SetECC 打开，用于在 --ecc 时额外采集 ECC 错误计数。
type GPU struct{ ecc bool }

func (g *GPU) SetECC(v bool) { g.ecc = v }

func (GPU) Name() string            { return "gpu" }
func (GPU) RequiredTools() []string { return []string{"nvidia-smi"} }

// gpuQuery 是 `nvidia-smi --query-gpu` 的查询串，输出 7 列：
// index, name, pci.bus_id, memory.total, power.draw, temperature.gpu, ecc.mode.current。
const gpuQuery = "--query-gpu=index,name,pci.bus_id,memory.total,power.draw,temperature.gpu,ecc.mode.current"

// parseGPU 解析 `nvidia-smi --query-gpu=... --format=csv,noheader` 输出。
// 主格式（7 列）：index, name, pci.bus_id, memory.total, power.draw, temperature.gpu, ecc.mode.current。
// 兼容旧格式（5 列）：name, memory.total, power.draw, temperature.gpu, ecc.mode.current，
// 此时 index 取行号、pci_bus_id 为 unknown。
// 每条记录都带 index / pci_bus_id（用于和 `nvidia-smi -q` 的每卡块对应），
// pcie_info 初始为 unknown，由 Collect 用 -q 逐卡补齐。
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
	var index, name, busID, memory, power, temperature, ecc string
	switch {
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
		"index":       gpuIndexMeasurement(index),
		"model":       contract.NewMeasurement(strings.TrimSpace(name), "", "real", contract.StatusOK, ""),
		"pci_bus_id":  gpuBusIDMeasurement(busID),
		"memory":      contract.NewMeasurement(strings.TrimSpace(memory), "", "real", contract.StatusOK, ""),
		"power":       contract.NewMeasurement(strings.TrimSpace(power), "", "real", contract.StatusOK, ""),
		"temperature": contract.NewMeasurement(strings.TrimSpace(temperature), "", "real", contract.StatusOK, ""),
		"ecc_status":  contract.NewMeasurement(normalizeECC(ecc), "", "real", contract.StatusOK, ""),
		"pcie_info":   contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未采集 nvidia-smi -q"),
	}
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

// applyGPUQBlocks 把每块卡自己的 -q 数据写回对应的 gpu 记录：
// pcie_info 取自该卡自己的 PCIe Generation / Link Width 小节，
// ecc 为 true 时再取该卡自己的 DRAM Correctable / Uncorrectable。
// 匹配按 pci_bus_id（忽略大小写与 domain 前导零）；匹配不到时按位置兜底，
// 且同一块 -q 数据只会用在一张卡上（不会把第一块卡的数据套给所有卡）。
// 没有匹配到任何块的卡：pcie_info 保持 unknown；ecc 为 true 时补 unknown 占位。
func applyGPUQBlocks(gpus []contract.Record, blocks []gpuQBlock, ecc bool) {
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

	const noBlock = "未匹配到该卡的 nvidia-smi -q 数据"
	for i, d := range gpus {
		j := assigned[i]
		if j < 0 {
			if ecc {
				d["ecc_correctable"] = contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, noBlock)
				d["ecc_uncorrectable"] = contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, noBlock)
			}
			continue
		}
		d["pcie_info"] = parsePCIeInfo(blocks[j].Text)
		if ecc {
			correctable, uncorrectable := parseECCDetail(blocks[j].Text)
			d["ecc_correctable"] = correctable
			d["ecc_uncorrectable"] = uncorrectable
		}
	}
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

// parseECCDetail 从 `nvidia-smi -q` 提取 ECC 错误计数（DRAM 可纠正/不可纠正）。
// 返回原始字符串（有 ECC 时为计数，无 ECC 时为 "N/A"）。
func parseECCDetail(qOut string) (correctable, uncorrectable contract.Measurement) {
	return contract.NewMeasurement(fieldValue(qOut, "DRAM Correctable"), "", "real", contract.StatusOK, ""),
		contract.NewMeasurement(fieldValue(qOut, "DRAM Uncorrectable"), "", "real", contract.StatusOK, "")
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

	// 用 -q 逐卡补充 pcie_info 与（可选）ecc 错误计数：
	// 按 pci_bus_id 把每块卡自己的 -q 片段对回自己的记录，不把第一块卡的数据套给所有卡。
	if qOut, qErr := run(ctx, "nvidia-smi", "-q"); qErr == nil {
		blocks := parseGPUQBlocks(qOut)
		if len(blocks) == 0 {
			blocks = []gpuQBlock{{Text: qOut}} // 没有 "GPU <busid>" 头行时，整段当作单卡
		}
		applyGPUQBlocks(gpus, blocks, g.ecc)
	} else {
		m.Warnings = append(m.Warnings, "nvidia-smi -q 失败: "+qErr.Error())
	}

	// topo -m 是整机拓扑，存模块级 nvlink_topology（不再放进每张卡）。
	if topoOut, tErr := run(ctx, "nvidia-smi", "topo", "-m"); tErr == nil {
		m.Data["nvlink_topology"] = contract.NewMeasurement(strings.TrimSpace(topoOut), "", "real", contract.StatusOK, "")
	} else {
		m.Warnings = append(m.Warnings, "nvidia-smi topo -m 失败: "+tErr.Error())
		m.Data["nvlink_topology"] = contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未采集 nvidia-smi topo -m")
	}

	return m, nil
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

// mockModule 返回固定的 GPU 样例。
func (g GPU) mockModule() *contract.Module {
	rec := contract.Record{
		"index":       contract.NewMeasurement(0, "", "mock", contract.StatusOK, ""),
		"model":       contract.NewMeasurement("Mock GPU Model", "", "mock", contract.StatusOK, ""),
		"pci_bus_id":  contract.NewMeasurement("00000000:01:00.0", "", "mock", contract.StatusOK, ""),
		"memory":      contract.NewMeasurement("16311 MiB", "", "mock", contract.StatusOK, ""),
		"power":       contract.NewMeasurement("21.81 W", "", "mock", contract.StatusOK, ""),
		"temperature": contract.NewMeasurement("30.78", "", "mock", contract.StatusOK, ""),
		"ecc_status":  contract.NewMeasurement("Enabled", "", "mock", contract.StatusOK, ""),
		"pcie_info":   contract.NewMeasurement("Gen 4, Width 16x", "", "mock", contract.StatusOK, ""),
	}
	if g.ecc {
		rec["ecc_correctable"] = contract.NewMeasurement(0, "", "mock", contract.StatusOK, "")
		rec["ecc_uncorrectable"] = contract.NewMeasurement(0, "", "mock", contract.StatusOK, "")
	}
	return &contract.Module{
		Status: contract.ModuleOK,
		Data: map[string]any{
			"gpus":            []contract.Record{rec},
			"nvlink_topology": contract.NewMeasurement(mockGPUTopology, "", "mock", contract.StatusOK, ""),
		},
	}
}
