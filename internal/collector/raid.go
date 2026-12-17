package collector

import (
	"context"
	"regexp"
	"strings"

	"aisuan/internal/contract"
)

// RAID 采集器：解析 storcli /c0 show all 输出。
// storcli 使用 "Key = Value" 格式（等号分隔），与 fieldValue 的冒号分隔不同。
type RAID struct{}

func (RAID) Name() string            { return "raid" }
func (RAID) RequiredTools() []string { return []string{"storcli"} }

// equalsField 提取 "Key = Value" 行的值（大小写不敏感、行首空白容忍）。
func equalsField(out, key string) string {
	re := regexp.MustCompile(`(?mi)^\s*` + regexp.QuoteMeta(key) + `\s*=\s*(.*)$`)
	if m := re.FindStringSubmatch(out); len(m) >= 2 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

// sectionLines 返回 startMarker 之后、endMarker 之前的行（endMarker 为空时取到结尾）。
func sectionLines(out, startMarker, endMarker string) []string {
	lines := strings.Split(out, "\n")
	var result []string
	in := false
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if !in {
			if strings.HasPrefix(t, startMarker) {
				in = true
			}
			continue
		}
		if endMarker != "" && strings.HasPrefix(t, endMarker) {
			break
		}
		result = append(result, line)
	}
	return result
}

// startsDigit 判断字符串是否以数字开头（用于区分表头/分隔线与数据行）。
func startsDigit(s string) bool {
	return len(s) > 0 && s[0] >= '0' && s[0] <= '9'
}

// parseRAID 解析 storcli 输出，生成 raid 模块。
func parseRAID(out string) *contract.Module {
	controller := equalsField(out, "Product Name")
	serial := equalsField(out, "Serial Number")
	firmware := equalsField(out, "Firmware Version")
	firmwarePackageBuild := equalsField(out, "Firmware Package Build")
	controllerStatus := equalsField(out, "Controller Status")
	vds := parseVirtualDrives(out)
	pds := parsePhysicalDrives(out)
	health := controllerStatus
	if health == "" {
		health = raidHealth(vds)
	}

	if controller == "" && len(vds) == 0 && len(pds) == 0 {
		return &contract.Module{Status: contract.ModuleMissing, Data: map[string]any{}}
	}

	return &contract.Module{
		Status: contract.ModuleOK,
		Data: map[string]any{
			"controller_model":       contract.NewMeasurement(controller, "", "real", contract.StatusOK, ""),
			"serial":                 contract.NewMeasurement(serial, "", "real", contract.StatusOK, ""),
			"firmware":               contract.NewMeasurement(firmware, "", "real", contract.StatusOK, ""),
			"firmware_package_build": contract.NewMeasurement(firmwarePackageBuild, "", "real", contract.StatusOK, ""),
			"logical_drives":         vds,
			"physical_drives":        pds,
			"raid_level":             contract.NewMeasurement(raidLevel(vds), "", "real", contract.StatusOK, ""),
			"health":                 contract.NewMeasurement(health, "", "real", contract.StatusOK, ""),
		},
	}
}

// parseVirtualDrives 解析 "Virtual Drives" 表。数据行首列形如 "0/0"。
func parseVirtualDrives(out string) []contract.Record {
	lines := sectionLines(out, "Virtual Drives", "Physical Drives")
	var vds []contract.Record
	for _, line := range lines {
		f := strings.Fields(line)
		if len(f) < 8 || !startsDigit(f[0]) {
			continue
		}
		vds = append(vds, contract.Record{
			"vd_id":      contract.NewMeasurement(f[0], "", "real", contract.StatusOK, ""),
			"raid_level": contract.NewMeasurement(f[1], "", "real", contract.StatusOK, ""),
			"state":      contract.NewMeasurement(f[2], "", "real", contract.StatusOK, ""),
			"size":       contract.NewMeasurement(f[8]+" "+f[9], "", "real", contract.StatusOK, ""),
			"name":       contract.NewMeasurement(f[len(f)-1], "", "real", contract.StatusOK, ""),
		})
	}
	return vds
}

// parsePhysicalDrives 解析 "Physical Drives" 表。数据行首列形如 "8:0"。
func parsePhysicalDrives(out string) []contract.Record {
	lines := sectionLines(out, "Physical Drives", "")
	var pds []contract.Record
	for _, line := range lines {
		f := strings.Fields(line)
		if len(f) < 8 || !startsDigit(f[0]) {
			continue
		}
		// 末位是 Spun 状态（如 "U"/"D"），倒数第二位是型号。
		pds = append(pds, contract.Record{
			"slot":  contract.NewMeasurement(f[0], "", "real", contract.StatusOK, ""),
			"state": contract.NewMeasurement(f[2], "", "real", contract.StatusOK, ""),
			"size":  contract.NewMeasurement(f[4]+" "+f[5], "", "real", contract.StatusOK, ""),
			"model": contract.NewMeasurement(f[len(f)-2], "", "real", contract.StatusOK, ""),
		})
	}
	return pds
}

