package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aisuan/internal/contract"
	"aisuan/internal/delivery"
	"aisuan/internal/flow"
)

func sampleGPUReport(model, temperature string) *contract.Report {
	return &contract.Report{
		SchemaVersion: "1.0",
		Mode:          contract.ModeReal,
		Modules: map[string]*contract.Module{
			"gpu": {
				Status: contract.ModuleOK,
				Data: map[string]any{
					"gpus": []contract.Record{
						{
							"model":            contract.NewMeasurement(model, "", "nvidia-smi", contract.StatusOK, ""),
							"temperature":      contract.NewMeasurement(temperature, "C", "nvidia-smi", contract.StatusOK, ""),
							"ecc_mode_current": contract.NewMeasurement("Enabled", "", "nvidia-smi", contract.StatusOK, ""),
						},
					},
					"count": contract.NewMeasurement(8, "", "nvidia-smi", contract.StatusOK, ""),
				},
				Warnings: []string{},
			},
		},
	}
}

func TestCompareGPUModulesAndRender(t *testing.T) {
	firstReport := sampleGPUReport("GPU-A", "35")
	secondReport := sampleGPUReport("GPU-A", "41")
	secondReport.Modules["gpu"].Data["gpus"].([]contract.Record)[0]["ecc_mode_current"] = contract.NewMeasurement("Disabled", "", "nvidia-smi", contract.StatusOK, "")
	firstReport.Modules["gpu"].Data["nvlink_topology"] = contract.NewMeasurement("GPU0 Legend", "", "nvidia-smi", contract.StatusOK, "")
	secondReport.Modules["gpu"].Data["nvlink_topology"] = contract.NewMeasurement("GPU0 Legend", "", "nvidia-smi", contract.StatusOK, "")
	firstReport.Modules["gpu"].Data["p2p_pcie"] = contract.NewMeasurement("GPU0 X", "", "nvidia-smi", contract.StatusOK, "")
	secondReport.Modules["gpu"].Data["p2p_pcie"] = contract.NewMeasurement("GPU0 X", "", "nvidia-smi", contract.StatusOK, "")
	first := firstReport.Modules["gpu"]
	second := secondReport.Modules["gpu"]

	rows := CompareGPUModules(first, second)
	diffByField := map[string]GPUCompareRow{}
	for _, row := range rows {
		diffByField[row.Field] = row
	}
	for _, ignored := range []string{"nvlink_topology", "p2p_pcie"} {
		if _, ok := diffByField[ignored]; ok {
			t.Errorf("对比表不应包含拓扑类字段 %q", ignored)
		}
	}
	tempRow, ok := diffByField["gpus[0].temperature"]
	if !ok {
		t.Fatalf("缺少字段 gpus[0].temperature，rows=%+v", rows)
	}
	if tempRow.Diff {
		t.Fatalf("非 ECC 字段（温度）不应标记 Diff: %+v", tempRow)
	}
	if tempRow.First != "35 C" || tempRow.Second != "41 C" {
		t.Fatalf("温度行值不符: %+v", tempRow)
	}
	eccRow, ok := diffByField["gpus[0].ecc_mode_current"]
	if !ok {
		t.Fatalf("缺少字段 gpus[0].ecc_mode_current，rows=%+v", rows)
	}
	if !eccRow.Diff || eccRow.First != "Enabled" || eccRow.Second != "Disabled" {
		t.Fatalf("ECC 字段变化行应标记 Diff: %+v", eccRow)
	}
	if modelRow := diffByField["gpus[0].model"]; modelRow.Diff || modelRow.First != "GPU-A" || modelRow.Second != "GPU-A" {
		t.Fatalf("相同字段不应标记差异: %+v", modelRow)
	}
	if countRow := diffByField["count"]; countRow.Diff || countRow.First != "8" {
		t.Fatalf("count 字段不符: %+v", countRow)
	}
	if len(rows) != 4 {
		t.Fatalf("行数 = %d，期望 4: %+v", len(rows), rows)
	}

	var buf bytes.Buffer
	RenderGPUCompareTable(&buf, rows)
	text := buf.String()
	for _, want := range []string{"字段", "首次采集", "二次采集", "差异", "gpus[0].temperature", "35 C", "41 C", "gpus[0].ecc_mode_current", "Enabled", "Disabled"} {
		if !strings.Contains(text, want) {
			t.Errorf("对比表缺少 %q:\n%s", want, text)
		}
	}
}

