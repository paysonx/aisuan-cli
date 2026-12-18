package collector

import (
	"regexp"
	"strings"

	"aisuan/internal/contract"
)

// cxFirmware 是 `mlxfwmanager --query` 中一个设备的资产/固件信息。
type cxFirmware struct {
	DeviceType      string
	PartNumber      string
	Description     string
	PSID            string
	PCIDeviceName   string
	BaseGUID        string
	BaseMAC         string
	FirmwareVersion string
	PXEVersion      string
	UEFIVersion     string
}

func parseMLXFWManager(out string) map[string]cxFirmware {
	result := map[string]cxFirmware{}
	var cur *cxFirmware
	inVersions := false
	flush := func() {
		if cur == nil {
			return
		}
		name := cur.PCIDeviceName
		switch {
		case mstBDFRe.MatchString(name):
			result[normalizePCIAddr(name)] = *cur
		case strings.HasPrefix(name, "/dev/mst/"):
			result[name] = *cur
		}
		cur = nil
		inVersions = false
	}
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "Device #") {
			flush()
			cur = &cxFirmware{}
			inVersions = false
			continue
		}
		if cur == nil {
			continue
		}
		if strings.HasPrefix(line, "Versions:") {
			inVersions = true
			continue
		}
		if inVersions {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				switch strings.ToUpper(fields[0]) {
				case "FW":
					cur.FirmwareVersion = fields[1]
				case "PXE":
					cur.PXEVersion = fields[1]
				case "UEFI":
					cur.UEFIVersion = fields[1]
				}
			}
			// 版本表之后出现新的键值行时回到普通解析。
			if !strings.Contains(line, ":") {
				continue
			}
			inVersions = false
		}
		idx := strings.Index(line, ":")
		if idx < 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(line[:idx]))
		val := strings.TrimSpace(line[idx+1:])
		switch strings.ReplaceAll(key, " ", "") {
		case "devicetype":
			cur.DeviceType = val
		case "partnumber":
			cur.PartNumber = val
		case "description":
			cur.Description = val
		case "psid":
			cur.PSID = val
		case "pcidevicename":
			cur.PCIDeviceName = val
		case "baseguid":
			cur.BaseGUID = val
		case "basemac":
			cur.BaseMAC = val
		case "fw", "fwversion", "firmwareversion":
			cur.FirmwareVersion = val
		case "pxe", "pxeversion":
			cur.PXEVersion = val
		case "uefi", "uefiversion":
			cur.UEFIVersion = val
		}
	}
	flush()
	return result
}

func parseMLXConfig(out string) (p1, p2 contract.Measurement) {
	vals := map[string]string{}
	// 不同 MFT 版本会显示一列或三列，不能把截断行的 Current 当作 Next Boot。
	next := -1
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if header, ok := strings.CutPrefix(line, "Configurations:"); ok {
			next = -1
			cols := strings.Fields(header)
			for i := 0; i+1 < len(cols); i++ {
				if cols[i] == "Next" && cols[i+1] == "Boot" {
					next = i + 1
					break
				}
			}
			continue
		}
		fields := strings.Fields(strings.TrimLeft(line, "* \t"))
		if next > 0 && len(fields) > next && (fields[0] == "LINK_TYPE_P1" || fields[0] == "LINK_TYPE_P2") {
			vals[fields[0]] = fields[next]
		}
	}
	makeMeasurement := func(key string) contract.Measurement {
		if v := vals[key]; v != "" {
			return contract.NewMeasurement(v, "", "real", contract.StatusOK, "")
		}
		return unknownMeasurement("mlxconfig 未返回 " + key)
	}
	return makeMeasurement("LINK_TYPE_P1"), makeMeasurement("LINK_TYPE_P2")
}

func parseMLXLinkOperational(out string) (speed, width contract.Measurement) {
	speed = unknownMeasurement("mlxlink 未返回 Speed")
	width = unknownMeasurement("mlxlink 未返回 Width")
	inOperational := false
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "Operational Info") {
			inOperational = true
			continue
		}
		if !inOperational {
			continue
		}
		if strings.HasPrefix(line, "Supported Info") || strings.HasPrefix(line, "Troubleshooting Info") || strings.HasPrefix(line, "Tool Information") || strings.HasPrefix(line, "Physical Info") {
			break
		}
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		if val == "" {
			continue
		}
		switch {
		case strings.EqualFold(key, "Speed"):
			speed = networkValue(val)
		case strings.EqualFold(key, "Width"):
			width = networkValue(val)
		}
	}
	return speed, width
}

