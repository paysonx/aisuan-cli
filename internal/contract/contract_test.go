package contract

import (
	"encoding/json"
	"testing"
)

func TestStatusConstants(t *testing.T) {
	cases := []struct {
		got  Status
		want string
	}{
		{StatusOK, "ok"},
		{StatusUnknown, "unknown"},
		{StatusNoDevice, "no_device"},
		{StatusUnsupported, "unsupported"},
		{StatusError, "error"},
	}
	for _, c := range cases {
		if string(c.got) != c.want {
			t.Errorf("status %q != %q", c.got, c.want)
		}
	}
}

func TestModuleStatusConstants(t *testing.T) {
	cases := []struct {
		got  ModuleStatus
		want string
	}{
		{ModuleOK, "ok"},
		{ModulePartial, "partial"},
		{ModuleMissing, "missing"},
		{ModuleUnsupported, "unsupported"},
		{ModuleLimited, "limited"},
		{ModuleError, "error"},
	}
	for _, c := range cases {
		if string(c.got) != c.want {
			t.Errorf("module status %q != %q", c.got, c.want)
		}
	}
}

func TestExitCodes(t *testing.T) {
	if ExitOK != 0 || ExitError != 1 || ExitPartial != 2 {
		t.Errorf("exit codes wrong: %d %d %d", ExitOK, ExitError, ExitPartial)
	}
}

func TestCanTransition(t *testing.T) {
	cases := []struct {
		from, to TaskStatus
		want     bool
	}{
		{TaskPending, TaskRunning, true},
		{TaskRunning, TaskCompleted, true},
		{TaskCompleted, TaskRunning, false},
		{TaskRunning, TaskPending, false},
	}
	for _, c := range cases {
		if got := CanTransition(c.from, c.to); got != c.want {
			t.Errorf("CanTransition(%q, %q) = %v, want %v", c.from, c.to, got, c.want)
		}
	}
}

func TestCanReviewTransition(t *testing.T) {
	cases := []struct {
		from, to ReviewStatus
		want     bool
	}{
		{ReviewPending, ReviewApproved, true},
		{ReviewApproved, ReviewPending, false},
	}
	for _, c := range cases {
		if got := CanReviewTransition(c.from, c.to); got != c.want {
			t.Errorf("CanReviewTransition(%q, %q) = %v, want %v", c.from, c.to, got, c.want)
		}
	}
}

func TestLabels(t *testing.T) {
	if StatusOK.Label() != "正常" {
		t.Errorf("StatusOK.Label() = %q, want 正常", StatusOK.Label())
	}
	if StatusNoDevice.Label() != "无设备" {
		t.Errorf("StatusNoDevice.Label() = %q, want 无设备", StatusNoDevice.Label())
	}
}

func TestNewMeasurement(t *testing.T) {
	ok := NewMeasurement("x", "", "", StatusOK, "")
	if ok.Value != "x" {
		t.Errorf("ok measurement Value = %v, want x", ok.Value)
	}
	err := NewMeasurement(0, "", "", StatusError, "boom")
	if err.Value != nil {
		t.Errorf("error measurement Value = %v, want nil", err.Value)
	}
	if err.Status != StatusError {
		t.Errorf("error measurement Status = %q, want error", err.Status)
	}
}

func TestModuleUnsupportedLabel(t *testing.T) {
	if ModuleUnsupported.Label() != "不支持" {
		t.Errorf("ModuleUnsupported.Label() = %q, want 不支持", ModuleUnsupported.Label())
	}
}

func TestReportRunDirJSON(t *testing.T) {
	orig := Report{
		SchemaVersion: "1",
		Mode:          ModeMock,
		RunDir:        "20261224T191300Z-abcd1234",
		Modules:       map[string]*Module{},
	}
	b, err := json.Marshal(orig)
	if err != nil {
		t.Fatalf("json.Marshal(Report): %v", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatalf("json.Unmarshal raw: %v", err)
	}
	if _, ok := raw["run_dir"]; !ok {
		t.Errorf("marshaled report missing run_dir: %s", b)
	}
	var got Report
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("json.Unmarshal(Report): %v", err)
	}
	if got.RunDir != orig.RunDir {
		t.Errorf("RunDir roundtrip = %q, want %q", got.RunDir, orig.RunDir)
	}
	if got.SchemaVersion != orig.SchemaVersion || got.Mode != orig.Mode {
		t.Errorf("existing report fields changed: %+v", got)
	}

	empty, err := json.Marshal(Report{})
	if err != nil {
		t.Fatalf("json.Marshal(empty Report): %v", err)
	}
	var emptyRaw map[string]json.RawMessage
	if err := json.Unmarshal(empty, &emptyRaw); err != nil {
		t.Fatalf("json.Unmarshal empty raw: %v", err)
	}
	if _, ok := emptyRaw["run_dir"]; ok {
		t.Errorf("empty RunDir should be omitted: %s", empty)
	}

	var legacy Report
	if err := json.Unmarshal([]byte(`{"schema_version":"1","mode":"mock","modules":{}}`), &legacy); err != nil {
		t.Fatalf("json.Unmarshal legacy report: %v", err)
	}
	if legacy.RunDir != "" {
		t.Errorf("legacy report RunDir = %q, want empty", legacy.RunDir)
	}
}