func TestCompareGPURoundTripKeepsValues(t *testing.T) {
	rt := testRuntime(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "report.json")
	original := sampleGPUReport("GPU-RT", "38")
	if err := delivery.WriteJSON(path, original); err != nil {
		t.Fatalf("WriteJSON error = %v", err)
	}
	var loaded contract.Report
	if err := delivery.ReadJSON(path, &loaded); err != nil {
		t.Fatalf("ReadJSON error = %v", err)
	}
	rows := CompareGPUReports(original, &loaded)
	if len(rows) != 4 {
		t.Fatalf("行数 = %d，期望 4: %+v", len(rows), rows)
	}
	for _, row := range rows {
		if row.Diff {
			t.Errorf("JSON 往返后字段不应有差异: %+v", row)
		}
	}
	if payload := func() string { var b bytes.Buffer; RenderGPUCompareTable(&b, rows); return b.String() }(); !strings.Contains(payload, "38 C") {
		t.Errorf("往返后表格缺少值 38 C:\n%s", payload)
	}
	_ = rt
}

func TestSecondCollectWritesCollect2AndShowsDiff(t *testing.T) {
	rt := testRuntime(t)
	run, err := delivery.NewRunDir(rt.Store.Root(), "node-second")
	if err != nil {
		t.Fatalf("NewRunDir error = %v", err)
	}
	firstPath := filepath.Join(run, delivery.StageCollect1, "report.json")
	if err := delivery.WriteJSON(firstPath, sampleGPUReport("Old GPU Model", "30")); err != nil {
		t.Fatalf("写首次报告失败: %v", err)
	}

	code, out := runWithRuntime(rt, "--machine-id", "node-second", "--mock", "second-collect")
	if code != 0 {
		t.Fatalf("second-collect 退出码 = %d，输出:\n%s", code, out)
	}
	for _, want := range []string{"二次采集完成", "首次采集", "二次采集", "差异", "Old GPU Model", "Mock GPU Model", "模拟数据"} {
		if !strings.Contains(out, want) {
			t.Errorf("输出缺少 %q:\n%s", want, out)
		}
	}

	secondPath := filepath.Join(run, delivery.StageCollect2, "report.json")
	var second contract.Report
	if err := delivery.ReadJSON(secondPath, &second); err != nil {
		t.Fatalf("读取 collect-2/report.json 失败: %v", err)
	}
	if second.Mode != contract.ModeMock {
		t.Fatalf("二次报告 Mode = %q，期望 mock", second.Mode)
	}
	if mod := second.Modules["gpu"]; mod == nil || mod.Status != contract.ModuleOK {
		t.Fatalf("二次报告 gpu 模块异常: %+v", mod)
	}
	if _, err := os.Stat(filepath.Join(run, delivery.StageCollect2, "raw", "gpu.json")); err != nil {
		t.Errorf("缺少 collect-2/raw/gpu.json: %v", err)
	}
	// 不应新建第二个运行目录
	entries, _ := os.ReadDir(filepath.Join(rt.Store.Root(), "delivery", "node-second"))
	if len(entries) != 1 {
		t.Fatalf("运行目录数 = %d，期望 1", len(entries))
	}
}

func TestSecondCollectRequiresFirstReport(t *testing.T) {
	rt := testRuntime(t)
	code, out := runWithRuntime(rt, "--machine-id", "node-nofirst", "--mock", "second-collect")
	if code == 0 {
		t.Fatalf("缺少首次报告时不应成功，输出:\n%s", out)
	}
	if !strings.Contains(out, "未找到首次采集报告") || !strings.Contains(out, "aisuan collect") {
		t.Errorf("错误输出不符合预期:\n%s", out)
	}
}

