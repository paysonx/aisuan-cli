package gfserver

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"aisuan/internal/contract"
	"aisuan/internal/server"
)

func TestDashboardAggregates(t *testing.T) {
	cst := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, cst)
	s, base := startTestServer(t, false, func() time.Time { return now })
	// 节点：3 台（2 在线 1 离线）
	for _, n := range []struct {
		id, os string
		seen   time.Time
	}{
		{"n1", "Ubuntu 22.04", now.Add(-20 * time.Second)},
		{"n2", "Ubuntu 22.04", now.Add(-5 * time.Second)},
		{"n3", "Rocky 9", now.AddDate(0, 0, -30)},
	} {
		if err := s.store.UpsertNodeAt(contract.NodeReport{MachineID: n.id, Hostname: "h", OS: n.os}, n.seen); err != nil {
			t.Fatal(err)
		}
	}
	// 执行：6 条在近 7 天内（今天 2 条，昨天 2 条，前天 1 条，6 天前 1 条），另 1 条 8 天前不计入 trend；失败 2 条
	execs := []struct {
		code int
		at   time.Time
	}{
		{0, now.Add(-1 * time.Hour)}, {1, now.Add(-2 * time.Hour)}, // 今天：2 条 1 失败
		{0, now.Add(-25 * time.Hour)}, {0, now.Add(-26 * time.Hour)}, // 昨天：2 成功
		{0, now.Add(-49 * time.Hour)},     // 前天：1 成功
		{0, now.Add(-6 * 24 * time.Hour)}, // 6 天前
		{1, now.Add(-8 * 24 * time.Hour)}, // 8 天前（总数计入，trend 不计）
	}
	for i, e := range execs {
		if _, err := s.store.SaveExecResultAt("n1", fmt.Sprintf("cmd-%d", i), e.code, "", "", 10, e.at); err != nil {
			t.Fatal(err)
		}
	}
	// 报告 2 份
	_, _ = s.store.SaveReportAt("n1", "a.json", 100, []byte(`{}`), "/tmp/a.json", now.Add(-time.Hour))
	_, _ = s.store.SaveReportAt("n2", "b.json", 250, []byte(`{}`), "/tmp/b.json", now.Add(-2*time.Hour))
	// 日志 6 条保证只取 5
	s.logs = nil
	for i := 0; i < 6; i++ {
		s.logf("info", "test", "log-%d", i)
	}

	st, body, _ := doReq(t, "GET", base+"/api/v1/dashboard", nil)
	if st != 200 {
		t.Fatalf("dashboard = %d %s", st, body)
	}
	d := decodeBody[dashboardResponse](t, body)
	if d.Nodes.Total != 3 || d.Nodes.Online != 2 || d.Nodes.Offline != 1 || d.Nodes.OnlineRate != 66.7 {
		t.Fatalf("nodes = %+v", d.Nodes)
	}
	if len(d.Deliveries) != 3 ||
		d.Deliveries[0].MachineID != "n2" || !d.Deliveries[0].Online ||
		d.Deliveries[1].MachineID != "n1" || !d.Deliveries[1].Online ||
		d.Deliveries[2].MachineID != "n3" || d.Deliveries[2].Online {
		t.Fatalf("首页节点应按心跳新旧依次返回 n2、n1、n3，实际 %+v", d.Deliveries)
	}
	if d.Execs.Total != 7 || d.Execs.Success != 5 || d.Execs.Failed != 2 || d.Execs.SuccessRate != 71.4 {
		t.Fatalf("execs = %+v", d.Execs)
	}
	if d.Reports.Total != 2 || d.Reports.TotalSize != 350 {
		t.Fatalf("reports = %+v", d.Reports)
	}
	if len(d.Trend) != 7 || d.Trend[0].Date != "2026-12-17" || d.Trend[6].Date != "2026-12-23" {
		t.Fatalf("trend dates = %+v", d.Trend)
	}
	if d.Trend[6].Execs != 2 || d.Trend[6].Success != 1 || d.Trend[6].Failed != 1 || d.Trend[6].SuccessRate != 50 {
		t.Fatalf("today trend = %+v", d.Trend[6])
	}
	if d.Trend[5].Execs != 2 || d.Trend[5].SuccessRate != 100 || d.Trend[4].Execs != 1 || d.Trend[0].Execs != 1 {
		t.Fatalf("trend = %+v", d.Trend)
	}
	if d.Trend[3].Execs != 0 || d.Trend[3].SuccessRate != 0 {
		t.Fatalf("空天 %+v", d.Trend[3])
	}
	if sum := func() int {
		n := 0
		for _, p := range d.Trend {
			n += p.Execs
		}
		return n
	}(); sum != 6 {
		t.Fatalf("trend 合计应排除 8 天前记录: %d", sum)
	}
	if len(d.OsDistribution) != 2 || d.OsDistribution[0] != (osDistItem{Name: "Ubuntu 22.04", Count: 2}) {
		t.Fatalf("os = %+v", d.OsDistribution)
	}
	if len(d.RecentExecs) != 5 || d.RecentExecs[0].Cmd != "cmd-0" {
		t.Fatalf("recent_execs = %+v", d.RecentExecs)
	}
	if len(d.RecentReports) != 2 || d.RecentReports[0].Manifest != nil || d.RecentReports[1].Manifest != nil || !strings.Contains(string(body), `"recent_reports"`) || strings.Contains(string(body), `"stored_path"`) {
		t.Fatalf("recent_reports 不应含 manifest/stored_path: %s", body)
	}
	if len(d.RecentLogs) != 5 || d.RecentLogs[0].Message != "log-5" {
		t.Fatalf("recent_logs = %+v", d.RecentLogs)
	}
	if !d.GeneratedAt.Equal(now.UTC()) {
		t.Fatalf("generated_at = %v", d.GeneratedAt)
	}
}

