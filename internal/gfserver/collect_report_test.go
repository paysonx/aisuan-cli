package gfserver

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"aisuan/internal/contract"
	"aisuan/internal/server"
)

func TestParseCollectReport(t *testing.T) {
	raw := `{
  "schema_version": "1.0",
  "mode": "real",
  "device": {"identity": "m1", "hostname": "host-m1"},
  "modules": {
    "cpu": {"status": "ok"},
    "bmc": {"status": "error", "warnings": ["ipmi 超时"]}
  }
}`
	report, err := parseCollectReport(raw)
	if err != nil {
		t.Fatalf("parseCollectReport 合法 JSON 返回错误：%v", err)
	}
	if report == nil {
		t.Fatal("parseCollectReport 返回 nil report")
	}
	if report.SchemaVersion != "1.0" || report.Mode != contract.ModeReal {
		t.Fatalf("解析字段不符：%+v", report)
	}
	if len(report.Modules) != 2 {
		t.Fatalf("应解析到 2 个模块，得到 %d：%+v", len(report.Modules), report.Modules)
	}
	if report.Modules["cpu"] == nil || report.Modules["cpu"].Status != contract.ModuleOK {
		t.Fatalf("cpu 模块解析不符：%+v", report.Modules["cpu"])
	}
	if report.Modules["bmc"] == nil || report.Modules["bmc"].Status != contract.ModuleError {
		t.Fatalf("bmc 模块解析不符：%+v", report.Modules["bmc"])
	}

	for _, bad := range []string{"", "not json", `{"modules":`, "OK{...}"} {
		if _, err := parseCollectReport(bad); err == nil {
			t.Errorf("parseCollectReport(%q) 应返回错误", bad)
		}
	}
}

func TestCollectPartialSummary(t *testing.T) {
	report := &contract.Report{Modules: map[string]*contract.Module{
		"cpu":  {Status: contract.ModuleOK},
		"bmc":  {Status: contract.ModuleError},
		"psu":  {Status: contract.ModuleMissing},
		"raid": {Status: contract.ModuleUnsupported},
	}}
	got := collectPartialSummary(report)
	if len(got) != 1 || got[0] != "bmc" {
		t.Fatalf("仅 ModuleError 应计入异常模块，得到 %v（期望 [bmc]）", got)
	}

	// 多模块异常时按名称稳定排序；nil 模块与 partial 不计入。
	multi := &contract.Report{Modules: map[string]*contract.Module{
		"psu":   {Status: contract.ModuleError},
		"bmc":   {Status: contract.ModuleError},
		"gpu":   {Status: contract.ModulePartial},
		"disk":  {Status: contract.ModuleOK},
		"empty": nil,
	}}
	got = collectPartialSummary(multi)
	if strings.Join(got, ",") != "bmc,psu" {
		t.Fatalf("异常模块应排序且仅含 error，得到 %v", got)
	}

	allOK := &contract.Report{Modules: map[string]*contract.Module{
		"cpu": {Status: contract.ModuleOK},
		"gpu": {Status: contract.ModuleOK},
	}}
	if got := collectPartialSummary(allOK); len(got) != 0 {
		t.Fatalf("全部正常应返回空，得到 %v", got)
	}

	if got := collectPartialSummary(nil); len(got) != 0 {
		t.Fatalf("nil 报告应返回空，得到 %v", got)
	}
}

func TestIsPartialExit(t *testing.T) {
	cases := []struct {
		exit int
		want bool
	}{
		{0, false},
		{1, false},
		{2, true},
		{3, false},
	}
	for _, tc := range cases {
		if got := isPartialExit(tc.exit); got != tc.want {
			t.Errorf("isPartialExit(%d) = %v，期望 %v", tc.exit, got, tc.want)
		}
	}
}

