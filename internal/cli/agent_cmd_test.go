package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"aisuan/internal/contract"
	"aisuan/internal/flow"
	"aisuan/internal/task"
)

// waitForAgent 轮询等待条件成立，避免测试对调度顺序做脆弱假设。
func waitForAgent(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("等待超时：%s", msg)
}

func TestAgentUnitTextAndPrintUnit(t *testing.T) {
	txt := agentUnitText("/opt/aisuan/bin/aisuan", "http://10.0.0.5:8080", 15*time.Second)
	for _, want := range []string{
		"[Unit]", "[Service]", "[Install]",
		"ExecStart=/opt/aisuan/bin/aisuan agent --server http://10.0.0.5:8080 --interval 15s",
		"Restart=always", "RestartSec=5", "WantedBy=multi-user.target",
	} {
		if !strings.Contains(txt, want) {
			t.Errorf("unit 模板缺少 %q:\n%s", want, txt)
		}
	}

	rt := testRuntime(t)
	code, out := runWithRuntime(rt, "agent", "--print-unit")
	if code != 0 {
		t.Fatalf("agent --print-unit 应成功，code=%d out=%s", code, out)
	}
	for _, want := range []string{
		"ExecStart=/usr/local/bin/aisuan agent --server <SERVER_URL> --interval 30s",
		"Restart=always", "[Service]", "[Install]",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("--print-unit 输出缺少 %q:\n%s", want, out)
		}
	}

	code, out = runWithRuntime(rt, "agent", "--print-unit", "--server", "http://hb.local:9000", "--interval", "10s")
	if code != 0 {
		t.Fatalf("带 --server 的 --print-unit 应成功，code=%d out=%s", code, out)
	}
	if !strings.Contains(out, "ExecStart=/usr/local/bin/aisuan agent --server http://hb.local:9000 --interval 10s") {
		t.Errorf("--print-unit 应使用传入的 server/interval:\n%s", out)
	}
}

func TestAgentBeaconEndpointValidation(t *testing.T) {
	cases := []struct {
		name    string
		server  string
		want    string
		wantErr bool
	}{
		{"基础地址", "http://127.0.0.1:8080", "http://127.0.0.1:8080/api/v1/beacon", false},
		{"末尾斜杠", "https://hb.example.com/", "https://hb.example.com/api/v1/beacon", false},
		{"带路径前缀", "https://hb.example.com/base/", "https://hb.example.com/base/api/v1/beacon", false},
		{"空地址", "   ", "", true},
		{"缺协议", "127.0.0.1:8080", "", true},
		{"非 HTTP 协议", "ftp://127.0.0.1", "", true},
		{"缺主机", "http://", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := agentBeaconEndpoint(tc.server)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("期望报错，实际得到 %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("不期望报错: %v", err)
			}
			if got != tc.want {
				t.Fatalf("端点 = %q，期望 %q", got, tc.want)
			}
		})
	}
}

func TestAgentCommandRejectsBadFlags(t *testing.T) {
	rt := testRuntime(t)
	code, out := runWithRuntime(rt, "agent")
	if code == 0 || !strings.Contains(out, "缺少 --server") {
		t.Fatalf("缺少 --server 应报错，code=%d out=%s", code, out)
	}
	code, out = runWithRuntime(rt, "agent", "--server", "ftp://bad")
	if code == 0 || !strings.Contains(out, "无效的服务器地址") {
		t.Fatalf("非法服务器地址应报错，code=%d out=%s", code, out)
	}
	code, out = runWithRuntime(rt, "agent", "--server", "http://127.0.0.1:1", "--interval", "0s")
	if code == 0 || !strings.Contains(out, "无效的上报间隔") {
		t.Fatalf("非正 interval 应报错，code=%d out=%s", code, out)
	}
}