func TestDashboardEmptyData(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return now })
	s.logs = nil
	_, body, _ := doReq(t, "GET", base+"/api/v1/dashboard", nil)
	raw := string(body)
	for _, want := range []string{`"trend":[`, `"os_distribution":[]`, `"recent_execs":[]`, `"recent_reports":[]`, `"recent_logs":[]`, `"deliveries":[]`, `"online_rate":0`, `"success_rate":0`} {
		if !strings.Contains(raw, want) {
			t.Fatalf("空数据应含 %s: %s", want, raw)
		}
	}
	d := decodeBody[dashboardResponse](t, body)
	if len(d.Trend) != 7 || d.Trend[0].Execs != 0 {
		t.Fatalf("空 trend = %+v", d.Trend)
	}
}

func TestDashboardDeliveries(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return now })
	for _, id := range []string{"n-nosteps", "n-running", "n-failed", "n-review", "n-done", "n-pending", "n-rerun"} {
		if err := s.store.UpsertNodeAt(contract.NodeReport{
			MachineID: id, Hostname: "host-" + id, IPs: []string{"10.10.0.9", "10.10.0.10"},
		}, now); err != nil {
			t.Fatal(err)
		}
	}
	// n-noip：无 IP 节点，验证 ips 输出为 [] 而非 null
	if err := s.store.UpsertNodeAt(contract.NodeReport{
		MachineID: "n-noip", Hostname: "host-n-noip",
	}, now); err != nil {
		t.Fatal(err)
	}
	steps := []server.DeliveryStepState{
		{MachineID: "n-running", Step: server.StepPrecheck, Status: server.StepSuccess},
		{MachineID: "n-running", Step: server.StepCollect, Status: server.StepRunning},
		{MachineID: "n-failed", Step: server.StepPrecheck, Status: server.StepSuccess},
		{MachineID: "n-failed", Step: server.StepCollect, Status: server.StepSuccess},
		{MachineID: "n-failed", Step: server.StepStressPlan, Status: server.StepSuccess},
		{MachineID: "n-failed", Step: server.StepStress, Status: server.StepFailed},
		{MachineID: "n-review", Step: server.StepPrecheck, Status: server.StepSuccess},
		{MachineID: "n-review", Step: server.StepCollect, Status: server.StepSuccess},
		{MachineID: "n-review", Step: server.StepStressPlan, Status: server.StepSuccess},
		{MachineID: "n-review", Step: server.StepStress, Status: server.StepSuccess},
		{MachineID: "n-review", Step: server.StepSecondCollect, Status: server.StepSuccess},
		{MachineID: "n-review", Step: server.StepReview, Status: server.StepReviewPending},
		{MachineID: "n-done", Step: server.StepPrecheck, Status: server.StepSuccess},
		{MachineID: "n-done", Step: server.StepCollect, Status: server.StepSuccess},
		{MachineID: "n-done", Step: server.StepStressPlan, Status: server.StepSuccess},
		{MachineID: "n-done", Step: server.StepStress, Status: server.StepSuccess},
		{MachineID: "n-done", Step: server.StepSecondCollect, Status: server.StepSuccess},
		{MachineID: "n-done", Step: server.StepReview, Status: server.StepSuccess},
		// 前序成功 + 当前 pending → 待<步骤简称>
		{MachineID: "n-pending", Step: server.StepPrecheck, Status: server.StepSuccess},
		{MachineID: "n-pending", Step: server.StepCollect, Status: server.StepPending},
		// 复核待处理时重跑预检：running 优先于 review-pending，应显示"预检中"
		{MachineID: "n-rerun", Step: server.StepPrecheck, Status: server.StepRunning},
		{MachineID: "n-rerun", Step: server.StepReview, Status: server.StepReviewPending},
	}
	for _, st := range steps {
		if err := s.store.UpsertStep(st); err != nil {
			t.Fatalf("UpsertStep %s/%s: %v", st.MachineID, st.Step, err)
		}
	}
	st, body, _ := doReq(t, "GET", base+"/api/v1/dashboard", nil)
	if st != 200 {
		t.Fatalf("dashboard = %d %s", st, body)
	}
	d := decodeBody[dashboardResponse](t, body)
	if len(d.Deliveries) != 8 {
		t.Fatalf("deliveries=%d, 期望 8", len(d.Deliveries))
	}
	byID := make(map[string]dashboardDelivery, len(d.Deliveries))
	for _, dv := range d.Deliveries {
		byID[dv.MachineID] = dv
	}
	cases := []struct {
		id, stage, step, status string
		attention               bool
	}{
		{"n-nosteps", "未开始", "", "", false},
		{"n-running", "采集中", "collect", "running", false},
		{"n-failed", "失败待重跑", "stress", "failed", true},
		{"n-review", "待复核", "review", "review", true},
		{"n-done", "已完成", "", "", false},
		{"n-pending", "待采集", "collect", "pending", false},
		{"n-rerun", "预检中", "precheck", "running", false},
		{"n-noip", "未开始", "", "", false},
	}
	for _, c := range cases {
		dv, ok := byID[c.id]
		if !ok {
			t.Fatalf("缺少机器 %s", c.id)
		}
		if dv.Stage != c.stage || dv.CurrentStep != c.step || dv.StepStatus != c.status || dv.NeedsAttention != c.attention {
			t.Fatalf("%s: got stage=%q step=%q status=%q attention=%v, want %q %q %q %v",
				c.id, dv.Stage, dv.CurrentStep, dv.StepStatus, dv.NeedsAttention, c.stage, c.step, c.status, c.attention)
		}
		wantIPs := 2
		if c.id == "n-noip" {
			wantIPs = 0
		}
		if !dv.Online || dv.Hostname == "" || len(dv.IPs) != wantIPs {
			t.Fatalf("%s: online/hostname/ips 缺失: %+v", c.id, dv)
		}
		if dv.IPs == nil {
			t.Fatalf("%s: ips 不应为 nil", c.id)
		}
	}
	raw := string(body)
	if strings.Contains(raw, `"ips":null`) {
		t.Fatalf("ips 不应序列化为 null: %s", raw)
	}
}
