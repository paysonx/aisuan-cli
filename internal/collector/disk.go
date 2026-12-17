package collector

import (
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"aisuan/internal/contract"
)

type Disk struct{}

func (Disk) Name() string            { return "disk" }
func (Disk) RequiredTools() []string { return []string{"lsblk", "smartctl"} }

type blockDevice struct {
	Name   string `json:"name"`
	Model  string `json:"model"`
	Size   int64  `json:"size"`
	Serial string `json:"serial"`
	Tran   string `json:"tran"`
	Rev    string `json:"rev"`
}

type lsblkDoc struct {
	Blockdevices []blockDevice `json:"blockdevices"`
}

// parseDisks 把 `lsblk -d -b -J` 输出解析为磁盘模块。
func parseDisks(lsblkJSON string) *contract.Module {
	var doc lsblkDoc
	if err := json.Unmarshal([]byte(lsblkJSON), &doc); err != nil {
		return &contract.Module{
			Status:   contract.ModuleError,
			Data:     map[string]any{"disks": []contract.Record{}},
			Warnings: []string{"lsblk 解析失败: " + err.Error()},
		}
	}
	if len(doc.Blockdevices) == 0 {
		return &contract.Module{
			Status: contract.ModuleMissing,
			Data:   map[string]any{"disks": []contract.Record{}},
		}
	}

	disks := make([]contract.Record, 0, len(doc.Blockdevices))
	for _, b := range doc.Blockdevices {
		if strings.EqualFold(strings.TrimSpace(b.Tran), "usb") {
			continue
		}
		disks = append(disks, contract.Record{
			"name":              contract.NewMeasurement(b.Name, "", "real", contract.StatusOK, ""),
			"model":             contract.NewMeasurement(b.Model, "", "real", contract.StatusOK, ""),
			"capacity":          contract.NewMeasurement(b.Size, "B", "real", contract.StatusOK, ""),
			"serial":            contract.NewMeasurement(b.Serial, "", "real", contract.StatusOK, ""),
			"interface":         contract.NewMeasurement(b.Tran, "", "real", contract.StatusOK, ""),
			"firmware":          contract.NewMeasurement(b.Rev, "", "real", contract.StatusOK, ""),
			"power_on_hours":    contract.NewMeasurement(nil, "h", "real", contract.StatusUnknown, "未采集 SMART"),
			"power_cycles":      contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未采集 SMART"),
			"unsafe_shutdowns":  contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未采集 SMART"),
			"temperature":       contract.NewMeasurement(nil, "C", "real", contract.StatusUnknown, "未采集 SMART"),
			"smart_errors":      contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未采集 SMART"),
			"smart_test_result": contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未采集 SMART"),
		})
	}
	if len(disks) == 0 {
		return &contract.Module{Status: contract.ModuleMissing, Data: map[string]any{"disks": []contract.Record{}}}
	}
	return &contract.Module{Status: contract.ModuleOK, Data: map[string]any{"disks": disks}}
}

type smartInfo struct {
	serial          string
	powerOnHours    contract.Measurement
	powerCycles     contract.Measurement
	unsafeShutdowns contract.Measurement
	temperature     contract.Measurement
	smartErrors     contract.Measurement
	smartTestResult contract.Measurement
}

// parseSMART 从 smartctl -a 输出解析 SMART 字段，返回序列号用于匹配磁盘。
func parseSMART(out string) smartInfo {
	info := smartInfo{
		serial:          fieldValue(out, "Serial Number"),
		smartTestResult: parseSMARTTestResult(out),
	}
	if isNVMe(out) {
		info.powerOnHours = intOrUnknown(fieldValue(out, "Power On Hours"), "h")
		info.powerCycles = intOrUnknown(fieldValue(out, "Power Cycles"), "")
		info.unsafeShutdowns = intOrUnknown(fieldValue(out, "Unsafe Shutdowns"), "")
		info.temperature = intOrUnknown(stripCelsius(fieldValue(out, "Temperature")), "C")
		info.smartErrors = intOrUnknown(fieldValue(out, "Media and Data Integrity Errors"), "")
	} else {
		info.powerOnHours = intOrUnknown(attrRaw(out, "Power_On_Hours"), "h")
		info.powerCycles = intOrUnknown(attrRaw(out, "Power_Cycle_Count"), "")
		info.unsafeShutdowns = intOrUnknown(attrRaw(out, "Unsafe_Shutdown_Count"), "")
		info.temperature = intOrUnknown(attrRaw(out, "Temperature_Celsius"), "C")
		info.smartErrors = sumATASMARTErrors(out)
	}
	return info
}

// parseSMARTTestResult 解析 SMART 总体健康自检结果。
func parseSMARTTestResult(out string) contract.Measurement {
	v := strings.TrimSpace(fieldValue(out, "SMART overall-health self-assessment test result"))
	if v == "" {
		v = strings.TrimSpace(fieldValue(out, "SMART Health Status"))
	}
	if v == "" {
		return contract.NewMeasurement(nil, "", "real", contract.StatusError, "SMART 健康状态缺失")
	}
	normalized := strings.ToUpper(strings.TrimSpace(strings.TrimSuffix(v, "!")))
	if normalized == "PASSED" || normalized == "OK" {
		return contract.NewMeasurement("PASSED", "", "real", contract.StatusOK, "")
	}
	return contract.NewMeasurement("不合格", "", "real", contract.StatusOK, "")
}

