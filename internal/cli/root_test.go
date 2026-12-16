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
