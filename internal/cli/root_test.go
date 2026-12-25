package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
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

func TestNoModuleFlagRequiresSelection(t *testing.T) {
	code, out := runCLI("--mock", "--json")
	if code != contract.ExitError {
		t.Errorf("--mock --json exit = %d, want %d", code, contract.ExitError)
	}
	if !bytes.Contains([]byte(out), []byte("需指定一个查询模块")) {
		t.Errorf("--mock --json output should mention missing module selection:\n%s", out)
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

func TestRAIDControllerDetection(t *testing.T) {
	for _, tc := range []struct {
		name, script, label string
		status              contract.ModuleStatus
	}{
		{"not found", "echo 'Status = Failure'\necho 'Description = Controller 0 not found'\nexit 1", "[未检测到 RAID 卡]", contract.ModuleMissing},
		{"empty output", "exit 0", "[未检测到 RAID 卡]", contract.ModuleMissing},
		{"tool missing", "", "storcli64 未安装", contract.ModuleError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("PATH", dir)
			if tc.script != "" {
				if err := os.WriteFile(dir+"/storcli64", []byte("#!/bin/sh\n"+tc.script+"\n"), 0755); err != nil {
					t.Fatal(err)
				}
			}
			_, text := runCLI("--raid")
			if !strings.Contains(text, tc.label) || (tc.status == contract.ModuleMissing && strings.Contains(text, "[失败]")) {
				t.Errorf("--raid want %s, got %s", tc.label, text)
			}
			_, out := runCLI("--raid", "--json")
			var r contract.Report
			if err := json.Unmarshal([]byte(out), &r); err != nil {
				t.Fatal(err)
			}
			if m := r.Modules["raid"]; m == nil || m.Status != tc.status {
				t.Errorf("want RAID status %s, got %+v", tc.status, m)
			}
		})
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
	var r struct {
		Modules map[string]struct {
			Data struct {
				GPUs []contract.Record `json:"gpus"`
			} `json:"data"`
		} `json:"modules"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if len(r.Modules) != 9 {
		t.Errorf("len(Modules) = %d, want 9", len(r.Modules))
	}
	gpus := r.Modules["gpu"].Data.GPUs
	if len(gpus) == 0 {
		t.Fatal("JSON has no GPU records")
	}
	if got := gpus[0]["ecc_status"].Value; got != "Enabled" {
		t.Errorf("JSON ECC status = %q, want Enabled", got)
	}
	if strings.Contains(out, "\x1b") || strings.Contains(out, `\u001b`) || strings.Contains(out, "已启用") {
		t.Error("JSON contains terminal display formatting")
	}
}

func TestPSUMockOutput(t *testing.T) {
	code, out := runCLI("--psu", "--mock", "--no-pager")
	if code != contract.ExitOK {
		t.Fatalf("--psu --mock --no-pager exit = %d, want 0; output=%s", code, out)
	}
	for _, want := range []string{"══════ 电源信息（PSU）══════", "位置", "名称", "制造商", "PSU1", "CRPS2700D2", "2700 W"} {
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

func TestChineseMockTables(t *testing.T) {
	code, out := runCLI("--all", "--mock", "--no-pager")
	if code != contract.ExitOK {
		t.Fatalf("--all --mock exit = %d, want 0; output=%s", code, out)
	}
	hasInOrder(t, out,
		"\x1b[1;93m══════ 带外管理信息（BMC）══════\x1b[0m",
		"\x1b[1;93m══════ 处理器信息（CPU）══════\x1b[0m",
		"\x1b[1;93m══════ 磁盘信息（Disk）══════\x1b[0m",
		"\x1b[1;93m══════ 显卡信息（GPU）══════\x1b[0m",
		"\x1b[1;93m══════ 内存信息（Memory）══════\x1b[0m",
		"\x1b[1;93m══════ 网卡信息（Network）══════\x1b[0m",
		"\x1b[1;93m══════ 服务器 OEM 信息（OEM）══════\x1b[0m",
		"\x1b[1;93m══════ 电源信息（PSU）══════\x1b[0m",
		"\x1b[1;93m══════ 阵列卡信息（RAID）══════\x1b[0m",
	)
	// Network 共两个分区，各一张表。
	tablesPerModule := []int{1, 1, 1, 3, 1, 2, 1, 1, 3}
	modules := strings.Split(stripANSI(out), "══════ ")
	if len(modules)-1 != len(tablesPerModule) {
		t.Fatalf("found %d modules, want %d", len(modules)-1, len(tablesPerModule))
	}
	for i, module := range modules[1:] {
		if got := strings.Count(module, "\n┌"); got != tablesPerModule[i] {
			title, _, _ := strings.Cut(module, "══════")
			t.Errorf("%s contains %d tables, want %d", title, got, tablesPerModule[i])
		}
	}
	width := 0
	for i, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "┌") {
			if width != 0 {
				t.Errorf("line %d starts a table before the previous table ended", i+1)
			}
			width = visibleWidth(line)
			continue
		}
		if width == 0 {
			continue
		}
		if got := visibleWidth(line); got != width {
			t.Errorf("table line %d visible width = %d, want %d: %s", i+1, got, width, line)
		}
		if strings.HasPrefix(line, "└") {
			width = 0
		}
	}
	if width != 0 {
		t.Error("last table has no bottom border")
	}
}

func TestGPUSubcommandSections(t *testing.T) {
	const title = "══════ 显卡信息（GPU）══════"
	code, full := runCLI("--gpu", "--mock")
	if code != contract.ExitOK {
		t.Fatalf("--gpu --mock exit = %d, want 0; output=%s", code, full)
	}
	cases := []struct {
		section string
		want    []string
		// styled 为每个分区：标题后紧跟的若干命令行。
		styled [][]string
		forbid string
	}{
		{"info", []string{"── GPU 基本信息 ──", "$ nvidia-smi --query-gpu=", "$ nvidia-smi -q"},
			[][]string{{"── GPU 基本信息 ──", "$ nvidia-smi --query-gpu=index,name,pci.bus_id,serial,memory.total,power.draw,power.limit,temperature.gpu,vbios_version,ecc.mode.current --format=csv,noheader", "$ nvidia-smi -q"}}, "$ nvidia-smi -q -d ECC"},
		{"ecc", []string{"── ECC 错误统计 ──", "$ nvidia-smi -q -d ECC"},
			[][]string{{"── ECC 错误统计 ──", "$ nvidia-smi -q -d ECC"}}, "$ nvidia-smi topo -m"},
		{"nvlink", []string{"── NVLink 链路状态 ──", "$ nvidia-smi nvlink --status"},
			[][]string{{"── NVLink 链路状态 ──", "$ nvidia-smi nvlink --status"}}, "$ nvidia-smi topo -p2p p"},
		{"topo", []string{"── GPU 互联拓扑 ──", "$ nvidia-smi topo -m"},
			[][]string{{"── GPU 互联拓扑 ──", "$ nvidia-smi topo -m"}}, "$ nvidia-smi nvlink --status"},
		{"p2p", []string{"── PCIe P2P 通信矩阵 ──", "$ nvidia-smi topo -p2p p", "── NVLink P2P 通信矩阵 ──", "$ nvidia-smi topo -p2p n"},
			[][]string{
				{"── PCIe P2P 通信矩阵 ──", "$ nvidia-smi topo -p2p p"},
				{"── NVLink P2P 通信矩阵 ──", "$ nvidia-smi topo -p2p n"},
			}, "$ nvidia-smi -q -d ECC"},
	}
	for _, c := range cases {
		t.Run(c.section, func(t *testing.T) {
			code, out := runCLI("gpu", c.section, "--mock")
			if code != contract.ExitOK {
				t.Fatalf("gpu %s --mock exit = %d, want 0; output=%s", c.section, code, out)
			}
			hasInOrder(t, stripANSI(out), append([]string{title}, c.want...)...)
			if strings.Contains(out, c.forbid) {
				t.Errorf("gpu %s output should not contain %q:\n%s", c.section, c.forbid, out)
			}
			moduleLine, body, _ := strings.Cut(out, "\n")
			fullModuleLine, _, _ := strings.Cut(full, "\n")
			if moduleLine != fullModuleLine || !strings.Contains(full, body) {
				t.Errorf("gpu %s differs from the matching section of --gpu:\n%s", c.section, out)
			}
			for _, group := range c.styled {
				want := "\x1b[1;96m" + group[0] + "\x1b[0m\n"
				for _, command := range group[1:] {
					want += "\x1b[90m" + command + "\x1b[0m\n"
				}
				hasInOrder(t, out, want)
			}
			if strings.Contains(out, "原始命令") {
				t.Errorf("gpu %s output should not contain 原始命令:\n%s", c.section, out)
			}
		})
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
	for _, key := range []string{"architecture", "serial", "vbios_version", "image_version", "pcie_gen_max"} {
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

func TestGPUSectionDiagnostics(t *testing.T) {
	data := gpuSectionTestData()
	gpu := data["gpus"].([]contract.Record)[0]
	gpu["ecc_mode_current"] = contract.NewMeasurement(nil, "", "real", contract.StatusError, "ECC detail")
	gpu["ecc_mode_pending"] = contract.NewMeasurement(nil, "", "real", contract.StatusError, "ECC leaf only")
	data["nvlink_topology"] = contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "未采集 nvidia-smi topo -m")
	data["p2p_pcie"] = contract.NewMeasurement(nil, "", "real", contract.StatusError, "P2P detail")
	data["nvlink_status"] = contract.NewMeasurement(nil, "", "real", contract.StatusUnknown, "NVLink detail")
	mod := &contract.Module{
		Status: contract.ModulePartial,
		Data:   data,
		Warnings: []string{
			"nvidia-smi -q 失败: PCIe detail",
			"nvidia-smi -q -d ECC 失败: ECC detail",
			"nvidia-smi topo -m 失败: Topo detail",
			"nvidia-smi nvlink --status 失败: NVLink detail",
			"GPU collection warning",
		},
	}
	for _, c := range []struct {
		section string
		allowed []string
		forbid  []string
	}{
		{"info", []string{"PCIe detail"}, []string{"ECC detail", "ECC leaf only", "NVLink detail", "P2P detail", "Topo detail"}},
		{"ecc", []string{"ECC detail", "ECC leaf only"}, []string{"PCIe detail", "NVLink detail", "P2P detail", "Topo detail"}},
		{"nvlink", []string{"NVLink detail"}, []string{"ECC detail", "ECC leaf only", "PCIe detail", "P2P detail", "Topo detail"}},
		{"topo", []string{"Topo detail"}, []string{"ECC detail", "ECC leaf only", "NVLink detail", "PCIe detail", "P2P detail", "未采集 nvidia-smi topo -m"}},
		{"p2p", []string{"P2P detail"}, []string{"ECC detail", "ECC leaf only", "NVLink detail", "PCIe detail", "Topo detail"}},
	} {
		t.Run(c.section, func(t *testing.T) {
			var buf bytes.Buffer
			renderGPUModuleSection(&buf, mod, c.section)
			out := buf.String()
			for _, reason := range append(c.allowed, "GPU collection warning") {
				if n := strings.Count(out, reason); n != 1 {
					t.Errorf("reason %q appeared %d times:\n%s", reason, n, out)
				}
			}
			for _, reason := range c.forbid {
				if strings.Contains(out, reason) {
					t.Errorf("unrelated reason %q appeared:\n%s", reason, out)
				}
			}
		})
	}
	full := renderOne(t, "gpu", mod)
	for _, reason := range []string{"ECC detail", "ECC leaf only", "NVLink detail", "PCIe detail", "Topo detail", "P2P detail", "GPU collection warning"} {
		if n := strings.Count(full, reason); n != 1 {
			t.Errorf("full GPU report shows %q %d times:\n%s", reason, n, full)
		}
	}

	// Data from a different failed command can be the only data available.
	mod.Status = contract.ModuleError
	mod.Data = map[string]any{"nvlink_status": data["nvlink_status"]}
	var buf bytes.Buffer
	renderGPUModuleSection(&buf, mod, "info")
	if strings.Contains(buf.String(), "NVLink detail") {
		t.Errorf("failed module leaked unrelated diagnostics:\n%s", buf.String())
	}
}

func TestOEMMockOutput(t *testing.T) {
	code, out := runCLI("--oem", "--mock", "--no-pager")
	if code != contract.ExitOK {
		t.Fatalf("--oem --mock --no-pager exit = %d, want 0; output=%s", code, out)
	}
	for _, want := range []string{
		"══════ 服务器 OEM 信息（OEM）══════",
		"服务器名称", "唯一序列号", "服务器版本", "服务器厂商",
		"BIOS 版本", "BIOS 厂商", "发布日期",
		"主板型号", "主板版本", "主板序列号",
		"MOCK-SERVER", "MOCK-BOARD",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("--oem output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "UUID") {
		t.Errorf("--oem output should not contain UUID:\n%s", out)
	}

	code, jsonOut := runCLI("--oem", "--mock", "--json")
	if code != contract.ExitOK {
		t.Fatalf("--oem --mock --json exit = %d, want 0; output=%s", code, jsonOut)
	}
	var r contract.Report
	if err := json.Unmarshal([]byte(jsonOut), &r); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	mod, ok := r.Modules["oem"]
	if !ok {
		t.Fatalf("Modules missing oem")
	}
	if _, ok := r.Modules["motherboard"]; ok {
		t.Errorf("Modules should not include motherboard")
	}
	if _, ok := mod.Data["uuid"]; ok {
		t.Errorf("oem data should not include uuid: %v", mod.Data)
	}

	code, oldOut := runCLI("--motherboard", "--mock")
	if code != contract.ExitError {
		t.Errorf("--motherboard exit = %d, want %d; output=%s", code, contract.ExitError, oldOut)
	}
}
