package collector

import (
	"regexp"
	"strings"

	"aisuan/internal/contract"
)

// cxVendorID 是 Mellanox/NVIDIA ConnectX 的 PCI 厂商 ID。
const cxVendorID = "15b3"

type pciNetworkDevice struct {
	Address   string
	ClassCode string
	ClassName string
	VendorID  string
	DeviceID  string
	Vendor    string
	Model     string
	VF        bool
}

var (
	pciNetworkLineRe  = regexp.MustCompile(`^((?:[0-9a-fA-F]{4}:)?[0-9a-fA-F]{2}:[0-9a-fA-F]{2}\.[0-9a-fA-F]+)\s+(.+?)\s+\[([0-9a-fA-F]{4})\]:\s+(.*)\s+\[([0-9a-fA-F]{4}):([0-9a-fA-F]{4})\](?:\s+\(rev\s+[^)]*\))?\s*$`)
	pciSectionStartRe = regexp.MustCompile(`^((?:[0-9a-fA-F]{4}:)?[0-9a-fA-F]{2}:[0-9a-fA-F]{2}\.[0-9a-fA-F]+)\s+`)
	permanentMACRe    = regexp.MustCompile(`(?i)^(?:[0-9a-f]{2}:){5}[0-9a-f]{2}$`)
	speedWidthRe      = regexp.MustCompile(`Speed\s+[^,]+,\s*Width\s+[^,]+`)
)

var pciVendorPrefixes = []string{
	"Mellanox Technologies",
	"NVIDIA Corporation",
	"Aquantia Corp.",
	"Realtek Semiconductor Co., Ltd.",
	"Intel Corporation",
	"Broadcom Inc.",
	"Advanced Micro Devices, Inc.",
	"Mellanox",
	"NVIDIA",
	"Aquantia",
	"Realtek",
	"Intel",
	"Broadcom",
	"AMD",
}

var pciVendorNames = map[string]string{
	"15b3": "Mellanox Technologies",
	"1d6a": "Aquantia Corp.",
	"10ec": "Realtek Semiconductor Co., Ltd.",
	"8086": "Intel Corporation",
	"14e4": "Broadcom Inc.",
	"1022": "Advanced Micro Devices, Inc.",
}

func normalizePCIAddr(addr string) string {
	addr = strings.ToLower(strings.TrimSpace(addr))
	if addr == "" {
		return ""
	}
	if strings.Count(addr, ":") == 1 {
		return "0000:" + addr
	}
	return addr
}

func unknownMeasurement(detail string) contract.Measurement {
	return contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, detail)
}

// splitPCIVendorModel 将 lspci 的设备描述切分为厂商与型号。
func splitPCIVendorModel(desc string) (vendor, model string) {
	desc = strings.TrimSpace(desc)
	for _, p := range pciVendorPrefixes {
		if len(desc) > len(p) && strings.EqualFold(desc[:len(p)], p) {
			if rest := strings.TrimSpace(desc[len(p):]); rest != "" {
				return p, rest
			}
		}
	}
	if loc := cxModelStartRe.FindStringIndex(desc); loc != nil && loc[0] > 0 {
		return strings.TrimSpace(desc[:loc[0]]), strings.TrimSpace(desc[loc[0]:])
	}
	return "", desc
}

var cxModelStartRe = regexp.MustCompile(`\bMT[0-9]{3,}`)

// parsePCINetworkDevices 从 `lspci -Dnn` 输出中解析网络类（02xx）PCI 设备。
func parsePCINetworkDevices(out string) []pciNetworkDevice {
	devices := []pciNetworkDevice{}
	for _, line := range strings.Split(out, "\n") {
		m := pciNetworkLineRe.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		classCode := strings.ToLower(m[3])
		if !strings.HasPrefix(classCode, "02") {
			continue
		}
		vendorID := strings.ToLower(m[5])
		deviceID := strings.ToLower(m[6])
		vendor, model := splitPCIVendorModel(m[4])
		if vendor == "" {
			vendor = pciVendorNames[vendorID]
		}
		devices = append(devices, pciNetworkDevice{
			Address:   normalizePCIAddr(m[1]),
			ClassCode: classCode,
			ClassName: strings.TrimSpace(m[2]),
			VendorID:  vendorID,
			DeviceID:  deviceID,
			Vendor:    vendor,
			Model:     strings.TrimSpace(model),
		})
	}
	return devices
}

