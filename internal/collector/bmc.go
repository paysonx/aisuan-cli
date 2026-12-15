package collector

import (
	"context"
	"strings"

	"aisuan/internal/contract"
)

type BMC struct{}

func (BMC) Name() string            { return "bmc" }
func (BMC) RequiredTools() []string { return []string{"ipmitool"} }

// parseBMC 解析 `ipmitool mc info`、`ipmitool sdr`、`ipmitool sel elist` 输出。
func parseBMC(mcInfo, sdr, sel string) *contract.Module {
	manufacturer := fieldValue(mcInfo, "Manufacturer Name")
	product := fieldValue(mcInfo, "Product Name")
	var parts []string
	if manufacturer != "" {
		parts = append(parts, manufacturer)
	}
	if product != "" {
		parts = append(parts, product)
	}
	controller := strings.Join(parts, " ")

	firmware := fieldValue(mcInfo, "Firmware Revision")
	sensors := parseSensors(sdr)

	if controller == "" && firmware == "" && len(sensors["temperature"]) == 0 &&
		len(sensors["power"]) == 0 && len(sensors["fan"]) == 0 {
		return &contract.Module{Status: contract.ModuleMissing, Data: map[string]any{
			"controller": contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未检测到 BMC"),
			"firmware":   contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未检测到 BMC"),
			"sensors":    sensors,
			"sel_log":    contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未检测到 BMC"),
		}}
	}

	selLog := contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "SEL 无条目")
	if trimmed := strings.TrimSpace(sel); trimmed != "" {
		selLog = contract.NewMeasurement(trimmed, "", "real", contract.StatusOK, "")
	}

	return &contract.Module{Status: contract.ModuleOK, Data: map[string]any{
		"controller": contract.NewMeasurement(controller, "", "real", contract.StatusOK, ""),
		"firmware":   contract.NewMeasurement(firmware, "", "real", contract.StatusOK, ""),
		"sensors":    sensors,
		"sel_log":    selLog,
	}}
}

// parseSensors 把 `ipmitool sdr` 的行分类为 temperature/power/fan 三类传感器。
func parseSensors(sdr string) map[string][]contract.Record {
	out := map[string][]contract.Record{
		"temperature": {},
		"power":       {},
		"fan":         {},
	}
	for _, line := range strings.Split(sdr, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Split(line, "|")
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimSpace(fields[0])
		reading := strings.TrimSpace(fields[len(fields)-1])
		cat := sensorCategory(name, reading)
		if cat == "" {
			continue
		}
		out[cat] = append(out[cat], contract.Record{
			"name":    contract.NewMeasurement(name, "", "real", contract.StatusOK, ""),
			"reading": contract.NewMeasurement(reading, "", "real", contract.StatusOK, ""),
		})
	}
	return out
}

// sensorCategory 依据传感器名与读数把 sdr 条目归类。
func sensorCategory(name, reading string) string {
	n := strings.ToLower(name)
	r := strings.ToLower(reading)
	switch {
	case strings.Contains(r, "degrees c") || strings.Contains(n, "temp"):
		return "temperature"
	case strings.Contains(r, "rpm") || strings.Contains(n, "fan"):
		return "fan"
	case strings.Contains(r, "watt") || strings.Contains(n, "power"):
		return "power"
	}
	return ""
}

// bmcMissingTool 构造 ipmitool 缺失时的模块级 error 结果。
func bmcMissingTool() *contract.Module {
	errLeaf := func() contract.Measurement {
		return contract.NewMeasurement(nil, "", "real", contract.StatusError, "ipmitool 未安装")
	}
	return &contract.Module{
		Status: contract.ModuleError,
		Data: map[string]any{
			"controller": errLeaf(),
			"firmware":   errLeaf(),
			"sensors":    map[string][]contract.Record{"temperature": {}, "power": {}, "fan": {}},
			"sel_log":    errLeaf(),
		},
	}
}

// Collect 采集 BMC 信息（mock 模式返回固定样例）。
func (BMC) Collect(ctx context.Context, mode contract.Mode) (*contract.Module, error) {
	if mode == contract.ModeMock {
		return (BMC{}).mockModule(), nil
	}

	mcInfo, err := run(ctx, "ipmitool", "mc", "info")
	if err != nil {
		if isCommandNotFound(err) {
			return bmcMissingTool(), nil
		}
		return nil, err
	}

	var warnings []string
	sdr, err := run(ctx, "ipmitool", "sdr")
	if err != nil {
		warnings = append(warnings, "ipmitool sdr 失败: "+err.Error())
	}
	sel, err := run(ctx, "ipmitool", "sel", "elist")
	if err != nil {
		warnings = append(warnings, "ipmitool sel elist 失败: "+err.Error())
	}

	m := parseBMC(mcInfo, sdr, sel)
	m.Warnings = append(m.Warnings, warnings...)
	return m, nil
}

// mockModule 返回固定的 BMC 样例。
func (BMC) mockModule() *contract.Module {
	sensors := map[string][]contract.Record{
		"temperature": {{"name": contract.NewMeasurement("CPU1 Temp", "", "mock", contract.StatusOK, ""), "reading": contract.NewMeasurement("42 degrees C", "", "mock", contract.StatusOK, "")}},
		"fan":         {{"name": contract.NewMeasurement("FAN1", "", "mock", contract.StatusOK, ""), "reading": contract.NewMeasurement("7000 RPM", "", "mock", contract.StatusOK, "")}},
		"power":       {{"name": contract.NewMeasurement("PS1 Input Power", "", "mock", contract.StatusOK, ""), "reading": contract.NewMeasurement("120 Watts", "", "mock", contract.StatusOK, "")}},
	}
	return &contract.Module{
		Status: contract.ModuleOK,
		Data: map[string]any{
			"controller": contract.NewMeasurement("Supermicro X11DPH-T", "", "mock", contract.StatusOK, ""),
			"firmware":   contract.NewMeasurement("1.23", "", "mock", contract.StatusOK, ""),
			"sensors":    sensors,
			"sel_log":    contract.NewMeasurement("2 entries", "", "mock", contract.StatusOK, ""),
		},
	}
}