func TestBuildNodeReportPayloadFields(t *testing.T) {
	rt := testRuntime(t)
	opts := &rootOpts{machineID: "node-agent-01"}
	rep := buildNodeReport(opts, rt, rt.Now())

	if rep.MachineID != "node-agent-01" {
		t.Errorf("MachineID = %q，期望 node-agent-01", rep.MachineID)
	}
	hostname, _ := os.Hostname()
	if strings.TrimSpace(hostname) != "" && rep.Hostname != hostname {
		t.Errorf("Hostname = %q，期望 %q", rep.Hostname, hostname)
	}
	if strings.TrimSpace(rep.Hostname) == "" {
		t.Error("Hostname 不应为空")
	}
	if rep.IPs == nil {
		t.Error("IPs 应为空切片而非 nil，以保证 JSON 中为数组")
	}
	if strings.TrimSpace(rep.OS) == "" {
		t.Error("OS 不应为空")
	}
	if rep.SentinelAt != "2026-12-22T12:00:00Z" {
		t.Errorf("SentinelAt = %q，期望固定时钟时间", rep.SentinelAt)
	}
	if rep.Progress == nil {
		t.Fatal("Progress 不应为 nil：无运行中任务时应上报 idle 摘要")
	}
	if rep.Progress.Phase != "idle" || rep.Progress.Step != "" || rep.Progress.Status != "pending" ||
		rep.Progress.Detail != "" || rep.Progress.Percent != 0 {
		t.Errorf("idle 进度摘要不符: %+v", *rep.Progress)
	}

	raw, err := json.Marshal(rep)
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatalf("反序列化失败: %v", err)
	}
	for _, key := range []string{"machine_id", "hostname", "ips", "os", "sentinel_at", "progress"} {
		if _, ok := fields[key]; !ok {
			t.Errorf("载荷 JSON 缺少字段 %q: %s", key, raw)
		}
	}
	if fields["machine_id"] != "node-agent-01" || fields["sentinel_at"] != "2026-12-22T12:00:00Z" {
		t.Errorf("载荷字段值不符: %s", raw)
	}
	progress, ok := fields["progress"].(map[string]any)
	if !ok {
		t.Fatalf("progress 应为 JSON 对象: %s", raw)
	}
	if progress["phase"] != "idle" || progress["status"] != "pending" || progress["percent"] != float64(0) {
		t.Errorf("progress JSON 不符: %s", raw)
	}
}

func TestHTTPAgentTransportPostsToBeacon(t *testing.T) {
	var mu sync.Mutex
	var gotMethod, gotPath, gotContentType string
	var gotReport contract.NodeReport
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var rep contract.NodeReport
		_ = json.NewDecoder(r.Body).Decode(&rep)
		mu.Lock()
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotContentType = r.Header.Get("Content-Type")
		gotReport = rep
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	rep := contract.NodeReport{
		MachineID:  "node-http-1",
		Hostname:   "worker-1",
		IPs:        []string{"10.0.0.8"},
		OS:         "Linux",
		SentinelAt: "2026-12-22T12:00:00Z",
		Progress: &contract.ProgressSummary{
			Phase: "stress", Step: "stress", Status: "running",
			Detail: "压测任务运行中：gpuburn", Percent: 42,
		},
	}
	endpoint := strings.TrimRight(srv.URL, "/") + "/api/v1/beacon"
	if err := newHTTPAgentTransport().Post(context.Background(), endpoint, rep); err != nil {
		t.Fatalf("上报失败: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if gotMethod != http.MethodPost || gotPath != "/api/v1/beacon" {
		t.Errorf("请求 = %s %s，期望 POST /api/v1/beacon", gotMethod, gotPath)
	}
	if !strings.HasPrefix(gotContentType, "application/json") {
		t.Errorf("Content-Type = %q，期望 application/json", gotContentType)
	}
	if gotReport.MachineID != rep.MachineID || gotReport.Hostname != rep.Hostname ||
		gotReport.OS != rep.OS || gotReport.SentinelAt != rep.SentinelAt ||
		len(gotReport.IPs) != 1 || gotReport.IPs[0] != "10.0.0.8" {
		t.Errorf("服务端收到的载荷不符: %+v", gotReport)
	}
	if gotReport.Progress == nil {
		t.Fatal("服务端收到的 Progress 不应为 nil")
	}
	if gotReport.Progress.Phase != "stress" || gotReport.Progress.Step != "stress" ||
		gotReport.Progress.Status != "running" || gotReport.Progress.Detail != "压测任务运行中：gpuburn" ||
		gotReport.Progress.Percent != 42 {
		t.Errorf("服务端收到的 Progress 不符: %+v", *gotReport.Progress)
	}
}

func TestHTTPAgentTransportNon2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "服务器维护中", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	err := newHTTPAgentTransport().Post(context.Background(), srv.URL+"/api/v1/beacon", contract.NodeReport{MachineID: "m"})
	if err == nil {
		t.Fatal("非 2xx 响应应返回错误")
	}
	if !strings.Contains(err.Error(), "503") {
		t.Errorf("错误信息应包含状态码 503: %v", err)
	}
}

