package collector

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"aisuan/internal/contract"
)

type CPU struct{}

func (CPU) Name() string            { return "cpu" }
func (CPU) RequiredTools() []string { return []string{"lscpu", "dmidecode"} }

type lscpuEntry struct {
	Field string `json:"field"`
	Data  string `json:"data"`
}

type lscpuDoc struct {
	Lscpu []lscpuEntry `json:"lscpu"`
}

type processorSocket struct {
	designation   string
	populated     bool
	manufacturer  string
	family        string
	coreCount     string
	coreEnabled   string
	threadCount   string
	threadEnabled string
}

// parseLscpu 将 `lscpu -J` 的输出解析为 CPU 汇总信息（无 dmidecode 插槽明细时 cpus 为空）。
func parseLscpu(out string) *contract.Module {
	return parseCPUs(out, "")
}

// parseCPUs 合并 lscpu 的 CPU 规格与 dmidecode -t 4 的插槽列表，每个 dmidecode 插槽一行。
// 不伪造缺失的插槽：没有 dmidecode 插槽数据时 cpus 为空并标记 partial。
func parseCPUs(lscpuOut, processorOut string) *contract.Module {
	var doc lscpuDoc
	if err := json.Unmarshal([]byte(lscpuOut), &doc); err != nil {
		return &contract.Module{
			Status:   contract.ModuleError,
			Data:     map[string]any{},
			Warnings: []string{"lscpu 解析失败: " + err.Error()},
		}
	}

	entries := map[string]string{}
	for _, e := range doc.Lscpu {
		entries[e.Field] = e.Data
	}

	base := map[string]contract.Measurement{
		"model":         strMeasurement(entries["Model name:"]),
		"cores":         intMeasurement(entries["Core(s) per socket:"]),
		"threads":       intMeasurement(entries["Thread(s) per core:"]),
		"max_clock_mhz": floatMeasurement(entries["CPU max MHz:"]),
		"min_clock_mhz": floatMeasurement(entries["CPU min MHz:"]),
	}
	baseLogicalThreads := cpuLogicalThreads(base["cores"], base["threads"])
	lscpuSockets := intMeasurement(entries["Socket(s):"])

	sockets := parseProcessorSockets(processorOut)
	cpus := make([]contract.Record, 0, len(sockets))
	populatedCount := 0
	for _, s := range sockets {
		socketM := strMeasurement(strings.TrimSpace(s.designation))
		if s.populated {
			populatedCount++
			cpus = append(cpus, contract.Record{
				"socket":          socketM,
				"model":           base["model"],
				"cores":           base["cores"],
				"threads":         base["threads"],
				"logical_threads": baseLogicalThreads,
				"max_clock_mhz":   base["max_clock_mhz"],
				"min_clock_mhz":   base["min_clock_mhz"],
				"manufacturer":    strMeasurement(strings.TrimSpace(s.manufacturer)),
				"family":          strMeasurement(strings.TrimSpace(s.family)),
				"core_count":      intMeasurement(strings.TrimSpace(s.coreCount)),
				"core_enabled":    intMeasurement(strings.TrimSpace(s.coreEnabled)),
				"thread_count":    intMeasurement(strings.TrimSpace(s.threadCount)),
				"thread_enabled":  intMeasurement(strings.TrimSpace(s.threadEnabled)),
			})
			continue
		}
		empty := func() contract.Measurement {
			return contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未安装")
		}
		cpus = append(cpus, contract.Record{
			"socket":          socketM,
			"model":           empty(),
			"cores":           empty(),
			"threads":         empty(),
			"logical_threads": empty(),
			"max_clock_mhz":   empty(),
			"min_clock_mhz":   empty(),
			"manufacturer":    empty(),
			"family":          empty(),
			"core_count":      empty(),
			"core_enabled":    empty(),
			"thread_count":    empty(),
			"thread_enabled":  empty(),
		})
	}

	status := contract.ModuleOK
	var warnings []string
	if len(cpus) == 0 {
		status = contract.ModulePartial
		warnings = append(warnings, "dmidecode -t 4 未返回 Processor Information")
	} else if populatedCount == 0 {
		status = contract.ModulePartial
		warnings = append(warnings, "dmidecode -t 4 未报告在位处理器")
	}

	// 插槽数优先反映 dmidecode 报告的实际物理插槽；没有插槽明细时显示 lscpu 的已安装插槽数。
	totalSockets := lscpuSockets
	if len(cpus) > 0 {
		totalSockets = contract.NewMeasurement(len(cpus), "", "real", contract.StatusOK, "")
	}
	totalCores, totalThreads := cpuTotalMeasurements(lscpuSockets, base["cores"], base["threads"], "real")
	return &contract.Module{
		Status: status,
		Data: map[string]any{
			"cpus":          cpus,
			"model":         base["model"],
			"sockets":       totalSockets,
			"cores":         base["cores"],
			"threads":       base["threads"],
			"total_cores":   totalCores,
			"total_threads": totalThreads,
			"max_clock_mhz": base["max_clock_mhz"],
			"min_clock_mhz": base["min_clock_mhz"],
		},
		Warnings: warnings,
	}
}