func TestIsPartialOutcome(t *testing.T) {
	cases := []struct {
		kind string
		exit int
		want bool
	}{
		{"collect", 2, true},
		{"second-collect", 2, true},
		{"collect", 1, false},
		{"collect", 0, false},
		{"second-collect", 3, false},
		{"precheck", 2, false},
		{"stress", 2, false},
		{"report", 2, false},
		{"", 2, false},
	}
	for _, tc := range cases {
		if got := isPartialOutcome(tc.kind, tc.exit); got != tc.want {
			t.Errorf("isPartialOutcome(%q, %d) = %v，期望 %v", tc.kind, tc.exit, got, tc.want)
		}
	}
}

func TestIsTerminalTaskStatusIncludesPartialSuccess(t *testing.T) {
	if !isTerminalTaskStatus(server.TaskPartialSuccess) {
		t.Fatal("isTerminalTaskStatus(TaskPartialSuccess) 应为 true")
	}
	for _, st := range []server.TaskStatus{server.TaskSuccess, server.TaskFailed, server.TaskCanceled} {
		if !isTerminalTaskStatus(st) {
			t.Errorf("isTerminalTaskStatus(%q) 应为 true", st)
		}
	}
	for _, st := range []server.TaskStatus{server.TaskRunning, server.TaskPending} {
		if isTerminalTaskStatus(st) {
			t.Errorf("isTerminalTaskStatus(%q) 应为 false", st)
		}
	}
}

// runSyncTaskForTest 启动真实服务端并执行一次同步流程步骤，返回最终任务与步骤状态。
func runSyncTaskForTest(t *testing.T, stepParam string, res server.SSHExec) (*Server, string, string, server.Task, server.DeliveryStepState) {
	t.Helper()
	s, base := startTestServer(t, true, nil)
	admin := loginAs(t, base, "admin", "admin123")
	prepareRemoteNode(t, base, "m4")
	s.dialer = &fakeDialer{dial: func(ctx context.Context, target server.Target) (server.SSHConn, error) {
		return &fakeRemoteConn{
			sftp: newMemSFTP(),
			exec: func(ctx context.Context, cmd string) (server.SSHExec, error) {
				return res, nil
			},
		}, nil
	}}
	status, body := doAs(t, "POST", base+"/api/v1/nodes/m4/steps/"+stepParam+"/run", admin, nil)
	if status != 200 {
		t.Fatalf("执行步骤 %s 失败：%d %s", stepParam, status, body)
	}
	runResp := decodeBody[struct {
		Task server.Task `json:"task"`
	}](t, body)
	task := waitTaskTerminal(t, base, admin, runResp.Task.ID, 5*time.Second)
	_, step, _, _ := stepForRunParam(stepParam)
	steps, err := s.store.ListSteps("m4")
	if err != nil {
		t.Fatalf("ListSteps: %v", err)
	}
	var got server.DeliveryStepState
	for _, st := range steps {
		if st.Step == step {
			got = st
		}
	}
	return s, base, admin, task, got
}

func TestRunSyncCollectExit2MarksPartialAndSavesReport(t *testing.T) {
	raw := `{"schema_version":"1.0","mode":"real","run_dir":"/var/lib/aisuan/delivery/m4/001","modules":{"cpu":{"status":"ok"},"bmc":{"status":"error"}}}` + "\n"
	s, base, admin, task, step := runSyncTaskForTest(t, "collect", server.SSHExec{ExitCode: 2, Stdout: raw})

	if task.Status != server.TaskPartialSuccess {
		t.Fatalf("collect 退出码 2 任务应为 partial_success，得到 %q（log=%q）", task.Status, task.Log)
	}
	if step.Status != server.StepPartialSuccess {
		t.Fatalf("collect 退出码 2 步骤应为 partial_success，得到 %+v", step)
	}
	if step.Detail != "部分成功：异常模块 bmc" {
		t.Fatalf("步骤 detail 不符：%q", step.Detail)
	}
	saved, err := s.store.GetDeliveryReport("m4", "collect")
	if err != nil {
		t.Fatalf("应保存采集报告：%v", err)
	}
	if saved != strings.TrimSpace(raw) {
		t.Fatalf("保存的报告应为原始 stdout（TrimSpace），得到 %q", saved)
	}
	// partial_success 是终态：取消端点应返回 400。
	if status, _ := doAs(t, "POST", base+"/api/v1/tasks/"+itoa64(task.ID)+"/cancel", admin, nil); status != 400 {
		t.Fatalf("partial_success 任务再次取消应 400，得到 %d", status)
	}
}

