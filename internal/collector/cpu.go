package collector

import (
	"context"
	"encoding/json"
	"fmt"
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
	designation string
	populated   bool
}

// parseLscpu 将 `lscpu -J` 的输出解析为 CPU 模块（无 DMI 插槽信息时按 lscpu 插槽数展开）。
func parseLscpu(out string) *contract.Module {
	return parseCPUs(out, "")
}

// parseCPUs 合并 lscpu 的 CPU 规格与 dmidecode -t 4 的插槽列表，每个插槽一行。
// 双路服务器即使只安装一颗 CPU，也会输出两行（空插槽为占位行）。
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
	socketsM := intMeasurement(entries["Socket(s):"])
	installed := 0
	if socketsM.Status == contract.StatusOK {
		installed, _ = socketsM.Value.(int)
	}

	sockets := parseProcessorSockets(processorOut)
	// dmidecode 可能未报告未插 CPU 的插槽，此时至少按 lscpu 的已安装插槽数补齐。
	for i := len(sockets); i < installed; i++ {
		sockets = append(sockets, processorSocket{designation: fmt.Sprintf("CPU%d", i), populated: true})
	}
	if len(sockets) == 0 {
		sockets = append(sockets, processorSocket{designation: "CPU0", populated: base["model"].Status == contract.StatusOK})
	}

	cpus := make([]contract.Record, 0, len(sockets))
	populatedCount := 0
	for i, s := range sockets {
		name := strings.TrimSpace(s.designation)
		if name == "" {
			name = fmt.Sprintf("CPU%d", i)
		}
		if s.populated {
			populatedCount++
			cpus = append(cpus, contract.Record{
				"socket":        contract.NewMeasurement(name, "", "real", contract.StatusOK, ""),
				"model":         base["model"],
				"cores":         base["cores"],
				"threads":       base["threads"],
				"max_clock_mhz": base["max_clock_mhz"],
				"min_clock_mhz": base["min_clock_mhz"],
			})
			continue
		}
		empty := func() contract.Measurement {
			return contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未安装")
		}
		cpus = append(cpus, contract.Record{
			"socket":        contract.NewMeasurement(name, "", "real", contract.StatusOK, ""),
			"model":         empty(),
			"cores":         empty(),
			"threads":       empty(),
			"max_clock_mhz": empty(),
			"min_clock_mhz": empty(),
		})
	}

	totalSockets := contract.NewMeasurement(len(cpus), "", "real", contract.StatusOK, "")
	status := contract.ModuleOK
	if populatedCount == 0 {
		status = contract.ModuleMissing
	}
	return &contract.Module{
		Status: status,
		Data: map[string]any{
			"cpus":          cpus,
			"model":         base["model"],
			"sockets":       totalSockets,
			"cores":         base["cores"],
			"threads":       base["threads"],
			"max_clock_mhz": base["max_clock_mhz"],
			"min_clock_mhz": base["min_clock_mhz"],
		},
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
			designation: strings.TrimSpace(cur["Socket Designation"]),
			populated:   strings.HasPrefix(strings.ToLower(status), "populated"),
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

// strMeasurement 把 lscpu 的字符串字段封装为 Measurement。
func strMeasurement(v string) contract.Measurement {
	if v == "" {
		return contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "字段缺失")
	}
	return contract.NewMeasurement(v, "", "real", contract.StatusOK, "")
}

// intMeasurement 把 lscpu 的整数字段封装为 Measurement。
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

// floatMeasurement 把 lscpu 的浮点字段封装为 Measurement。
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
			"socket":        contract.NewMeasurement(socket, "", "mock", contract.StatusOK, ""),
			"model":         contract.NewMeasurement("Mock CPU Model", "", "mock", contract.StatusOK, ""),
			"cores":         contract.NewMeasurement(8, "", "mock", contract.StatusOK, ""),
			"threads":       contract.NewMeasurement(2, "", "mock", contract.StatusOK, ""),
			"max_clock_mhz": contract.NewMeasurement(4200.0, "", "mock", contract.StatusOK, ""),
			"min_clock_mhz": contract.NewMeasurement(800.0, "", "mock", contract.StatusOK, ""),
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
			"max_clock_mhz": contract.NewMeasurement(4200.0, "", "mock", contract.StatusOK, ""),
			"min_clock_mhz": contract.NewMeasurement(800.0, "", "mock", contract.StatusOK, ""),
		},
	}
}

// Collect 采集 CPU 信息（mock 模式返回固定双路样例）。
func (CPU) Collect(ctx context.Context, mode contract.Mode) (*contract.Module, error) {
	if mode == contract.ModeMock {
		return cpuMockModule(), nil
	}

	lscpuOut, err := run(ctx, "lscpu", "-J")
	if err != nil {
		return nil, err
	}
	processorOut, err := run(ctx, "dmidecode", "-t", "4")
	if err != nil {
		return nil, err
	}
	return parseCPUs(lscpuOut, processorOut), nil
}