func TestRunAgentLoopRetriesOnTickWithoutBusyLoop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var attempts atomic.Int32
	ticks := make(chan time.Time, 2)
	transport := agentTransportFunc(func(ctx context.Context, endpoint string, rep contract.NodeReport) error {
		n := attempts.Add(1)
		if n < 3 {
			return errors.New("连接被拒绝")
		}
		cancel()
		return nil
	})
	var out bytes.Buffer
	errCh := make(chan error, 1)
	go func() {
		errCh <- runAgentLoop(ctx, "http://example.test/api/v1/beacon", 2*time.Second, transport,
			func() contract.NodeReport {
				return contract.NodeReport{MachineID: "m1", SentinelAt: "2026-12-22T12:00:00Z"}
			}, ticks, &out)
	}()

	waitForAgent(t, func() bool { return attempts.Load() >= 1 }, "首次上报")
	time.Sleep(25 * time.Millisecond)
	if got := attempts.Load(); got != 1 {
		t.Fatalf("未到 tick 前不应忙等重试，尝试次数=%d", got)
	}
	ticks <- time.Now()
	waitForAgent(t, func() bool { return attempts.Load() >= 2 }, "第二个 tick 的重试")
	time.Sleep(25 * time.Millisecond)
	if got := attempts.Load(); got != 2 {
		t.Fatalf("等待下一个 tick 时不应忙等重试，尝试次数=%d", got)
	}
	ticks <- time.Now()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("ctx 取消后 loop 应返回 nil: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("第三次上报成功后 loop 未退出")
	}
	if got := attempts.Load(); got != 3 {
		t.Fatalf("尝试次数 = %d，期望 3", got)
	}
	text := out.String()
	if strings.Count(text, "上报失败") != 2 || !strings.Contains(text, "2s 后重试") {
		t.Errorf("失败重试日志不符:\n%s", text)
	}
	if !strings.Contains(text, "上报成功") || !strings.Contains(text, "机器=m1") {
		t.Errorf("成功日志不符:\n%s", text)
	}
}

func TestRunAgentLoopContextCancel(t *testing.T) {
	rt := testRuntime(t)
	// 取消前返回错误也不应继续忙等。
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var called atomic.Int32
	err := runAgentLoop(ctx, "http://example.test/api/v1/beacon", time.Second,
		agentTransportFunc(func(ctx context.Context, endpoint string, rep contract.NodeReport) error {
			called.Add(1)
			return nil
		}),
		func() contract.NodeReport { return contract.NodeReport{} },
		make(chan time.Time), &bytes.Buffer{})
	if err != nil {
		t.Fatalf("已取消的 ctx 应直接返回 nil: %v", err)
	}
	if called.Load() != 0 {
		t.Errorf("已取消的 ctx 不应发起上报，called=%d", called.Load())
	}
	// nil 依赖应返回错误而不是 panic。
	if err := runAgentLoop(context.Background(), "x", time.Second, nil, nil, nil, nil); err == nil {
		t.Error("nil transport 应报错")
	}
	_ = rt
}

