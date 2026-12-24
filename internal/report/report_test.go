package report

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"aisuan/internal/collector"
	"aisuan/internal/contract"
)

func TestExtractSheetItemsTableDriven(t *testing.T) {
	rep := &contract.Report{
		SchemaVersion: "1.0",
		Mode:          contract.ModeReal,
		Device:        contract.DeviceInfo{Identity: "SN-001", Hostname: "node-a", OS: "Linux", CollectedAt: "2026-12-22T12:00:00Z"},
		Modules: map[string]*contract.Module{
			"cpu": {Status: contract.ModuleOK, Data: map[string]any{
				"model": contract.NewMeasurement("Xeon 8592+", "", "lscpu", contract.StatusOK, ""),
			}},
			"gpu": {Status: contract.ModuleOK, Data: map[string]any{
				"gpus": []contract.Record{
					{
						"model":       contract.NewMeasurement("GPU-A", "", "nvidia-smi", contract.StatusOK, ""),
						"memory":      contract.NewMeasurement("80", "GiB", "nvidia-smi", contract.StatusOK, ""),
						"serial":      contract.NewMeasurement("SN0", "", "nvidia-smi", contract.StatusOK, ""),
						"temperature": contract.NewMeasurement(nil, "", "nvidia-smi", contract.StatusError, "查询失败"),
					},
					{
						"model":  contract.NewMeasurement("GPU-A", "", "nvidia-smi", contract.StatusOK, ""),
						"memory": contract.NewMeasurement("80", "GiB", "nvidia-smi", contract.StatusOK, ""),
					},
				},
			}},
		},
	}
	items, err := ExtractSheetItems(rep)
	if err != nil {
		t.Fatalf("ExtractSheetItems error = %v", err)
	}
	type wantItem struct {
		module, field, value, source string
		status                       contract.Status
	}
	want := []wantItem{
		{"cpu", "CPU 型号", "Xeon 8592+", "lscpu", contract.StatusOK},
		{"gpu", "GPU 型号[0]", "GPU-A", "nvidia-smi", contract.StatusOK},
		{"gpu", "GPU 型号[1]", "GPU-A", "nvidia-smi", contract.StatusOK},
		{"gpu", "GPU 序列号[0]", "SN0", "nvidia-smi", contract.StatusOK},
		{"gpu", "GPU 显存[0]", "80 GiB", "nvidia-smi", contract.StatusOK},
		{"gpu", "GPU 显存[1]", "80 GiB", "nvidia-smi", contract.StatusOK},
	}
	if len(items) != len(want) {
		t.Fatalf("条目数 = %d，期望 %d: %+v", len(items), len(want), items)
	}
	for i, w := range want {
		got := items[i]
		if got.Module != w.module || got.Field != w.field || got.Value != w.value || got.Source != w.source || got.Status != w.status {
			t.Errorf("items[%d] = %+v，期望 %+v", i, got, w)
		}
	}
	// JSON 往返后（数值/结构变化）应产生相同提取结果。
	raw, _ := json.Marshal(rep)
	var loaded contract.Report
	if err := json.Unmarshal(raw, &loaded); err != nil {
		t.Fatalf("Unmarshal error = %v", err)
	}
	roundTrip, err := ExtractSheetItems(&loaded)
	if err != nil {
		t.Fatalf("ExtractSheetItems(roundtrip) error = %v", err)
	}
	if len(roundTrip) != len(items) {
		t.Fatalf("往返后条目数 = %d，期望 %d", len(roundTrip), len(items))
	}
	for i := range items {
		if roundTrip[i] != items[i] {
			t.Errorf("往返后 items[%d] = %+v，期望 %+v", i, roundTrip[i], items[i])
		}
	}
}

