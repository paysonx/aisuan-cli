package collector

import (
	"context"
	"strings"

	"aisuan/internal/contract"
)

type BMC struct{}

func (BMC) Name() string            { return "bmc" }
func (BMC) RequiredTools() []string { return []string{"ipmitool"} }

// parseBMC 解析 `ipmitool mc info`、`ipmitool sdr`、`ipmitool sel elist`、
// `ipmitool fru print` 输出。mc info 动态提取参数值；sdr/sel/fru 保留原始输出，
// 不对传感器分类，也不假设厂商固定值。
func parseBMC(mcInfo, sdr, sel, fru string) *contract.Module {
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

	rawMeasurement := func(text, emptyDetail string) contract.Measurement {
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			return contract.NewMeasurement(trimmed, "", "real", contract.StatusOK, "")
		}
		return contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, emptyDetail)
	}
	sensors := rawMeasurement(sdr, "SDR 无条目")
	selLog := rawMeasurement(sel, "SEL 无条目")
	fruData := rawMeasurement(fru, "FRU 无条目")

	if controller == "" && firmware == "" && sensors.Status != contract.StatusOK &&
		selLog.Status != contract.StatusOK && fruData.Status != contract.StatusOK {
		return &contract.Module{Status: contract.ModuleMissing, Data: map[string]any{
			"controller": contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未检测到 BMC"),
			"firmware":   contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未检测到 BMC"),
			"sensors":    sensors,
			"sel_log":    selLog,
			"fru":        fruData,
		}}
	}

	return &contract.Module{Status: contract.ModuleOK, Data: map[string]any{
		"controller": contract.NewMeasurement(controller, "", "real", contract.StatusOK, ""),
		"firmware":   contract.NewMeasurement(firmware, "", "real", contract.StatusOK, ""),
		"sensors":    sensors,
		"sel_log":    selLog,
		"fru":        fruData,
	}}
}

// bmcMissingTool 构造 ipmitool 缺失时的模块级 missing 结果。
func bmcMissingTool() *contract.Module {
	unknownLeaf := func() contract.Measurement {
		return contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "ipmitool 未安装")
	}
	return &contract.Module{
		Status:   contract.ModuleMissing,
		Warnings: []string{"ipmitool 未安装"},
		Data: map[string]any{
			"controller": unknownLeaf(),
			"firmware":   unknownLeaf(),
			"sensors":    unknownLeaf(),
			"sel_log":    unknownLeaf(),
			"fru":        unknownLeaf(),
		},
	}
}

// isBMCNoDeviceError 判断 ipmitool mc info 失败是否由"本机无 BMC 设备节点"引起。
// 典型输出："Could not open device at /dev/ipmi0 ...: No such file or directory"；
// 权限不足、IPMI 会话建立失败等真实故障不算无设备。
func isBMCNoDeviceError(err error) bool {
	if err == nil {
		return false
	}
	text := strings.ToLower(err.Error())
	for _, realFailure := range []string{"permission denied", "operation not permitted", "access denied"} {
		if strings.Contains(text, realFailure) {
			return false
		}
	}
	return strings.Contains(text, "could not open device")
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
		m := parseBMC("", "", "", "")
		// 仅"无设备节点"归为 missing（缺失）；权限、会话等其他真实失败归为 error。
		if !isBMCNoDeviceError(err) {
			m.Status = contract.ModuleError
		}
		m.Warnings = append([]string{"ipmitool mc info 失败: " + err.Error()}, m.Warnings...)
		return m, nil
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
	fru, err := run(ctx, "ipmitool", "fru", "print")
	if err != nil {
		warnings = append(warnings, "ipmitool fru print 失败: "+err.Error())
	}

	m := parseBMC(mcInfo, sdr, sel, fru)
	m.Warnings = append(m.Warnings, warnings...)
	return m, nil
}

// mockModule 返回固定的 BMC 样例。
func (BMC) mockModule() *contract.Module {
	sensors := "CPU1 Temp        | 04h | ok  |  3.1 | 42 degrees C\n" +
		"CPU2 Temp        | 05h | ok  |  3.2 | 38 degrees C\n" +
		"FAN1             | 41h | ok  | 29.1 | 7000 RPM\n" +
		"PS1 Input Power  | 2Ch | ok  | 10.1 | 120 Watts"
	selLog := "   1 | 12/16/2026 | 00:04:02 | Power Unit #0 | Power off/down | Asserted\n" +
		"   2 | 12/15/2026 | 19:05:47 | System Event | Undetermined | Asserted"
	fru := "FRU Device Description : Builtin FRU Device (ID 0)\n" +
		" Board Mfg             : Supermicro\n" +
		" Board Product         : X11DPH-T\n" +
		" Board Serial          : MOCK-BOARD-SERIAL\n" +
		" Product Manufacturer  : Supermicro\n" +
		" Product Name          : X11DPH-T\n" +
		" Product Serial        : MOCK-SYSTEM-SERIAL"
	return &contract.Module{
		Status: contract.ModuleOK,
		Data: map[string]any{
			"controller": contract.NewMeasurement("Supermicro X11DPH-T", "", "mock", contract.StatusOK, ""),
			"firmware":   contract.NewMeasurement("1.23", "", "mock", contract.StatusOK, ""),
			"sensors":    contract.NewMeasurement(sensors, "", "mock", contract.StatusOK, ""),
			"sel_log":    contract.NewMeasurement(selLog, "", "mock", contract.StatusOK, ""),
			"fru":        contract.NewMeasurement(fru, "", "mock", contract.StatusOK, ""),
		},
	}
}