func TestRunSyncSecondCollectExit2MarksPartialWithoutReport(t *testing.T) {
	raw := `{"schema_version":"1.0","mode":"real","modules":{"cpu":{"status":"ok"}}}`
	s, _, _, task, step := runSyncTaskForTest(t, "second-collect", server.SSHExec{ExitCode: 2, Stdout: raw})

	if task.Status != server.TaskPartialSuccess {
		t.Fatalf("second-collect 退出码 2 任务应为 partial_success，得到 %q", task.Status)
	}
	if step.Status != server.StepPartialSuccess {
		t.Fatalf("second-collect 退出码 2 步骤应为 partial_success，得到 %+v", step)
	}
	if step.Detail != "部分成功（退出码 2）" {
		t.Fatalf("无异常模块时 detail 不符：%q", step.Detail)
	}
	if _, err := s.store.GetDeliveryReport("m4", "second-collect"); !errors.Is(err, server.ErrNotFound) {
		t.Fatalf("second-collect 不应落盘报告，err=%v", err)
	}
}

func TestRunSyncCollectExit2InvalidJSONFallsBackToFailed(t *testing.T) {
	s, _, _, task, step := runSyncTaskForTest(t, "collect", server.SSHExec{ExitCode: 2, Stdout: "OK{broken"})

	if task.Status != server.TaskFailed {
		t.Fatalf("非法 JSON 应回退 failed，得到 %q", task.Status)
	}
	if step.Status != server.StepFailed {
		t.Fatalf("非法 JSON 步骤应 failed，得到 %+v", step)
	}
	if !strings.HasPrefix(step.Detail, "采集报告解析失败：") {
		t.Fatalf("非法 JSON detail 不符：%q", step.Detail)
	}
	if _, err := s.store.GetDeliveryReport("m4", "collect"); !errors.Is(err, server.ErrNotFound) {
		t.Fatalf("非法 JSON 不应保存报告，err=%v", err)
	}
}

func TestRunSyncNonCollectExit2RemainsFailed(t *testing.T) {
	for _, tc := range []struct {
		param string
		step  string
	}{
		{"precheck", "precheck"},
		{"report", ""},
	} {
		t.Run(tc.param, func(t *testing.T) {
			s, _, _, task, step := runSyncTaskForTest(t, tc.param, server.SSHExec{
				ExitCode: 2,
				Stdout:   `{"schema_version":"1.0","modules":{"cpu":{"status":"ok"}}}`,
			})
			if task.Status != server.TaskFailed {
				t.Fatalf("%s 退出码 2 应仍为 failed，得到 %q", tc.param, task.Status)
			}
			if tc.step != "" {
				if step.Status != server.StepFailed || step.Detail != "执行失败（退出码 2）" {
					t.Fatalf("%s 退出码 2 步骤应 failed，得到 %+v", tc.param, step)
				}
			}
			if _, err := s.store.GetDeliveryReport("m4", "collect"); !errors.Is(err, server.ErrNotFound) {
				t.Fatalf("%s 不应保存采集报告，err=%v", tc.param, err)
			}
		})
	}
}

// ---- Task 11：仅重试异常模块 + 复用成功结果 ----

