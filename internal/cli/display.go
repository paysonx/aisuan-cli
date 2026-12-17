package cli

import (
	"fmt"
	"io"

	"aisuan/internal/contract"
)

const (
	moduleTitleStyle = "\x1b[1;93m"
	sectionStyle     = "\x1b[1;96m"
	headerStyle      = "\x1b[1;36m"
	commandStyle     = "\x1b[90m"
	statusOKStyle    = "\x1b[32m"
	statusWarnStyle  = "\x1b[33m"
	statusErrorStyle = "\x1b[31m"
	resetStyle       = "\x1b[0m"
)

var moduleTitles = map[string]string{
	"cpu":         "处理器信息（CPU）",
	"memory":      "内存信息（Memory）",
	"disk":        "磁盘信息（Disk）",
	"network":     "网卡信息（Network）",
	"gpu":         "显卡信息（GPU）",
	"bmc":         "带外管理信息（BMC）",
	"raid":        "阵列卡信息（RAID）",
	"motherboard": "主板信息（Motherboard）",
	"psu":         "电源信息（PSU）",
}

func writeModuleTitle(w io.Writer, name string, status contract.ModuleStatus) {
	title, ok := moduleTitles[name]
	if !ok {
		title = name
	}
	fmt.Fprintf(w, "%s══════ %s══════%s", moduleTitleStyle, title, resetStyle)
	if status != contract.ModuleOK {
		style := ""
		switch status {
		case contract.ModulePartial, contract.ModuleMissing:
			style = statusWarnStyle
		case contract.ModuleError:
			style = statusErrorStyle
		}
		fmt.Fprint(w, " ", styledStatus("["+status.Label()+"]", style))
	}
	fmt.Fprintln(w)
}

func writeSection(w io.Writer, title string) {
	fmt.Fprintf(w, "%s── %s ──%s\n", sectionStyle, title, resetStyle)
}

func writeGPUSection(w io.Writer, title string, commands ...string) {
	writeSection(w, title)
	for _, command := range commands {
		fmt.Fprintf(w, "%s$ %s%s\n", commandStyle, command, resetStyle)
	}
}

type statusDisplay struct {
	label string
	style string
}

var (
	eccModes = map[string]statusDisplay{
		"Enabled":  {"已启用", statusOKStyle},
		"Disabled": {"已禁用", ""},
		"N/A":      {"不适用", statusWarnStyle},
		"Unknown":  {contract.StatusUnknown.Label(), statusWarnStyle},
	}
	yesNo = map[string]statusDisplay{
		"Yes": {"是", ""},
		"No":  {"否", ""},
		"N/A": {"不适用", statusWarnStyle},
	}
	displayStatuses = map[string]map[string]statusDisplay{
		"ecc_status":                            eccModes,
		"ecc_mode_current":                      eccModes,
		"ecc_mode_pending":                      eccModes,
		"ecc_aggregate_sram_threshold_exceeded": yesNo,
		"ecc_channel_repair_pending":            yesNo,
		"ecc_tpc_repair_pending":                yesNo,
		"ecc_unrepairable_memory":               yesNo,
		"psu_plugged":                           yesNo,
		"psu_hot_replaceable":                   yesNo,
		"dimm_vendor": {
			"Unknown": {contract.StatusUnknown.Label(), statusWarnStyle},
		},
		"psu_status": {
			"Present, OK":           {"在位，正常", statusOKStyle},
			"Present, Non-critical": {"在位，非严重告警", statusWarnStyle},
			"Present, Critical":     {"在位，严重故障", statusErrorStyle},
			"Not Present":           {"不在位", statusWarnStyle},
			"Unknown":               {contract.StatusUnknown.Label(), statusWarnStyle},
		},
		"raid_health": {
			"healthy":  {"健康（healthy）", statusOKStyle},
			"degraded": {"降级（degraded）", statusWarnStyle},
			"N/A":      {"不适用（N/A）", statusWarnStyle},
		},
		"raid_state": {
			"Optl":  {"最优（Optl）", statusOKStyle},
			"Onln":  {"在线（Onln）", statusOKStyle},
			"Dgrd":  {"降级（Dgrd）", statusWarnStyle},
			"Pdgd":  {"部分降级（Pdgd）", statusWarnStyle},
			"Rbld":  {"重建中（Rbld）", statusWarnStyle},
			"Offln": {"离线（Offln）", statusErrorStyle},
			"Msng":  {"缺失（Msng）", statusWarnStyle},
			"Fld":   {"故障（Fld）", statusErrorStyle},
		},
		"tool_present": {
			"yes": {"可用", statusOKStyle},
			"no":  {contract.ModuleMissing.Label(), statusWarnStyle},
		},
	}
)

// displayStatus only translates exact values for an explicitly selected field.
func displayStatus(key, value string) string {
	if status, ok := displayStatuses[key][value]; ok {
		return styledStatus(status.label, status.style)
	}
	return value
}

func styledStatus(text, style string) string {
	if style == "" {
		return text
	}
	return style + text + resetStyle
}

func diagnosticStyle(status contract.Status) string {
	switch status {
	case contract.StatusUnknown, contract.StatusNoDevice, contract.StatusUnsupported:
		return statusWarnStyle
	case contract.StatusError:
		return statusErrorStyle
	default:
		return ""
	}
}

func writeDiagnostic(w io.Writer, label, style, detail string) {
	fmt.Fprint(w, styledStatus("["+label+"]", style))
	if detail != "" {
		fmt.Fprint(w, " ", detail)
	}
	fmt.Fprintln(w)
}
