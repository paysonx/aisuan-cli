package collector

import (
	"context"
	"strconv"
	"strings"

	"aisuan/internal/contract"
)

type Memory struct{}

func (Memory) Name() string            { return "memory" }
func (Memory) RequiredTools() []string { return []string{"dmidecode"} }

// parseDmidecodeMemory 解析 `dmidecode -t memory` 输出为内存模块。
func parseDmidecodeMemory(out string) *contract.Module {
	lines := strings.Split(out, "\n")
	var dimms []contract.Record
	var cur map[string]string
	installedCount := 0

	flush := func() {
		if cur == nil {
			return
		}
		if installed(cur["Size"]) {
			installedCount++
			dimms = append(dimms, buildDimm(cur))
		} else {
			dimms = append(dimms, buildEmptyDimm(cur))
		}
		cur = nil
	}

	for _, raw := range lines {
		line := strings.TrimRight(raw, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "Memory Device" {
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

	if installedCount == 0 {
		if dimms == nil {
			dimms = []contract.Record{}
		}
		return &contract.Module{
			Status: contract.ModuleMissing,
			Data: map[string]any{
				"dimms":          dimms,
				"total_modules":  contract.NewMeasurement(0, "", "real", contract.StatusOK, ""),
				"total_capacity": contract.NewMeasurement(0.0, "GB", "real", contract.StatusOK, ""),
			},
		}
	}

	var totalCap float64
	for _, d := range dimms {
		if v, ok := d["capacity"].Value.(float64); ok {
			totalCap += v
		}
	}

	return &contract.Module{
		Status: contract.ModuleOK,
		Data: map[string]any{
			"dimms":          dimms,
			"total_modules":  contract.NewMeasurement(installedCount, "", "real", contract.StatusOK, ""),
			"total_capacity": contract.NewMeasurement(totalCap, "GB", "real", contract.StatusOK, ""),
		},
	}
}

// installed 判断一个内存槽位是否安装了 DIMM。
func installed(size string) bool {
	s := strings.TrimSpace(size)
	return s != "" && s != "No Module Installed" && s != "None"
}

// buildDimm 把一个槽位的原始字段组装成 Record。
func buildDimm(cur map[string]string) contract.Record {
	gb, _ := parseSizeGB(cur["Size"])
	return contract.Record{
		"slot":             contract.NewMeasurement(cur["Locator"], "", "real", contract.StatusOK, ""),
		"type":             contract.NewMeasurement(cur["Type"], "", "real", contract.StatusOK, ""),
		"capacity":         contract.NewMeasurement(gb, "GB", "real", contract.StatusOK, ""),
		"configured_speed": contract.NewMeasurement(cur["Configured Memory Speed"], "", "real", contract.StatusOK, ""),
		"speed":            contract.NewMeasurement(cur["Speed"], "", "real", contract.StatusOK, ""),
		"part_number":      contract.NewMeasurement(cur["Part Number"], "", "real", contract.StatusOK, ""),
		"serial":           contract.NewMeasurement(cur["Serial Number"], "", "real", contract.StatusOK, ""),
		"vendor":           contract.NewMeasurement(cur["Manufacturer"], "", "real", contract.StatusOK, ""),
	}
}

// buildEmptyDimm 为未安装内存的槽位生成占位记录（保留槽位名，其余字段为 unknown）。
func buildEmptyDimm(cur map[string]string) contract.Record {
	empty := func() contract.Measurement {
		return contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未安装")
	}
	return contract.Record{
		"slot":             contract.NewMeasurement(cur["Locator"], "", "real", contract.StatusOK, ""),
		"type":             empty(),
		"capacity":         empty(),
		"configured_speed": empty(),
		"speed":            empty(),
		"part_number":      empty(),
		"serial":           empty(),
		"vendor":           empty(),
	}
}

// parseSizeGB 把 dmidecode 的 Size（如 "48 GB"）解析为 GB 数值。
func parseSizeGB(s string) (float64, bool) {
	fields := strings.Fields(s)
	if len(fields) < 2 {
		return 0, false
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0, false
	}
	switch fields[1] {
	case "GB":
		return v, true
	case "MB":
		return v / 1024, true
	default:
		return 0, false
	}
}

// Collect 采集内存信息（mock 模式返回固定样例）。
func (Memory) Collect(ctx context.Context, mode contract.Mode) (*contract.Module, error) {
	if mode == contract.ModeMock {
		return &contract.Module{
			Status: contract.ModuleOK,
			Data: map[string]any{
				"dimms": []contract.Record{
					{
						"slot":             contract.NewMeasurement("DIMMA2", "", "mock", contract.StatusOK, ""),
						"type":             contract.NewMeasurement("DDR5", "", "mock", contract.StatusOK, ""),
						"capacity":         contract.NewMeasurement(48.0, "GB", "mock", contract.StatusOK, ""),
						"configured_speed": contract.NewMeasurement("5600 MT/s", "", "mock", contract.StatusOK, ""),
						"speed":            contract.NewMeasurement("5600 MT/s", "", "mock", contract.StatusOK, ""),
						"part_number":      contract.NewMeasurement("VAM5UH64C32DG-CVARWM", "", "mock", contract.StatusOK, ""),
						"serial":           contract.NewMeasurement("00000112", "", "mock", contract.StatusOK, ""),
						"vendor":           contract.NewMeasurement("Unknown", "", "mock", contract.StatusOK, ""),
					},
					{
						"slot":             contract.NewMeasurement("DIMMB1", "", "mock", contract.StatusOK, ""),
						"type":             contract.NewMeasurement(nil, "", "mock", contract.StatusUnknown, "未安装"),
						"capacity":         contract.NewMeasurement(nil, "", "mock", contract.StatusUnknown, "未安装"),
						"configured_speed": contract.NewMeasurement(nil, "", "mock", contract.StatusUnknown, "未安装"),
						"speed":            contract.NewMeasurement(nil, "", "mock", contract.StatusUnknown, "未安装"),
						"part_number":      contract.NewMeasurement(nil, "", "mock", contract.StatusUnknown, "未安装"),
						"serial":           contract.NewMeasurement(nil, "", "mock", contract.StatusUnknown, "未安装"),
						"vendor":           contract.NewMeasurement(nil, "", "mock", contract.StatusUnknown, "未安装"),
					},
				},
				"total_modules":  contract.NewMeasurement(1, "", "mock", contract.StatusOK, ""),
				"total_capacity": contract.NewMeasurement(48.0, "GB", "mock", contract.StatusOK, ""),
			},
		}, nil
	}

	out, err := run(ctx, "dmidecode", "-t", "memory")
	if err != nil {
		return nil, err
	}
	return parseDmidecodeMemory(out), nil
}
