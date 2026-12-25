package gfserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"aisuan/internal/server"
)

func TestReportTaskArchivesAcceptancePDF(t *testing.T) {
	fixed := time.Date(2026, 12, 25, 16, 30, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	admin := loginAs(t, base, "admin", "admin123")
	prepareRemoteNode(t, base, "m4")

	pdf := []byte("%PDF-1.4\nacceptance report body\n")
	remotePDF := "/var/lib/aisuan/delivery/m4/003/report.pdf"
	stdout, err := json.Marshal(map[string]any{
		"run_dir":            "/var/lib/aisuan/delivery/m4/003",
		"pdf_path":           remotePDF,
		"config_sheet_path":  "/var/lib/aisuan/delivery/m4/003/config-sheet.json",
		"config_sheet_items": 82,
		"anomaly_count":      0,
		"unverified_count":   6,
	})
	if err != nil {
		t.Fatalf("序列化测试输出失败：%v", err)
	}
	sftp := newMemSFTP()
	sftp.dirs["/var/lib/aisuan/delivery/m4/003"] = true
	sftp.files[remotePDF] = pdf
	s.dialer = &fakeDialer{dial: func(ctx context.Context, target server.Target) (server.SSHConn, error) {
		return &fakeRemoteConn{
			sftp: sftp,
			exec: func(ctx context.Context, cmd string) (server.SSHExec, error) {
				return server.SSHExec{Stdout: string(stdout) + "\n"}, nil
			},
		}, nil
	}}

	status, body := doAs(t, "POST", base+"/api/v1/nodes/m4/steps/report/run", admin, nil)
	if status != 200 {
		t.Fatalf("生成报告任务启动失败：%d %s", status, body)
	}
	runResp := decodeBody[struct {
		Task server.Task `json:"task"`
	}](t, body)
	task := waitTaskTerminal(t, base, admin, runResp.Task.ID, 5*time.Second)
	if task.Status != server.TaskSuccess {
		t.Fatalf("报告任务应为 success，得到 %q（log=%q）", task.Status, task.Log)
	}

	reports, err := s.store.RecentReports("m4", 5)
	if err != nil {
		t.Fatalf("RecentReports：%v", err)
	}
	if len(reports) != 1 {
		t.Fatalf("报告任务成功后应归档 1 份验收报告，得到 %d 份", len(reports))
	}
	report := reports[0]
	wantFilename := "m4_003_acceptance_20261225_163000.pdf"
	if report.Filename != wantFilename {
		t.Fatalf("验收报告文件名应为 %q，得到 %q", wantFilename, report.Filename)
	}
	if report.Size != int64(len(pdf)) {
		t.Fatalf("验收报告大小应为 %d，得到 %d", len(pdf), report.Size)
	}
	got, err := os.ReadFile(report.StoredPath)
	if err != nil {
		t.Fatalf("读取归档报告失败：%v", err)
	}
	if !bytes.Equal(got, pdf) {
		t.Fatalf("归档报告内容不符：%q", got)
	}
	var manifest struct {
		Kind             string `json:"kind"`
		RunDir           string `json:"run_dir"`
		ConfigSheetItems int    `json:"config_sheet_items"`
		AnomalyCount     int    `json:"anomaly_count"`
		UnverifiedCount  int    `json:"unverified_count"`
	}
	if err := json.Unmarshal(report.Manifest, &manifest); err != nil {
		t.Fatalf("解析报告 manifest 失败：%v (%s)", err, report.Manifest)
	}
	if manifest.Kind != "acceptance_report" || manifest.RunDir != "/var/lib/aisuan/delivery/m4/003" ||
		manifest.ConfigSheetItems != 82 || manifest.AnomalyCount != 0 || manifest.UnverifiedCount != 6 {
		t.Fatalf("报告 manifest 不符：%+v", manifest)
	}

	status, body = doAs(t, "GET", base+"/api/v1/nodes/m4", admin, nil)
	if status != 200 {
		t.Fatalf("查询节点详情失败：%d %s", status, body)
	}
	detail := decodeBody[struct {
		RecentReports []server.Report `json:"recent_reports"`
	}](t, body)
	if len(detail.RecentReports) != 1 || detail.RecentReports[0].ID != report.ID {
		t.Fatalf("节点详情应包含最新验收报告：%+v", detail.RecentReports)
	}

	status, body = doAs(t, "GET", fmt.Sprintf("%s/api/v1/reports/%d/download", base, report.ID), admin, nil)
	if status != 200 {
		t.Fatalf("下载验收报告失败：%d %s", status, body)
	}
	if !bytes.Equal(body, pdf) {
		t.Fatalf("下载内容不符：%q", body)
	}
}

func TestReportTaskSkipsArchiveForUnsafeOrMissingPDF(t *testing.T) {
	cases := []struct {
		name    string
		pdfPath string
		putPDF  bool
	}{
		{name: "outside delivery root", pdfPath: "/etc/passwd", putPDF: true},
		{name: "missing remote pdf", pdfPath: "/var/lib/aisuan/delivery/m4/003/report.pdf"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fixed := time.Date(2026, 12, 25, 16, 30, 0, 0, time.UTC)
			s, base := startTestServer(t, false, func() time.Time { return fixed })
			admin := loginAs(t, base, "admin", "admin123")
			prepareRemoteNode(t, base, "m4")

			stdout, err := json.Marshal(map[string]any{
				"run_dir":  "/var/lib/aisuan/delivery/m4/003",
				"pdf_path": tc.pdfPath,
			})
			if err != nil {
				t.Fatalf("序列化测试输出失败：%v", err)
			}
			sftp := newMemSFTP()
			if tc.putPDF {
				sftp.files[tc.pdfPath] = []byte("%PDF-1.4\n")
			}
			s.dialer = &fakeDialer{dial: func(ctx context.Context, target server.Target) (server.SSHConn, error) {
				return &fakeRemoteConn{
					sftp: sftp,
					exec: func(ctx context.Context, cmd string) (server.SSHExec, error) {
						return server.SSHExec{Stdout: string(stdout) + "\n"}, nil
					},
				}, nil
			}}

			status, body := doAs(t, "POST", base+"/api/v1/nodes/m4/steps/report/run", admin, nil)
			if status != 200 {
				t.Fatalf("生成报告任务启动失败：%d %s", status, body)
			}
			runResp := decodeBody[struct {
				Task server.Task `json:"task"`
			}](t, body)
			task := waitTaskTerminal(t, base, admin, runResp.Task.ID, 5*time.Second)
			if task.Status != server.TaskSuccess {
				t.Fatalf("归档失败不应影响报告任务成功，得到 %q（log=%q）", task.Status, task.Log)
			}
			reports, err := s.store.RecentReports("m4", 5)
			if err != nil {
				t.Fatalf("RecentReports：%v", err)
			}
			if len(reports) != 0 {
				t.Fatalf("不应归档不可用/缺失的 PDF，得到 %+v", reports)
			}
		})
	}
}
