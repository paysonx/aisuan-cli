package cli

import (
	"strings"
	"testing"

	"aisuan/internal/contract"
	"aisuan/internal/pdf"
	"aisuan/internal/report"
)

func measurement[V any](v V) contract.Measurement {
	return contract.NewMeasurement(v, "", "test", contract.StatusOK, "")
}

// hardwareSampleReport 构造一份覆盖九模块的采集报告，覆盖空内存槽位、GPU 链路格式化、
// 缺失模块与原始文本节。
func hardwareSampleReport() *contract.Report {
	gpu := func(index int, bus, model string) contract.Record {
		return contract.Record{
			"index":                   measurement(index),
			"pci_bus_id":              measurement(bus),
			"model":                   measurement(model),
			"architecture":            measurement("Blackwell"),
			"serial":                  measurement("SN-" + model),
			"memory":                  measurement("16311 MiB"),
			"power":                   measurement("9.23 W"),
			"current_power_limit":     measurement("180.00 W"),
			"temperature":             measurement(28.39),
			"pcie_gen_max":            measurement("5"),
			"pcie_link_width_max":     measurement("8x"),
			"pcie_gen_current":        measurement("5"),
			"pcie_link_width_current": measurement("8x"),
			"ecc_status":              measurement("N/A"),
			"vbios_version":           measurement("98.06.4E.40.88"),
			"image_version":           measurement("G005.0000.98.01"),
		}
	}
	topo := "GPU0\tGPU1\tCPU Affinity\tNUMA Affinity\tGPU NUMA ID\n" +
		"GPU0\t X \tNV4\t X \t X \t 0 \nGPU1\tNV4\t X \t X \t X \t 1 \n"
	return &contract.Report{
		SchemaVersion: "1.0",
		Mode:          contract.ModeReal,
		Modules: map[string]*contract.Module{
			"cpu": {Status: contract.ModuleOK, Data: map[string]any{
				"cpus": []contract.Record{{
					"socket": measurement("AM5"), "model": measurement("AMD Ryzen 9 9950X3D"),
					"manufacturer": measurement("AMD"), "family": measurement("Zen"),
					"cores": measurement(16), "threads": measurement(32),
					"core_count": measurement(16), "core_enabled": measurement(16),
					"thread_count": measurement(32), "thread_enabled": measurement(32),
					"max_clock_mhz": measurement(5752), "min_clock_mhz": measurement(600),
				}},
				"sockets": measurement(1), "total_cores": measurement(16), "total_threads": measurement(32),
			}},
			"memory": {Status: contract.ModuleOK, Data: map[string]any{
				"dimms": []contract.Record{
					{"locator": measurement("DIMMA1")},
					{
						"locator": measurement("DIMMA2"), "serial": measurement("00000112"),
						"part_number": measurement("VAM5UH64C32DG-CVARWM"), "type": measurement("DDR5"),
						"size": measurement("48"), "configured_speed": measurement("5600 MT/s"),
						"speed": measurement("5600 MT/s"), "manufacturer": measurement("Unknown"),
					},
					{"locator": measurement("DIMMB1")},
				},
				"total_modules": measurement(1), "total_capacity": measurement("48 GB"),
			}},
			"disk": {Status: contract.ModulePartial, Data: map[string]any{
				"disks": []contract.Record{{
					"name": measurement("nvme0n1"), "model": measurement("Lexar NQ790 1TB"),
					"serial": measurement("QHJ282R"), "capacity": measurement(int64(1000204886016)),
					"interface": measurement("nvme"), "firmware": measurement("22788"),
					"power_on_hours": measurement(325), "power_cycles": measurement(253),
					"unsafe_shutdowns": measurement(93), "temperature": measurement(31),
					"smart_test_result": measurement("PASSED"),
				}},
			}},
			"gpu": {Status: contract.ModuleOK, Data: map[string]any{
				"gpus":            []contract.Record{gpu(0, "00000000:01:00.0", "RTX 5060 Ti"), gpu(1, "00000000:02:00.0", "RTX 5060 Ti")},
				"nvlink_topology": measurement(topo),
				"p2p_pcie":        measurement("GPU0\tX\t1\nGPU1\t1\tX\n"),
			}},
			"network": {Status: contract.ModuleOK, Data: map[string]any{
				"pci_nics": []contract.Record{{
					"pci_address": measurement("0000:0a:00.0"), "vendor": measurement("Intel Corporation"),
					"model": measurement("Ethernet Controller"), "interface": measurement("eth0"),
					"permanent_mac": measurement("aa:bb:cc:dd:ee:ff"),
					"pcie_link_cap": measurement("Speed 32GT/s (ok), Width x4 (ok)"),
					"pcie_link_sta": measurement("Speed 32GT/s (ok), Width x4 (ok)"),
				}},
			}},
			"bmc":  {Status: contract.ModuleMissing},
			"raid": {Status: contract.ModuleError, Data: map[string]any{}},
			"oem": {Status: contract.ModuleOK, Data: map[string]any{
				"server_vendor": measurement("Micro-Star International Co., Ltd."),
				"board_model":   measurement("MPG X870E EDGE TI WIFI (MS-7E59)"),
				"bios_version":  measurement("1.A92"),
			}},
			"psu": {Status: contract.ModuleMissing},
		},
	}
}

