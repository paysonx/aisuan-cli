package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"aisuan/internal/collector"
	"aisuan/internal/contract"
)

func runCLI(args ...string) (int, string) {
	var buf bytes.Buffer
	code := execute(args, &buf)
	return code, buf.String()
}

func TestNoArgsShowsHelp(t *testing.T) {
	code, out := runCLI()
	if code != contract.ExitOK {
		t.Fatalf("no args exit = %d, want %d; output=%s", code, contract.ExitOK, out)
	}
	for _, want := range []string{"Usage:", "Available Commands:", "check-tools", "--all", "--cpu"} {
		if !bytes.Contains([]byte(out), []byte(want)) {
			t.Errorf("help output missing %q:\n%s", want, out)
		}
	}
	if bytes.Contains([]byte(out), []byte("需指定一个查询模块")) {
		t.Errorf("no args should not print module-required error:\n%s", out)
	}
}

func TestMutuallyExclusiveQueryFlags(t *testing.T) {
	code, _ := runCLI("--cpu", "--memory")
	if code != contract.ExitError {
		t.Errorf("--cpu --memory exit = %d, want %d", code, contract.ExitError)
	}
}

func TestECCParameterRemoved(t *testing.T) {
	for _, args := range [][]string{{"--ecc"}, {"--gpu", "--ecc"}} {
		code, out := runCLI(args...)
		if code != contract.ExitError {
			t.Errorf("%v exit = %d, want %d", args, code, contract.ExitError)
		}
		if !bytes.Contains([]byte(out), []byte("--ecc")) {
			t.Errorf("%v output should mention removed flag --ecc:\n%s", args, out)
		}
	}
}

func TestAllConflictsWithSingle(t *testing.T) {
	code, _ := runCLI("--all", "--cpu")
	if code != contract.ExitError {
		t.Errorf("--all --cpu exit = %d, want %d", code, contract.ExitError)
	}
}

func TestGPUJSONMock(t *testing.T) {
	code, out := runCLI("--gpu", "--json", "--mock")
	if code != contract.ExitOK {
		t.Fatalf("--gpu --json --mock exit = %d, want 0; output=%s", code, out)
	}
	var r contract.Report
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if r.Mode != contract.ModeMock {
		t.Errorf("Mode = %q, want mock", r.Mode)
	}
	if _, ok := r.Modules["gpu"]; !ok {
		t.Errorf("Modules missing gpu")
	}
}

func TestAllJSONMock(t *testing.T) {
	code, out := runCLI("--all", "--json", "--mock")
	if code != contract.ExitOK {
		t.Fatalf("--all --json --mock exit = %d, want 0; output=%s", code, out)
	}
	var r contract.Report
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if len(r.Modules) != 9 {
		t.Errorf("len(Modules) = %d, want 9", len(r.Modules))
	}
}

func TestPSUMockOutput(t *testing.T) {
	code, out := runCLI("--psu", "--mock", "--no-pager")
	if code != contract.ExitOK {
		t.Fatalf("--psu --mock --no-pager exit = %d, want 0; output=%s", code, out)
	}
	for _, want := range []string{"=== psu ===", "SLOT", "NAME", "MANUFACTURER", "PSU1", "CRPS2700D2", "2700 W"} {
		if !bytes.Contains([]byte(out), []byte(want)) {
			t.Errorf("--psu output missing %q:\n%s", want, out)
		}
	}

	code, jsonOut := runCLI("--psu", "--mock", "--json")
	if code != contract.ExitOK {
		t.Fatalf("--psu --mock --json exit = %d, want 0; output=%s", code, jsonOut)
	}
	var r contract.Report
	if err := json.Unmarshal([]byte(jsonOut), &r); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	mod, ok := r.Modules["psu"]
	if !ok {
		t.Fatalf("Modules missing psu")
	}
	psus, ok := mod.Data["psus"].([]any)
	if !ok || len(psus) != 4 {
		t.Errorf("psu data psus = %v, want 4 records", mod.Data["psus"])
	}
}

func TestCollectReportMockSource(t *testing.T) {
	r, err := collector.CollectReport(context.Background(), contract.ModeMock, nil)
	if err != nil {
		t.Fatalf("CollectReport: %v", err)
	}
	if got := r.Modules["cpu"].Data["model"].(contract.Measurement).Source; got != "mock" {
		t.Errorf("cpu model Source = %q, want mock", got)
	}
}

func TestGPUSubcommandSections(t *testing.T) {
	cases := []struct {
		section string
		want    string
		forbid  string
	}{
		{"info", "$ nvidia-smi -q", "$ nvidia-smi -q -d ECC"},
		{"ecc", "$ nvidia-smi -q -d ECC", "$ nvidia-smi topo -m"},
		{"nvlink", "$ nvidia-smi nvlink --status", "$ nvidia-smi topo -p2p p"},
		{"topo", "$ nvidia-smi topo -m", "$ nvidia-smi nvlink --status"},
		{"p2p", "$ nvidia-smi topo -p2p p", "$ nvidia-smi -q -d ECC"},
	}
	for _, c := range cases {
		code, out := runCLI("gpu", c.section, "--mock")
		if code != contract.ExitOK {
			t.Errorf("gpu %s --mock exit = %d, want 0; output=%s", c.section, code, out)
		}
		if !bytes.Contains([]byte(out), []byte(c.want)) {
			t.Errorf("gpu %s output missing %q:\n%s", c.section, c.want, out)
		}
		if bytes.Contains([]byte(out), []byte(c.forbid)) {
			t.Errorf("gpu %s output should not contain %q:\n%s", c.section, c.forbid, out)
		}
	}
}