func TestCollectCommandModules(t *testing.T) {
	good := []struct {
		in   []string
		want string
	}{
		{[]string{"bmc"}, "aisuan collect --bmc --json --no-pager"},
		{[]string{"bmc", "psu"}, "aisuan collect --bmc --psu --json --no-pager"},
		// 固定顺序：输入逆序也按白名单顺序输出。
		{[]string{"psu", "bmc"}, "aisuan collect --bmc --psu --json --no-pager"},
		// 去重 + 固定顺序。
		{[]string{"psu", "cpu", "bmc", "cpu"}, "aisuan collect --cpu --bmc --psu --json --no-pager"},
		{
			[]string{"cpu", "memory", "disk", "network", "gpu", "bmc", "raid", "oem", "psu"},
			"aisuan collect --cpu --memory --disk --network --gpu --bmc --raid --oem --psu --json --no-pager",
		},
	}
	for _, tc := range good {
		cmd, err := collectCommandModules(tc.in)
		if err != nil {
			t.Errorf("collectCommandModules(%v) 返回错误：%v", tc.in, err)
			continue
		}
		if cmd != tc.want {
			t.Errorf("collectCommandModules(%v) = %q，期望 %q", tc.in, cmd, tc.want)
		}
	}

	bad := [][]string{
		nil,
		{},
		{""},
		{"bogus"},
		{"--all"},
		{"all"},
		{"CPU"},
		{"cpu;rm"},
		{"cpu --all"},
		{"--bmc"},
		{"bmc\n"},
		{"cpu", "bogus"},
		{"psu", "psu;rm -rf /"},
		{"cpu", "bmc", "--all"},
	}
	for _, in := range bad {
		cmd, err := collectCommandModules(in)
		if err == nil {
			t.Errorf("collectCommandModules(%v) 应返回错误，却得到 %q", in, cmd)
			continue
		}
		if cmd != "" {
			t.Errorf("collectCommandModules(%v) 失败时命令应为空，得到 %q", in, cmd)
		}
		if !errors.Is(err, ErrCommandNotAllowed) {
			t.Errorf("collectCommandModules(%v) 错误应包装 ErrCommandNotAllowed，得到 %v", in, err)
		}
	}
}

