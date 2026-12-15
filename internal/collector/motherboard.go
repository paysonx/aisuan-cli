package collector

import (
	"context"

	"aisuan/internal/contract"
)

// Motherboard 采集器：解析 dmidecode -t baseboard 与 -t bios 输出。
type Motherboard struct{}

func (Motherboard) Name() string            { return "motherboard" }
func (Motherboard) RequiredTools() []string { return []string{"dmidecode"} }

// parseMotherboard 解析主板与 BIOS 信息，生成 motherboard 模块。
func parseMotherboard(baseboard, bios string) *contract.Module {
	serial := fieldValue(baseboard, "Serial Number")
	vendor := fieldValue(baseboard, "Manufacturer")
	biosVersion := fieldValue(bios, "Version")

	if serial == "" && vendor == "" && biosVersion == "" {
		return &contract.Module{Status: contract.ModuleMissing, Data: map[string]any{}}
	}

	return &contract.Module{
		Status: contract.ModuleOK,
		Data: map[string]any{
			"serial":       strMeasurement(serial),
			"vendor":       strMeasurement(vendor),
			"bios_version": strMeasurement(biosVersion),
		},
	}
}

// Collect 采集主板信息（mock 模式返回固定样例）。
func (Motherboard) Collect(ctx context.Context, mode contract.Mode) (*contract.Module, error) {
	if mode == contract.ModeMock {
		return &contract.Module{
			Status: contract.ModuleOK,
			Data: map[string]any{
				"serial":       contract.NewMeasurement("MOCK-SERIAL", "", "mock", contract.StatusOK, ""),
				"vendor":       contract.NewMeasurement("Mock Vendor", "", "mock", contract.StatusOK, ""),
				"bios_version": contract.NewMeasurement("1.0", "", "mock", contract.StatusOK, ""),
			},
		}, nil
	}

	baseboard, err := run(ctx, "dmidecode", "-t", "baseboard")
	if err != nil {
		return nil, err
	}
	bios, err := run(ctx, "dmidecode", "-t", "bios")
	if err != nil {
		return nil, err
	}
	return parseMotherboard(baseboard, bios), nil
}
