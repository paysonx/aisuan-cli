package collector

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"aisuan/internal/contract"
)

type Network struct{}

func (Network) Name() string            { return "network" }
func (Network) RequiredTools() []string { return []string{"ip", "lspci", "ethtool"} }

type ipLinkInfo struct {
	InfoKind string `json:"info_kind"`
}

type ipLink struct {
	Ifname   string      `json:"ifname"`
	LinkType string      `json:"link_type"`
	LinkInfo *ipLinkInfo `json:"linkinfo"`
}

// parseNetwork 把 `ip -j link` 输出解析为网卡模块，只保留物理网卡
// （link_type==ether 且无 linkinfo，即排除 lo 与 veth/bridge/bond 等虚拟口）。
func parseNetwork(ipLinkJSON string) *contract.Module {
	var links []ipLink
	if err := json.Unmarshal([]byte(ipLinkJSON), &links); err != nil {
		return &contract.Module{
			Status:   contract.ModuleError,
			Data:     map[string]any{"interfaces": []contract.Record{}},
			Warnings: []string{"ip link 解析失败: " + err.Error()},
		}
	}

	var ifaces []contract.Record
	for _, l := range links {
		if l.LinkType != "ether" || l.LinkInfo != nil {
			continue
		}
		ifaces = append(ifaces, contract.Record{
			"name":           contract.NewMeasurement(l.Ifname, "", "real", contract.StatusOK, ""),
			"link_speed":     contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未采集 ethtool"),
			"serial":         contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未采集 ethtool -P"),
			"pcie_bandwidth": contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未采集 lspci"),
			"pcie_speed":     contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未采集 lspci"),
		})
	}
	if len(ifaces) == 0 {
		return &contract.Module{
			Status: contract.ModuleMissing,
			Data:   map[string]any{"interfaces": []contract.Record{}},
		}
	}
	return &contract.Module{Status: contract.ModuleOK, Data: map[string]any{"interfaces": ifaces}}
}

// parseEthtoolSpeed 从 `ethtool <if>` 输出提取协商速率。
func parseEthtoolSpeed(out string) contract.Measurement {
	v := fieldValue(out, "Speed")
	if v == "" {
		return contract.NewMeasurement(nil, "", "real", contract.StatusError, "ethtool 未返回 Speed")
	}
	return contract.NewMeasurement(v, "", "real", contract.StatusOK, "")
}

// parsePermanentMAC 从 `ethtool -P <if>` 输出提取永久 MAC 地址。
func parsePermanentMAC(out string) contract.Measurement {
	v := fieldValue(out, "Permanent address")
	if v == "" {
		return contract.NewMeasurement(nil, "", "real", contract.StatusError, "ethtool -P 未返回永久地址")
	}
	return contract.NewMeasurement(v, "", "real", contract.StatusOK, "")
}

// parsePCILink 从 `lspci -vv` 输出提取某 PCI 设备的 LnkCap（带宽上限）与 LnkSta（当前速率）。
func parsePCILink(lspciOut, addr string) (bandwidth, speed contract.Measurement) {
	notFound := contract.NewMeasurement(nil, "", "real", contract.StatusError, "lspci 未找到设备 "+addr)
	section := extractPCISection(lspciOut, addr)
	if section == "" {
		return notFound, notFound
	}
	bw := extractSpeedWidth(fieldValue(section, "LnkCap"))
	sp := extractSpeedWidth(fieldValue(section, "LnkSta"))
	if bw == "" || sp == "" {
		missing := contract.NewMeasurement(nil, "", "real", contract.StatusError, "lspci 缺少 LnkCap/LnkSta")
		return missing, missing
	}
	return contract.NewMeasurement(bw, "", "real", contract.StatusOK, ""),
		contract.NewMeasurement(sp, "", "real", contract.StatusOK, "")
}

// cxVendorID 是 Mellanox/NVIDIA ConnectX 网卡的 PCI 厂商 ID。
const cxVendorID = "15b3"

