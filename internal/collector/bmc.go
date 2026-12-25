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

// bmcLimitedModule 构造“BMC 未识别（检测受限）”结果：IPMI 设备节点无法打开等
// 场景下无法判断 BMC 是否存在，既不是正常，也不是缺失或失败。
func bmcLimitedModule(warnings ...string) *contract.Module {
	unknownLeaf := func() contract.Measurement {
		return contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "BMC 未识别（检测受限）")
	}
	return &contract.Module{
		Status:   contract.ModuleLimited,
		Warnings: warnings,
		Data: map[string]any{
			"controller": unknownLeaf(),
			"firmware":   unknownLeaf(),
			"sensors":    unknownLeaf(),
			"sel_log":    unknownLeaf(),
			"fru":        unknownLeaf(),
		},
	}
}

// bmcMissingToolModule 构造 ipmitool 未安装时的模块级缺失结果，文案明确“缺少
// ipmitool”，避免被误读为服务器本身没有 BMC。
func bmcMissingToolModule() *contract.Module {
	const detail = "缺少 ipmitool，无法采集 BMC 信息"
	unknownLeaf := func() contract.Measurement {
		return contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, detail)
	}
	return &contract.Module{
		Status:   contract.ModuleMissing,
		Warnings: []string{"缺少 ipmitool：未安装 ipmitool，无法采集 BMC 信息"},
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
// 权限不足、IPMI 会话建立失败等真实故障不算无设备。此类“无法打开设备”说明
// 当前环境不具备可用的 IPMI 设备节点，归为“BMC 未识别（检测受限）”，不归为缺失。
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
			return bmcMissingToolModule(), nil
		}
		if isBMCNoDeviceError(err) {
			return bmcLimitedModule("BMC 未识别（检测受限）：ipmitool mc info 失败: " + err.Error()), nil
		}
		m := parseBMC("", "", "", "")
		// 权限不足、IPMI 会话失败等真实故障归为 error。
		m.Status = contract.ModuleError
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