// parsePCISections 按设备起始行切分 `lspci -Dvv` 输出，key 为完整 BDF。
func parsePCISections(out string) map[string]string {
	sections := map[string]string{}
	var current string
	var sb strings.Builder
	flush := func() {
		if current != "" {
			sections[current] = sb.String()
		}
		sb.Reset()
	}
	for _, line := range strings.Split(out, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			if current != "" {
				sb.WriteString(line)
				sb.WriteString("\n")
			}
			continue
		}
		if line[0] != ' ' && line[0] != '\t' {
			m := pciSectionStartRe.FindStringSubmatch(trimmed)
			if m != nil {
				flush()
				current = normalizePCIAddr(m[1])
				sb.WriteString(line)
				sb.WriteString("\n")
				continue
			}
			if current != "" {
				flush()
				current = ""
				continue
			}
		}
		if current != "" {
			sb.WriteString(line)
			sb.WriteString("\n")
		}
	}
	flush()
	return sections
}

func extractSpeedWidth(s string) string {
	return speedWidthRe.FindString(s)
}

func parsePCILinkAndVPD(section string) (cap, sta, pn, sn, ec contract.Measurement) {
	if strings.TrimSpace(section) == "" {
		u := func() contract.Measurement { return unknownMeasurement("未找到 PCI 设备段") }
		return u(), u(), u(), u(), u()
	}
	capVal := extractSpeedWidth(fieldValue(section, "LnkCap"))
	if capVal == "" {
		cap = unknownMeasurement("lspci 缺少 LnkCap")
	} else {
		cap = contract.NewMeasurement(capVal, "", "real", contract.StatusOK, "")
	}
	staVal := extractSpeedWidth(fieldValue(section, "LnkSta"))
	if staVal == "" {
		sta = unknownMeasurement("lspci 缺少 LnkSta")
	} else {
		sta = contract.NewMeasurement(staVal, "", "real", contract.StatusOK, "")
	}
	pn = parseVPDField(section, "PN")
	sn = parseVPDField(section, "SN")
	ec = parseVPDField(section, "EC")
	return cap, sta, pn, sn, ec
}

func parseVPDField(section, tag string) contract.Measurement {
	prefix := "[" + tag + "]"
	for _, line := range strings.Split(section, "\n") {
		t := strings.TrimSpace(line)
		if !strings.HasPrefix(t, prefix) {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(t, prefix))
		if i := strings.Index(rest, ":"); i >= 0 {
			rest = strings.TrimSpace(rest[i+1:])
		}
		if rest != "" {
			return contract.NewMeasurement(rest, "", "real", contract.StatusOK, "")
		}
	}
	return unknownMeasurement("VPD 无 [" + tag + "]")
}

// parsePermanentMAC 从 `ethtool -P <if>` 输出提取永久 MAC 地址。
func parsePermanentMAC(out string) contract.Measurement {
	v := fieldValue(out, "Permanent address")
	if !permanentMACRe.MatchString(v) || v == "00:00:00:00:00:00" || strings.EqualFold(v, "ff:ff:ff:ff:ff:ff") {
		return unknownMeasurement("ethtool -P 未返回有效永久地址")
	}
	return contract.NewMeasurement(v, "", "real", contract.StatusOK, "")
}

// pciCardKey 去掉功能号（最后一个 "." 之后的部分），得到 "bus:device" 作为同一张卡的 key。
func pciCardKey(addr string) string {
	addr = normalizePCIAddr(addr)
	if i := strings.LastIndex(addr, "."); i >= 0 {
		return addr[:i]
	}
	return addr
}