func TestAgentCommandInjectsTransportAndSendsPayload(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rt := testRuntime(t)
	var mu sync.Mutex
	var gotEndpoint string
	var gotReport contract.NodeReport
	calls := 0
	rt.AgentTransport = agentTransportFunc(func(ctx context.Context, endpoint string, rep contract.NodeReport) error {
		mu.Lock()
		calls++
		gotEndpoint = endpoint
		gotReport = rep
		mu.Unlock()
		cancel()
		return nil
	})
	opts := &rootOpts{machineID: "node-inject-1"}
	var buf bytes.Buffer
	cmd := newAgentCmd(&buf, opts, rt)
	cmd.SetArgs([]string{"--server", "http://beat.test:9090/", "--interval", "5s"})
	cmd.SetContext(ctx)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("agent 命令应干净退出: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if calls != 1 {
		t.Fatalf("注入 transport 调用次数 = %d，期望 1", calls)
	}
	if gotEndpoint != "http://beat.test:9090/api/v1/beacon" {
		t.Errorf("endpoint = %q", gotEndpoint)
	}
	if gotReport.MachineID != "node-inject-1" || gotReport.SentinelAt != "2026-12-22T12:00:00Z" ||
		strings.TrimSpace(gotReport.Hostname) == "" || strings.TrimSpace(gotReport.OS) == "" || gotReport.IPs == nil {
		t.Errorf("命令上报载荷字段不完整: %+v", gotReport)
	}
	if gotReport.Progress == nil || gotReport.Progress.Phase != "idle" || gotReport.Progress.Status != "pending" ||
		gotReport.Progress.Percent != 0 {
		t.Errorf("无运行中任务时心跳 Progress 应为 idle/pending: %+v", gotReport.Progress)
	}
	text := buf.String()
	if !strings.Contains(text, "开始节点心跳上报") || !strings.Contains(text, "上报成功") || !strings.Contains(text, "节点心跳上报已停止") {
		t.Errorf("命令输出不符:\n%s", text)
	}
}

func TestNodeReportWithoutProgressOmitsField(t *testing.T) {
	// 向后兼容：未设置 Progress 时 JSON 不包含 progress 字段，老服务端可正常解析。
	raw, err := json.Marshal(contract.NodeReport{
		MachineID:  "legacy-node",
		Hostname:   "legacy-host",
		IPs:        []string{"10.0.0.9"},
		OS:         "Linux",
		SentinelAt: "2026-12-22T12:00:00Z",
	})
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatalf("反序列化失败: %v", err)
	}
	if _, ok := fields["progress"]; ok {
		t.Errorf("Progress 为 nil 时 JSON 不应包含 progress 字段: %s", raw)
	}
}

func TestAgentProgressFromLocalTaskAndFlowState(t *testing.T) {
	t.Run("运行中任务上报 stress/running", func(t *testing.T) {
		rt := testRuntime(t)
		seedStoredTask(t, rt.Store, task.Task{
			Type:      "gpuburn",
			Status:    contract.TaskRunning,
			StartedAt: rt.Now(),
		})
		opts := &rootOpts{machineID: "node-progress-task"}
		rep := buildNodeReport(opts, rt, rt.Now())
		if rep.Progress == nil {
			t.Fatal("运行中任务应上报 Progress")
		}
		p := rep.Progress
		if p.Phase != "stress" || p.Step != "stress" || p.Status != "running" || p.Percent != 0 {
			t.Errorf("运行中任务的 Progress 不符: %+v", *p)
		}
		if !strings.Contains(p.Detail, "gpuburn") {
			t.Errorf("运行中任务的 Detail 应包含任务类型 gpuburn: %q", p.Detail)
		}
	})

	t.Run("交付流程进行中分区上报 delivery/running", func(t *testing.T) {
		rt := testRuntime(t)
		opts := &rootOpts{machineID: "node-progress-flow"}
		state := flow.NewState("node-progress-flow")
		flow.MarkPhase(state, contract.PhasePrecheck, contract.PhaseDone, "预检通过")
		flow.MarkPhase(state, contract.PhaseCollect, contract.PhaseInProgress, "采集进行中")
		if err := flow.SaveState(rt.Store.Root(), state); err != nil {
			t.Fatalf("保存交付状态失败: %v", err)
		}
		rep := buildNodeReport(opts, rt, rt.Now())
		if rep.Progress == nil {
			t.Fatal("交付流程进行中应上报 Progress")
		}
		p := rep.Progress
		if p.Phase != "delivery" || p.Step != "collect" || p.Status != "running" ||
			p.Detail != "采集进行中" || p.Percent != 16 {
			t.Errorf("交付流程进行中的 Progress 不符: %+v", *p)
		}
	})

	t.Run("六分区已完成且无运行中任务时为 idle", func(t *testing.T) {
		rt := testRuntime(t)
		opts := &rootOpts{machineID: "node-progress-done"}
		state := flow.NewState("node-progress-done")
		for _, p := range contract.Phases() {
			flow.MarkPhase(state, p, contract.PhaseDone, "完成")
		}
		if err := flow.SaveState(rt.Store.Root(), state); err != nil {
			t.Fatalf("保存交付状态失败: %v", err)
		}
		rep := buildNodeReport(opts, rt, rt.Now())
		if rep.Progress == nil || rep.Progress.Phase != "idle" || rep.Progress.Status != "pending" ||
			rep.Progress.Percent != 0 {
			t.Errorf("无运行中任务/流程时应为 idle/pending: %+v", rep.Progress)
		}
	})

	t.Run("runtime 为 nil 时按 idle 处理", func(t *testing.T) {
		rep := buildNodeReport(&rootOpts{machineID: "node-progress-nil"}, nil, time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC))
		if rep.Progress == nil || rep.Progress.Phase != "idle" || rep.Progress.Status != "pending" {
			t.Errorf("nil runtime 应回退 idle/pending: %+v", rep.Progress)
		}
	})
}

