package collector

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"aisuan/internal/checktools"
	"aisuan/internal/contract"
)

// CollectReport 组装一次采集的完整报告。
// names 为空表示采集全部模块。
// 单个采集器失败不中断整体：该模块记为 ModuleError（叶子无 detail），全局失败（如未知模块）才返回 error。
func CollectReport(ctx context.Context, mode contract.Mode, names []string) (*contract.Report, error) {
	var cs []Collector
	if len(names) == 0 {
		cs = All()
	} else {
		for _, n := range names {
			c, ok := ByName(n)
			if !ok {
				return nil, fmt.Errorf("未知模块: %s", n)
			}
			cs = append(cs, c)
		}
	}
	return collectReportWith(ctx, mode, cs)
}

// CollectPostStressReport 采集压测后复查所需的轻量报告：
// 只包含 GPU 基本信息与 ECC，不执行拓扑/NVLink/P2P 类补充查询。
func CollectPostStressReport(ctx context.Context, mode contract.Mode) (*contract.Report, error) {
	return collectReportWith(ctx, mode, []Collector{&GPU{PostStress: true}})
}

func collectReportWith(ctx context.Context, mode contract.Mode, cs []Collector) (*contract.Report, error) {
	modules := make(map[string]*contract.Module, len(cs))
	for _, c := range cs {
		m, err := c.Collect(withModule(ctx, c.Name()), mode)
		if err != nil {
			modules[c.Name()] = &contract.Module{
				Status:   contract.ModuleError,
				Data:     map[string]any{},
				Warnings: []string{err.Error()},
			}
			continue
		}
		modules[c.Name()] = m
	}

	return &contract.Report{
		SchemaVersion: "1.0",
		Mode:          mode,
		Device:        collectDevice(),
		Toolchain:     checktools.Detect(RequiredTools(), nil),
		Modules:       modules,
	}, nil
}

// collectDevice 组装设备标识信息，system-uuid 读取失败时回退 hostname。
func collectDevice() contract.DeviceInfo {
	hostname, _ := os.Hostname()
	identity := hostname
	if uuid := systemUUID(); uuid != "" {
		identity = hostname + " " + uuid
	}
	return contract.DeviceInfo{
		Identity:    identity,
		Hostname:    hostname,
		OS:          osPrettyName(),
		CollectedAt: time.Now().Format(time.RFC3339),
	}
}

func systemUUID() string {
	b, err := os.ReadFile("/sys/class/dmi/id/product_uuid")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func osPrettyName() string {
	b, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return "linux"
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "PRETTY_NAME=") {
			return strings.Trim(strings.TrimPrefix(line, "PRETTY_NAME="), `"`)
		}
	}
	return "linux"
}