func TestExtractSheetItemsNonOKStatusAndFallbackSource(t *testing.T) {
	rep := &contract.Report{Modules: map[string]*contract.Module{
		"cpu": {Status: contract.ModulePartial, Data: map[string]any{
			"model": contract.NewMeasurement(nil, "", "", contract.StatusError, "部分失败"),
		}},
	}}
	items, err := ExtractSheetItems(rep)
	if err != nil {
		t.Fatalf("ExtractSheetItems error = %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("条目数 = %d，期望 1", len(items))
	}
	it := items[0]
	if it.Value != "" || it.Status != contract.StatusError {
		t.Errorf("非 ok 条目不应带猜测值: %+v", it)
	}
	if it.Source == "" {
		t.Errorf("Source 为空时应回退到报告路径: %+v", it)
	}
}

func TestSheetRulesCoverAllModulesWithMockReport(t *testing.T) {
	rep, err := collector.CollectReport(context.Background(), contract.ModeMock, nil)
	if err != nil {
		t.Fatalf("CollectReport error = %v", err)
	}
	items, err := ExtractSheetItems(rep)
	if err != nil {
		t.Fatalf("ExtractSheetItems error = %v", err)
	}
	byModule := map[string]int{}
	for _, it := range items {
		if it.Status != contract.StatusOK && it.Value != "" {
			t.Errorf("非 ok 条目不应携带值: %+v", it)
		}
		if it.Source == "" {
			t.Errorf("mock 条目缺少 Source: %+v", it)
		}
		byModule[it.Module]++
	}
	for _, mod := range ModuleOrder {
		if byModule[mod] == 0 {
			t.Errorf("模块 %s 在 mock 报告中未提取到任何配置单条目", mod)
		}
	}
	if byModule["gpu"] != 8 {
		t.Errorf("gpu 条目数 = %d，期望 8（单卡 mock 的 8 个规则）", byModule["gpu"])
	}
	// 规则表内模块+字段不应重复。
	seen := map[string]bool{}
	for _, r := range SheetRules {
		key := r.Module + "|" + r.Field + "|" + r.Path
		if seen[key] {
			t.Errorf("规则重复: %+v", r)
		}
		seen[key] = true
	}
}

func TestBuildConfigSheet(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	rep := &contract.Report{
		SchemaVersion: "1.0",
		Device:        contract.DeviceInfo{Identity: "SN-001", Hostname: "node-a", OS: "Linux"},
		Modules:       map[string]*contract.Module{"cpu": {Status: contract.ModuleOK, Data: map[string]any{"model": contract.NewMeasurement("Xeon", "", "lscpu", contract.StatusOK, "")}}},
	}
	sheet, err := BuildConfigSheet(rep, now)
	if err != nil {
		t.Fatalf("BuildConfigSheet error = %v", err)
	}
	if sheet.SchemaVersion != "1.0" || sheet.Device.Identity != "SN-001" || sheet.GeneratedAt != "2026-12-22T12:00:00Z" {
		t.Errorf("配置单头部不符: %+v", sheet)
	}
	if len(sheet.Items) != 1 || sheet.Items[0].Field != "CPU 型号" {
		t.Errorf("配置单条目不符: %+v", sheet.Items)
	}
	if _, err := BuildConfigSheet(nil, now); err == nil {
		t.Error("nil 报告应报错")
	}
}

func TestCollectAnomaliesLevelRules(t *testing.T) {
	rep := &contract.Report{Modules: map[string]*contract.Module{
		"cpu":     {Status: contract.ModuleOK, Warnings: []string{"频率读取回退", "  "}},
		"gpu":     {Status: contract.ModuleMissing, Warnings: []string{"nvidia-smi 不存在"}},
		"memory":  {Status: contract.ModuleError, Warnings: []string{"dmidecode 失败"}},
		"disk":    {Status: contract.ModulePartial, Warnings: []string{"部分盘 SMART 不可读"}},
		"network": {Status: contract.ModuleOK},
		"raid":    {Status: contract.ModuleUnsupported},
		"bmc":     nil,
	}}
	anomalies := CollectAnomalies(rep)
	type want struct {
		module, level, message string
	}
	wants := []want{
		{"bmc", "warning", "模块结果为空（未采集）"},
		{"cpu", "warning", "频率读取回退"},
		{"disk", "warning", "模块状态：部分（partial）"},
		{"disk", "warning", "部分盘 SMART 不可读"},
		{"gpu", "warning", "模块状态：缺失（missing）"},
		{"gpu", "warning", "nvidia-smi 不存在"},
		{"memory", "error", "模块状态：失败（error）"},
		{"memory", "warning", "dmidecode 失败"},
		{"raid", "warning", "模块状态：不支持（unsupported）"},
	}
	if len(anomalies) != len(wants) {
		t.Fatalf("异常数 = %d，期望 %d: %+v", len(anomalies), len(wants), anomalies)
	}
	for i, w := range wants {
		got := anomalies[i]
		if got.Module != w.module || got.Level != w.level || got.Message != w.message {
			t.Errorf("anomalies[%d] = %+v，期望 %+v", i, got, w)
		}
	}
	if got := CollectAnomalies(nil); got == nil || len(got) != 0 {
		t.Errorf("nil 报告应返回空切片")
	}
}

func TestBuildEvidencePackageAndDefaultUnverified(t *testing.T) {
	unverified := DefaultUnverified()
	if len(unverified) < 3 {
		t.Fatalf("DefaultUnverified 条目过少: %d", len(unverified))
	}
	joined := ""
	for _, u := range unverified {
		joined += u + "\n"
	}
	for _, keyword := range []string{"温度保护", "mock"} {
		if !strings.Contains(joined, keyword) {
			t.Errorf("未验证声明缺少关键词 %q", keyword)
		}
	}
	anomalies := []contract.Anomaly{{Module: "gpu", Level: "warning", Message: "x"}}
	manifest := BuildEvidencePackage(EvidenceInput{RunDir: "/var/lib/aisuan/delivery/node/001", Anomalies: anomalies, Unverified: unverified})
	if manifest.Dir != "/var/lib/aisuan/delivery/node/001" || manifest.PDF != "report.pdf" || manifest.RawLogs != "raw" || manifest.ConfigSheet != "config-sheet.json" {
		t.Errorf("清单路径不符: %+v", manifest)
	}
	if len(manifest.Anomalies) != 1 || len(manifest.Unverified) != len(unverified) {
		t.Errorf("清单内容不符: %+v", manifest)
	}
	defaulted := BuildEvidencePackage(EvidenceInput{RunDir: "/tmp/run"})
	if len(defaulted.Unverified) == 0 || defaulted.Anomalies == nil {
		t.Errorf("默认清单应补齐 Unverified 且 Anomalies 非 nil: %+v", defaulted)
	}
}