func TestMergeReports(t *testing.T) {
	oldReport := &contract.Report{
		SchemaVersion: "1.0",
		Mode:          contract.ModeReal,
		RunDir:        "old-run",
		Device:        contract.DeviceInfo{Identity: "old-id", Hostname: "old-host"},
		Toolchain:     map[string]contract.ToolInfo{"lspci": {Present: true, Version: "1"}},
		Modules: map[string]*contract.Module{
			"cpu": {Status: contract.ModuleOK, Data: map[string]any{
				"model": contract.NewMeasurement("Xeon", "", "cpuinfo", contract.StatusOK, ""),
			}},
			"bmc": {Status: contract.ModuleError, Warnings: []string{"ipmi 超时"}},
			"psu": {Status: contract.ModuleMissing, Data: map[string]any{}},
		},
	}
	newReport := &contract.Report{
		SchemaVersion: "1.0",
		Mode:          contract.ModeReal,
		RunDir:        "new-run",
		Device:        contract.DeviceInfo{Identity: "new-id", Hostname: "new-host"},
		Toolchain:     map[string]contract.ToolInfo{"lspci": {Present: true, Version: "2"}},
		Modules: map[string]*contract.Module{
			"bmc": {Status: contract.ModuleOK, Data: map[string]any{
				"temp": contract.NewMeasurement(40, "C", "ipmi", contract.StatusOK, ""),
			}},
			"psu": {Status: contract.ModuleOK, Data: map[string]any{}},
			// 未被重试的模块即使出现在 new 中也不应并入。
			"gpu": {Status: contract.ModuleOK},
		},
	}

	merged := mergeReports(oldReport, newReport, []string{"bmc", "psu"})
	if merged == nil {
		t.Fatal("mergeReports 返回 nil")
	}
	// 只保留 old 的其它模块 + 被重试覆盖的模块。
	if len(merged.Modules) != 3 {
		t.Fatalf("合并后应含 cpu/bmc/psu 共 3 个模块，得到 %d：%v", len(merged.Modules), merged.Modules)
	}
	if merged.Modules["cpu"] == nil || merged.Modules["cpu"].Status != contract.ModuleOK {
		t.Fatalf("cpu 应原样保留，得到 %+v", merged.Modules["cpu"])
	}
	if merged.Modules["bmc"] == nil || merged.Modules["bmc"].Status != contract.ModuleOK || len(merged.Modules["bmc"].Warnings) != 0 {
		t.Fatalf("bmc 应被 new 覆盖为 ok，得到 %+v", merged.Modules["bmc"])
	}
	if merged.Modules["psu"] == nil || merged.Modules["psu"].Status != contract.ModuleOK {
		t.Fatalf("psu 应被 new 覆盖为 ok，得到 %+v", merged.Modules["psu"])
	}
	if _, ok := merged.Modules["gpu"]; ok {
		t.Fatalf("未被重试的 new 模块不应并入合并报告")
	}
	// 深拷贝：保留模块指针与内容均不与 old 共享。
	if merged.Modules["cpu"] == oldReport.Modules["cpu"] {
		t.Fatalf("合并报告的 cpu 模块不应与 old 共享指针")
	}
	if !reflect.DeepEqual(merged.Modules["cpu"], oldReport.Modules["cpu"]) {
		t.Fatalf("保留的 cpu 内容应与 old 一致：merged=%+v old=%+v", merged.Modules["cpu"], oldReport.Modules["cpu"])
	}
	mergedCpuData := merged.Modules["cpu"].Data
	mergedCpuData["injected"] = "x"
	if _, ok := oldReport.Modules["cpu"].Data["injected"]; ok {
		t.Fatalf("修改合并报告 Data 不应影响 old 报告（应深拷贝）")
	}
	// old 自身不被修改。
	if oldReport.Modules["bmc"].Status != contract.ModuleError || len(oldReport.Modules["bmc"].Warnings) != 1 {
		t.Fatalf("old 报告的 bmc 不应被 mergeReports 修改：%+v", oldReport.Modules["bmc"])
	}
	// 顶层字段取 new（本次实采）。
	if merged.Device.Identity != "new-id" || merged.Device.Hostname != "new-host" {
		t.Fatalf("顶层 Device 应取 new：%+v", merged.Device)
	}
	if merged.Toolchain["lspci"].Version != "2" {
		t.Fatalf("顶层 Toolchain 应取 new：%+v", merged.Toolchain)
	}
	if merged.SchemaVersion != "1.0" || merged.Mode != contract.ModeReal || merged.RunDir != "new-run" {
		t.Fatalf("顶层标量应取 new：%+v", merged)
	}

	// old 为 nil：返回 new 的深拷贝副本。
	fromNil := mergeReports(nil, newReport, []string{"bmc"})
	if fromNil == nil || len(fromNil.Modules) != 3 {
		t.Fatalf("old 为 nil 应直接返回 new 的副本，得到 %+v", fromNil)
	}
	if fromNil == newReport || fromNil.Modules["bmc"] == newReport.Modules["bmc"] {
		t.Fatalf("old 为 nil 也应深拷贝 new，避免共享指针")
	}
	if !reflect.DeepEqual(fromNil.Modules["bmc"], newReport.Modules["bmc"]) {
		t.Fatalf("old 为 nil 时模块内容应与 new 一致：%+v", fromNil.Modules["bmc"])
	}

	// new 为 nil：返回 old 的副本。
	fromNilNew := mergeReports(oldReport, nil, []string{"bmc"})
	if fromNilNew == nil || len(fromNilNew.Modules) != 3 || fromNilNew.Modules["bmc"].Status != contract.ModuleError {
		t.Fatalf("new 为 nil 应返回 old 副本，得到 %+v", fromNilNew)
	}
	if fromNilNew == oldReport || fromNilNew.Modules["cpu"] == oldReport.Modules["cpu"] {
		t.Fatalf("new 为 nil 也应深拷贝 old，避免共享指针")
	}
}