var (
	// pciNicLineRe 匹配 `lspci -nn` 的设备行：可选的 0000: 域前缀 + bus:device.function + 其余描述。
	pciNicLineRe = regexp.MustCompile(`^(?:[0-9a-fA-F]{4}:)?([0-9a-fA-F]{2}:[0-9a-fA-F]{2}\.[0-9a-fA-F]+)\s+(.*)$`)
	// cxVendorIDRe 匹配行内的 "[15b3:xxxx]" 厂商:设备 ID。
	cxVendorIDRe = regexp.MustCompile(`\[` + cxVendorID + `:[0-9a-fA-F]{4}\]`)
	// cxModelStartRe 定位型号（MTxxxx）的起点，用于在没有已知厂商前缀时切分厂商与型号。
	cxModelStartRe = regexp.MustCompile(`\bMT[0-9]{3,}`)
)

// cxVendorPrefixes 是 lspci 输出里可能出现的厂商名前缀（长的在前，优先匹配）。
var cxVendorPrefixes = []string{"Mellanox Technologies", "NVIDIA Corporation", "Mellanox", "NVIDIA"}

// unknownMeasurement 构造一个 StatusUnknown 的 real 测量值。
func unknownMeasurement(detail string) contract.Measurement {
	return contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, detail)
}

// parsePCINics 从 `lspci -nn` 输出中提取 PCI 厂商 ID 为 15b3（Mellanox/NVIDIA ConnectX）的
// 网卡功能，其它厂商的行被忽略；随后按 PCI 地址关联到 ifaces 里的网卡接口。
// 空输出/无匹配时返回空切片（非 nil）。
func parsePCINics(lspciOut string, ifaces []contract.Record) []contract.Record {
	return parsePCINicsWithAddr(lspciOut, ifaces, pciAddrFor)
}

// parsePCINicsWithAddr 与 parsePCINics 相同，但用 addrOf 解析接口名的 PCI 地址（测试可注入）。
func parsePCINicsWithAddr(lspciOut string, ifaces []contract.Record, addrOf func(string) string) []contract.Record {
	nics := []contract.Record{}

	byAddr := map[string]contract.Record{}
	for _, d := range ifaces {
		name, _ := d["name"].Value.(string)
		if name == "" || addrOf == nil {
			continue
		}
		addr := normalizePCIAddr(addrOf(name))
		if addr == "" {
			continue
		}
		byAddr[addr] = d
	}

	for _, line := range strings.Split(lspciOut, "\n") {
		m := pciNicLineRe.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		addr, rest := normalizePCIAddr(m[1]), m[2]

		idLoc := cxVendorIDRe.FindStringIndex(rest)
		if idLoc == nil {
			continue // 非 15b3 厂商，忽略
		}

		// 去掉末尾的 "[15b3:xxxx] (rev xx)"，再跳过 "Ethernet controller [0200]: " 这段类别前缀。
		desc := strings.TrimSpace(rest[:idLoc[0]])
		if i := strings.Index(desc, ": "); i >= 0 {
			desc = strings.TrimSpace(desc[i+2:])
		}
		vendor, model := splitCXVendorModel(desc)

		rec := contract.Record{
			"pci_address": contract.NewMeasurement(addr, "", "real", contract.StatusOK, ""),
			"vendor":      contract.NewMeasurement(vendor, "", "real", contract.StatusOK, ""),
		}
		if model == "" {
			rec["model"] = unknownMeasurement("无法从 lspci 解析型号")
		} else {
			rec["model"] = contract.NewMeasurement(model, "", "real", contract.StatusOK, "")
		}

		if iface, ok := byAddr[addr]; ok {
			if name, _ := iface["name"].Value.(string); name != "" {
				rec["interface"] = contract.NewMeasurement(name, "", "real", contract.StatusOK, "")
			} else {
				rec["interface"] = unknownMeasurement("未匹配到网卡接口")
			}
			if ls, ok := iface["link_speed"]; ok {
				rec["link_speed"] = ls
			} else {
				rec["link_speed"] = unknownMeasurement("接口缺少 link_speed")
			}
		} else {
			rec["interface"] = unknownMeasurement("未匹配到网卡接口")
			rec["link_speed"] = unknownMeasurement("未匹配到网卡接口")
		}

		nics = append(nics, rec)
	}
	return nics
}

