package collector

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aisuan/internal/contract"
)

func TestParseGPU(t *testing.T) {
	mod := parseGPU(readTestdata(t, "nvidia-smi.csv"))

	if mod.Status != contract.ModuleOK {
		t.Fatalf("module status = %q, want ok", mod.Status)
	}
	gpus, ok := mod.Data["gpus"].([]contract.Record)
	if !ok || len(gpus) != 1 {
		t.Fatalf("gpus = %v, want 1 record", mod.Data["gpus"])
	}
	g := gpus[0]
	want := map[string]any{
		"index":               0,
		"model":               "NVIDIA GeForce RTX 5060 Ti",
		"pci_bus_id":          "00000000:01:00.0",
		"serial":              "0",
		"memory":              "16311 MiB",
		"power":               "21.81 W",
		"current_power_limit": "180.00 W",
		"temperature":         "30.78",
		"vbios_version":       "98.06.4E.40.88",
		"ecc_status":          "N/A",
	}
	for k, w := range want {
		m, ok := g[k]
		if !ok {
			t.Errorf("g[%q] missing", k)
			continue
		}
		if m.Value != w {
			t.Errorf("g[%q].Value = %v (%T), want %v (%T)", k, m.Value, m.Value, w, w)
		}
		if m.Status != contract.StatusOK {
			t.Errorf("g[%q].Status = %q, want ok", k, m.Status)
		}
		if m.Source != "real" {
			t.Errorf("g[%q].Source = %q, want real", k, m.Source)
		}
	}
	if _, ok := g["nvlink_topology"]; ok {
		t.Errorf("per-GPU nvlink_topology should be removed (module level only)")
	}
	pcie := g["pcie_info"]
	if pcie.Status != contract.StatusUnknown || pcie.Value != nil {
		t.Errorf("pcie_info = %+v, want unknown with nil value", pcie)
	}
	for _, k := range []string{"image_version", "pcie_gen_max", "pcie_gen_current", "pcie_link_width_max", "pcie_link_width_current"} {
		if m := g[k]; m.Status != contract.StatusUnknown || m.Value != nil {
			t.Errorf("g[%q] = %+v, want unknown with nil value before -q merge", k, m)
		}
	}
}

func TestParseGPUMulti(t *testing.T) {
	mod := parseGPU(readTestdata(t, "nvidia-smi-multi.csv"))

	if mod.Status != contract.ModuleOK {
		t.Fatalf("module status = %q, want ok", mod.Status)
	}
	gpus, _ := mod.Data["gpus"].([]contract.Record)
	if len(gpus) != 2 {
		t.Fatalf("gpus len = %d, want 2", len(gpus))
	}
	wantIdx := []int{0, 1}
	wantBus := []string{"00000000:01:00.0", "00000000:02:00.0"}
	for i, g := range gpus {
		if g["index"].Value != wantIdx[i] {
			t.Errorf("gpus[%d].index = %v (%T), want %d", i, g["index"].Value, g["index"].Value, wantIdx[i])
		}
		if g["pci_bus_id"].Value != wantBus[i] {
			t.Errorf("gpus[%d].pci_bus_id = %v, want %s", i, g["pci_bus_id"].Value, wantBus[i])
		}
	}
}

func TestParseGPURejectsWrongColumnCount(t *testing.T) {
	legacy := "NVIDIA GeForce RTX 5060 Ti, 16311 MiB, 21.81 W, 30.78, [N/A]\n"
	mod := parseGPU(legacy)
	if mod.Status != contract.ModuleError {
		t.Fatalf("module status = %q, want error for 5-column csv", mod.Status)
	}
	if len(mod.Warnings) == 0 || !strings.Contains(mod.Warnings[0], "csv") {
		t.Errorf("warnings = %v, want csv column warning", mod.Warnings)
	}
}

func TestParseGPUNoDevices(t *testing.T) {
	for _, in := range []string{"No devices were found", "", "   \n"} {
		mod := parseGPU(in)
		if mod.Status != contract.ModuleMissing {
			t.Fatalf("parseGPU(%q) status = %q, want missing", in, mod.Status)
		}
		gpus, _ := mod.Data["gpus"].([]contract.Record)
		if len(gpus) != 0 {
			t.Errorf("parseGPU(%q) gpus len = %d, want 0", in, len(gpus))
		}
	}
}