// parseProcessorSockets 解析 `dmidecode -t 4` 的 Processor Information 块。
func parseProcessorSockets(out string) []processorSocket {
	lines := strings.Split(out, "\n")
	var sockets []processorSocket
	var cur map[string]string

	flush := func() {
		if cur == nil {
			return
		}
		status := strings.TrimSpace(cur["Status"])
		sockets = append(sockets, processorSocket{
			designation:   strings.TrimSpace(cur["Socket Designation"]),
			populated:     strings.HasPrefix(strings.ToLower(status), "populated"),
			manufacturer:  cur["Manufacturer"],
			family:        cur["Family"],
			coreCount:     cur["Core Count"],
			coreEnabled:   cur["Core Enabled"],
			threadCount:   cur["Thread Count"],
			threadEnabled: cur["Thread Enabled"],
		})
		cur = nil
	}

	for _, raw := range lines {
		line := strings.TrimRight(raw, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "Processor Information" {
			flush()
			cur = map[string]string{}
			continue
		}
		if cur == nil {
			continue
		}
		if strings.HasPrefix(line, "\t") {
			kv := strings.TrimPrefix(line, "\t")
			if i := strings.Index(kv, ":"); i >= 0 {
				key := strings.TrimSpace(kv[:i])
				val := strings.TrimSpace(kv[i+1:])
				cur[key] = val
			}
		}
	}
	flush()
	return sockets
}

// measurementIntValue 读取状态为 ok 的整数 Measurement。
func measurementIntValue(m contract.Measurement) (int, bool) {
	if m.Status != contract.StatusOK {
		return 0, false
	}
	v, ok := m.Value.(int)
	return v, ok
}

// cpuLogicalThreads 计算每路 CPU 的逻辑线程数（每路核心数 × 每核线程数）。
func cpuLogicalThreads(cores, threads contract.Measurement) contract.Measurement {
	c, ok1 := measurementIntValue(cores)
	t, ok2 := measurementIntValue(threads)
	if !ok1 || !ok2 {
		return contract.NewMeasurement(nil, "", cores.Source, contract.StatusUnknown, "核心数或线程数缺失")
	}
	return contract.NewMeasurement(c*t, "", cores.Source, contract.StatusOK, "")
}

// cpuTotalMeasurements 按 lscpu 的已安装插槽数计算总核心数和总线程数。
func cpuTotalMeasurements(sockets, cores, threads contract.Measurement, source string) (contract.Measurement, contract.Measurement) {
	s, ok0 := measurementIntValue(sockets)
	c, ok1 := measurementIntValue(cores)
	t, ok2 := measurementIntValue(threads)
	if !ok0 || !ok1 || !ok2 {
		unknown := contract.NewMeasurement(nil, "", source, contract.StatusUnknown, "插槽数、核心数或线程数缺失")
		return unknown, unknown
	}
	return contract.NewMeasurement(s*c, "", source, contract.StatusOK, ""),
		contract.NewMeasurement(s*c*t, "", source, contract.StatusOK, "")
}

// strMeasurement 把字符串字段封装为 Measurement。
func strMeasurement(v string) contract.Measurement {
	if v == "" {
		return contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "字段缺失")
	}
	return contract.NewMeasurement(v, "", "real", contract.StatusOK, "")
}