// runCollectStepForTest 启动真实服务端、预置旧报告并带请求体执行一次 collect 步骤。
func runCollectStepForTest(t *testing.T, oldJSON string, reqBody map[string]any, res server.SSHExec) (*Server, string, server.Task, server.DeliveryStepState, []string) {
	t.Helper()
	s, base := startTestServer(t, true, nil)
	admin := loginAs(t, base, "admin", "admin123")
	prepareRemoteNode(t, base, "m4")
	if oldJSON != "" {
		if err := s.store.SaveDeliveryReport("m4", "collect", oldJSON); err != nil {
			t.Fatalf("预置旧报告失败：%v", err)
		}
	}
	var mu sync.Mutex
	var cmds []string
	s.dialer = &fakeDialer{dial: func(ctx context.Context, target server.Target) (server.SSHConn, error) {
		return &fakeRemoteConn{
			sftp: newMemSFTP(),
			exec: func(ctx context.Context, cmd string) (server.SSHExec, error) {
				mu.Lock()
				cmds = append(cmds, cmd)
				mu.Unlock()
				return res, nil
			},
		}, nil
	}}
	status, body := doAs(t, "POST", base+"/api/v1/nodes/m4/steps/collect/run", admin, reqBody)
	if status != 200 {
		t.Fatalf("执行 collect 失败：%d %s", status, body)
	}
	runResp := decodeBody[struct {
		Task server.Task `json:"task"`
	}](t, body)
	task := waitTaskTerminal(t, base, admin, runResp.Task.ID, 5*time.Second)
	steps, err := s.store.ListSteps("m4")
	if err != nil {
		t.Fatalf("ListSteps: %v", err)
	}
	var got server.DeliveryStepState
	for _, st := range steps {
		if st.Step == server.StepCollect {
			got = st
		}
	}
	mu.Lock()
	gotCmds := append([]string(nil), cmds...)
	mu.Unlock()
	return s, base, task, got, gotCmds
}

func TestRunCollectRetryModulesMergesAndReusesSuccess(t *testing.T) {
	oldJSON := `{"schema_version":"1.0","mode":"real","device":{"identity":"m4","hostname":"h4"},"modules":{"cpu":{"status":"ok"},"bmc":{"status":"error","warnings":["ipmi 超时"]},"psu":{"status":"missing"}}}`
	newStdout := `{"schema_version":"1.0","mode":"real","device":{"identity":"m4","hostname":"h4"},"modules":{"bmc":{"status":"ok"},"psu":{"status":"ok"}}}` + "\n"
	s, _, task, step, cmds := runCollectStepForTest(t, oldJSON,
		map[string]any{"modules": []string{"psu", "bmc"}},
		server.SSHExec{ExitCode: 0, Stdout: newStdout})

	if len(cmds) != 1 || cmds[0] != "aisuan collect --bmc --psu --json --no-pager" {
		t.Fatalf("重试命令应按固定顺序只含被重试模块，实际：%v", cmds)
	}
	if task.Status != server.TaskSuccess {
		t.Fatalf("合并后无异常模块任务应为 success，得到 %q（log=%q）", task.Status, task.Log)
	}
	if step.Status != server.StepSuccess {
		t.Fatalf("合并后无异常模块步骤应为 success，得到 %+v", step)
	}
	saved, err := s.store.GetDeliveryReport("m4", "collect")
	if err != nil {
		t.Fatalf("应保存合并后的采集报告：%v", err)
	}
	merged, err := parseCollectReport(saved)
	if err != nil {
		t.Fatalf("合并报告应是合法 JSON：%v（%s）", err, saved)
	}
	if len(merged.Modules) != 3 {
		t.Fatalf("合并报告应含 cpu/bmc/psu，得到 %v", merged.Modules)
	}
	if merged.Modules["cpu"] == nil || merged.Modules["cpu"].Status != contract.ModuleOK {
		t.Fatalf("cpu 应保留旧成功结果：%+v", merged.Modules["cpu"])
	}
	if merged.Modules["bmc"] == nil || merged.Modules["bmc"].Status != contract.ModuleOK {
		t.Fatalf("bmc 应被重试结果覆盖为 ok：%+v", merged.Modules["bmc"])
	}
	if merged.Modules["psu"] == nil || merged.Modules["psu"].Status != contract.ModuleOK {
		t.Fatalf("psu 应被重试结果覆盖为 ok：%+v", merged.Modules["psu"])
	}
}