func TestParsePCIeInfo(t *testing.T) {
	info := parsePCIeInfo(readTestdata(t, "nvidia-smi-q.txt"))

	if info.Status != contract.StatusOK {
		t.Fatalf("info.Status = %q, want ok (%q)", info.Status, info.Detail)
	}
	if info.Value != "Gen 5, Width 8x" {
		t.Errorf("info.Value = %v, want Gen 5, Width 8x", info.Value)
	}
}

func TestParseGPUQBlocks(t *testing.T) {
	blocks := parseGPUQBlocks(readTestdata(t, "nvidia-smi-q-multi.txt"))

	if len(blocks) != 2 {
		t.Fatalf("blocks len = %d, want 2", len(blocks))
	}
	wantBus := []string{"00000000:01:00.0", "00000000:02:00.0"}
	for i, b := range blocks {
		if b.BusID != wantBus[i] {
			t.Errorf("blocks[%d].BusID = %q, want %q", i, b.BusID, wantBus[i])
		}
		if strings.Contains(b.Text, "NVSMI LOG") {
			t.Errorf("blocks[%d] should not contain the header before the first GPU block", i)
		}
	}
	// 每块卡只带自己的数据。
	if got := parsePCIeInfo(blocks[0].Text); got.Value != "Gen 5, Width 8x" {
		t.Errorf("blocks[0] pcie = %v, want Gen 5, Width 8x", got.Value)
	}
	if got := parsePCIeInfo(blocks[1].Text); got.Value != "Gen 4, Width 16x" {
		t.Errorf("blocks[1] pcie = %v, want Gen 4, Width 16x", got.Value)
	}
}

func TestParseGPUQBlocksNoHeader(t *testing.T) {
	if blocks := parseGPUQBlocks(readTestdata(t, "nvidia-smi-q.txt")); len(blocks) != 1 {
		t.Fatalf("blocks len = %d, want 1", len(blocks))
	}
	if blocks := parseGPUQBlocks("    Product Name : X\n    Bus Id : 00000000:01:00.0\n"); len(blocks) != 0 {
		t.Errorf("blocks = %d, want 0 when there is no GPU header line", len(blocks))
	}
}

func TestApplyGPUQBlocksMatchesByBusID(t *testing.T) {
	gpus, _ := parseGPU(readTestdata(t, "nvidia-smi-multi.csv")).Data["gpus"].([]contract.Record)
	// 把 -q 块顺序反过来、并把 domain 改写成 4 位，确认是按 bus id 而不是位置匹配。
	blocks := parseGPUQBlocks(readTestdata(t, "nvidia-smi-q-multi.txt"))
	if len(blocks) != 2 {
		t.Fatalf("blocks len = %d, want 2", len(blocks))
	}
	reordered := []gpuQBlock{
		{BusID: "0000:02:00.0", Text: blocks[1].Text},
		{BusID: "0000:01:00.0", Text: blocks[0].Text},
	}

	applyGPUQBlocks(gpus, reordered)

	if got := gpus[0]["pcie_info"].Value; got != "Gen 5, Width 8x" {
		t.Errorf("gpus[0].pcie_info = %v, want Gen 5, Width 8x", got)
	}
	if got := gpus[1]["pcie_info"].Value; got != "Gen 4, Width 16x" {
		t.Errorf("gpus[1].pcie_info = %v, want Gen 4, Width 16x", got)
	}
	wantSplit := []struct {
		key    string
		first  any
		second any
	}{
		{"pcie_gen_max", "5", "5"},
		{"pcie_gen_current", "5", "4"},
		{"pcie_link_width_max", "8x", "16x"},
		{"pcie_link_width_current", "8x", "16x"},
		{"architecture", "Blackwell", "Blackwell"},
		{"image_version", "G005.0000.98.01", "G005.0000.98.02"},
	}
	for _, w := range wantSplit {
		if got := gpus[0][w.key].Value; got != w.first {
			t.Errorf("gpus[0][%q] = %v, want %v", w.key, got, w.first)
		}
		if got := gpus[1][w.key].Value; got != w.second {
			t.Errorf("gpus[1][%q] = %v, want %v", w.key, got, w.second)
		}
	}
	if _, ok := gpus[0]["ecc_mode_current"]; ok {
		t.Errorf("applyGPUQBlocks must not add ECC fields")
	}
	// 同一块 -q 数据不能被多张卡共用。
	if gpus[0]["pcie_info"].Value == gpus[1]["pcie_info"].Value {
		t.Errorf("both GPUs got the same pcie_info %v; block data must not be shared", gpus[0]["pcie_info"].Value)
	}
}

