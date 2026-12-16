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
	if len(r.Modules) != 8 {
		t.Errorf("len(Modules) = %d, want 8", len(r.Modules))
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

func TestGPUSubcommandJSONIncludesRawSections(t *testing.T) {
	code, out := runCLI("gpu", "nvlink", "--mock", "--json")
	if code != contract.ExitOK {
		t.Fatalf("gpu nvlink --json --mock exit = %d, want 0; output=%s", code, out)
	}
	var r contract.Report
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	mod, ok := r.Modules["gpu"]
	if !ok {
		t.Fatalf("Modules missing gpu")
	}
	for _, key := range []string{"nvlink_status", "nvlink_topology", "p2p_pcie", "p2p_nvlink"} {
		raw, ok := mod.Data[key].(map[string]any)
		if !ok {
			t.Errorf("gpu data missing raw measurement %q: %v", key, mod.Data[key])
			continue
		}
		if raw["status"] != "ok" || raw["source"] != "mock" {
			t.Errorf("gpu data %q = %v, want status ok/source mock", key, raw)
		}
	}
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
