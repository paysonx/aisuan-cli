package gfserver

import (
	"context"
	"errors"
	"strings"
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