func TestApplyGPUQBlocksPositionalFallback(t *testing.T) {
	blocks := parseGPUQBlocks(readTestdata(t, "nvidia-smi-q-multi.txt"))
	gpus, _ := parseGPU(readTestdata(t, "nvidia-smi-multi.csv")).Data["gpus"].([]contract.Record)
	gpus[0]["pci_bus_id"] = contract.NewMeasurement("00000000:09:00.0", "", "real", contract.StatusOK, "")
	gpus[1]["pci_bus_id"] = contract.NewMeasurement("00000000:0A:00.0", "", "real", contract.StatusOK, "")
	applyGPUQBlocks(gpus, blocks)
	if got := gpus[0]["pcie_info"].Value; got != "Gen 5, Width 8x" {
		t.Errorf("gpus[0].pcie_info = %v, want Gen 5, Width 8x", got)
	}
	if got := gpus[1]["pcie_info"].Value; got != "Gen 4, Width 16x" {
		t.Errorf("gpus[1].pcie_info = %v, want Gen 4, Width 16x", got)
	}

	// 块比卡少：没有可认领的块的卡保持 unknown，而不是复制别的卡的数据。
	one := []gpuQBlock{blocks[0]}
	gpus2, _ := parseGPU(readTestdata(t, "nvidia-smi-multi.csv")).Data["gpus"].([]contract.Record)
	gpus2[0]["pci_bus_id"] = contract.NewMeasurement("00000000:09:00.0", "", "real", contract.StatusOK, "")
	gpus2[1]["pci_bus_id"] = contract.NewMeasurement("00000000:0A:00.0", "", "real", contract.StatusOK, "")
	applyGPUQBlocks(gpus2, one)
	if got := gpus2[0]["pcie_info"].Value; got != "Gen 5, Width 8x" {
		t.Errorf("gpus2[0].pcie_info = %v, want the single block by position", got)
	}
	if gpus2[1]["pcie_info"].Status != contract.StatusUnknown || gpus2[1]["pcie_info"].Value != nil {
		t.Errorf("gpus2[1].pcie_info = %+v, want unknown (block already claimed)", gpus2[1]["pcie_info"])
	}
}

func TestNormalizeGPUBusID(t *testing.T) {
	cases := []struct {
		a, b string
		same bool
	}{
		{"00000000:01:00.0", "0000:01:00.0", true},
		{"00000000:01:00.0", "00000000:01:00.0", true},
		{"00000000:0A:00.0", "00000000:0a:00.0", true},
		{"00000000:01:00.0", "00000000:02:00.0", false},
		{"", "00000000:01:00.0", false},
	}
	for _, c := range cases {
		if got := gpuBusIDMatch(c.a, c.b); got != c.same {
			t.Errorf("gpuBusIDMatch(%q, %q) = %v, want %v", c.a, c.b, got, c.same)
		}
	}
}

func TestGPUMetadata(t *testing.T) {
	c := GPU{}
	if c.Name() != "gpu" {
		t.Errorf("Name() = %q, want gpu", c.Name())
	}
	if !contains(c.RequiredTools(), "nvidia-smi") {
		t.Errorf("RequiredTools() missing nvidia-smi")
	}
}