func TestGPUSubcommandJSONFiltersBySection(t *testing.T) {
	code, nvOut := runCLI("gpu", "nvlink", "--mock", "--json")
	if code != contract.ExitOK {
		t.Fatalf("gpu nvlink --json --mock exit = %d, want 0; output=%s", code, nvOut)
	}
	var r contract.Report
	if err := json.Unmarshal([]byte(nvOut), &r); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	mod, ok := r.Modules["gpu"]
	if !ok {
		t.Fatalf("Modules missing gpu")
	}
	raw, ok := mod.Data["nvlink_status"].(map[string]any)
	if !ok {
		t.Errorf("gpu nvlink data missing nvlink_status: %v", mod.Data)
	} else if raw["status"] != "ok" || raw["source"] != "mock" {
		t.Errorf("gpu nvlink_status = %v, want status ok/source mock", raw)
	}
	for _, key := range []string{"gpus", "nvlink_topology", "p2p_pcie", "p2p_nvlink"} {
		if _, ok := mod.Data[key]; ok {
			t.Errorf("gpu nvlink --json should not contain %q: %v", key, mod.Data)
		}
	}

	code, infoOut := runCLI("gpu", "info", "--mock", "--json")
	if code != contract.ExitOK {
		t.Fatalf("gpu info --json --mock exit = %d, want 0; output=%s", code, infoOut)
	}
	code, eccOut := runCLI("gpu", "ecc", "--mock", "--json")
	if code != contract.ExitOK {
		t.Fatalf("gpu ecc --json --mock exit = %d, want 0; output=%s", code, eccOut)
	}
	if infoOut == eccOut {
		t.Fatalf("gpu info --json and gpu ecc --json should differ")
	}

	var infoReport, eccReport contract.Report
	if err := json.Unmarshal([]byte(infoOut), &infoReport); err != nil {
		t.Fatalf("info json.Unmarshal: %v", err)
	}
	if err := json.Unmarshal([]byte(eccOut), &eccReport); err != nil {
		t.Fatalf("ecc json.Unmarshal: %v", err)
	}
	infoGPU := firstGPUJSONRecord(t, infoReport)
	eccGPU := firstGPUJSONRecord(t, eccReport)
	for _, key := range []string{"serial", "vbios_version", "image_version", "pcie_gen_max"} {
		if _, ok := infoGPU[key]; !ok {
			t.Errorf("gpu info --json missing %q", key)
		}
	}
	if _, ok := infoGPU["ecc_mode_current"]; ok {
		t.Errorf("gpu info --json should not contain ecc detail field ecc_mode_current")
	}
	for _, key := range []string{"ecc_mode_current", "ecc_volatile_sram_correctable"} {
		if _, ok := eccGPU[key]; !ok {
			t.Errorf("gpu ecc --json missing %q", key)
		}
	}
	if _, ok := eccGPU["serial"]; ok {
		t.Errorf("gpu ecc --json should not contain serial")
	}
	if _, ok := infoReport.Modules["gpu"].Data["nvlink_status"]; ok {
		t.Errorf("gpu info --json should not contain nvlink_status")
	}
	if _, ok := eccReport.Modules["gpu"].Data["nvlink_status"]; ok {
		t.Errorf("gpu ecc --json should not contain nvlink_status")
	}
}

func firstGPUJSONRecord(t *testing.T, r contract.Report) map[string]any {
	t.Helper()
	mod, ok := r.Modules["gpu"]
	if !ok {
		t.Fatalf("Modules missing gpu")
	}
	gpus, ok := mod.Data["gpus"].([]any)
	if !ok || len(gpus) == 0 {
		t.Fatalf("gpu data missing gpus: %v", mod.Data)
	}
	rec, ok := gpus[0].(map[string]any)
	if !ok {
		t.Fatalf("gpu record is not an object: %v", gpus[0])
	}
	return rec
}

func TestGPUSubcommandRejectsUnknownSection(t *testing.T) {
	code, out := runCLI("gpu", "bogus", "--mock")
	if code != contract.ExitError {
		t.Errorf("gpu bogus exit = %d, want %d; output=%s", code, contract.ExitError, out)
	}
	for _, want := range []string{"info", "nvlink", "topo", "p2p", "ecc"} {
		if !bytes.Contains([]byte(out), []byte(want)) {
			t.Errorf("unknown section error should list %q:\n%s", want, out)
		}
	}
}

func TestGPUSubcommandNoArgShowsHelp(t *testing.T) {
	code, out := runCLI("gpu")
	if code != contract.ExitOK {
		t.Fatalf("gpu no args exit = %d, want 0; output=%s", code, out)
	}
	for _, want := range []string{"info", "nvlink", "topo", "p2p", "ecc"} {
		if !bytes.Contains([]byte(out), []byte(want)) {
			t.Errorf("gpu help missing section %q:\n%s", want, out)
		}
	}
}

func TestNoPagerFlagAccepted(t *testing.T) {
	code, out := runCLI("--gpu", "--mock", "--no-pager")
	if code != contract.ExitOK {
		t.Fatalf("--gpu --mock --no-pager exit = %d, want 0; output=%s", code, out)
	}
	if !bytes.Contains([]byte(out), []byte("$ nvidia-smi --query-gpu=")) {
		t.Errorf("--no-pager output missing GPU section:\n%s", out)
	}
}