// splitCXVendorModel 把 lspci 的设备描述切分为厂商与型号，
// 例如 "Mellanox Technologies MT28800 Family [ConnectX-5 Ex]" →
// ("Mellanox Technologies", "MT28800 Family [ConnectX-5 Ex]")。
func splitCXVendorModel(desc string) (vendor, model string) {
	desc = strings.TrimSpace(desc)
	for _, p := range cxVendorPrefixes {
		if len(desc) <= len(p) || !strings.EqualFold(desc[:len(p)], p) {
			continue
		}
		if rest := strings.TrimSpace(desc[len(p):]); rest != "" {
			return p, rest
		}
	}
	if loc := cxModelStartRe.FindStringIndex(desc); loc != nil && loc[0] > 0 {
		return strings.TrimSpace(desc[:loc[0]]), strings.TrimSpace(desc[loc[0]:])
	}
	return "Mellanox", desc
}

// normalizePCIAddr 把 PCI 地址统一为 pciAddrFor 的格式（去掉 0000: 域前缀，小写）。
func normalizePCIAddr(addr string) string {
	addr = strings.ToLower(strings.TrimSpace(addr))
	if i := strings.Index(addr, ":"); i >= 0 && i+1 < len(addr) && strings.Count(addr, ":") == 2 {
		return addr[i+1:] // 形如 0000:01:00.0 → 01:00.0
	}
	return addr
}

// pciCardKey 去掉功能号（最后一个 "." 之后的部分），得到 "bus:device" 作为同一张卡的 key。
func pciCardKey(addr string) string {
	if i := strings.LastIndex(addr, "."); i >= 0 {
		return addr[:i]
	}
	return addr
}

// countCXCards 统计 CX 卡数量（按 bus:device 去重，忽略功能号）与 PCI 功能数量。
func countCXCards(nics []contract.Record) (cards, funcs int) {
	cardKeys := map[string]bool{}
	funcKeys := map[string]bool{}
	for i, n := range nics {
		addr, _ := n["pci_address"].Value.(string)
		if addr == "" {
			addr = fmt.Sprintf("#%d", i) // 地址缺失时按独立功能计数
		}
		funcKeys[addr] = true
		cardKeys[pciCardKey(addr)] = true
	}
	return len(cardKeys), len(funcKeys)
}