func TestGPUMock(t *testing.T) {
	mod, err := (GPU{}).Collect(context.Background(), contract.ModeMock)
	if err != nil {
		t.Fatalf("Collect(mock) err = %v", err)
	}
	if mod.Status != contract.ModuleOK {
		t.Errorf("mock module status = %q, want ok", mod.Status)
	}
	gpus, _ := mod.Data["gpus"].([]contract.Record)
	if len(gpus) != 1 {
		t.Fatalf("mock gpus len = %d, want 1", len(gpus))
	}
	g := gpus[0]
	model := g["model"]
	if model.Source != "mock" {
		t.Errorf("mock model.Source = %q, want mock", model.Source)
	}
	if g["index"].Value != 0 || g["index"].Source != "mock" {
		t.Errorf("mock index = %+v, want 0 from mock", g["index"])
	}
	if g["pci_bus_id"].Value != "00000000:01:00.0" || g["pci_bus_id"].Source != "mock" {
		t.Errorf("mock pci_bus_id = %+v, want 00000000:01:00.0 from mock", g["pci_bus_id"])
	}
	if _, ok := g["nvlink_topology"]; ok {
		t.Errorf("mock per-GPU nvlink_topology should be removed (module level only)")
	}
	for _, k := range []string{
		"serial", "current_power_limit", "vbios_version", "image_version",
		"pcie_gen_max", "pcie_gen_current", "pcie_link_width_max", "pcie_link_width_current",
	} {
		m, ok := g[k]
		if !ok {
			t.Errorf("mock GPU missing field %q", k)
			continue
		}
		if m.Source != "mock" || m.Status != contract.StatusOK {
			t.Errorf("mock %s = %+v, want ok from mock", k, m)
		}
	}
	for _, k := range []string{
		"ecc_mode_current", "ecc_mode_pending",
		"ecc_volatile_dram_correctable", "ecc_volatile_dram_uncorrectable",
		"ecc_aggregate_dram_correctable", "ecc_aggregate_dram_uncorrectable",
	} {
		m, ok := g[k]
		if !ok {
			t.Errorf("mock GPU missing ECC field %q", k)
			continue
		}
		if m.Source != "mock" || m.Status != contract.StatusOK {
			t.Errorf("mock %s = %+v, want ok from mock", k, m)
		}
	}

	topo, ok := mod.Data["nvlink_topology"].(contract.Measurement)
	if !ok {
		t.Fatalf("module-level nvlink_topology missing: %v", mod.Data)
	}
	if topo.Status != contract.StatusOK || topo.Source != "mock" {
		t.Errorf("mock nvlink_topology = %+v, want ok from mock", topo)
	}
	text, _ := topo.Value.(string)
	if !strings.Contains(text, "GPU0") || !strings.Contains(text, "Legend") {
		t.Errorf("mock nvlink_topology value = %q, want a GPU0 row and a Legend section", text)
	}
}

func TestGPUTopoFixtureShape(t *testing.T) {
	// 渲染端按 "含 GPU0 且含制表符的表头行 + GPU 行 + Legend 段" 解析拓扑矩阵。
	topo := readTestdata(t, "nvidia-smi-topo-multi.txt")
	var header, row, legend bool
	for _, line := range strings.Split(topo, "\n") {
		t := strings.TrimSpace(line)
		switch {
		case !header && strings.Contains(t, "GPU0") && strings.Contains(line, "\t"):
			header = true
		case header && strings.HasPrefix(t, "GPU0"):
			row = true
		case strings.HasPrefix(t, "Legend"):
			legend = true
		}
	}
	if !header || !row || !legend {
		t.Errorf("topo fixture shape: header=%v row=%v legend=%v", header, row, legend)
	}
}

func TestGPUCommandMeasurement(t *testing.T) {
	ok := rawCommandMeasurement(
		"nvidia-smi nvlink --status",
		"GPU 00000000:01:00.0\n\tLink 0: 26.562 GB/s\n",
		nil,
		"real",
	)
	if ok.Status != contract.StatusOK || ok.Source != "real" {
		t.Fatalf("ok measurement = %+v, want ok/real", ok)
	}
	if text, _ := ok.Value.(string); !strings.Contains(text, "Link 0: 26.562 GB/s") {
		t.Errorf("ok value = %v, want raw output trimmed", ok.Value)
	}

	unsupported := rawCommandMeasurement(
		"nvidia-smi nvlink --status",
		"Device does not have or support Nvlink\n",
		nil,
		"real",
	)
	if unsupported.Status != contract.StatusUnsupported {
		t.Errorf("unsupported status = %q, want unsupported", unsupported.Status)
	}
	if unsupported.Value != nil {
		t.Errorf("unsupported value = %v, want nil", unsupported.Value)
	}
	if !strings.Contains(unsupported.Detail, "Device does not have or support Nvlink") {
		t.Errorf("unsupported detail = %q, want raw message", unsupported.Detail)
	}

	failed := rawCommandMeasurement("nvidia-smi nvlink --status", "", errors.New("nvidia-smi: boom"), "real")
	if failed.Status != contract.StatusUnknown || failed.Value != nil {
		t.Errorf("failed measurement = %+v, want unknown with nil value", failed)
	}
	if !strings.Contains(failed.Detail, "boom") {
		t.Errorf("failed detail = %q, want error text", failed.Detail)
	}

	empty := rawCommandMeasurement("nvidia-smi topo -p2p p", " \n", nil, "real")
	if empty.Status != contract.StatusUnknown {
		t.Errorf("empty output status = %q, want unknown", empty.Status)
	}
}