// attachSMART 把 smartctl 输出按序列号合入对应磁盘记录。
func attachSMART(m *contract.Module, out string) *contract.Module {
	info := parseSMART(out)
	if info.serial == "" {
		m.Warnings = append(m.Warnings, "smartctl 输出缺少序列号，无法匹配磁盘")
		return m
	}
	disks, _ := m.Data["disks"].([]contract.Record)
	for _, d := range disks {
		if s, ok := d["serial"].Value.(string); ok && s == info.serial {
			d["power_on_hours"] = info.powerOnHours
			d["power_cycles"] = info.powerCycles
			d["unsafe_shutdowns"] = info.unsafeShutdowns
			d["temperature"] = info.temperature
			d["smart_errors"] = info.smartErrors
			d["smart_test_result"] = info.smartTestResult
			return m
		}
	}
	m.Warnings = append(m.Warnings, "smartctl 序列号 "+info.serial+" 未在 lsblk 中找到对应磁盘")
	return m
}

// Collect 采集磁盘信息（mock 模式返回固定样例）。
func (Disk) Collect(ctx context.Context, mode contract.Mode) (*contract.Module, error) {
	if mode == contract.ModeMock {
		return &contract.Module{
			Status: contract.ModuleOK,
			Data: map[string]any{
				"disks": []contract.Record{
					{
						"name":           contract.NewMeasurement("sda", "", "mock", contract.StatusOK, ""),
						"model":          contract.NewMeasurement("SSD", "", "mock", contract.StatusOK, ""),
						"capacity":       contract.NewMeasurement(int64(256060514304), "B", "mock", contract.StatusOK, ""),
						"serial":         contract.NewMeasurement("S7HUNJOX10201103737#", "", "mock", contract.StatusOK, ""),
						"interface":      contract.NewMeasurement("sata", "", "mock", contract.StatusOK, ""),
						"firmware":       contract.NewMeasurement("01A2", "", "mock", contract.StatusOK, ""),
						"power_on_hours": contract.NewMeasurement(1198, "h", "mock", contract.StatusOK, ""),
						"temperature":    contract.NewMeasurement(32, "C", "mock", contract.StatusOK, ""),
						"smart_errors":   contract.NewMeasurement(0, "", "mock", contract.StatusOK, ""),
					},
				},
			},
		}, nil
	}

	out, err := run(ctx, "lsblk", "-d", "-b", "-J", "-o", "NAME,MODEL,SIZE,SERIAL,TRAN,REV")
	if err != nil {
		return nil, err
	}
	m := parseDisks(out)

	disks, _ := m.Data["disks"].([]contract.Record)
	for _, d := range disks {
		name, _ := d["name"].Value.(string)
		smartOut, smartErr, err := runCapture(ctx, "smartctl", "-a", "/dev/"+name)
		if err != nil && !strings.Contains(smartOut, "Serial Number") {
			msg := smartErr
			if msg == "" {
				msg = err.Error()
			}
			d["power_on_hours"] = contract.NewMeasurement(nil, "h", "real", contract.StatusError, msg)
			d["power_cycles"] = contract.NewMeasurement(nil, "", "real", contract.StatusError, msg)
			d["unsafe_shutdowns"] = contract.NewMeasurement(nil, "", "real", contract.StatusError, msg)
			d["temperature"] = contract.NewMeasurement(nil, "C", "real", contract.StatusError, msg)
			d["smart_errors"] = contract.NewMeasurement(nil, "", "real", contract.StatusError, msg)
			d["smart_test_result"] = contract.NewMeasurement(nil, "", "real", contract.StatusError, msg)
			continue
		}
		attachSMART(m, smartOut)
	}
	return m, nil
}

// isNVMe 判断 smartctl 输出属于 NVMe 盘（按 SMART/Health Information 段）。
func isNVMe(out string) bool {
	return strings.Contains(out, "SMART/Health Information")
}

// fieldValue 提取形如 "Key: Value" 的行值（大小写不敏感，精确匹配键）。
func fieldValue(out, key string) string {
	re := regexp.MustCompile(`(?mi)^\s*` + regexp.QuoteMeta(key) + `\s*:\s*(.*)$`)
	if m := re.FindStringSubmatch(out); len(m) >= 2 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

// attrRaw 提取 ATA SMART 属性表某属性的原始值（行末最后一列）。
func attrRaw(out, name string) string {
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, name) {
			fields := strings.Fields(line)
			if len(fields) > 0 {
				return fields[len(fields)-1]
			}
		}
	}
	return ""
}

// intOrUnknown 把（可能带千分位逗号的）数值字符串解析为 Measurement。
func intOrUnknown(s, unit string) contract.Measurement {
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	if s == "" {
		return contract.NewMeasurement(nil, unit, "real", contract.StatusUnknown, "SMART 字段缺失")
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return contract.NewMeasurement(nil, unit, "real", contract.StatusError, "SMART 字段无法解析")
	}
	return contract.NewMeasurement(n, unit, "real", contract.StatusOK, "")
}

// stripCelsius 去掉 NVMe 温度值末尾的 " Celsius"。
func stripCelsius(s string) string {
	return strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "Celsius"))
}

// sumATASMARTErrors 汇总 ATA 盘三个典型错误计数。
func sumATASMARTErrors(out string) contract.Measurement {
	total := 0
	for _, name := range []string{"Reallocated_Sector_Ct", "Current_Pending_Sector", "Offline_Uncorrectable"} {
		if s := attrRaw(out, name); s != "" {
			if n, err := strconv.Atoi(s); err == nil {
				total += n
			}
		}
	}
	return contract.NewMeasurement(total, "", "real", contract.StatusOK, "")
}