func TestBuildHardwareSectionsOrderAndStatus(t *testing.T) {
	sections := buildHardwareSections(hardwareSampleReport())
	if len(sections) != len(report.ModuleOrder) {
		t.Fatalf("sections 数量 = %d，期望 %d", len(sections), len(report.ModuleOrder))
	}
	for i, m := range report.ModuleOrder {
		if sections[i].Module != m {
			t.Errorf("sections[%d].Module = %q，期望 %q", i, sections[i].Module, m)
		}
	}
	byModule := map[string]pdf.HardwareSection{}
	for _, s := range sections {
		byModule[s.Module] = s
	}
	if s := byModule["bmc"]; len(s.Tables) != 0 || s.Note == "" || !strings.Contains(s.Status, "缺失") {
		t.Errorf("bmc 缺失模块应带状态与说明: %+v", s)
	}
	if s := byModule["raid"]; s.Note == "" || len(s.Tables) != 0 {
		t.Errorf("raid 无数据模块应带说明: %+v", s)
	}
	if s := byModule["disk"]; len(s.Tables) != 1 || !strings.Contains(s.Intro, "1 块硬盘") {
		t.Errorf("disk 部分状态有数据时应输出表格: %+v", s)
	}
}

func TestBuildHardwareSectionsGPUTableMatchesCLI(t *testing.T) {
	sections := buildHardwareSections(hardwareSampleReport())
	var gpu pdf.HardwareSection
	for _, s := range sections {
		if s.Module == "gpu" {
			gpu = s
		}
	}
	if len(gpu.Tables) == 0 {
		t.Fatal("gpu 无表格")
	}
	info := gpu.Tables[0]
	wantHeaders := []string{"GPU ID", "Bus ID", "型号", "架构", "序列号", "显存", "当前功耗", "当前最大功耗", "温度 (°C)", "PCIe 最大", "PCIe 当前", "ECC", "VBIOS 版本", "镜像版本"}
	if len(info.Headers) != len(wantHeaders) {
		t.Fatalf("GPU 表头列数 = %d，期望 %d", len(info.Headers), len(wantHeaders))
	}
	for i := range wantHeaders {
		if info.Headers[i] != wantHeaders[i] {
			t.Errorf("GPU 表头[%d] = %q，期望 %q", i, info.Headers[i], wantHeaders[i])
		}
	}
	if len(info.Rows) != 2 {
		t.Fatalf("GPU 行数 = %d，期望 2", len(info.Rows))
	}
	row := info.Rows[0]
	for i, want := range []string{"0", "01:00.0", "RTX 5060 Ti", "Blackwell", "SN-RTX 5060 Ti", "16311 MiB", "9.23 W", "180.00 W", "28.39", "Gen 5 x8", "Gen 5 x8", "N/A", "98.06.4E.40.88", "G005.0000.98.01"} {
		if row[i] != want {
			t.Errorf("GPU 行[%d] = %q，期望 %q", i, row[i], want)
		}
	}
	// 首次 ECC 查询列表紧随 GPU 基本信息展示，即使 ECC 全为 N/A 或缺失也保留
	// CLI `gpu ecc` 的参数层级与行；多卡时随后出拓扑表与 P2P 矩阵。
	var titles []string
	for _, tbl := range gpu.Tables[1:] {
		titles = append(titles, tbl.Title)
	}
	if len(gpu.Tables) < 2 || !strings.HasPrefix(gpu.Tables[1].Title, "首次 ECC 查询列表") {
		t.Fatalf("GPU 基本信息下应始终有首次 ECC 查询列表: %v", titles)
	}
	ecc := gpu.Tables[1]
	wantECCHeaders := []string{"ECC 参数", "GPU0 01:00.0", "GPU1 02:00.0"}
	if len(ecc.Headers) != len(wantECCHeaders) {
		t.Fatalf("首次 ECC 列表表头 = %v", ecc.Headers)
	}
	for i := range wantECCHeaders {
		if ecc.Headers[i] != wantECCHeaders[i] {
			t.Errorf("首次 ECC 列表表头[%d] = %q，期望 %q", i, ecc.Headers[i], wantECCHeaders[i])
		}
	}
	if len(ecc.Rows) != len(eccTreeRows) {
		t.Fatalf("首次 ECC 列表行数 = %d，期望 %d", len(ecc.Rows), len(eccTreeRows))
	}
	if ecc.Rows[0][0] != "ECC 模式" || ecc.Rows[1][0] != "  当前模式" || ecc.Rows[8][0] != "    DRAM 可纠正错误" {
		t.Errorf("首次 ECC 列表应保留 CLI 参数层级与缩进: %q / %q / %q", ecc.Rows[0][0], ecc.Rows[1][0], ecc.Rows[8][0])
	}
	for i, row := range ecc.Rows {
		if eccTreeRows[i].key == "" {
			if len(row) > 1 && row[1] != "" {
				t.Errorf("分组标题行不应填值: %v", row)
			}
			continue
		}
		for j := 1; j < len(row); j++ {
			if row[j] != "-" {
				t.Errorf("缺失 ECC 字段应显示 -: %v", row)
			}
		}
	}
	var topo pdf.HardwareTable
	for _, tbl := range gpu.Tables {
		if strings.Contains(tbl.Title, "互联拓扑") {
			topo = tbl
		}
	}
	if len(topo.Rows) != 2 {
		t.Errorf("拓扑表异常: %+v", topo)
	}
	if topo.Headers[1] != "GPU0" || topo.Headers[2] != "GPU1" {
		t.Errorf("拓扑表表头异常: %v", topo.Headers)
	}
	if topo.Rows[0][2] != "NV4" || topo.Rows[1][1] != "NV4" {
		t.Errorf("拓扑表数据异常: %v", topo.Rows)
	}
}