func TestRunCollectRetryModulesStillPartialKeepsErrorSummary(t *testing.T) {
	oldJSON := `{"schema_version":"1.0","mode":"real","modules":{"cpu":{"status":"ok"},"bmc":{"status":"error"},"psu":{"status":"ok"}}}`
	newStdout := `{"schema_version":"1.0","mode":"real","modules":{"bmc":{"status":"error","warnings":["仍超时"]}}}` + "\n"
	s, _, task, step, _ := runCollectStepForTest(t, oldJSON,
		map[string]any{"modules": []string{"bmc"}},
		server.SSHExec{ExitCode: 2, Stdout: newStdout})

	if task.Status != server.TaskPartialSuccess {
		t.Fatalf("合并后仍有异常模块任务应为 partial_success，得到 %q（log=%q）", task.Status, task.Log)
	}
	if step.Status != server.StepPartialSuccess {
		t.Fatalf("合并后仍有异常模块步骤应为 partial_success，得到 %+v", step)
	}
	if step.Detail != "部分成功：异常模块 bmc" {
		t.Fatalf("异常清单应重算，detail 不符：%q", step.Detail)
	}
	saved, err := s.store.GetDeliveryReport("m4", "collect")
	if err != nil {
		t.Fatalf("应保存合并后的采集报告：%v", err)
	}
	merged, err := parseCollectReport(saved)
	if err != nil {
		t.Fatalf("合并报告应是合法 JSON：%v", err)
	}
	if len(merged.Modules) != 3 {
		t.Fatalf("合并报告应保留 cpu/bmc/psu，得到 %v", merged.Modules)
	}
	if merged.Modules["bmc"] == nil || merged.Modules["bmc"].Status != contract.ModuleError {
		t.Fatalf("bmc 仍为 error：%+v", merged.Modules["bmc"])
	}
	if merged.Modules["cpu"] == nil || merged.Modules["cpu"].Status != contract.ModuleOK {
		t.Fatalf("cpu 应保留旧成功结果：%+v", merged.Modules["cpu"])
	}
}

func TestRunCollectRetryModulesNoOldReportUsesNew(t *testing.T) {
	newStdout := `{"schema_version":"1.0","mode":"real","modules":{"bmc":{"status":"ok"},"psu":{"status":"ok"}}}`
	s, _, task, step, _ := runCollectStepForTest(t, "",
		map[string]any{"modules": []string{"bmc", "psu"}},
		server.SSHExec{ExitCode: 0, Stdout: newStdout})

	if task.Status != server.TaskSuccess || step.Status != server.StepSuccess {
		t.Fatalf("无旧报告时应直接用本次结果并成功：task=%+v step=%+v", task, step)
	}
	saved, err := s.store.GetDeliveryReport("m4", "collect")
	if err != nil {
		t.Fatalf("应保存本次采集报告：%v", err)
	}
	report, err := parseCollectReport(saved)
	if err != nil || len(report.Modules) != 2 {
		t.Fatalf("保存的报告应含 bmc/psu，得到 %q（err=%v）", saved, err)
	}
}

func TestRunCollectRetryModulesInvalidJSONFailsAndKeepsOldReport(t *testing.T) {
	oldJSON := `{"schema_version":"1.0","mode":"real","modules":{"cpu":{"status":"ok"},"bmc":{"status":"error"}}}`
	s, _, task, step, _ := runCollectStepForTest(t, oldJSON,
		map[string]any{"modules": []string{"bmc"}},
		server.SSHExec{ExitCode: 0, Stdout: "OK{broken"})

	if task.Status != server.TaskFailed || step.Status != server.StepFailed {
		t.Fatalf("重试输出非法 JSON 应回退 failed：task=%+v step=%+v", task, step)
	}
	if !strings.HasPrefix(step.Detail, "采集报告解析失败：") {
		t.Fatalf("非法 JSON detail 不符：%q", step.Detail)
	}
	saved, err := s.store.GetDeliveryReport("m4", "collect")
	if err != nil || saved != oldJSON {
		t.Fatalf("非法输出不应覆盖旧报告：saved=%q err=%v", saved, err)
	}
}