var mstBDFRe = regexp.MustCompile(`^(?:[0-9a-fA-F]{4}:)?[0-9a-fA-F]{2}:[0-9a-fA-F]{2}\.[0-9a-fA-F]+$`)

func parseMSTDevices(out string) map[string]string {
	result := map[string]string{}
	for _, raw := range strings.Split(out, "\n") {
		fields := strings.Fields(raw)
		bdf := ""
		dev := ""
		for _, f := range fields {
			if bdf == "" && mstBDFRe.MatchString(f) {
				bdf = f
			}
			if strings.HasPrefix(f, "/dev/mst/") {
				dev = f
			}
		}
		if bdf != "" && dev != "" {
			result[normalizePCIAddr(bdf)] = dev
		}
	}
	return result
}

// 不能只依据 15b3 计数：BlueField、VF 等也使用该厂商号。
func isConnectXPF(dev pciNetworkDevice, fw cxFirmware) bool {
	if dev.VendorID != cxVendorID || dev.VF {
		return false
	}
	model := strings.ToLower(dev.Model + " " + fw.DeviceType + " " + fw.Description)
	if strings.Contains(model, "bluefield") || strings.Contains(model, "virtual function") {
		return false
	}
	switch dev.DeviceID {
	case "1012", "1014", "1016", "1018", "101a", "101c", "101e", "1020", "1022", "1024", "a2d2", "a2d3", "a2d6", "a2dc":
		return false
	case "1011", "1013", "1015", "1017", "1019", "101b", "101d", "101f", "1021", "1023":
		return true
	}
	return strings.Contains(model, "connectx")
}

func cardIdentity(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "", "n/a", "na", "-", "unknown", "none", "not available":
		return ""
	}
	if strings.Trim(strings.TrimPrefix(s, "0x"), "0:-") == "" {
		return ""
	}
	return s
}

// 同一物理卡的资产可能分布在不同 PF 上。共享 VPD/GUID/MAC 可跨总线归并，
// 同一 PCI 槽的功能即使只有一个提供了固件信息也只计一次。
func groupCXCards(devices []pciNetworkDevice, pci map[string]contract.Record, fw map[string]cxFirmware) []contract.Record {
	// 同一槽多功能先共享身份，再按最可靠的可用标识跨槽分组。
	type identity struct{ guid, mac, sn string }
	slots := map[string]identity{}
	for _, dev := range devices {
		addr := dev.Address
		slot := pciCardKey(addr)
		id := slots[slot]
		if id.guid == "" {
			id.guid = cardIdentity(fw[addr].BaseGUID)
		}
		if id.mac == "" {
			id.mac = cardIdentity(fw[addr].BaseMAC)
		}
		if id.sn == "" {
			id.sn = cardIdentity(measurementString(pci[addr]["serial_number"]))
		}
		slots[slot] = id
	}
	groups := map[string][]string{}
	var order []string
	for _, dev := range devices {
		slot := pciCardKey(dev.Address)
		id := slots[slot]
		key := "pci:" + slot
		switch {
		case id.guid != "":
			key = "guid:" + id.guid
		case id.mac != "":
			key = "mac:" + id.mac
		case id.sn != "":
			key = "sn:" + id.sn
		}
		if len(groups[key]) == 0 {
			order = append(order, key)
		}
		groups[key] = append(groups[key], dev.Address)
	}
	cards := make([]contract.Record, 0, len(order))
	for _, key := range order {
		addrs := groups[key]
		rec := contract.Record{"pci_address": networkValue(addrs[0]), "pci_functions": networkValue(strings.Join(addrs, ", "))}
		for _, addr := range addrs {
			for _, k := range []string{"vpd_part_number", "serial_number", "revision"} {
				if rec[k].Status != contract.StatusOK {
					rec[k] = pci[addr][k]
				}
			}
			f := fw[addr]
			for k, v := range map[string]string{
				"device_type":      f.DeviceType,
				"part_number":      f.PartNumber,
				"description":      f.Description,
				"psid":             f.PSID,
				"pci_device_name":  f.PCIDeviceName,
				"base_guid":        f.BaseGUID,
				"base_mac":         f.BaseMAC,
				"firmware_version": f.FirmwareVersion,
				"pxe_version":      f.PXEVersion,
				"uefi_version":     f.UEFIVersion,
			} {
				if rec[k].Status != contract.StatusOK {
					if cardIdentity(v) == "" {
						v = ""
					}
					rec[k] = networkText(v, "mlxfwmanager 未返回 "+k)
				}
			}
		}
		cards = append(cards, rec)
	}
	return cards
}
