package collector

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"aisuan/internal/contract"
)

type Network struct{}

func (Network) Name() string            { return "network" }
func (Network) RequiredTools() []string { return []string{"ip", "ethtool"} }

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
			},
		}, nil
	}

	out, err := run(ctx, "ip", "-j", "link")
	if err != nil {
		return nil, err
	}
	m := parseNetwork(out)

	ifaces, _ := m.Data["interfaces"].([]contract.Record)
	if len(ifaces) == 0 {
		return m, nil
	}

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