// intMeasurement 把整数字段封装为 Measurement。
func intMeasurement(v string) contract.Measurement {
	if v == "" {
		return contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "字段缺失")
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "无法解析为整数")
	}
	return contract.NewMeasurement(n, "", "real", contract.StatusOK, "")
}

// floatMeasurement 把浮点字段封装为 Measurement。
func floatMeasurement(v string) contract.Measurement {
	if v == "" {
		return contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "字段缺失")
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "无法解析为浮点数")
	}
	return contract.NewMeasurement(f, "", "real", contract.StatusOK, "")
}

// cpuMockModule 返回两路相同 CPU 的模拟数据。
func cpuMockModule() *contract.Module {
	cpu := func(socket string) contract.Record {
		return contract.Record{
			"socket":          contract.NewMeasurement(socket, "", "mock", contract.StatusOK, ""),
			"model":           contract.NewMeasurement("Mock CPU Model", "", "mock", contract.StatusOK, ""),
			"cores":           contract.NewMeasurement(8, "", "mock", contract.StatusOK, ""),
			"threads":         contract.NewMeasurement(2, "", "mock", contract.StatusOK, ""),
			"logical_threads": contract.NewMeasurement(16, "", "mock", contract.StatusOK, ""),
			"max_clock_mhz":   contract.NewMeasurement(4200.0, "", "mock", contract.StatusOK, ""),
			"min_clock_mhz":   contract.NewMeasurement(800.0, "", "mock", contract.StatusOK, ""),
			"manufacturer":    contract.NewMeasurement("Mock CPU Manufacturer", "", "mock", contract.StatusOK, ""),
			"family":          contract.NewMeasurement("Mock CPU Family", "", "mock", contract.StatusOK, ""),
			"core_count":      contract.NewMeasurement(8, "", "mock", contract.StatusOK, ""),
			"core_enabled":    contract.NewMeasurement(8, "", "mock", contract.StatusOK, ""),
			"thread_count":    contract.NewMeasurement(16, "", "mock", contract.StatusOK, ""),
			"thread_enabled":  contract.NewMeasurement(16, "", "mock", contract.StatusOK, ""),
		}
	}
	return &contract.Module{
		Status: contract.ModuleOK,
		Data: map[string]any{
			"cpus":          []contract.Record{cpu("CPU0"), cpu("CPU1")},
			"model":         contract.NewMeasurement("Mock CPU Model", "", "mock", contract.StatusOK, ""),
			"sockets":       contract.NewMeasurement(2, "", "mock", contract.StatusOK, ""),
			"cores":         contract.NewMeasurement(8, "", "mock", contract.StatusOK, ""),
			"threads":       contract.NewMeasurement(2, "", "mock", contract.StatusOK, ""),
			"total_cores":   contract.NewMeasurement(16, "", "mock", contract.StatusOK, ""),
			"total_threads": contract.NewMeasurement(32, "", "mock", contract.StatusOK, ""),
			"max_clock_mhz": contract.NewMeasurement(4200.0, "", "mock", contract.StatusOK, ""),
			"min_clock_mhz": contract.NewMeasurement(800.0, "", "mock", contract.StatusOK, ""),
		},
	}
}

// Collect 采集 CPU 信息（mock 模式返回固定双路样例）。
// lscpu 失败时整个模块失败；dmidecode -t 4 失败时保留 lscpu 汇总信息并标记 partial + warning。
func (CPU) Collect(ctx context.Context, mode contract.Mode) (*contract.Module, error) {
	if mode == contract.ModeMock {
		return cpuMockModule(), nil
	}

	lscpuOut, err := run(ctx, "lscpu", "-J")
	if err != nil {
		return nil, err
	}
	processorOut, procErr := run(ctx, "dmidecode", "-t", "4")
	mod := parseCPUs(lscpuOut, processorOut)
	if procErr != nil {
		mod.Warnings = append(mod.Warnings, "dmidecode -t 4 失败: "+procErr.Error())
		if mod.Status == contract.ModuleOK {
			mod.Status = contract.ModulePartial
		}
	}
	return mod, nil
}
