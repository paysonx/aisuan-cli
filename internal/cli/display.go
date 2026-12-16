package cli

import (
	"fmt"
	"io"

	"aisuan/internal/contract"
)

const (
	moduleTitleStyle = "\x1b[1;93m"
	sectionStyle     = "\x1b[1;97m"
	headerStyle      = "\x1b[1;36m"
	commandStyle     = "\x1b[90m"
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
		fmt.Fprintf(w, " [%s]", status.Label())
	}
	fmt.Fprintln(w)
}

func writeSection(w io.Writer, title string) {
	fmt.Fprintf(w, "%s── %s ──%s\n", sectionStyle, title, resetStyle)
}

func writeGPUSection(w io.Writer, title, command string) {
	writeSection(w, title)
	fmt.Fprintf(w, "%s原始命令 $ %s%s\n", commandStyle, command, resetStyle)
}