func TestBuildHardwareSectionsMemorySkipsEmptySlots(t *testing.T) {
	sections := buildHardwareSections(hardwareSampleReport())
	var mem pdf.HardwareSection
	for _, s := range sections {
		if s.Module == "memory" {
			mem = s
		}
	}
	if len(mem.Tables) != 1 {
		t.Fatalf("memory 表格数 = %d，期望 1", len(mem.Tables))
	}
	tbl := mem.Tables[0]
	if len(tbl.Rows) != 1 {
		t.Fatalf("memory 行数 = %d，期望 1（跳过 2 个空槽位）", len(tbl.Rows))
	}
	if tbl.Rows[0][0] != "DIMMA2" || tbl.Rows[0][4] != "48" {
		t.Errorf("memory 行内容异常: %v", tbl.Rows[0])
	}
	if !strings.Contains(mem.Intro, "3 个内存槽位") || !strings.Contains(mem.Intro, "1 个已安装") {
		t.Errorf("memory 说明异常: %q", mem.Intro)
	}
	if len(tbl.Footers) != 2 || tbl.Footers[0][0] != "已安装条数" || tbl.Footers[1][1] != "48 GB" {
		t.Errorf("memory 汇总行异常: %v", tbl.Footers)
	}
}

func TestBuildHardwareSectionsBMCLimitedStatus(t *testing.T) {
	rep := hardwareSampleReport()
	rep.Modules["bmc"] = &contract.Module{
		Status: contract.ModuleLimited,
		Data: map[string]any{
			"controller": measurement(""),
			"firmware":   measurement(""),
		},
		Warnings: []string{"BMC 未识别（检测受限）：ipmitool mc info 失败: Could not open device"},
	}
	sections := buildHardwareSections(rep)
	var bmc pdf.HardwareSection
	for _, s := range sections {
		if s.Module == "bmc" {
			bmc = s
		}
	}
	if bmc.Status != "BMC 未识别（检测受限）" {
		t.Errorf("bmc.Status = %q，期望 BMC 未识别（检测受限）", bmc.Status)
	}
	if !strings.Contains(bmc.Note, "BMC 未识别（检测受限）") || !strings.Contains(bmc.Note, "不判定为异常") {
		t.Errorf("bmc.Note 应说明检测受限且不计异常: %q", bmc.Note)
	}
}