func TestRunCollectStepRejectsIllegalModules(t *testing.T) {
	s, base := startTestServer(t, true, nil)
	admin := loginAs(t, base, "admin", "admin123")
	prepareRemoteNode(t, base, "m4")
	executed := 0
	s.dialer = &fakeDialer{dial: func(ctx context.Context, target server.Target) (server.SSHConn, error) {
		return &fakeRemoteConn{
			sftp: newMemSFTP(),
			exec: func(ctx context.Context, cmd string) (server.SSHExec, error) {
				executed++
				return server.SSHExec{ExitCode: 0, Stdout: `{"modules":{"bmc":{"status":"ok"}}}`}, nil
			},
		}, nil
	}}
	for _, modules := range [][]string{
		{"bogus"},
		{"cpu;rm"},
		{"--all"},
		{"bmc", "bogus"},
		{"bmc", "--all"},
	} {
		status, body := doAs(t, "POST", base+"/api/v1/nodes/m4/steps/collect/run", admin,
			map[string]any{"modules": modules})
		if status != 400 {
			t.Errorf("非法模块 %v 应返回 400，得到 %d %s", modules, status, body)
			continue
		}
		if !strings.Contains(string(body), "采集模块校验失败") {
			t.Errorf("非法模块 %v 错误信息应说明模块校验失败：%s", modules, body)
		}
	}
	if executed != 0 {
		t.Fatalf("非法模块不应执行远端命令，实际执行 %d 次", executed)
	}
	tasks, err := s.store.ListTasks("m4", 50)
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	if len(tasks) != 0 {
		t.Fatalf("非法模块不应创建任务，得到 %+v", tasks)
	}
}

func TestRunSyncCollectExit0SuccessSavesReport(t *testing.T) {
	raw := `{"schema_version":"1.0","mode":"real","run_dir":"/var/lib/aisuan/delivery/m4/001","modules":{"cpu":{"status":"ok"},"gpu":{"status":"ok"}}}` + "\n"
	s, base, admin, task, step := runSyncTaskForTest(t, "collect", server.SSHExec{ExitCode: 0, Stdout: raw})

	if task.Status != server.TaskSuccess {
		t.Fatalf("完整 collect 退出码 0 任务应为 success，得到 %q（log=%q）", task.Status, task.Log)
	}
	if step.Status != server.StepSuccess {
		t.Fatalf("完整 collect 退出码 0 步骤应为 success，得到 %+v", step)
	}
	saved, err := s.store.GetDeliveryReport("m4", "collect")
	if err != nil {
		t.Fatalf("完整 collect 退出码 0 应落盘报告：%v", err)
	}
	if saved != strings.TrimSpace(raw) {
		t.Fatalf("保存的报告应为原始 stdout（TrimSpace），得到 %q", saved)
	}
	status, body := doAs(t, "GET", base+"/api/v1/nodes/m4/report?step=collect", admin, nil)
	if status != 200 {
		t.Fatalf("成功采集后报告接口应返回 200，得到 %d %s", status, body)
	}
}

func TestRunCollectWithoutModulesUsesFullCommand(t *testing.T) {
	newStdout := `{"schema_version":"1.0","mode":"real","modules":{"cpu":{"status":"ok"}}}`
	_, _, task, step, cmds := runCollectStepForTest(t, "", nil, server.SSHExec{ExitCode: 0, Stdout: newStdout})
	if len(cmds) != 1 || cmds[0] != "aisuan collect --all --json --no-pager" {
		t.Fatalf("未指定模块时应执行全量采集命令，实际：%v", cmds)
	}
	if task.Status != server.TaskSuccess || step.Status != server.StepSuccess {
		t.Fatalf("全量采集应成功：task=%+v step=%+v", task, step)
	}
}
