package collector

import (
	"context"
	"encoding/json"
	"strconv"

	"aisuan/internal/contract"
)

type CPU struct{}

func (CPU) Name() string            { return "cpu" }
func (CPU) RequiredTools() []string { return []string{"lscpu"} }

type lscpuEntry struct {
	Field string `json:"field"`
	Data  string `json:"data"`
}

type lscpuDoc struct {
	Lscpu []lscpuEntry `json:"lscpu"`
}

// parseLscpu 将 `lscpu -J` 的输出解析为 CPU 模块。
func parseLscpu(out string) *contract.Module {
	var doc lscpuDoc
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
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

	return &contract.Module{
		Status: contract.ModuleOK,
		Data: map[string]any{
			"model":         strMeasurement(entries["Model name:"]),
			"sockets":       intMeasurement(entries["Socket(s):"]),
			"cores":         intMeasurement(entries["Core(s) per socket:"]),
			"threads":       intMeasurement(entries["Thread(s) per core:"]),
			"max_clock_mhz": floatMeasurement(entries["CPU max MHz:"]),
			"min_clock_mhz": floatMeasurement(entries["CPU min MHz:"]),
		},
	}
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

// Collect 采集 CPU 信息（mock 模式返回固定样例）。
func (CPU) Collect(ctx context.Context, mode contract.Mode) (*contract.Module, error) {
	if mode == contract.ModeMock {
		return &contract.Module{
			Status: contract.ModuleOK,
			Data: map[string]any{
				"model":         contract.NewMeasurement("Mock CPU Model", "", "mock", contract.StatusOK, ""),
				"sockets":       contract.NewMeasurement(1, "", "mock", contract.StatusOK, ""),
				"cores":         contract.NewMeasurement(8, "", "mock", contract.StatusOK, ""),
				"threads":       contract.NewMeasurement(2, "", "mock", contract.StatusOK, ""),
				"max_clock_mhz": contract.NewMeasurement(4200.0, "", "mock", contract.StatusOK, ""),
				"min_clock_mhz": contract.NewMeasurement(800.0, "", "mock", contract.StatusOK, ""),
			},
		}, nil
	}

	out, err := run(ctx, "lscpu", "-J")
	if err != nil {
		return nil, err
	}
	return parseLscpu(out), nil
}