func TestBuildHardwareSectionsBMCMissingTool(t *testing.T) {
	rep := hardwareSampleReport()
	rep.Modules["bmc"] = &contract.Module{
		Status:   contract.ModuleMissing,
		Warnings: []string{"缺少 ipmitool：未安装 ipmitool，无法采集 BMC 信息"},
		Data: map[string]any{
			"controller": contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "缺少 ipmitool，无法采集 BMC 信息"),
		},
	}
	sections := buildHardwareSections(rep)
	var bmc pdf.HardwareSection
	for _, s := range sections {
		if s.Module == "bmc" {
			bmc = s
		}
	}
	if bmc.Status != "缺失（缺少 ipmitool）" {
		t.Errorf("bmc.Status = %q，期望 缺失（缺少 ipmitool）", bmc.Status)
	}
	if !strings.Contains(bmc.Note, "缺少 ipmitool") || !strings.Contains(bmc.Note, "不判定为异常") {
		t.Errorf("bmc.Note 应说明缺少 ipmitool 且不计异常: %q", bmc.Note)
	}
}

func TestBuildHardwareSectionsCPUAndNetwork(t *testing.T) {
	sections := buildHardwareSections(hardwareSampleReport())
	byModule := map[string]pdf.HardwareSection{}
	for _, s := range sections {
		byModule[s.Module] = s
	}
	cpu := byModule["cpu"].Tables[0]
	if len(cpu.Headers) != 12 || len(cpu.Footers) != 3 || cpu.Footers[0][1] != "1" {
		t.Errorf("CPU 表结构异常: headers=%d footers=%v", len(cpu.Headers), cpu.Footers)
	}
	net := byModule["network"]
	if len(net.Tables) != 1 || net.Tables[0].Title != "基础网卡" || !strings.Contains(net.Intro, "未检测到 CX 智能网卡") {
		t.Errorf("network 表结构异常: intro=%q tables=%+v", net.Intro, net.Tables)
	}
	nic := net.Tables[0].Rows[0]
	if nic[0] != "0000:0a:00.0" || nic[1] != "Intel" || nic[5] != "Gen5 x4 / Gen5 x4" {
		t.Errorf("基础网卡行内容异常: %v", nic)
	}
}

func TestBuildHardwareSectionsEmptyReport(t *testing.T) {
	if got := buildHardwareSections(nil); got != nil {
		t.Errorf("nil 报告应返回 nil，得到 %d 节", len(got))
	}
	sections := buildHardwareSections(&contract.Report{Modules: map[string]*contract.Module{}})
	if len(sections) != len(report.ModuleOrder) {
		t.Fatalf("空报告仍应输出九模块占位，得到 %d", len(sections))
	}
	for _, s := range sections {
		if len(s.Tables) != 0 || s.Note == "" {
			t.Errorf("空报告模块应仅有说明: %+v", s)
		}
	}
}
