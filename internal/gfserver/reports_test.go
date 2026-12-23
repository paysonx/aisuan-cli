package gfserver

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aisuan/internal/server"
)

func TestReportsListSearchPaginateOmitManifest(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	mk := func(id, file string, ago time.Duration) {
		_, err := s.store.SaveReportAt(id, file, 1024, []byte(`{"modules":{"gpu":{"status":"ok"}}}`), "/tmp/"+file, fixed.Add(-ago))
		if err != nil {
			t.Fatal(err)
		}
	}
	mk("srv-gpu-001", "srv-gpu-001_20261223.json", time.Minute)
	mk("srv-cpu-001", "srv-cpu-001_20261222.json", 24*time.Hour)
	mk("srv-gpu-001", "srv-gpu-001_20261221.json", 48*time.Hour)

	type listResp struct {
		Reports  []server.Report `json:"reports"`
		Total    int             `json:"total"`
		Page     int             `json:"page"`
		PageSize int             `json:"page_size"`
	}
	get := func(q string) listResp {
		st, body, _ := doReq(t, "GET", base+"/api/v1/reports"+q, nil)
		if st != 200 {
			t.Fatalf("GET reports%s = %d %s", q, st, body)
		}
		if strings.Contains(string(body), `"manifest"`) || strings.Contains(string(body), `"stored_path"`) || strings.Contains(string(body), "modules") {
			t.Fatalf("列表不得含 manifest/stored_path：%s", body)
		}
		return decodeBody[listResp](t, body)
	}
	if out := get(""); out.Total != 3 || out.PageSize != 10 || out.Reports[0].Filename != "srv-gpu-001_20261223.json" {
		t.Fatalf("默认 %+v", out)
	}
	if out := get("?q=GPU-001"); out.Total != 2 {
		t.Fatalf("q = %+v", out)
	}
	if out := get("?machine_id=srv-cpu-001"); out.Total != 1 {
		t.Fatalf("machine = %+v", out)
	}
	if out := get("?page=2&page_size=1"); out.Page != 2 || len(out.Reports) != 1 || out.Reports[0].Filename != "srv-cpu-001_20261222.json" {
		t.Fatalf("分页 = %+v", out)
	}
	if out := get("?page=0&page_size=9999"); out.Page != 1 || out.PageSize != 100 || out.Total != 3 {
		t.Fatalf("兜底 = %+v", out)
	}
	// 详情仍带 manifest
	st, body, _ := doReq(t, "GET", fmt.Sprintf("%s/api/v1/reports/%d", base, 1), nil)
	if st != 200 || !strings.Contains(string(body), "modules") {
		t.Fatalf("详情 manifest = %d %s", st, body)
	}
}

func TestReportsListGarbageParamsFallback(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	if _, err := s.store.SaveReportAt("srv-gpu-001", "srv-gpu-001_20261223.json", 1024, []byte(`{"modules":{"gpu":{"status":"ok"}}}`), "/tmp/x", fixed); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"?page=abc&page_size=xyz", "?page=-3&page_size=0", "?q=&machine_id=&page=1&page_size=abc"} {
		st, body, _ := doReq(t, "GET", base+"/api/v1/reports"+q, nil)
		if st != 200 {
			t.Fatalf("GET reports%s = %d %s", q, st, body)
		}
		if !strings.Contains(string(body), `"reports":[`) {
			t.Fatalf("reports 应为数组非 null：%s", body)
		}
		out := decodeBody[struct {
			Reports  []server.Report `json:"reports"`
			Total    int             `json:"total"`
			Page     int             `json:"page"`
			PageSize int             `json:"page_size"`
		}](t, body)
		if out.Page != 1 || out.PageSize != 10 || out.Total != 1 || len(out.Reports) != 1 {
			t.Fatalf("GET reports%s 兜底 = %+v", q, out)
		}
	}
	// 越界页返回 [] 非 null
	st, body, _ := doReq(t, "GET", base+"/api/v1/reports?page=9", nil)
	if st != 200 || !strings.Contains(string(body), `"reports":[]`) {
		t.Fatalf("空页应为 [] 非 null：%d %s", st, body)
	}
}

