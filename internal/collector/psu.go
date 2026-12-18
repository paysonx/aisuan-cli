package collector

import (
	"context"
	"strings"

	"aisuan/internal/contract"
)

// PSU 采集器：解析 `dmidecode -t 39`（SMBIOS System Power Supply）输出。
type PSU struct{}

func (PSU) Name() string            { return "psu" }
func (PSU) RequiredTools() []string { return []string{"dmidecode"} }

// parsePSUs 解析 `dmidecode -t 39` 的多个 System Power Supply 块。
func parsePSUs(out string) *contract.Module {
	lines := strings.Split(out, "\n")
	var psus []contract.Record
	var cur map[string]string

	flush := func() {
		if cur == nil {
			return
		}
		psus = append(psus, buildPSU(cur))
		cur = nil
	}

	for _, raw := range lines {
		line := strings.TrimRight(raw, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "System Power Supply" {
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

	if len(psus) == 0 {
		return &contract.Module{
			Status: contract.ModuleMissing,
			Data: map[string]any{
				"psus": []contract.Record{},
			},
		}
	}
	return &contract.Module{
		Status: contract.ModuleOK,
		Data: map[string]any{
			"psus": psus,
		},
	}
}

// buildPSU 把单个 System Power Supply 块的字段组装成 Record。
func buildPSU(cur map[string]string) contract.Record {
	field := func(key string) contract.Measurement {
		v := strings.TrimSpace(cur[key])
		if v == "" {
			return contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "字段缺失")
		}
		return contract.NewMeasurement(v, "", "real", contract.StatusOK, "")
	}
	return contract.Record{
		"location":           field("Location"),
		"name":               field("Name"),
		"manufacturer":       field("Manufacturer"),
		"serial_number":      field("Serial Number"),
		"revision":           field("Revision"),
		"type":               field("Type"),
		"max_power_capacity": field("Max Power Capacity"),
		"status":             field("Status"),
		"plugged":            field("Plugged"),
		"hot_replaceable":    field("Hot Replaceable"),
	}
}

// psuMockModule 返回固定的 PSU 样例。
func psuMockModule() *contract.Module {
	psu := func(location, serial string) contract.Record {
		return contract.Record{
			"location":           contract.NewMeasurement(location, "", "mock", contract.StatusOK, ""),
			"name":               contract.NewMeasurement("CRPS2700D2", "", "mock", contract.StatusOK, ""),
			"manufacturer":       contract.NewMeasurement("Great Wall", "", "mock", contract.StatusOK, ""),
			"serial_number":      contract.NewMeasurement(serial, "", "mock", contract.StatusOK, ""),
			"revision":           contract.NewMeasurement("1", "", "mock", contract.StatusOK, ""),
			"type":               contract.NewMeasurement("Switching", "", "mock", contract.StatusOK, ""),
			"max_power_capacity": contract.NewMeasurement("2700 W", "", "mock", contract.StatusOK, ""),
			"status":             contract.NewMeasurement("Present, OK", "", "mock", contract.StatusOK, ""),
			"plugged":            contract.NewMeasurement("Yes", "", "mock", contract.StatusOK, ""),
			"hot_replaceable":    contract.NewMeasurement("Yes", "", "mock", contract.StatusOK, ""),
		}
	}
	return &contract.Module{
		Status: contract.ModuleOK,
		Data: map[string]any{
			"psus": []contract.Record{
				psu("PSU1", "Q0Q84073518"),
				psu("PSU2", "Q0Q84073524"),
				psu("PSU3", "Q0Q84073523"),
				psu("PSU4", "Q0Q84073521"),
			},
		},
	}
}

// Collect 采集电源信息（mock 模式返回固定样例）。
func (PSU) Collect(ctx context.Context, mode contract.Mode) (*contract.Module, error) {
	if mode == contract.ModeMock {
		return psuMockModule(), nil
	}
	out, err := run(ctx, "dmidecode", "-t", "39")
	if err != nil {
		return nil, err
	}
	return parsePSUs(out), nil
}