// Collect 采集网卡信息（mock 模式返回固定样例）。
func (Network) Collect(ctx context.Context, mode contract.Mode) (*contract.Module, error) {
	if mode == contract.ModeMock {
		return &contract.Module{
			Status: contract.ModuleOK,
			Data: map[string]any{
				"interfaces": []contract.Record{
					{
						"name":           contract.NewMeasurement("enp6s0", "", "mock", contract.StatusOK, ""),
						"link_speed":     contract.NewMeasurement("1000Mb/s", "", "mock", contract.StatusOK, ""),
						"serial":         contract.NewMeasurement("48:5f:08:4d:1f:0d", "", "mock", contract.StatusOK, ""),
						"pcie_bandwidth": contract.NewMeasurement("Speed 8GT/s, Width x4", "", "mock", contract.StatusOK, ""),
						"pcie_speed":     contract.NewMeasurement("Speed 8GT/s, Width x1 (downgraded)", "", "mock", contract.StatusOK, ""),
					},
				},
				"pci_nics": []contract.Record{
					{
						"pci_address": contract.NewMeasurement("01:00.0", "", "mock", contract.StatusOK, ""),
						"model":       contract.NewMeasurement("MT28800 Family [ConnectX-5 Ex]", "", "mock", contract.StatusOK, ""),
						"vendor":      contract.NewMeasurement("Mellanox Technologies", "", "mock", contract.StatusOK, ""),
						"interface":   contract.NewMeasurement("enp6s0", "", "mock", contract.StatusOK, ""),
						"link_speed":  contract.NewMeasurement("1000Mb/s", "", "mock", contract.StatusOK, ""),
					},
				},
				"cx_count":          contract.NewMeasurement(1, "", "mock", contract.StatusOK, ""),
				"cx_function_count": contract.NewMeasurement(1, "", "mock", contract.StatusOK, ""),
			},
		}, nil
	}

	out, err := run(ctx, "ip", "-j", "link")
	if err != nil {
		return nil, err
	}
	m := parseNetwork(out)

	ifaces, _ := m.Data["interfaces"].([]contract.Record)
	if len(ifaces) > 0 {
		lspciOut, lspciErr := run(ctx, "lspci", "-vv")
		for _, d := range ifaces {
			name, _ := d["name"].Value.(string)

			if so, err := run(ctx, "ethtool", name); err == nil {
				d["link_speed"] = parseEthtoolSpeed(so)
			} else {
				d["link_speed"] = contract.NewMeasurement(nil, "", "real", contract.StatusError, err.Error())
			}

			if po, err := run(ctx, "ethtool", "-P", name); err == nil {
				d["serial"] = parsePermanentMAC(po)
			} else {
				d["serial"] = contract.NewMeasurement(nil, "", "real", contract.StatusError, err.Error())
			}

			if lspciErr == nil {
				addr := pciAddrFor(name)
				if addr == "" {
					d["pcie_bandwidth"] = contract.NewMeasurement(nil, "", "real", contract.StatusError, "未找到 "+name+" 的 PCI 地址")
					d["pcie_speed"] = contract.NewMeasurement(nil, "", "real", contract.StatusError, "未找到 "+name+" 的 PCI 地址")
					continue
				}
				bw, sp := parsePCILink(lspciOut, addr)
				d["pcie_bandwidth"] = bw
				d["pcie_speed"] = sp
			} else {
				d["pcie_bandwidth"] = contract.NewMeasurement(nil, "", "real", contract.StatusError, lspciErr.Error())
				d["pcie_speed"] = contract.NewMeasurement(nil, "", "real", contract.StatusError, lspciErr.Error())
			}
		}
	}

	// Mellanox/NVIDIA ConnectX 网卡识别（lspci -nn 的 [15b3:xxxx]）。
	nnOut, nnErr := run(ctx, "lspci", "-nn")
	if nnErr != nil {
		nnOut = ""
		m.Warnings = append(m.Warnings, "lspci -nn 执行失败: "+nnErr.Error())
	}
	nics := parsePCINics(nnOut, ifaces)
	cards, funcs := countCXCards(nics)
	m.Data["pci_nics"] = nics
	m.Data["cx_count"] = contract.NewMeasurement(cards, "", "real", contract.StatusOK, "")
	m.Data["cx_function_count"] = contract.NewMeasurement(funcs, "", "real", contract.StatusOK, "")

	return m, nil
}

// pciAddrFor 通过 /sys/class/net/<if>/device 解析网卡的 PCI 地址（去 0000: 域前缀）。
func pciAddrFor(ifname string) string {
	target, err := os.Readlink("/sys/class/net/" + ifname + "/device")
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(filepath.Base(target), "0000:")
}

var pciAddrLineRe = regexp.MustCompile(`^[0-9a-fA-F]{2}:[0-9a-fA-F]{2}\.[0-9a-fA-F]`)

// extractPCISection 从 lspci -vv 输出中切出指定 PCI 地址所在的设备段。
func extractPCISection(out, addr string) string {
	lines := strings.Split(out, "\n")
	start := -1
	for i, l := range lines {
		if strings.HasPrefix(l, addr+" ") {
			start = i
			break
		}
	}
	if start < 0 {
		return ""
	}
	var sb strings.Builder
	for i := start; i < len(lines); i++ {
		if i > start && pciAddrLineRe.MatchString(lines[i]) {
			break
		}
		sb.WriteString(lines[i])
		sb.WriteString("\n")
	}
	return sb.String()
}

var speedWidthRe = regexp.MustCompile(`Speed\s+[^,]+,\s*Width\s+[^,]+`)

// extractSpeedWidth 从 LnkCap/LnkSta 值中提取 "Speed X, Width Y" 片段。
func extractSpeedWidth(s string) string {
	return speedWidthRe.FindString(s)
}
