package collector

import (
	"context"

	"aisuan/internal/contract"
)

// OEM 采集器：解析 dmidecode -t system / -t bios / -t baseboard 输出。
type OEM struct{}

func (OEM) Name() string            { return "oem" }
func (OEM) RequiredTools() []string { return []string{"dmidecode"} }

// parseOEM 按命令顺序解析系统、BIOS 与主板信息，生成 oem 模块。
func parseOEM(system, bios, baseboard string) *contract.Module {
	serverName := fieldValue(system, "Product Name")
	serial := fieldValue(system, "Serial Number")
	serverVersion := fieldValue(system, "Version")
	serverVendor := fieldValue(system, "Manufacturer")
	biosVersion := fieldValue(bios, "Version")
	biosVendor := fieldValue(bios, "Vendor")
	biosReleaseDate := fieldValue(bios, "Release Date")
	boardModel := fieldValue(baseboard, "Product Name")
	boardVersion := fieldValue(baseboard, "Version")
	boardSerial := fieldValue(baseboard, "Serial Number")

	if serverName == "" && serial == "" && serverVersion == "" && serverVendor == "" &&
		biosVersion == "" && biosVendor == "" && biosReleaseDate == "" &&
		boardModel == "" && boardVersion == "" && boardSerial == "" {
		return &contract.Module{Status: contract.ModuleMissing, Data: map[string]any{}}
	}

	return &contract.Module{
		Status: contract.ModuleOK,
		Data: map[string]any{
			"server_name":       strMeasurement(serverName),
			"serial":            strMeasurement(serial),
			"server_version":    strMeasurement(serverVersion),
			"server_vendor":     strMeasurement(serverVendor),
			"bios_version":      strMeasurement(biosVersion),
			"bios_vendor":       strMeasurement(biosVendor),
			"bios_release_date": strMeasurement(biosReleaseDate),
			"board_model":       strMeasurement(boardModel),
			"board_version":     strMeasurement(boardVersion),
			"board_serial":      strMeasurement(boardSerial),
		},
	}
}

// Collect 采集服务器 OEM 信息（mock 模式返回固定样例）。
func (OEM) Collect(ctx context.Context, mode contract.Mode) (*contract.Module, error) {
	if mode == contract.ModeMock {
		return &contract.Module{
			Status: contract.ModuleOK,
			Data: map[string]any{
				"server_name":       contract.NewMeasurement("MOCK-SERVER", "", "mock", contract.StatusOK, ""),
				"serial":            contract.NewMeasurement("MOCK-SERIAL", "", "mock", contract.StatusOK, ""),
				"server_version":    contract.NewMeasurement("1.0", "", "mock", contract.StatusOK, ""),
				"server_vendor":     contract.NewMeasurement("Mock Vendor", "", "mock", contract.StatusOK, ""),
				"bios_version":      contract.NewMeasurement("1.0", "", "mock", contract.StatusOK, ""),
				"bios_vendor":       contract.NewMeasurement("Mock BIOS Vendor", "", "mock", contract.StatusOK, ""),
				"bios_release_date": contract.NewMeasurement("2026-01-01", "", "mock", contract.StatusOK, ""),
				"board_model":       contract.NewMeasurement("MOCK-BOARD", "", "mock", contract.StatusOK, ""),
				"board_version":     contract.NewMeasurement("1.0", "", "mock", contract.StatusOK, ""),
				"board_serial":      contract.NewMeasurement("MOCK-BOARD-SERIAL", "", "mock", contract.StatusOK, ""),
			},
		}, nil
	}

	system, err := run(ctx, "dmidecode", "-t", "system")
	if err != nil {
		return nil, err
	}
	bios, err := run(ctx, "dmidecode", "-t", "bios")
	if err != nil {
		return nil, err
	}
	baseboard, err := run(ctx, "dmidecode", "-t", "baseboard")
	if err != nil {
		return nil, err
	}
	return parseOEM(system, bios, baseboard), nil
}
