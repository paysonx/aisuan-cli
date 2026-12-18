package collector

import (
	"regexp"
	"strconv"
	"strings"

	"aisuan/internal/contract"
)

var (
	ibCAHeader   = regexp.MustCompile(`^CA\s+['"]?([^'"\s:]+)['"]?:?$`)
	ibPortHeader = regexp.MustCompile(`^Port\s+([0-9]+):$`)
)

// 只识别 CA 和数字端口标题，避免把 CA type 或空的 Port GUID 当作新记录。
func parseIBStat(out string) ([]contract.Record, []contract.Record) {
	devices, ports := []contract.Record{}, []contract.Record{}
	var device, port contract.Record
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if m := ibCAHeader.FindStringSubmatch(line); m != nil && m[1] != "type" {
			device = contract.Record{
				"rdma_device": networkValue(m[1]),
				"port_count":  unknownMeasurement("ibstat 未返回 Number of ports"),
				"node_guid":   unknownMeasurement("ibstat 未返回 Node GUID"),
			}
			devices = append(devices, device)
			port = nil
			continue
		}
		if device == nil {
			continue
		}
		if m := ibPortHeader.FindStringSubmatch(line); m != nil {
			port = contract.Record{
				"rdma_device":    device["rdma_device"],
				"port":           networkValue(m[1]),
				"port_guid":      unknownMeasurement("ibstat 未返回 Port GUID"),
				"link_layer":     unknownMeasurement("ibstat 未返回 Link layer"),
				"state":          unknownMeasurement("ibstat 未返回 State"),
				"physical_state": unknownMeasurement("ibstat 未返回 Physical state"),
			}
			ports = append(ports, port)
			continue
		}
		key, val, ok := strings.Cut(line, ":")
		val = strings.TrimSpace(val)
		if !ok || val == "" {
			continue
		}
		key = strings.TrimSpace(key)
		if port == nil {
			switch key {
			case "Number of ports":
				if n, err := strconv.Atoi(val); err == nil && n >= 0 {
					device["port_count"] = networkValue(n)
				}
			case "Node GUID":
				device["node_guid"] = networkValue(val)
			}
			continue
		}
		switch key {
		case "Port GUID":
			port["port_guid"] = networkValue(val)
		case "Link layer":
			port["link_layer"] = networkValue(val)
		case "State":
			port["state"] = networkValue(val)
		case "Physical state":
			port["physical_state"] = networkValue(val)
		}
	}
	return devices, ports
}
