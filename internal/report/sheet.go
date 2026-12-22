// Package report 负责从采集 Report 构建实测配置单与异常清单，并生成证据包清单。
package report

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"aisuan/internal/contract"
)

// FieldRule 描述配置单提取规则：从某模块 Data 的路径（支持 [*] 数组通配）提取字段。
type FieldRule struct {
	Module string // 模块名（cpu/gpu/memory/...）
	Field  string // 配置单展示字段（中文标签）
	Path   string // Data 内路径，支持 [*] 通配数组下标，例如 gpus[*].model
}

// SheetRules 是配置单字段提取规则表（表驱动，按顺序输出）。
var SheetRules = []FieldRule{
	// CPU
	{Module: "cpu", Field: "CPU 型号", Path: "model"},
	{Module: "cpu", Field: "CPU 插槽数", Path: "sockets"},
	{Module: "cpu", Field: "CPU 总核心数", Path: "total_cores"},
	{Module: "cpu", Field: "CPU 总线程数", Path: "total_threads"},
	{Module: "cpu", Field: "CPU 最大频率(MHz)", Path: "max_clock_mhz"},
	{Module: "cpu", Field: "CPU 厂商", Path: "cpus[*].manufacturer"},
	{Module: "cpu", Field: "CPU 单颗型号", Path: "cpus[*].model"},

	// 内存
	{Module: "memory", Field: "内存总容量", Path: "total_capacity"},
	{Module: "memory", Field: "内存条数", Path: "total_modules"},
	{Module: "memory", Field: "内存厂商", Path: "dimms[*].manufacturer"},
	{Module: "memory", Field: "内存料号", Path: "dimms[*].part_number"},
	{Module: "memory", Field: "内存容量", Path: "dimms[*].size"},
	{Module: "memory", Field: "内存类型", Path: "dimms[*].type"},
	{Module: "memory", Field: "内存速率", Path: "dimms[*].speed"},
	{Module: "memory", Field: "内存序列号", Path: "dimms[*].serial"},

	// 硬盘
	{Module: "disk", Field: "硬盘名称", Path: "disks[*].name"},
	{Module: "disk", Field: "硬盘型号", Path: "disks[*].model"},
	{Module: "disk", Field: "硬盘序列号", Path: "disks[*].serial"},
	{Module: "disk", Field: "硬盘容量", Path: "disks[*].capacity"},
	{Module: "disk", Field: "硬盘接口", Path: "disks[*].interface"},
	{Module: "disk", Field: "硬盘固件", Path: "disks[*].firmware"},

	// GPU
	{Module: "gpu", Field: "GPU 序号", Path: "gpus[*].index"},
	{Module: "gpu", Field: "GPU 型号", Path: "gpus[*].model"},
	{Module: "gpu", Field: "GPU 序列号", Path: "gpus[*].serial"},
	{Module: "gpu", Field: "GPU 总线地址", Path: "gpus[*].pci_bus_id"},
	{Module: "gpu", Field: "GPU 显存", Path: "gpus[*].memory"},
	{Module: "gpu", Field: "GPU 架构", Path: "gpus[*].architecture"},
	{Module: "gpu", Field: "GPU VBIOS", Path: "gpus[*].vbios_version"},
	{Module: "gpu", Field: "GPU ECC 状态", Path: "gpus[*].ecc_status"},

	// 网络
	{Module: "network", Field: "智能网卡数量", Path: "cx_count"},
	{Module: "network", Field: "智能网卡型号", Path: "cx_cards[*].description"},
	{Module: "network", Field: "智能网卡序列号", Path: "cx_cards[*].serial_number"},
	{Module: "network", Field: "智能网卡固件版本", Path: "cx_cards[*].firmware_version"},
	{Module: "network", Field: "智能网卡料号", Path: "cx_cards[*].part_number"},
	{Module: "network", Field: "PCI 网卡型号", Path: "pci_nics[*].model"},
	{Module: "network", Field: "PCI 网卡永久 MAC", Path: "pci_nics[*].permanent_mac"},

	// BMC
	{Module: "bmc", Field: "BMC 控制器", Path: "controller"},
	{Module: "bmc", Field: "BMC 固件版本", Path: "firmware"},
	{Module: "bmc", Field: "BMC FRU", Path: "fru"},

	// RAID
	{Module: "raid", Field: "RAID 控制器型号", Path: "controller_model"},
	{Module: "raid", Field: "RAID 控制器状态", Path: "controller_status"},
	{Module: "raid", Field: "RAID 固件版本", Path: "firmware_version"},
	{Module: "raid", Field: "RAID 级别", Path: "raid_level"},
	{Module: "raid", Field: "RAID 序列号", Path: "serial_number"},
	{Module: "raid", Field: "逻辑盘名称", Path: "logical_drives[*].name"},
	{Module: "raid", Field: "逻辑盘容量", Path: "logical_drives[*].size"},
	{Module: "raid", Field: "逻辑盘 RAID 级别", Path: "logical_drives[*].raid_level"},
	{Module: "raid", Field: "物理盘型号", Path: "physical_drives[*].model"},
	{Module: "raid", Field: "物理盘槽位", Path: "physical_drives[*].slot"},

	// 整机/OEM
	{Module: "oem", Field: "服务器厂商", Path: "server_vendor"},
	{Module: "oem", Field: "服务器型号", Path: "server_name"},
	{Module: "oem", Field: "服务器版本", Path: "server_version"},
	{Module: "oem", Field: "整机序列号", Path: "serial"},
	{Module: "oem", Field: "主板型号", Path: "board_model"},
	{Module: "oem", Field: "主板序列号", Path: "board_serial"},
	{Module: "oem", Field: "BIOS 厂商", Path: "bios_vendor"},
	{Module: "oem", Field: "BIOS 版本", Path: "bios_version"},
	{Module: "oem", Field: "BIOS 发布日期", Path: "bios_release_date"},

	// 电源
	{Module: "psu", Field: "电源名称", Path: "psus[*].name"},
	{Module: "psu", Field: "电源厂商", Path: "psus[*].manufacturer"},
	{Module: "psu", Field: "电源序列号", Path: "psus[*].serial_number"},
	{Module: "psu", Field: "电源额定功率", Path: "psus[*].max_power_capacity"},
	{Module: "psu", Field: "电源状态", Path: "psus[*].status"},
}

