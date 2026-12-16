package collector

import (
	"context"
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
		"index":       0,
		"model":       "NVIDIA GeForce RTX 5060 Ti",
		"pci_bus_id":  "00000000:01:00.0",
		"memory":      "16311 MiB",
		"power":       "21.81 W",
		"temperature": "30.78",
		"ecc_status":  "N/A",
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

func TestParseGPULegacyFiveColumns(t *testing.T) {
	legacy := "NVIDIA GeForce RTX 5060 Ti, 16311 MiB, 21.81 W, 30.78, [N/A]\n" +
		"NVIDIA GeForce RTX 5060 Ti, 16311 MiB, 20.00 W, 31.00, [N/A]\n"
	mod := parseGPU(legacy)

	if mod.Status != contract.ModuleOK {
		t.Fatalf("module status = %q, want ok", mod.Status)
	}
	gpus, _ := mod.Data["gpus"].([]contract.Record)
	if len(gpus) != 2 {
		t.Fatalf("gpus len = %d, want 2", len(gpus))
	}
	for i, g := range gpus {
		if g["index"].Value != i {
			t.Errorf("gpus[%d].index = %v, want row number %d", i, g["index"].Value, i)
		}
		if g["pci_bus_id"].Status != contract.StatusUnknown {
			t.Errorf("gpus[%d].pci_bus_id status = %q, want unknown", i, g["pci_bus_id"].Status)
		}
		if g["model"].Value != "NVIDIA GeForce RTX 5060 Ti" {
			t.Errorf("gpus[%d].model = %v", i, g["model"].Value)
		}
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

func TestParseECCDetail(t *testing.T) {
	correctable, uncorrectable := parseECCDetail(readTestdata(t, "nvidia-smi-q.txt"))

	if correctable.Value != "N/A" {
		t.Errorf("correctable.Value = %v, want N/A", correctable.Value)
	}
	if uncorrectable.Value != "N/A" {
		t.Errorf("uncorrectable.Value = %v, want N/A", uncorrectable.Value)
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
	c0, u0 := parseECCDetail(blocks[0].Text)
	if c0.Value != "2" || u0.Value != "0" {
		t.Errorf("blocks[0] ecc = %v/%v, want 2/0", c0.Value, u0.Value)
	}
	c1, u1 := parseECCDetail(blocks[1].Text)
	if c1.Value != "0" || u1.Value != "0" {
		t.Errorf("blocks[1] ecc = %v/%v, want 0/0", c1.Value, u1.Value)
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

	applyGPUQBlocks(gpus, reordered, true)

	if got := gpus[0]["pcie_info"].Value; got != "Gen 5, Width 8x" {
		t.Errorf("gpus[0].pcie_info = %v, want Gen 5, Width 8x", got)
	}
	if got := gpus[0]["ecc_correctable"].Value; got != "2" {
		t.Errorf("gpus[0].ecc_correctable = %v, want 2", got)
	}
	if got := gpus[0]["ecc_uncorrectable"].Value; got != "0" {
		t.Errorf("gpus[0].ecc_uncorrectable = %v, want 0", got)
	}
	if got := gpus[1]["pcie_info"].Value; got != "Gen 4, Width 16x" {
		t.Errorf("gpus[1].pcie_info = %v, want Gen 4, Width 16x", got)
	}
	if got := gpus[1]["ecc_correctable"].Value; got != "0" {
		t.Errorf("gpus[1].ecc_correctable = %v, want 0", got)
	}
	// 同一块 -q 数据不能被多张卡共用。
	if gpus[0]["pcie_info"].Value == gpus[1]["pcie_info"].Value {
		t.Errorf("both GPUs got the same pcie_info %v; block data must not be shared", gpus[0]["pcie_info"].Value)
	}
}

func TestApplyGPUQBlocksPositionalFallback(t *testing.T) {
	blocks := parseGPUQBlocks(readTestdata(t, "nvidia-smi-q-multi.txt"))

	// 旧格式 csv 没有 bus id：按位置各自认领一块，仍然不是同一块套给所有卡。
	gpus, _ := parseGPU("A, 1 MiB, 1 W, 1, [N/A]\nB, 2 MiB, 2 W, 2, [N/A]\n").Data["gpus"].([]contract.Record)
	applyGPUQBlocks(gpus, blocks, false)
	if got := gpus[0]["pcie_info"].Value; got != "Gen 5, Width 8x" {
		t.Errorf("gpus[0].pcie_info = %v, want Gen 5, Width 8x", got)
	}
	if got := gpus[1]["pcie_info"].Value; got != "Gen 4, Width 16x" {
		t.Errorf("gpus[1].pcie_info = %v, want Gen 4, Width 16x", got)
	}
	if _, ok := gpus[0]["ecc_correctable"]; ok {
		t.Errorf("ecc=false must not add ecc_correctable")
	}

	// 块比卡少：没有可认领的块的卡保持 unknown，而不是复制别的卡的数据。
	one := []gpuQBlock{blocks[0]}
	gpus2, _ := parseGPU(readTestdata(t, "nvidia-smi-multi.csv")).Data["gpus"].([]contract.Record)
	gpus2[0]["pci_bus_id"] = contract.NewMeasurement("00000000:09:00.0", "", "real", contract.StatusOK, "")
	gpus2[1]["pci_bus_id"] = contract.NewMeasurement("00000000:0A:00.0", "", "real", contract.StatusOK, "")
	applyGPUQBlocks(gpus2, one, true)
	if got := gpus2[0]["pcie_info"].Value; got != "Gen 5, Width 8x" {
		t.Errorf("gpus2[0].pcie_info = %v, want the single block by position", got)
	}
	if gpus2[1]["pcie_info"].Status != contract.StatusUnknown || gpus2[1]["pcie_info"].Value != nil {
		t.Errorf("gpus2[1].pcie_info = %+v, want unknown (block already claimed)", gpus2[1]["pcie_info"])
	}
	if gpus2[1]["ecc_correctable"].Status != contract.StatusUnknown {
		t.Errorf("gpus2[1].ecc_correctable status = %q, want unknown", gpus2[1]["ecc_correctable"].Status)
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
	if _, ok := g["ecc_correctable"]; ok {
		t.Errorf("mock without --ecc must not carry ecc_correctable")
	}
	if _, ok := g["ecc_uncorrectable"]; ok {
		t.Errorf("mock without --ecc must not carry ecc_uncorrectable")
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

func TestGPUMockECC(t *testing.T) {
	g := GPU{}
	g.SetECC(true)
	mod, err := g.Collect(context.Background(), contract.ModeMock)
	if err != nil {
		t.Fatalf("Collect(mock, ecc) err = %v", err)
	}
	gpus, _ := mod.Data["gpus"].([]contract.Record)
	if len(gpus) != 1 {
		t.Fatalf("mock gpus len = %d, want 1", len(gpus))
	}
	for _, k := range []string{"ecc_correctable", "ecc_uncorrectable"} {
		m, ok := gpus[0][k]
		if !ok {
			t.Errorf("mock with --ecc missing %q", k)
			continue
		}
		if m.Source != "mock" || m.Status != contract.StatusOK {
			t.Errorf("mock %s = %+v, want ok from mock", k, m)
		}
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
