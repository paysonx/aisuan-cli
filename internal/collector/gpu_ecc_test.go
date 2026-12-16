package collector

import (
	"testing"

	"aisuan/internal/contract"
)

func TestParseECCBlockSingle(t *testing.T) {
	rec := parseECCBlock(readTestdata(t, "nvidia-smi-ecc.txt"))

	want := map[string]string{
		"ecc_mode_current":                           "N/A",
		"ecc_mode_pending":                           "N/A",
		"ecc_volatile_sram_correctable":              "N/A",
		"ecc_volatile_sram_uncorrectable_parity":     "N/A",
		"ecc_volatile_sram_uncorrectable_sec_ded":    "N/A",
		"ecc_volatile_dram_correctable":              "N/A",
		"ecc_volatile_dram_uncorrectable":            "N/A",
		"ecc_aggregate_sram_correctable":             "N/A",
		"ecc_aggregate_sram_uncorrectable_parity":    "N/A",
		"ecc_aggregate_sram_uncorrectable_sec_ded":   "N/A",
		"ecc_aggregate_dram_correctable":             "N/A",
		"ecc_aggregate_dram_uncorrectable":           "N/A",
		"ecc_aggregate_sram_threshold_exceeded":      "N/A",
		"ecc_aggregate_sram_sources_l2":              "N/A",
		"ecc_aggregate_sram_sources_sm":              "N/A",
		"ecc_aggregate_sram_sources_microcontroller": "N/A",
		"ecc_aggregate_sram_sources_pcie":            "N/A",
		"ecc_aggregate_sram_sources_other":           "N/A",
		"ecc_channel_repair_pending":                 "No",
		"ecc_tpc_repair_pending":                     "No",
		"ecc_unrepairable_memory":                    "N/A",
	}
	for k, w := range want {
		m, ok := rec[k]
		if !ok {
			t.Errorf("ecc[%q] missing", k)
			continue
		}
		if m.Value != w {
			t.Errorf("ecc[%q].Value = %v, want %v", k, m.Value, w)
		}
		if m.Status != contract.StatusOK || m.Source != "real" {
			t.Errorf("ecc[%q] = %+v, want ok/real", k, m)
		}
	}
}

func TestParseECCBlockMulti(t *testing.T) {
	blocks := parseGPUQBlocks(readTestdata(t, "nvidia-smi-ecc-multi.txt"))
	if len(blocks) != 2 {
		t.Fatalf("blocks len = %d, want 2", len(blocks))
	}
	first := parseECCBlock(blocks[0].Text)
	if first["ecc_mode_current"].Value != "Enabled" {
		t.Errorf("block[0] ecc_mode_current = %v, want Enabled", first["ecc_mode_current"].Value)
	}
	if first["ecc_volatile_dram_correctable"].Value != "2" {
		t.Errorf("block[0] volatile dram correctable = %v, want 2", first["ecc_volatile_dram_correctable"].Value)
	}
	if first["ecc_aggregate_dram_correctable"].Value != "7" {
		t.Errorf("block[0] aggregate dram correctable = %v, want 7", first["ecc_aggregate_dram_correctable"].Value)
	}
	if first["ecc_aggregate_dram_uncorrectable"].Value != "1" {
		t.Errorf("block[0] aggregate dram uncorrectable = %v, want 1", first["ecc_aggregate_dram_uncorrectable"].Value)
	}
	for k, want := range map[string]string{
		"ecc_aggregate_sram_sources_l2":              "1",
		"ecc_aggregate_sram_sources_sm":              "2",
		"ecc_aggregate_sram_sources_microcontroller": "0",
		"ecc_aggregate_sram_sources_pcie":            "0",
		"ecc_aggregate_sram_sources_other":           "3",
	} {
		if first[k].Value != want {
			t.Errorf("block[0] %s = %v, want %s", k, first[k].Value, want)
		}
	}
	second := parseECCBlock(blocks[1].Text)
	if second["ecc_aggregate_dram_correctable"].Value != "0" {
		t.Errorf("block[1] aggregate dram correctable = %v, want 0", second["ecc_aggregate_dram_correctable"].Value)
	}
	if second["ecc_aggregate_sram_sources_l2"].Status != contract.StatusUnknown || second["ecc_aggregate_sram_sources_l2"].Value != nil {
		t.Errorf("block[1] without SRAM Sources section should be unknown: %+v", second["ecc_aggregate_sram_sources_l2"])
	}
}

func TestApplyGPUECCBlocksMatchesByBusID(t *testing.T) {
	gpus, _ := parseGPU(readTestdata(t, "nvidia-smi-multi.csv")).Data["gpus"].([]contract.Record)
	blocks := parseGPUQBlocks(readTestdata(t, "nvidia-smi-ecc-multi.txt"))
	if len(blocks) != 2 {
		t.Fatalf("blocks len = %d, want 2", len(blocks))
	}
	reordered := []gpuQBlock{
		{BusID: "0000:02:00.0", Text: blocks[1].Text},
		{BusID: "0000:01:00.0", Text: blocks[0].Text},
	}

	applyGPUECCBlocks(gpus, reordered)

	if got := gpus[0]["ecc_volatile_dram_correctable"].Value; got != "2" {
		t.Errorf("gpus[0] volatile dram correctable = %v, want 2", got)
	}
	if got := gpus[0]["ecc_aggregate_dram_uncorrectable"].Value; got != "1" {
		t.Errorf("gpus[0] aggregate dram uncorrectable = %v, want 1", got)
	}
	if got := gpus[1]["ecc_aggregate_dram_correctable"].Value; got != "0" {
		t.Errorf("gpus[1] aggregate dram correctable = %v, want 0", got)
	}
	if gpus[0]["ecc_aggregate_dram_uncorrectable"].Value == gpus[1]["ecc_aggregate_dram_uncorrectable"].Value {
		t.Errorf("both GPUs share the same ECC value; blocks must match by bus id")
	}
}

func TestApplyGPUECCBlocksUnmatchedUnknown(t *testing.T) {
	gpus, _ := parseGPU(readTestdata(t, "nvidia-smi-multi.csv")).Data["gpus"].([]contract.Record)
	blocks := parseGPUQBlocks(readTestdata(t, "nvidia-smi-ecc-multi.txt"))

	// 两张卡的 bus id 都不在块里，只有一个块：第一张按位置兜底，第二张为 unknown。
	gpus[0]["pci_bus_id"] = contract.NewMeasurement("00000000:09:00.0", "", "real", contract.StatusOK, "")
	gpus[1]["pci_bus_id"] = contract.NewMeasurement("00000000:0A:00.0", "", "real", contract.StatusOK, "")
	applyGPUECCBlocks(gpus, blocks[:1])

	if gpus[0]["ecc_volatile_dram_correctable"].Value != "2" {
		t.Errorf("gpus[0] should claim the single block by position, got %v", gpus[0]["ecc_volatile_dram_correctable"].Value)
	}
	if gpus[1]["ecc_mode_current"].Status != contract.StatusUnknown || gpus[1]["ecc_mode_current"].Value != nil {
		t.Errorf("gpus[1] ecc_mode_current = %+v, want unknown nil", gpus[1]["ecc_mode_current"])
	}
}
