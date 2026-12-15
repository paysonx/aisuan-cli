package collector

import (
	"context"
	"encoding/csv"
	"strings"

	"aisuan/internal/contract"
)

// GPU 采集器。ecc 字段由 CLI 通过 SetECC 打开，用于在 --ecc 时额外采集 ECC 错误计数。
type GPU struct{ ecc bool }

func (g *GPU) SetECC(v bool) { g.ecc = v }

func (GPU) Name() string            { return "gpu" }
func (GPU) RequiredTools() []string { return []string{"nvidia-smi"} }

// parseGPU 解析 `nvidia-smi --query-gpu=... --format=csv,noheader` 输出。
// 字段顺序：name, memory.total, power.draw, temperature.gpu, ecc.mode.current。
func parseGPU(csvOut string) *contract.Module {
	trimmed := strings.TrimSpace(csvOut)
	if trimmed == "" || strings.Contains(trimmed, "No devices were found") {
		return &contract.Module{Status: contract.ModuleMissing, Data: map[string]any{"gpus": []contract.Record{}}}
	}

	r := csv.NewReader(strings.NewReader(csvOut))
	r.TrimLeadingSpace = true
	rows, err := r.ReadAll()
	if err != nil {
		return &contract.Module{
			Status:   contract.ModuleError,
			Data:     map[string]any{"gpus": []contract.Record{}},
			Warnings: []string{"nvidia-smi csv 解析失败: " + err.Error()},
		}
	}

	gpus := make([]contract.Record, 0, len(rows))
	for _, row := range rows {
		if len(row) < 5 {
			continue
		}
		gpus = append(gpus, contract.Record{
			"model":           contract.NewMeasurement(row[0], "", "real", contract.StatusOK, ""),
			"memory":          contract.NewMeasurement(row[1], "", "real", contract.StatusOK, ""),
			"power":           contract.NewMeasurement(row[2], "", "real", contract.StatusOK, ""),
			"temperature":     contract.NewMeasurement(row[3], "", "real", contract.StatusOK, ""),
			"ecc_status":      contract.NewMeasurement(normalizeECC(row[4]), "", "real", contract.StatusOK, ""),
			"pcie_info":       contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未采集 nvidia-smi -q"),
			"nvlink_topology": contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未采集 nvidia-smi topo -m"),
		})
	}
	if len(gpus) == 0 {
		return &contract.Module{Status: contract.ModuleMissing, Data: map[string]any{"gpus": []contract.Record{}}}
	}
	return &contract.Module{Status: contract.ModuleOK, Data: map[string]any{"gpus": gpus}}
}

// normalizeECC 去掉 nvidia-smi 对 "[N/A]" 这类值加上的方括号。
func normalizeECC(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	return s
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

	out, err := run(ctx, "nvidia-smi",
		"--query-gpu=name,memory.total,power.draw,temperature.gpu,ecc.mode.current",
		"--format=csv,noheader")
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

	// 用 -q 补充 pcie_info 与（可选）ecc 错误计数。单 GPU 场景下取第一块卡的 PCIe 信息。
	if qOut, qErr := run(ctx, "nvidia-smi", "-q"); qErr == nil {
		gen := nestedValue(qOut, "PCIe Generation", "Current")
		width := nestedValue(qOut, "Link Width", "Current")
		for _, d := range gpus {
			if gen != "" && width != "" {
				d["pcie_info"] = contract.NewMeasurement("Gen "+gen+", Width "+width, "", "real", contract.StatusOK, "")
			}
			if g.ecc {
				correctable, uncorrectable := parseECCDetail(qOut)
				d["ecc_correctable"] = correctable
				d["ecc_uncorrectable"] = uncorrectable
			}
		}
	} else {
		m.Warnings = append(m.Warnings, "nvidia-smi -q 失败: "+qErr.Error())
	}

	if topoOut, tErr := run(ctx, "nvidia-smi", "topo", "-m"); tErr == nil {
		for _, d := range gpus {
			d["nvlink_topology"] = contract.NewMeasurement(strings.TrimSpace(topoOut), "", "real", contract.StatusOK, "")
		}
	} else {
		m.Warnings = append(m.Warnings, "nvidia-smi topo -m 失败: "+tErr.Error())
	}

	return m, nil
}

// mockModule 返回固定的 GPU 样例。
func (g GPU) mockModule() *contract.Module {
	rec := contract.Record{
		"model":           contract.NewMeasurement("Mock GPU Model", "", "mock", contract.StatusOK, ""),
		"memory":          contract.NewMeasurement("16311 MiB", "", "mock", contract.StatusOK, ""),
		"power":           contract.NewMeasurement("21.81 W", "", "mock", contract.StatusOK, ""),
		"temperature":     contract.NewMeasurement("30.78", "", "mock", contract.StatusOK, ""),
		"ecc_status":      contract.NewMeasurement("Enabled", "", "mock", contract.StatusOK, ""),
		"pcie_info":       contract.NewMeasurement("Gen 4, Width 16x", "", "mock", contract.StatusOK, ""),
		"nvlink_topology": contract.NewMeasurement("GPU0 X", "", "mock", contract.StatusOK, ""),
	}
	if g.ecc {
		rec["ecc_correctable"] = contract.NewMeasurement(0, "", "mock", contract.StatusOK, "")
		rec["ecc_uncorrectable"] = contract.NewMeasurement(0, "", "mock", contract.StatusOK, "")
	}
	return &contract.Module{Status: contract.ModuleOK, Data: map[string]any{"gpus": []contract.Record{rec}}}
}
