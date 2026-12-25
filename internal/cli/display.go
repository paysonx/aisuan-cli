package cli

import (
	"fmt"
	"io"
	"strings"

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
	"cpu":     "处理器信息（CPU）",
	"memory":  "内存信息（Memory）",
	"disk":    "磁盘信息（Disk）",
	"network": "网卡信息（Network）",
	"gpu":     "显卡信息（GPU）",
	"bmc":     "带外管理信息（BMC）",
	"raid":    "阵列卡信息（RAID）",
	"oem":     "服务器 OEM 信息（OEM）",
	"psu":     "电源信息（PSU）",
}

func writeModuleTitle(w io.Writer, name string, status contract.ModuleStatus, mod ...*contract.Module) {
	title, ok := moduleTitles[name]
	if !ok {
		title = name
	}
	fmt.Fprintf(w, "%s══════ %s══════%s", moduleTitleStyle, title, resetStyle)
	if status != contract.ModuleOK {
		style := ""
		switch status {
		case contract.ModulePartial, contract.ModuleMissing, contract.ModuleLimited:
			style = statusWarnStyle
		case contract.ModuleError:
			style = statusErrorStyle
		}
		label := status.Label()
		if name == "raid" && status == contract.ModuleMissing {
			label = "未检测到 RAID 卡"
		}
		if name == "bmc" && status == contract.ModuleLimited {
			label = "BMC 未识别（检测受限）"
		}
		if name == "bmc" && status == contract.ModuleMissing && len(mod) > 0 && mod[0] != nil && bmcToolMissing(mod[0].Warnings) {
			label = "缺失（缺少 ipmitool）"
		}
		fmt.Fprint(w, " ", styledStatus("["+label+"]", style))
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
	yesNo = map[string]statusDisplay{
		"Yes": {"是", ""},
		"No":  {"否", ""},
		"N/A": {"不适用", statusWarnStyle},
	}
	displayStatuses = map[string]map[string]statusDisplay{
		"psu_plugged":         yesNo,
		"psu_hot_replaceable": yesNo,
		"psu_status": {
			"Present, OK":           {"在位，正常", statusOKStyle},
			"Present, Non-critical": {"在位，非严重告警", statusWarnStyle},
			"Present, Critical":     {"在位，严重故障", statusErrorStyle},
			"Not Present":           {"不在位", statusWarnStyle},
			"Unknown":               {contract.StatusUnknown.Label(), statusWarnStyle},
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

// bmcToolMissing 判断 BMC 缺失是否由未安装 ipmitool 引起，用于展示明确文案，
// 避免让读者误以为服务器本身没有 BMC。
func bmcToolMissing(warnings []string) bool {
	return strings.Contains(strings.Join(warnings, "\n"), "缺少 ipmitool")
}