func TestGPUMockIncludesRawSections(t *testing.T) {
	mod, err := (GPU{}).Collect(context.Background(), contract.ModeMock)
	if err != nil {
		t.Fatalf("Collect(mock) err = %v", err)
	}
	for _, key := range []string{"nvlink_status", "p2p_pcie", "p2p_nvlink"} {
		m, ok := mod.Data[key].(contract.Measurement)
		if !ok {
			t.Errorf("mock missing %q measurement: %v", key, mod.Data[key])
			continue
		}
		if m.Status != contract.StatusOK || m.Source != "mock" {
			t.Errorf("mock %s = %+v, want ok/mock", key, m)
		}
		if text, _ := m.Value.(string); strings.TrimSpace(text) == "" {
			t.Errorf("mock %s value = %v, want non-empty raw text", key, m.Value)
		}
	}
}

func TestGPUPostStressMockSkipsTopology(t *testing.T) {
	mod, err := (GPU{PostStress: true}).Collect(context.Background(), contract.ModeMock)
	if err != nil {
		t.Fatalf("Collect(mock post-stress) err = %v", err)
	}
	if mod.Status != contract.ModuleOK {
		t.Fatalf("post-stress mock status = %q, want ok", mod.Status)
	}
	for _, key := range []string{"nvlink_status", "nvlink_topology", "p2p_pcie", "p2p_nvlink"} {
		if _, ok := mod.Data[key]; ok {
			t.Errorf("post-stress mock should not contain %q", key)
		}
	}
	gpus, _ := mod.Data["gpus"].([]contract.Record)
	if len(gpus) != 1 {
		t.Fatalf("post-stress mock gpus len = %d, want 1", len(gpus))
	}
	if _, ok := gpus[0]["ecc_mode_current"]; !ok {
		t.Errorf("post-stress mock must keep ECC fields")
	}
}

func TestGPUPostStressRealSkipsTopologyCommands(t *testing.T) {
	dir := t.TempDir()
	writeFixture := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatalf("write fixture %s: %v", name, err)
		}
		return p
	}
	csvPath := writeFixture("nvidia-smi.csv", readTestdata(t, "nvidia-smi.csv"))
	qPath := writeFixture("nvidia-smi-q.txt", readTestdata(t, "nvidia-smi-q.txt"))
	eccPath := writeFixture("nvidia-smi-ecc.txt", readTestdata(t, "nvidia-smi-ecc.txt"))
	logPath := filepath.Join(dir, "args.log")
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$*\" >> " + logPath + "\n" +
		"case \"$*\" in\n" +
		"  *--query-gpu*) /bin/cat " + csvPath + " ;;\n" +
		"  \"-q\") /bin/cat " + qPath + " ;;\n" +
		"  \"-q -d ECC\") /bin/cat " + eccPath + " ;;\n" +
		"  *) echo \"unexpected args: $*\" >&2; exit 1 ;;\n" +
		"esac\n"
	if err := os.WriteFile(filepath.Join(dir, "nvidia-smi"), []byte(script), 0o755); err != nil {
		t.Fatalf("write fake nvidia-smi: %v", err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))

	mod, err := (GPU{PostStress: true}).Collect(context.Background(), contract.ModeReal)
	if err != nil {
		t.Fatalf("Collect(real post-stress) err = %v", err)
	}
	if mod.Status != contract.ModuleOK {
		t.Fatalf("post-stress real status = %q, want ok (warnings=%v)", mod.Status, mod.Warnings)
	}
	for _, key := range []string{"nvlink_status", "nvlink_topology", "p2p_pcie", "p2p_nvlink"} {
		if _, ok := mod.Data[key]; ok {
			t.Errorf("post-stress real should not contain %q", key)
		}
	}
	logged, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read args log: %v", err)
	}
	argsLog := string(logged)
	if !strings.Contains(argsLog, "-q -d ECC") {
		t.Errorf("post-stress must still query ECC, args log:\n%s", argsLog)
	}
	for _, forbidden := range []string{"topo", "nvlink", "p2p"} {
		if strings.Contains(argsLog, forbidden) {
			t.Errorf("post-stress should not call %q, args log:\n%s", forbidden, argsLog)
		}
	}
}