func TestModuleFieldJSON(t *testing.T) {
	b, err := json.Marshal(ModuleField{Key: "cpus.socket", Label: "插槽"})
	if err != nil {
		t.Fatalf("json.Marshal(ModuleField): %v", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatalf("json.Unmarshal(ModuleField): %v", err)
	}
	if len(raw) != 2 || raw["key"] != "cpus.socket" || raw["label"] != "插槽" {
		t.Errorf("ModuleField JSON = %s, want {\"key\":\"cpus.socket\",\"label\":\"插槽\"}", b)
	}
}

func TestModuleSchemaCoverage(t *testing.T) {
	cases := []struct {
		name       string
		count      int
		firstKey   string
		firstLabel string
		lastKey    string
		lastLabel  string
	}{
		{"cpu", 15, "cpus.socket", "插槽", "total_threads", "总线程数"},
		{"memory", 11, "dimms.locator", "槽位", "total_capacity", "总容量"},
		{"disk", 11, "disks.name", "设备名", "disks.smart_test_result", "SMART 测试结果"},
		{"network", 15, "pci_nics.pci_address", "PCI 地址", "port_configs.link_type_p1+port_configs.link_type_p2", "下次启动协议"},
		{"gpu", 39, "gpus.index", "GPU ID", "p2p_nvlink", "NVLink P2P 通信矩阵"},
		{"bmc", 5, "controller", "控制器", "fru", "现场可更换单元（FRU）"},
		{"raid", 14, "controller_model", "控制器型号", "physical_drives.model", "型号"},
		{"oem", 10, "server_name", "服务器名称", "board_serial", "主板序列号"},
		{"psu", 10, "psus.location", "位置", "psus.hot_replaceable", "热插拔"},
	}
	for _, c := range cases {
		fields, ok := ModuleSchema(c.name)
		if !ok {
			t.Errorf("ModuleSchema(%q) ok = false, want true", c.name)
			continue
		}
		if len(fields) != c.count {
			t.Errorf("ModuleSchema(%q) len = %d, want %d", c.name, len(fields), c.count)
		}
		if len(fields) == 0 {
			continue
		}
		if fields[0].Key != c.firstKey || fields[0].Label != c.firstLabel {
			t.Errorf("ModuleSchema(%q) first = %+v, want %s/%s", c.name, fields[0], c.firstKey, c.firstLabel)
		}
		last := fields[len(fields)-1]
		if last.Key != c.lastKey || last.Label != c.lastLabel {
			t.Errorf("ModuleSchema(%q) last = %+v, want %s/%s", c.name, last, c.lastKey, c.lastLabel)
		}
		seen := make(map[string]bool, len(fields))
		for i, f := range fields {
			if f.Key == "" || f.Label == "" {
				t.Errorf("ModuleSchema(%q)[%d] has empty key or label: %+v", c.name, i, f)
			}
			if seen[f.Key] {
				t.Errorf("ModuleSchema(%q) duplicate key %q", c.name, f.Key)
			}
			seen[f.Key] = true
		}
	}
}

func TestModuleFieldFormatDiskCapacity(t *testing.T) {
	modules := []string{"cpu", "memory", "disk", "network", "gpu", "bmc", "raid", "oem", "psu"}
	formats := map[string]string{}
	for _, name := range modules {
		fields, ok := ModuleSchema(name)
		if !ok {
			t.Fatalf("ModuleSchema(%q) ok = false", name)
		}
		for _, f := range fields {
			b, err := json.Marshal(f)
			if err != nil {
				t.Fatalf("json.Marshal(%+v): %v", f, err)
			}
			var raw map[string]any
			if err := json.Unmarshal(b, &raw); err != nil {
				t.Fatalf("json.Unmarshal(%s): %v", b, err)
			}
			if format, ok := raw["format"]; ok {
				formats[name+"."+f.Key] = format.(string)
			}
		}
	}
	if got := formats["disk.disks.capacity"]; got != "human_bytes" {
		t.Errorf("disks.capacity format = %q, want human_bytes", got)
	}
	for key, format := range formats {
		if key != "disk.disks.capacity" {
			t.Errorf("%s 不应声明 format，得到 %q", key, format)
		}
	}
}

func TestModuleSchemaReturnsCopy(t *testing.T) {
	original, ok := ModuleSchema("cpu")
	if !ok || len(original) == 0 {
		t.Fatalf("ModuleSchema(cpu) = (%v, %v), want non-empty ok fields", original, ok)
	}
	first := original[0]
	original[0] = ModuleField{Key: "mutated", Label: "被修改"}
	again, ok := ModuleSchema("cpu")
	if !ok || len(again) == 0 {
		t.Fatalf("ModuleSchema(cpu) second call = (%v, %v), want non-empty ok fields", again, ok)
	}
	if again[0] != first {
		t.Errorf("ModuleSchema(cpu)[0] after mutating returned slice = %+v, want %+v (must return a defensive copy)", again[0], first)
	}
}

func mustModuleSchema(t *testing.T, name string) []ModuleField {
	t.Helper()
	fields, ok := ModuleSchema(name)
	if !ok {
		t.Fatalf("ModuleSchema(%q) ok = false, want true", name)
	}
	return fields
}

func TestModuleSchemaOrder(t *testing.T) {
	cpu := mustModuleSchema(t, "cpu")
	if len(cpu) != 15 {
		t.Fatalf("ModuleSchema(cpu) len = %d, want 15", len(cpu))
	}
	if cpu[12].Key != "sockets" || cpu[12].Label != "插槽数" ||
		cpu[13].Key != "total_cores" || cpu[13].Label != "总核心数" ||
		cpu[14].Key != "total_threads" || cpu[14].Label != "总线程数" {
		t.Errorf("cpu footer fields = %+v, want sockets/total_cores/total_threads in order", cpu[12:])
	}
	mem := mustModuleSchema(t, "memory")
	if len(mem) != 11 {
		t.Fatalf("ModuleSchema(memory) len = %d, want 11", len(mem))
	}
	if mem[8].Key != "dimms.count" || mem[8].Label != "计数" {
		t.Errorf("memory[8] = %+v, want dimms.count/计数", mem[8])
	}
	if mem[9].Key != "total_modules" || mem[9].Label != "已安装条数" ||
		mem[10].Key != "total_capacity" || mem[10].Label != "总容量" {
		t.Errorf("memory footer fields = %+v", mem[9:])
	}
	net := mustModuleSchema(t, "network")
	if len(net) != 15 {
		t.Fatalf("ModuleSchema(network) len = %d, want 15", len(net))
	}
	if net[5].Key != "pci_nics.pcie_link_cap+pci_nics.pcie_link_sta" || net[5].Label != "PCIe 链路" {
		t.Errorf("network[5] = %+v", net[5])
	}
	if net[6].Key != "cx_cards.pci_address" || net[6].Label != "PCI 地址" {
		t.Errorf("network[6] = %+v, want CX table starts here", net[6])
	}
	gpu := mustModuleSchema(t, "gpu")
	if len(gpu) != 39 {
		t.Fatalf("ModuleSchema(gpu) len = %d, want 39", len(gpu))
	}
	if gpu[9].Key != "gpus.pcie_gen_max+gpus.pcie_link_width_max" || gpu[9].Label != "PCIe 最大" {
		t.Errorf("gpu[9] = %+v", gpu[9])
	}
	if gpu[14].Key != "gpus.ecc_mode_current" || gpu[14].Label != "当前模式" {
		t.Errorf("gpu[14] = %+v, want ECC table starts here", gpu[14])
	}
	if gpu[35].Key != "nvlink_topology" || gpu[35].Label != "GPU 互联拓扑" ||
		gpu[36].Key != "nvlink_status" || gpu[36].Label != "NVLink 链路状态" ||
		gpu[37].Key != "p2p_pcie" || gpu[37].Label != "PCIe P2P 通信矩阵" ||
		gpu[38].Key != "p2p_nvlink" || gpu[38].Label != "NVLink P2P 通信矩阵" {
		t.Errorf("gpu raw section fields = %+v", gpu[35:])
	}
	raid := mustModuleSchema(t, "raid")
	if len(raid) != 14 {
		t.Fatalf("ModuleSchema(raid) len = %d, want 14", len(raid))
	}
	if raid[5].Key != "logical_drives.vd_id" || raid[5].Label != "逻辑盘编号" ||
		raid[10].Key != "physical_drives.slot" || raid[10].Label != "插槽" {
		t.Errorf("raid section boundaries wrong: [5]=%+v [10]=%+v", raid[5], raid[10])
	}
}

func TestModuleSchemaUnknown(t *testing.T) {
	for _, name := range []string{"", "CPU", "unknown", "bogus"} {
		fields, ok := ModuleSchema(name)
		if ok || fields != nil {
			t.Errorf("ModuleSchema(%q) = (%v, %v), want (nil, false)", name, fields, ok)
		}
	}
}