// ModuleOrder 是九模块在配置单/报告中的固定展示顺序。
var ModuleOrder = []string{"cpu", "memory", "disk", "gpu", "network", "bmc", "raid", "oem", "psu"}

// ModuleLabel 返回模块中文名（未知模块原样返回）。
func ModuleLabel(module string) string {
	switch module {
	case "cpu":
		return "CPU"
	case "memory":
		return "内存"
	case "disk":
		return "硬盘"
	case "gpu":
		return "GPU"
	case "network":
		return "网络"
	case "bmc":
		return "BMC"
	case "raid":
		return "RAID"
	case "oem":
		return "整机/BIOS"
	case "psu":
		return "电源"
	default:
		return module
	}
}

type pathSegment struct {
	key      string
	wildcard bool
}

type sheetMatch struct {
	indexes []int
	meas    contract.Measurement
}

func parseRulePath(path string) []pathSegment {
	parts := strings.Split(path, ".")
	segs := make([]pathSegment, 0, len(parts))
	for _, part := range parts {
		seg := pathSegment{key: part}
		if strings.HasSuffix(part, "[*]") {
			seg.key = strings.TrimSuffix(part, "[*]")
			seg.wildcard = true
		}
		segs = append(segs, seg)
	}
	return segs
}

// normalizeData 把 Module.Data 转为纯 JSON 通用树（map/slice/标量），以兼容内存对象与反序列化结果。
func normalizeData(data map[string]any) (any, error) {
	if data == nil {
		return nil, nil
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func decodeMeasurement(node any) (contract.Measurement, bool) {
	m, ok := node.(map[string]any)
	if !ok || len(m) == 0 {
		return contract.Measurement{}, false
	}
	var meas contract.Measurement
	hasValue := false
	for k, v := range m {
		switch k {
		case "value":
			meas.Value = v
			hasValue = true
		case "unit":
			s, ok := v.(string)
			if !ok {
				return contract.Measurement{}, false
			}
			meas.Unit = s
		case "source":
			s, ok := v.(string)
			if !ok {
				return contract.Measurement{}, false
			}
			meas.Source = s
		case "status":
			s, ok := v.(string)
			if !ok {
				return contract.Measurement{}, false
			}
			meas.Status = contract.Status(s)
		case "detail":
			s, ok := v.(string)
			if !ok {
				return contract.Measurement{}, false
			}
			meas.Detail = s
		default:
			return contract.Measurement{}, false
		}
	}
	if !hasValue {
		return contract.Measurement{}, false
	}
	return meas, true
}

func resolveRulePath(node any, segs []pathSegment, idx []int) []sheetMatch {
	if len(segs) == 0 {
		meas, ok := decodeMeasurement(node)
		if !ok {
			return nil
		}
		return []sheetMatch{{indexes: append([]int(nil), idx...), meas: meas}}
	}
	obj, ok := node.(map[string]any)
	if !ok {
		return nil
	}
	child, ok := obj[segs[0].key]
	if !ok {
		return nil
	}
	if segs[0].wildcard {
		arr, ok := child.([]any)
		if !ok {
			return nil
		}
		var out []sheetMatch
		for i, item := range arr {
			out = append(out, resolveRulePath(item, segs[1:], append(idx, i))...)
		}
		return out
	}
	return resolveRulePath(child, segs[1:], idx)
}

// measurementValueText 把测量值渲染为配置单文本；无可信值时返回空字符串（避免填入猜测值）。
func measurementValueText(m contract.Measurement) string {
	if m.Value == nil {
		return ""
	}
	if m.Unit == "B" {
		return humanizeBytes(m.Value)
	}
	text := fmt.Sprintf("%v", m.Value)
	if m.Unit != "" && !strings.Contains(text, m.Unit) {
		text += " " + m.Unit
	}
	return text
}

// ExtractSheetItems 按规则表从采集报告提取配置单条目。
func ExtractSheetItems(rep *contract.Report) ([]contract.SheetItem, error) {
	items := make([]contract.SheetItem, 0)
	if rep == nil {
		return nil, fmt.Errorf("采集报告为空，无法生成配置单")
	}
	normalized := make(map[string]any, len(rep.Modules))
	for name, mod := range rep.Modules {
		if mod == nil {
			continue
		}
		data, err := normalizeData(mod.Data)
		if err != nil {
			return nil, fmt.Errorf("规范化模块 %s 数据失败: %w", name, err)
		}
		normalized[name] = data
	}
	for _, rule := range SheetRules {
		root, ok := normalized[rule.Module]
		if !ok || root == nil {
			continue
		}
		matches := resolveRulePath(root, parseRulePath(rule.Path), nil)
		sort.SliceStable(matches, func(i, j int) bool { return lessIndexes(matches[i].indexes, matches[j].indexes) })
		for _, match := range matches {
			field := rule.Field
			for _, i := range match.indexes {
				field += fmt.Sprintf("[%d]", i)
			}
			source := match.meas.Source
			if source == "" {
				source = fmt.Sprintf("collect-1/report.json#modules.%s.data.%s", rule.Module, rule.Path)
			}
			items = append(items, contract.SheetItem{
				Module: rule.Module,
				Field:  field,
				Value:  measurementValueText(match.meas),
				Unit:   match.meas.Unit,
				Source: source,
				Status: match.meas.Status,
			})
		}
	}
	return items, nil
}

func lessIndexes(a, b []int) bool {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return len(a) < len(b)
}

// BuildConfigSheet 从采集报告生成实测配置单（只记录实测值，不做基线比对）。
func BuildConfigSheet(rep *contract.Report, now time.Time) (*contract.ConfigSheet, error) {
	items, err := ExtractSheetItems(rep)
	if err != nil {
		return nil, err
	}
	version := "1.0"
	if rep != nil && strings.TrimSpace(rep.SchemaVersion) != "" {
		version = rep.SchemaVersion
	}
	return &contract.ConfigSheet{
		SchemaVersion: version,
		Device:        rep.Device,
		GeneratedAt:   now.Format(time.RFC3339),
		Items:         items,
	}, nil
}
