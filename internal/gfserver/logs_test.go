package gfserver

import (
	"strings"
	"testing"
	"time"
)

func TestLogsFilterPaginateNewestFirst(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, nil)
	tick := fixed
	s.now = func() time.Time { tick = tick.Add(time.Second); return tick }
	s.logs = nil
	s.logf("info", "server", "服务启动")
	s.logf("success", "beacon", "收到心跳：srv-gpu-001")
	s.logf("warning", "seed", "写入节点失败：x")
	s.logf("error", "retry", "重跑失败：连接超时")

	type logResp struct {
		Logs     []LogEntry `json:"logs"`
		Total    int        `json:"total"`
		Page     int        `json:"page"`
		PageSize int        `json:"page_size"`
	}
	get := func(q string) logResp {
		st, body, _ := doReq(t, "GET", base+"/api/v1/logs"+q, nil)
		if st != 200 {
			t.Fatalf("GET logs%s = %d %s", q, st, body)
		}
		if strings.Contains(string(body), `"logs":null`) {
			t.Fatalf("logs 不能为 null：%s", body)
		}
		return decodeBody[logResp](t, body)
	}
	if out := get(""); out.Total != 4 || out.PageSize != 50 || out.Logs[0].Level != "error" || out.Logs[3].Message != "服务启动" {
		t.Fatalf("默认最新在前 = %+v", out)
	}
	if out := get("?q=心跳"); out.Total != 1 || out.Logs[0].Source != "beacon" {
		t.Fatalf("q message = %+v", out)
	}
	if out := get("?q=RETRY"); out.Total != 1 {
		t.Fatalf("q source = %+v", out)
	}
	if out := get("?level=success"); out.Total != 1 || out.Logs[0].Level != "success" {
		t.Fatalf("level = %+v", out)
	}
	if out := get("?source=seed"); out.Total != 1 {
		t.Fatalf("source = %+v", out)
	}
	// 最新在前顺序为 error, warning, success, info，第 2 页取第 3–4 条。
	if out := get("?page=2&page_size=2"); out.Total != 4 || len(out.Logs) != 2 || out.Logs[0].Level != "success" || out.Logs[1].Level != "info" {
		t.Fatalf("分页 = %+v", out)
	}
	if out := get("?page=0&page_size=9999&level=bogus&source=nope"); out.Page != 1 || out.PageSize != 100 || out.Total != 0 || out.Logs == nil {
		t.Fatalf("兜底 = %+v", out)
	}
}

func TestLogsGarbageParamsFallback(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, nil)
	tick := fixed
	s.now = func() time.Time { tick = tick.Add(time.Second); return tick }
	s.logs = nil
	s.logf("info", "server", "服务启动")
	s.logf("warning", "seed", "写入节点失败：x")

	for _, q := range []string{
		"?page=abc&page_size=xyz&level=bogus",
		"?page=-3&page_size=0&source=",
		"?page=999999999999999999999&page_size=0",
	} {
		st, body, _ := doReq(t, "GET", base+"/api/v1/logs"+q, nil)
		if st != 200 {
			t.Fatalf("GET logs%s = %d %s", q, st, body)
		}
		if !strings.Contains(string(body), `"logs":[`) {
			t.Fatalf("logs 应为数组非 null：%s", body)
		}
		out := decodeBody[struct {
			Logs     []LogEntry `json:"logs"`
			Total    int        `json:"total"`
			Page     int        `json:"page"`
			PageSize int        `json:"page_size"`
		}](t, body)
		if out.Page != 1 || out.PageSize != 50 || out.Total != 2 || len(out.Logs) != 2 {
			t.Fatalf("GET logs%s 兜底 = %+v", q, out)
		}
	}

	// 越界页返回 [] 非 null；未知 level 不参与过滤
	st, body, _ := doReq(t, "GET", base+"/api/v1/logs?page=9&level=bogus", nil)
	if st != 200 || !strings.Contains(string(body), `"logs":[]`) {
		t.Fatalf("空页应为 [] 非 null：%d %s", st, body)
	}
}