func TestDeleteReportRemovesRowAndFile(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	dir := t.TempDir()
	file := filepath.Join(dir, "r.json")
	if err := os.WriteFile(file, []byte(`{"a":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	rep, _ := s.store.SaveReport("m-1", "r.json", 7, []byte(`{"a":1}`), file)

	st, body, _ := doReq(t, "DELETE", fmt.Sprintf("%s/api/v1/reports/%d", base, rep.ID), nil)
	if st != 200 {
		t.Fatalf("DELETE report = %d %s", st, body)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("归档文件应已删除: %v", err)
	}
	if _, err := s.store.GetReport(rep.ID); !errors.Is(err, server.ErrNotFound) {
		t.Fatalf("报告应已删除: %v", err)
	}
	st, body, _ = doReq(t, "DELETE", fmt.Sprintf("%s/api/v1/reports/%d", base, rep.ID), nil)
	if st != 404 || !strings.Contains(string(body), "报告不存在") {
		t.Fatalf("重复删除 = %d %s", st, body)
	}
	// 删除成功日志包含报告编号与文件名，且不泄漏归档路径
	st, logsBody, _ := doReq(t, "GET", base+"/api/v1/logs", nil)
	if st != 200 || !strings.Contains(string(logsBody), fmt.Sprintf("删除报告 #%d（r.json）", rep.ID)) {
		t.Fatalf("删除日志 = %d %s", st, logsBody)
	}
	if strings.Contains(string(logsBody), file) {
		t.Fatalf("日志泄漏归档路径：%s", logsBody)
	}
}

func TestDeleteReportMissingFileStillSucceeds(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	rep, _ := s.store.SaveReport("m-1", "gone.json", 7, []byte(`{}`), filepath.Join(t.TempDir(), "missing.json"))
	st, body, _ := doReq(t, "DELETE", fmt.Sprintf("%s/api/v1/reports/%d", base, rep.ID), nil)
	if st != 200 {
		t.Fatalf("归档缺失时删除应 200，得到 %d %s", st, body)
	}
	if _, err := s.store.GetReport(rep.ID); !errors.Is(err, server.ErrNotFound) {
		t.Fatalf("报告应已删除: %v", err)
	}
}

func TestDeleteReportRemoveErrorStillSucceedsAndLogsWarning(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	dir := t.TempDir()
	// 非空目录触发 os.Remove 的非 IsNotExist 错误（ENOTEMPTY）
	stored := filepath.Join(dir, "not-empty")
	if err := os.MkdirAll(stored, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stored, "child"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	rep, _ := s.store.SaveReport("m-1", "stuck.json", 7, []byte(`{}`), stored)

	st, body, _ := doReq(t, "DELETE", fmt.Sprintf("%s/api/v1/reports/%d", base, rep.ID), nil)
	if st != 200 {
		t.Fatalf("归档删除失败时仍应 200（DB 权威），得到 %d %s", st, body)
	}
	if _, err := s.store.GetReport(rep.ID); !errors.Is(err, server.ErrNotFound) {
		t.Fatalf("报告应已删除: %v", err)
	}
	st, logsBody, _ := doReq(t, "GET", base+"/api/v1/logs", nil)
	if st != 200 || !strings.Contains(string(logsBody), "删除报告归档文件失败") {
		t.Fatalf("应记录归档删除失败 warning 日志：%d %s", st, logsBody)
	}
	if !strings.Contains(string(logsBody), fmt.Sprintf("删除报告 #%d（stuck.json）", rep.ID)) {
		t.Fatalf("仍应记录成功删除日志：%s", logsBody)
	}
	if strings.Contains(string(logsBody), stored) || strings.Contains(string(logsBody), dir) {
		t.Fatalf("日志不得泄漏内部归档路径：%s", logsBody)
	}
}