func TestRunReviewInputsRecordState(t *testing.T) {
	cases := []struct {
		name       string
		input      string
		want       contract.Verdict
		reason     string
		wantOutput []string
	}{
		{
			name:       "数字1通过",
			input:      "1\n\n",
			want:       contract.VerdictPass,
			wantOutput: []string{"复核已记录", "通过", "交付实施部", "Z5 人工复核 已完成"},
		},
		{
			name:       "数字2不通过带理由",
			input:      "2\n显存温度偏高需复测\n",
			want:       contract.VerdictFail,
			reason:     "显存温度偏高需复测",
			wantOutput: []string{"不通过", "交付实施部", "显存温度偏高需复测"},
		},
		{
			name:       "中文暂缓",
			input:      "暂缓\n\n",
			want:       contract.VerdictHold,
			wantOutput: []string{"暂缓", "交付实施部"},
		},
		{
			name:       "非法输入重问后通过",
			input:      "9\npass\n复测完成\n",
			want:       contract.VerdictPass,
			reason:     "复测完成",
			wantOutput: []string{"无法识别的复核结论", "通过", "交付实施部"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt := testRuntime(t)
			var out bytes.Buffer
			if err := runReview(strings.NewReader(tc.input), &out, rt, &rootOpts{machineID: "node-review"}); err != nil {
				t.Fatalf("runReview error = %v，输出:\n%s", err, out.String())
			}
			text := out.String()
			for _, want := range tc.wantOutput {
				if !strings.Contains(text, want) {
					t.Errorf("输出缺少 %q:\n%s", want, text)
				}
			}
			state, err := flow.LoadState(rt.Store.Root(), "node-review")
			if err != nil {
				t.Fatalf("LoadState error = %v", err)
			}
			if state.Review == nil {
				t.Fatal("Review 未写入")
			}
			if state.Review.Verdict != tc.want {
				t.Errorf("Verdict = %q，期望 %q", state.Review.Verdict, tc.want)
			}
			if state.Review.Reviewer != "交付实施部" {
				t.Errorf("Reviewer = %q，期望统一为交付实施部", state.Review.Reviewer)
			}
			if state.Review.Reason != tc.reason {
				t.Errorf("Reason = %q，期望 %q", state.Review.Reason, tc.reason)
			}
			if state.Review.ReviewedAt != rt.Now().UTC().Format("2006-01-02T15:04:05Z07:00") && state.Review.ReviewedAt != rt.Now().Format("2006-01-02T15:04:05Z07:00") {
				t.Errorf("ReviewedAt = %q，与注入时钟不一致（now=%v）", state.Review.ReviewedAt, rt.Now())
			}
			if rec := state.Phases[contract.PhaseReview]; rec.Status != contract.PhaseDone {
				t.Errorf("Z5 分区状态 = %q，期望 done", rec.Status)
			}
		})
	}
}

func TestRunReviewRejectsMissingInputs(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "空输入不自动生成结论", input: "", want: "未输入复核结论"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rt := testRuntime(t)
			var out bytes.Buffer
			err := runReview(strings.NewReader(tc.input), &out, rt, &rootOpts{machineID: "node-bad"})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v，期望包含 %q", err, tc.want)
			}
			state, loadErr := flow.LoadState(rt.Store.Root(), "node-bad")
			if loadErr != nil {
				t.Fatalf("LoadState error = %v", loadErr)
			}
			if state.Review != nil {
				t.Errorf("失败时不应写入 Review: %+v", state.Review)
			}
			if rec := state.Phases[contract.PhaseReview]; rec.Status == contract.PhaseDone {
				t.Errorf("失败时不应把 Z5 标记为 done")
			}
		})
	}
}

func TestReviewCommandWiring(t *testing.T) {
	rt := testRuntime(t)
	var out bytes.Buffer
	code := executeWithRuntime([]string{"--machine-id", "node-review-cmd", "review"}, &out, strings.NewReader("1\n\n"), rt)
	if code != 0 {
		t.Fatalf("review 命令退出码 = %d，输出:\n%s", code, out.String())
	}
	state, err := flow.LoadState(rt.Store.Root(), "node-review-cmd")
	if err != nil {
		t.Fatalf("LoadState error = %v", err)
	}
	if state.Review == nil || state.Review.Verdict != contract.VerdictPass || state.Review.Reviewer != "交付实施部" {
		t.Fatalf("review 未正确写入: %+v", state.Review)
	}
}
