package gfserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"aisuan/internal/server"
)

func decodeTaskResult(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	if len(raw) == 0 {
		t.Fatalf("任务 result 为空")
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("解析任务 result 失败: %v (%s)", err, raw)
	}
	return out
}

func TestRunStepStoresReadableStructuredResults(t *testing.T) {
	cases := []struct {
		name        string
		step        string
		res         server.SSHExec
		wantStatus  server.TaskStatus
		wantKind    string
		wantSummary string
		check       func(t *testing.T, result map[string]any)
	}{
		{
			name: "precheck",
			step: "precheck",
			res: server.SSHExec{ExitCode: 0, Stdout: `{
				"schema_version":"1.0",
				"tools":{"bmc":{"present":true,"version":"1.2"},"gpu":{"present":false}},
				"required":["bmc","gpu"],"missing":["gpu"],"ok":false,"exit_code":0
			}`},
			wantStatus:  server.TaskSuccess,
			wantKind:    "precheck",
			wantSummary: "预检查未通过：缺失 gpu",
			check: func(t *testing.T, result map[string]any) {
				tools, ok := result["tools"].([]any)
				if !ok || len(tools) != 2 {
					t.Fatalf("precheck result 应包含两个工具，得到 %#v", result["tools"])
				}
			},
		},
		{
			name: "collect-partial",
			step: "collect",
			res: server.SSHExec{ExitCode: 2, Stdout: `{
				"schema_version":"1.0","mode":"real","run_dir":"/var/lib/aisuan/delivery/m4/001",
				"modules":{
					"cpu":{"status":"ok","data":{},"warnings":[]},
					"bmc":{"status":"error","data":{},"warnings":["ipmitool 不可用"]}
				}
			}`},
			wantStatus:  server.TaskPartialSuccess,
			wantKind:    "collect",
			wantSummary: "部分成功：bmc",
			check: func(t *testing.T, result map[string]any) {
				abnormal, ok := result["abnormal_modules"].([]any)
				if !ok || len(abnormal) != 1 || abnormal[0] != "bmc" {
					t.Fatalf("collect result abnormal_modules 不符: %#v", result["abnormal_modules"])
				}
				if result["modules_total"] != float64(2) {
					t.Fatalf("modules_total 应为 2，得到 %#v", result["modules_total"])
				}
			},
		},
		{
			name: "second-collect-partial",
			step: "second-collect",
			res: server.SSHExec{ExitCode: 2, Stdout: `{
				"schema_version":"1.0","run_dir":"/var/lib/aisuan/delivery/m4/001",
				"rows":[
					{"field":"name","first":"A","second":"A","diff":false},
					{"field":"temperature","first":"50","second":"62","diff":true}
				],
				"gpu_status":"ok"
			}`},
			wantStatus:  server.TaskPartialSuccess,
			wantKind:    "second-collect",
			wantSummary: "二次采集部分成功：对比 2 项，1 项有差异；GPU 状态：ok",
			check: func(t *testing.T, result map[string]any) {
				if result["diff_count"] != float64(1) {
					t.Fatalf("second-collect result diff_count 应为 1，得到 %#v", result["diff_count"])
				}
				rows, ok := result["rows"].([]any)
				if !ok || len(rows) != 2 {
					t.Fatalf("second-collect result rows 不符: %#v", result["rows"])
				}
			},
		},
		{
			name: "report",
			step: "report",
			res: server.SSHExec{ExitCode: 0, Stdout: `{
				"schema_version":"1.0","run_dir":"/var/lib/aisuan/delivery/m4/001",
				"pdf_path":"/var/lib/aisuan/delivery/m4/001/report.pdf",
				"config_sheet_path":"/var/lib/aisuan/delivery/m4/001/config-sheet.txt",
				"evidence_path":"/var/lib/aisuan/delivery/m4/001/evidence",
				"evidence_archive":"/var/lib/aisuan/delivery/m4/001/evidence.tar.gz",
				"config_sheet_items":4,"anomaly_count":1,"unverified_count":2
			}`},
			wantStatus:  server.TaskSuccess,
			wantKind:    "report",
			wantSummary: "验收报告已生成：异常 1 项，未实机验证 2 项，配置表 4 项",
			check: func(t *testing.T, result map[string]any) {
				if result["config_sheet_items"] != float64(4) {
					t.Fatalf("report result config_sheet_items 应为 4，得到 %#v", result["config_sheet_items"])
				}
				if result["run_dir"] != "/var/lib/aisuan/delivery/m4/001" {
					t.Fatalf("report result run_dir 不符: %#v", result["run_dir"])
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, base, admin, task, _ := runSyncTaskForTest(t, tc.step, tc.res)
			if task.Status != tc.wantStatus {
				t.Fatalf("任务状态应为 %q，得到 %q（log=%s）", tc.wantStatus, task.Status, task.Log)
			}
			result := decodeTaskResult(t, task.Result)
			if result["kind"] != tc.wantKind {
				t.Fatalf("result.kind 应为 %q，得到 %#v", tc.wantKind, result["kind"])
			}
			if result["summary"] != tc.wantSummary {
				t.Fatalf("result.summary 应为 %q，得到 %#v", tc.wantSummary, result["summary"])
			}
			if tc.check != nil {
				tc.check(t, result)
			}
			// 任务详情 API 应返回同一条结构化结果。
			status, body := doAs(t, "GET", base+"/api/v1/tasks/"+itoa64(task.ID), admin, nil)
			if status != 200 {
				t.Fatalf("GET 任务失败: %d %s", status, body)
			}
			detail := decodeBody[struct {
				Task server.Task `json:"task"`
			}](t, body).Task
			if string(detail.Result) != string(task.Result) {
				t.Fatalf("任务详情 result 不一致: want=%s got=%s", task.Result, detail.Result)
			}
			s.logf("info", "test", "case %s ok", tc.name)
		})
	}
}

func TestLegacyStressPlanStepsMergeIntoFiveSteps(t *testing.T) {
	s, base := startTestServer(t, false, nil)
	admin := loginAs(t, base, "admin", "admin123")
	// 建节点（心跳）与凭据。
	if status, body := doAs(t, "POST", base+"/api/v1/beacon", "", map[string]any{
		"machine_id": "m-legacy", "hostname": "host-legacy", "ips": []string{"10.9.0.2"}, "os": "linux",
	}); status != 200 {
		t.Fatalf("beacon 失败: %d %s", status, body)
	}
	if err := s.store.UpsertStep(server.DeliveryStepState{
		MachineID: "m-legacy", Step: server.StepStressPlan, Status: server.StepSuccess, Detail: "旧压测计划成功",
	}); err != nil {
		t.Fatalf("写入旧步骤失败: %v", err)
	}
	status, body := doAs(t, "GET", base+"/api/v1/nodes/m-legacy/steps", admin, nil)
	if status != 200 {
		t.Fatalf("步骤查询失败: %d %s", status, body)
	}
	steps := decodeBody[struct {
		Steps []server.DeliveryStepState `json:"steps"`
	}](t, body).Steps
	if len(steps) != 5 {
		t.Fatalf("应返回 5 个步骤，得到 %d: %+v", len(steps), steps)
	}
	byStep := map[server.DeliveryStep]server.DeliveryStepState{}
	for _, st := range steps {
		byStep[st.Step] = st
	}
	if _, exists := byStep[server.StepStressPlan]; exists {
		t.Fatalf("不应返回旧 stress-plan 步骤: %+v", byStep)
	}
	if byStep[server.StepStress].Status != server.StepSuccess || byStep[server.StepStress].Detail != "旧压测计划成功" {
		t.Fatalf("旧 stress-plan 应映射为 stress 成功: %+v", byStep[server.StepStress])
	}
}

func waitStressRefresherGone(t *testing.T, s *Server, taskID int64) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if s.refresherOf(taskID) == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("压测任务 #%d 的日志刷新器未注销", taskID)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func waitTaskLogContains(t *testing.T, base, admin string, taskID int64, substr string, timeout time.Duration) server.Task {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		status, body := doAs(t, "GET", base+"/api/v1/tasks/"+itoa64(taskID), admin, nil)
		if status != 200 {
			t.Fatalf("GET 任务失败: %d %s", status, body)
		}
		task := decodeBody[struct {
			Task server.Task `json:"task"`
		}](t, body).Task
		if strings.Contains(task.Log, substr) {
			return task
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待任务日志包含 %q 超时，当前日志：%s", substr, task.Log)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

const (
	stressLogTestTaskID = "task-01234567-89ab-cdef-0123-456789abcdef"
	stressLogTestMap    = `{"schema_version":"1.0","tasks":[{"index":1,"tool":"gpuburn","task_id":"` + stressLogTestTaskID + `","status":"running"}]}`
	stressLogTestLog    = `/var/lib/aisuan/evidence/` + stressLogTestTaskID + `/run.log`
)

func newStressLogSFTP(runBase string) *memSFTP {
	fs := newMemSFTP()
	fs.dirs[runBase] = true
	fs.files[runBase+"/stress-tasks.json"] = []byte(stressLogTestMap)
	fs.files[stressLogTestLog] = []byte("INITIAL_LOG_LINE\n")
	return fs
}

func stressLogDialer(fs *memSFTP, fallback bool) *fakeDialer {
	return &fakeDialer{dial: func(ctx context.Context, target server.Target) (server.SSHConn, error) {
		return &fakeRemoteConn{
			sftp: fs,
			exec: func(ctx context.Context, cmd string) (server.SSHExec, error) {
				switch {
				case strings.Contains(cmd, "gpu stress --plan") && strings.Contains(cmd, "--detach"):
					if fallback {
						return server.SSHExec{ExitCode: 2, Stderr: "错误：--plan 计划模式按顺序执行全部工具，不支持 --detach"}, nil
					}
					return server.SSHExec{ExitCode: 0, Stdout: `{"task_id":"` + stressLogTestTaskID + `"}` + "\n"}, nil
				case strings.Contains(cmd, "gpu stress --plan"):
					return server.SSHExec{ExitCode: 0, Stdout: "SYNC_OUTPUT_ONLY\n"}, nil
				case strings.HasPrefix(cmd, "aisuan task show "):
					return server.SSHExec{ExitCode: 0, Stdout: `{"id":"` + stressLogTestTaskID + `","status":"running"}`}, nil
				case strings.Contains(cmd, "aisuan task cancel "):
					return server.SSHExec{ExitCode: 0}, nil
				}
				return server.SSHExec{ExitCode: 1, Stderr: "unexpected: " + cmd}, nil
			},
		}, nil
	}}
}

func TestStressRunningLogAutoPollAndFullDownload(t *testing.T) {
	s, base := startTestServer(t, true, nil)
	admin := loginAs(t, base, "admin", "admin123")
	prepareRemoteNode(t, base, "m-auto")
	runBase := "/var/lib/aisuan/delivery/m-auto/001"
	fs := newStressLogSFTP(runBase)
	s.dialer = stressLogDialer(fs, false)
	s.pollInterval = time.Hour
	s.logPollInterval = 5 * time.Millisecond

	status, body := doAs(t, "POST", base+"/api/v1/nodes/m-auto/steps/stress/run", admin, map[string]any{"preset": "burn-30m"})
	if status != 200 {
		t.Fatalf("执行 stress 失败: %d %s", status, body)
	}
	taskID := decodeBody[struct {
		Task server.Task `json:"task"`
	}](t, body).Task.ID
	waitTaskLogContains(t, base, admin, taskID, "INITIAL_LOG_LINE", 3*time.Second)

	longLog := "FULL_LOG_BEGIN\n" + strings.Repeat("0123456789", 1000) + "\nFULL_LOG_END\n"
	fs.mu.Lock()
	fs.files[stressLogTestLog] = []byte(longLog)
	fs.mu.Unlock()

	task := waitTaskLogContains(t, base, admin, taskID, "FULL_LOG_END", 3*time.Second)
	if !strings.Contains(task.Log, "FULL_LOG_BEGIN") || strings.Contains(task.Log, "…(截断)…") {
		t.Fatalf("运行中压测日志应完整未截断: len=%d", len(task.Log))
	}
	if !strings.Contains(task.Log, "===== 工具 1：gpuburn") {
		t.Fatalf("压测日志缺少工具分段标题: %s", task.Log)
	}

	// 取消任务并等待最终日志归档。
	if status, body := doAs(t, "POST", base+"/api/v1/tasks/"+itoa64(taskID)+"/cancel", admin, nil); status != 200 {
		t.Fatalf("取消失败: %d %s", status, body)
	}
	waitStressRefresherGone(t, s, taskID)
	final, err := s.store.GetTask(taskID)
	if err != nil {
		t.Fatalf("查询任务失败: %v", err)
	}
	if final.Status != server.TaskCanceled {
		t.Fatalf("任务应 canceled，得到 %q", final.Status)
	}
	if !strings.Contains(final.Log, "FULL_LOG_END") {
		t.Fatalf("终态任务日志应由 run.log 完整归档: %s", final.Log)
	}
	if fileLog := s.readTaskLogFile(taskID); !strings.Contains(fileLog, "FULL_LOG_END") {
		t.Fatalf("终态任务日志文件应已落盘")
	}
	status, body = doAs(t, "GET", base+"/api/v1/tasks/"+itoa64(taskID)+"/log/download", admin, nil)
	if status != 200 {
		t.Fatalf("下载任务日志失败: %d %s", status, body)
	}
	if !strings.Contains(string(body), "FULL_LOG_BEGIN") || !strings.Contains(string(body), "FULL_LOG_END") {
		t.Fatalf("下载日志不完整: len=%d", len(body))
	}
}

func TestStressLogManualRefresh(t *testing.T) {
	s, base := startTestServer(t, true, nil)
	admin := loginAs(t, base, "admin", "admin123")
	prepareRemoteNode(t, base, "m-manual")
	runBase := "/var/lib/aisuan/delivery/m-manual/001"
	fs := newStressLogSFTP(runBase)
	s.dialer = stressLogDialer(fs, false)
	s.pollInterval = time.Hour
	s.logPollInterval = time.Hour // 只靠手动刷新
	status, body := doAs(t, "POST", base+"/api/v1/nodes/m-manual/steps/stress/run", admin, map[string]any{"preset": "burn-30m"})
	if status != 200 {
		t.Fatalf("执行 stress 失败: %d %s", status, body)
	}
	taskID := decodeBody[struct {
		Task server.Task `json:"task"`
	}](t, body).Task.ID
	// 等待任务启动并登记刷新器。
	deadline := time.Now().Add(3 * time.Second)
	for s.refresherOf(taskID) == nil {
		if time.Now().After(deadline) {
			t.Fatalf("压测刷新器未登记")
		}
		time.Sleep(5 * time.Millisecond)
	}
	fs.mu.Lock()
	fs.files[stressLogTestLog] = []byte("MANUAL_REFRESH_LINE\n")
	fs.mu.Unlock()
	status, body = doAs(t, "POST", base+"/api/v1/tasks/"+itoa64(taskID)+"/log/refresh", admin, nil)
	if status != 200 {
		t.Fatalf("手动刷新失败: %d %s", status, body)
	}
	task := decodeBody[struct {
		Task server.Task `json:"task"`
	}](t, body).Task
	if !strings.Contains(task.Log, "MANUAL_REFRESH_LINE") {
		t.Fatalf("手动刷新后日志未包含最新内容: %s", task.Log)
	}
	if !strings.Contains(task.Log, "===== 工具 1：gpuburn") {
		t.Fatalf("手动刷新日志缺少工具标题: %s", task.Log)
	}
	if status, _ := doAs(t, "POST", base+"/api/v1/tasks/"+itoa64(taskID)+"/cancel", admin, nil); status != 200 {
		t.Fatalf("取消失败: %d", status)
	}
	waitStressRefresherGone(t, s, taskID)
}

func TestStressFallbackArchivesFullLogAndDownload(t *testing.T) {
	s, base := startTestServer(t, true, nil)
	admin := loginAs(t, base, "admin", "admin123")
	prepareRemoteNode(t, base, "m-fallback")
	runBase := "/var/lib/aisuan/delivery/m-fallback/001"
	fs := newStressLogSFTP(runBase)
	fullLog := "FULL_LOG_BEGIN\n" + strings.Repeat("abcdefghij", 900) + "\nFULL_LOG_END\n"
	fs.files[stressLogTestLog] = []byte(fullLog)
	s.dialer = stressLogDialer(fs, true)
	s.pollInterval = 5 * time.Millisecond
	status, body := doAs(t, "POST", base+"/api/v1/nodes/m-fallback/steps/stress/run", admin, map[string]any{"preset": "burn-30m"})
	if status != 200 {
		t.Fatalf("执行 stress 失败: %d %s", status, body)
	}
	taskID := decodeBody[struct {
		Task server.Task `json:"task"`
	}](t, body).Task.ID
	task := waitTaskTerminal(t, base, admin, taskID, 5*time.Second)
	if task.Status != server.TaskSuccess {
		t.Fatalf("回退同步压测应成功，得到 %+v", task)
	}
	waitStressRefresherGone(t, s, taskID)
	task, err := s.store.GetTask(taskID)
	if err != nil {
		t.Fatalf("查询任务失败: %v", err)
	}
	if !strings.Contains(task.Log, "FULL_LOG_BEGIN") || !strings.Contains(task.Log, "FULL_LOG_END") {
		t.Fatalf("回退压测终态日志应归档完整 run.log，当前：%s", task.Log)
	}
	if strings.Contains(task.Log, "…(截断)…") || strings.Contains(task.Log, "SYNC_OUTPUT_ONLY") {
		t.Fatalf("回退压测日志不应被截断或被命令 stdout 覆盖")
	}
	if fileLog := s.readTaskLogFile(taskID); fileLog != task.Log {
		t.Fatalf("落盘日志与任务日志不一致: file=%d task=%d", len(fileLog), len(task.Log))
	}
	status, body = doAs(t, "GET", base+"/api/v1/tasks/"+itoa64(taskID)+"/log/download", admin, nil)
	if status != 200 {
		t.Fatalf("下载日志失败: %d %s", status, body)
	}
	if !strings.Contains(string(body), "FULL_LOG_BEGIN") || !strings.Contains(string(body), "FULL_LOG_END") {
		t.Fatalf("下载日志不完整: len=%d", len(body))
	}
}
