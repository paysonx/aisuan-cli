package contract

// ModuleField describes one displayed field of a hardware module.
//
// Key identifies the source measurement in Module.Data:
//   - "key" for a top-level measurement (e.g. "controller_model");
//   - "array.field" for a field of each record in a record array
//     (e.g. "cpus.socket");
//   - "a.x+b.y" when one rendered cell combines several measurements
//     (e.g. "gpus.pcie_gen_max+gpus.pcie_link_width_max").
//
// Derived cells use the primary source keys they aggregate (for example the
// network CX RDMA cell uses "pci_nics.rdma_device", matched through the card's
// PCI functions). The memory "计数" column is a rendered row ordinal and uses
// the synthetic key "dimms.count".
//
// Label is the exact label displayed by the CLI renderer and the Web table.
// Format is an optional display hint consumed by the Web table renderer
// (currently only "human_bytes": the numeric byte value is rendered with
// binary units B/K/M/G/T/P/E, matching the CLI humanBytes helper);
// empty means plain text.
type ModuleField struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Format string `json:"format,omitempty"`
}

// moduleSchemas lists each known module's displayed fields in the order
// internal/cli/render.go renders them (table columns, summary rows, and raw
// data sections). Keep it in sync with that renderer.
var moduleSchemas = map[string][]ModuleField{
	"cpu": {
		{"cpus.socket", "插槽", ""},
		{"cpus.model", "处理器型号", ""},
		{"cpus.manufacturer", "制造商", ""},
		{"cpus.family", "家族", ""},
		{"cpus.cores", "每路核心数", ""},
		{"cpus.threads", "每路线程数", ""},
		{"cpus.core_count", "核心总数", ""},
		{"cpus.core_enabled", "启用核心数", ""},
		{"cpus.thread_count", "线程总数", ""},
		{"cpus.thread_enabled", "启用线程数", ""},
		{"cpus.max_clock_mhz", "最高频率 (MHz)", ""},
		{"cpus.min_clock_mhz", "最低频率 (MHz)", ""},
		{"sockets", "插槽数", ""},
		{"total_cores", "总核心数", ""},
		{"total_threads", "总线程数", ""},
	},
	"memory": {
		{"dimms.locator", "槽位", ""},
		{"dimms.serial", "序列号", ""},
		{"dimms.part_number", "物料号", ""},
		{"dimms.type", "类型", ""},
		{"dimms.size", "容量", ""},
		{"dimms.configured_speed", "当前频率", ""},
		{"dimms.speed", "最大频率", ""},
		{"dimms.manufacturer", "厂商", ""},
		{"dimms.count", "计数", ""},
		{"total_modules", "已安装条数", ""},
		{"total_capacity", "总容量", ""},
	},
	"disk": {
		{"disks.name", "设备名", ""},
		{"disks.model", "型号", ""},
		{"disks.serial", "序列号", ""},
		{"disks.capacity", "容量", "human_bytes"},
		{"disks.interface", "传输接口", ""},
		{"disks.firmware", "固件版本", ""},
		{"disks.power_on_hours", "通电时间", ""},
		{"disks.power_cycles", "通电次数", ""},
		{"disks.unsafe_shutdowns", "不正常关机次数", ""},
		{"disks.temperature", "温度", ""},
		{"disks.smart_test_result", "SMART 测试结果", ""},
	},
	"network": {
		{"pci_nics.pci_address", "PCI 地址", ""},
		{"pci_nics.vendor", "厂商", ""},
		{"pci_nics.model", "型号", ""},
		{"pci_nics.interface", "网络接口", ""},
		{"pci_nics.permanent_mac", "永久 MAC", ""},
		{"pci_nics.pcie_link_cap+pci_nics.pcie_link_sta", "PCIe 链路", ""},
		{"cx_cards.pci_address", "PCI 地址", ""},
		{"cx_cards.device_type", "设备类型", ""},
		{"cx_cards.serial_number", "序列号", ""},
		{"cx_cards.part_number", "部件号", ""},
		{"cx_cards.firmware_version+cx_cards.pxe_version+cx_cards.uefi_version", "固件 / PXE / UEFI", ""},
		{"pci_nics.rdma_device", "RDMA 设备", ""},
		{"rdma_ports.speed", "网络速率", ""},
		{"rdma_ports.width", "通道宽度", ""},
		{"port_configs.link_type_p1+port_configs.link_type_p2", "下次启动协议", ""},
	},
	"gpu": {
		{"gpus.index", "GPU ID", ""},
		{"gpus.pci_bus_id", "Bus ID", ""},
		{"gpus.model", "型号", ""},
		{"gpus.architecture", "架构", ""},
		{"gpus.serial", "序列号", ""},
		{"gpus.memory", "显存", ""},
		{"gpus.power", "当前功耗", ""},
		{"gpus.current_power_limit", "当前最大功耗", ""},
		{"gpus.temperature", "温度 (°C)", ""},
		{"gpus.pcie_gen_max+gpus.pcie_link_width_max", "PCIe 最大", ""},
		{"gpus.pcie_gen_current+gpus.pcie_link_width_current", "PCIe 当前", ""},
		{"gpus.ecc_status", "ECC", ""},
		{"gpus.vbios_version", "VBIOS 版本", ""},
		{"gpus.image_version", "镜像版本", ""},
		// ECC 错误统计表的参数行（分组标题行不是字段）；顺序同 eccTreeRows。
		{"gpus.ecc_mode_current", "当前模式", ""},
		{"gpus.ecc_mode_pending", "待生效模式", ""},
		{"gpus.ecc_volatile_sram_correctable", "SRAM 可纠正错误", ""},
		{"gpus.ecc_volatile_sram_uncorrectable_parity", "SRAM 不可纠正错误（Parity）", ""},
		{"gpus.ecc_volatile_sram_uncorrectable_sec_ded", "SRAM 不可纠正错误（SEC-DED）", ""},
		{"gpus.ecc_volatile_dram_correctable", "DRAM 可纠正错误", ""},
		{"gpus.ecc_volatile_dram_uncorrectable", "DRAM 不可纠正错误", ""},
		{"gpus.ecc_aggregate_sram_correctable", "SRAM 可纠正错误", ""},
		{"gpus.ecc_aggregate_sram_uncorrectable_parity", "SRAM 不可纠正错误（Parity）", ""},
		{"gpus.ecc_aggregate_sram_uncorrectable_sec_ded", "SRAM 不可纠正错误（SEC-DED）", ""},
		{"gpus.ecc_aggregate_dram_correctable", "DRAM 可纠正错误", ""},
		{"gpus.ecc_aggregate_dram_uncorrectable", "DRAM 不可纠正错误", ""},
		{"gpus.ecc_aggregate_sram_threshold_exceeded", "SRAM 错误超过阈值", ""},
		{"gpus.ecc_aggregate_sram_sources_l2", "SRAM L2", ""},
		{"gpus.ecc_aggregate_sram_sources_sm", "SRAM SM", ""},
		{"gpus.ecc_aggregate_sram_sources_microcontroller", "SRAM 微控制器", ""},
		{"gpus.ecc_aggregate_sram_sources_pcie", "SRAM PCIe", ""},
		{"gpus.ecc_aggregate_sram_sources_other", "SRAM 其他", ""},
		{"gpus.ecc_channel_repair_pending", "待修复通道", ""},
		{"gpus.ecc_tpc_repair_pending", "待修复 TPC", ""},
		{"gpus.ecc_unrepairable_memory", "不可修复显存", ""},
		// 原始数据分区。
		{"nvlink_topology", "GPU 互联拓扑", ""},
		{"nvlink_status", "NVLink 链路状态", ""},
		{"p2p_pcie", "PCIe P2P 通信矩阵", ""},
		{"p2p_nvlink", "NVLink P2P 通信矩阵", ""},
	},
	"bmc": {
		{"controller", "控制器", ""},
		{"firmware", "固件版本", ""},
		{"sensors", "传感器", ""},
		{"sel_log", "系统事件日志（SEL）", ""},
		{"fru", "现场可更换单元（FRU）", ""},
	},
	"raid": {
		{"controller_model", "控制器型号", ""},
		{"serial_number", "序列号", ""},
		{"firmware_version", "固件版本", ""},
		{"firmware_package_build", "固件打包构建", ""},
		{"raid_level", "RAID 级别", ""},
		{"logical_drives.vd_id", "逻辑盘编号", ""},
		{"logical_drives.raid_level", "RAID 级别", ""},
		{"logical_drives.state", "状态", ""},
		{"logical_drives.size", "容量", ""},
		{"logical_drives.name", "名称", ""},
		{"physical_drives.slot", "插槽", ""},
		{"physical_drives.state", "状态", ""},
		{"physical_drives.size", "容量", ""},
		{"physical_drives.model", "型号", ""},
	},
	"oem": {
		{"server_name", "服务器名称", ""},
		{"serial", "唯一序列号", ""},
		{"server_version", "服务器版本", ""},
		{"server_vendor", "服务器厂商", ""},
		{"bios_version", "BIOS 版本", ""},
		{"bios_vendor", "BIOS 厂商", ""},
		{"bios_release_date", "发布日期", ""},
		{"board_model", "主板型号", ""},
		{"board_version", "主板版本", ""},
		{"board_serial", "主板序列号", ""},
	},
	"psu": {
		{"psus.location", "位置", ""},
		{"psus.name", "名称", ""},
		{"psus.manufacturer", "制造商", ""},
		{"psus.serial_number", "序列号", ""},
		{"psus.revision", "修订版本", ""},
		{"psus.type", "类型", ""},
		{"psus.max_power_capacity", "最大功率", ""},
		{"psus.status", "状态", ""},
		{"psus.plugged", "已接入", ""},
		{"psus.hot_replaceable", "热插拔", ""},
	},
}

// ModuleSchema returns the ordered display fields for a module.
// Each ModuleField carries Key/Label and an optional Format hint
// (only disk "disks.capacity" currently declares "human_bytes").
// Unknown module names return (nil, false); callers fall back to generic output.
func ModuleSchema(name string) ([]ModuleField, bool) {
	fields, ok := moduleSchemas[name]
	if !ok {
		return nil, false
	}
	return append([]ModuleField(nil), fields...), true
}