func TestAgentCommandReportsProgressPayload(t *testing.T) {
	cases := []struct {
		name        string
		seed        func(t *testing.T, rt *runtime)
		wantPhase   string
		wantStep    string
		wantStatus  string
		wantPercent float64
	}{
		{
			name:        "无运行中任务为 idle",
			seed:        func(t *testing.T, rt *runtime) {},
			wantPhase:   "idle",
			wantStep:    "",
			wantStatus:  "pending",
			wantPercent: 0,
		},
		{
			name: "运行中压测任务为 stress",
			seed: func(t *testing.T, rt *runtime) {
				seedStoredTask(t, rt.Store, task.Task{
					Type:      "gpuburn",
					Status:    contract.TaskRunning,
					StartedAt: rt.Now(),
				})
			},
			wantPhase:   "stress",
			wantStep:    "stress",
			wantStatus:  "running",
			wantPercent: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			rt := testRuntime(t)
			tc.seed(t, rt)
			var mu sync.Mutex
			var got contract.NodeReport
			rt.AgentTransport = agentTransportFunc(func(ctx context.Context, endpoint string, rep contract.NodeReport) error {
				mu.Lock()
				got = rep
				mu.Unlock()
				cancel()
				return nil
			})
			opts := &rootOpts{machineID: "node-progress-cmd"}
			var buf bytes.Buffer
			cmd := newAgentCmd(&buf, opts, rt)
			cmd.SetArgs([]string{"--server", "http://beat.test:9090", "--interval", "5s"})
			cmd.SetContext(ctx)
			if err := cmd.Execute(); err != nil {
				t.Fatalf("agent 命令应干净退出: %v", err)
			}
			mu.Lock()
			rep := got
			mu.Unlock()
			if rep.Progress == nil {
				t.Fatal("上报载荷缺少 Progress")
			}
			if rep.Progress.Phase != tc.wantPhase || rep.Progress.Step != tc.wantStep ||
				rep.Progress.Status != tc.wantStatus {
				t.Errorf("Progress = %+v，期望 phase=%q step=%q status=%q",
					*rep.Progress, tc.wantPhase, tc.wantStep, tc.wantStatus)
			}
			raw, err := json.Marshal(rep)
			if err != nil {
				t.Fatalf("序列化上报载荷失败: %v", err)
			}
			var fields map[string]any
			if err := json.Unmarshal(raw, &fields); err != nil {
				t.Fatalf("反序列化上报载荷失败: %v", err)
			}
			progress, ok := fields["progress"].(map[string]any)
			if !ok {
				t.Fatalf("上报 JSON 缺少 progress 对象: %s", raw)
			}
			if progress["phase"] != tc.wantPhase || progress["step"] != tc.wantStep ||
				progress["status"] != tc.wantStatus || progress["percent"] != tc.wantPercent {
				t.Errorf("progress JSON 不符: %s", raw)
			}
		})
	}
}