// raidLevel 汇总所有逻辑盘的 RAID 级别（去重、逗号连接）。
func raidLevel(vds []contract.Record) string {
	seen := map[string]bool{}
	var levels []string
	for _, vd := range vds {
		lv := vd["raid_level"].Value.(string)
		if !seen[lv] {
			seen[lv] = true
			levels = append(levels, lv)
		}
	}
	if len(levels) == 0 {
		return "N/A"
	}
	return strings.Join(levels, ", ")
}

// raidHealth 所有逻辑盘均健康（Optl/Onln）时为 healthy，否则 degraded。
func raidHealth(vds []contract.Record) string {
	if len(vds) == 0 {
		return "N/A"
	}
	for _, vd := range vds {
		switch vd["state"].Value.(string) {
		case "Optl", "Onln":
		default:
			return "degraded"
		}
	}
	return "healthy"
}

// raidMissingTool 返回 storcli 未安装时的错误模块。
func raidMissingTool() *contract.Module {
	errLeaf := contract.NewMeasurement(nil, "", "real", contract.StatusError, "storcli 未安装")
	return &contract.Module{
		Status: contract.ModuleError,
		Data: map[string]any{
			"controller_model":       errLeaf,
			"serial":                 errLeaf,
			"firmware":               errLeaf,
			"firmware_package_build": errLeaf,
			"logical_drives":         []contract.Record{},
			"physical_drives":        []contract.Record{},
			"raid_level":             errLeaf,
			"health":                 errLeaf,
		},
	}
}

// Collect 采集 RAID 信息。
func (RAID) Collect(ctx context.Context, mode contract.Mode) (*contract.Module, error) {
	if mode == contract.ModeMock {
		return raidMockModule(), nil
	}
	out, err := run(ctx, "storcli", "/c0", "show", "all")
	if err != nil {
		if isCommandNotFound(err) {
			return raidMissingTool(), nil
		}
		return nil, err
	}
	return parseRAID(out), nil
}

func raidMockModule() *contract.Module {
	return &contract.Module{
		Status: contract.ModuleOK,
		Data: map[string]any{
			"controller_model":       contract.NewMeasurement("Mock MegaRAID SAS 9361-8i", "", "mock", contract.StatusOK, ""),
			"serial":                 contract.NewMeasurement("SK01234567", "", "mock", contract.StatusOK, ""),
			"firmware":               contract.NewMeasurement("4.680.00-8446", "", "mock", contract.StatusOK, ""),
			"firmware_package_build": contract.NewMeasurement("24.12.0-0017", "", "mock", contract.StatusOK, ""),
			"logical_drives": []contract.Record{{
				"vd_id":      contract.NewMeasurement("0/0", "", "mock", contract.StatusOK, ""),
				"raid_level": contract.NewMeasurement("RAID1", "", "mock", contract.StatusOK, ""),
				"state":      contract.NewMeasurement("Optl", "", "mock", contract.StatusOK, ""),
				"size":       contract.NewMeasurement("558.912 GB", "", "mock", contract.StatusOK, ""),
				"name":       contract.NewMeasurement("VD0", "", "mock", contract.StatusOK, ""),
			}},
			"physical_drives": []contract.Record{{
				"slot":  contract.NewMeasurement("8:0", "", "mock", contract.StatusOK, ""),
				"state": contract.NewMeasurement("Onln", "", "mock", contract.StatusOK, ""),
				"size":  contract.NewMeasurement("558.912 GB", "", "mock", contract.StatusOK, ""),
				"model": contract.NewMeasurement("WD6003FFBX-68K9LN0", "", "mock", contract.StatusOK, ""),
			}, {
				"slot":  contract.NewMeasurement("8:1", "", "mock", contract.StatusOK, ""),
				"state": contract.NewMeasurement("Onln", "", "mock", contract.StatusOK, ""),
				"size":  contract.NewMeasurement("558.912 GB", "", "mock", contract.StatusOK, ""),
				"model": contract.NewMeasurement("WD6003FFBX-68K9LN0", "", "mock", contract.StatusOK, ""),
			}},
			"raid_level": contract.NewMeasurement("RAID1", "", "mock", contract.StatusOK, ""),
			"health":     contract.NewMeasurement("Optimal", "", "mock", contract.StatusOK, ""),
		},
	}
}
