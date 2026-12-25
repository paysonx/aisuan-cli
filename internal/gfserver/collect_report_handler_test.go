package gfserver

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"aisuan/internal/contract"
	"aisuan/internal/server"
)

// seedCollectNode 通过 beacon 创建一个节点，返回节点 ID。
func seedCollectNode(t *testing.T, base, machineID string) {
	t.Helper()
	if status, body := doAs(t, "POST", base+"/api/v1/beacon", "", map[string]any{
		"machine_id": machineID, "hostname": "host-" + machineID, "ips": []string{"10.0.0.1"}, "os": "linux",
	}); status != 200 {
		t.Fatalf("beacon 失败: %d %s", status, body)
	}
}

// sampleCollectReport 构造一份含已知模块与未知模块的合法采集报告。
func sampleCollectReport() contract.Report {
	return contract.Report{
		SchemaVersion: "1.0",
		Mode:          contract.ModeReal,
		Device: contract.DeviceInfo{
			Identity:    "m1",
			Hostname:    "host-m1",
			OS:          "linux",
			CollectedAt: "2026-12-24T10:00:00Z",
		},
		Modules: map[string]*contract.Module{
			"cpu":    {Status: contract.ModuleOK, Data: map[string]any{"sockets": contract.NewMeasurement(2, "", "dmidecode", contract.StatusOK, "")}},
			"custom": {Status: contract.ModuleOK},
		},
	}
}

func TestCollectReportHandler(t *testing.T) {
	fixed := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, true, func() time.Time { return fixed })
	admin := loginAs(t, base, "admin", "admin123")
	seedCollectNode(t, base, "m1")
	seedCollectNode(t, base, "m2")

	report := sampleCollectReport()
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("序列化报告失败: %v", err)
	}
	if err := s.store.SaveDeliveryReport("m1", "collect", string(raw)); err != nil {
		t.Fatalf("SaveDeliveryReport: %v", err)
	}

	// 有报告：显式 step=collect
	t.Run("has report", func(t *testing.T) {
		status, body := doAs(t, "GET", base+"/api/v1/nodes/m1/report?step=collect", admin, nil)
		if status != 200 {
			t.Fatalf("期望 200，得到 %d %s", status, body)
		}
		var got struct {
			Report *contract.Report                  `json:"report"`
			Schema map[string][]contract.ModuleField `json:"schema"`
		}
		if err := json.Unmarshal(body, &got); err != nil {
			t.Fatalf("解析响应失败: %v %s", err, body)
		}
		if got.Report == nil {
			t.Fatalf("响应缺少 report 字段: %s", body)
		}
		if got.Report.SchemaVersion != "1.0" || got.Report.Mode != contract.ModeReal ||
			got.Report.Device.Identity != "m1" || got.Report.Device.Hostname != "host-m1" {
			t.Fatalf("report 字段不符: %+v", got.Report)
		}
		if len(got.Report.Modules) != 2 || got.Report.Modules["cpu"] == nil {
			t.Fatalf("report.modules 不符: %+v", got.Report.Modules)
		}
		// schema 含已知模块字段定义，未知模块不臆造 schema（由前端通用回退）。
		wantCPU, ok := contract.ModuleSchema("cpu")
		if !ok {
			t.Fatal("contract.ModuleSchema(cpu) 应存在")
		}
		gotCPU, ok := got.Schema["cpu"]
		if !ok || len(gotCPU) != len(wantCPU) || len(gotCPU) == 0 || gotCPU[0] != wantCPU[0] {
			t.Fatalf("schema.cpu 不符: %+v（期望 %+v）", gotCPU, wantCPU)
		}
		if _, exists := got.Schema["custom"]; exists {
			t.Fatalf("未知模块不应有 schema 条目: %+v", got.Schema["custom"])
		}
	})

	// 缺省 step 默认 collect
	t.Run("default step", func(t *testing.T) {
		status, body := doAs(t, "GET", base+"/api/v1/nodes/m1/report", admin, nil)
		if status != 200 || !strings.Contains(string(body), `"report"`) || !strings.Contains(string(body), `"schema"`) {
			t.Fatalf("缺省 step 应返回 collect 报告，得到 %d %s", status, body)
		}
	})

	// 无报告节点 → 404
	t.Run("no report", func(t *testing.T) {
		status, body := doAs(t, "GET", base+"/api/v1/nodes/m2/report?step=collect", admin, nil)
		if status != 404 || !strings.Contains(string(body), "error") {
			t.Fatalf("无报告应 404，得到 %d %s", status, body)
		}
	})

	// 不存在的节点 → 404
	t.Run("unknown node", func(t *testing.T) {
		status, body := doAs(t, "GET", base+"/api/v1/nodes/no-such/report?step=collect", admin, nil)
		if status != 404 || !strings.Contains(string(body), "error") {
			t.Fatalf("未知节点应 404，得到 %d %s", status, body)
		}
	})

	// 非法 step → 400
	for _, step := range []string{"stress", "second-collect", "report"} {
		t.Run("invalid step "+step, func(t *testing.T) {
			status, body := doAs(t, "GET", base+"/api/v1/nodes/m1/report?step="+step, admin, nil)
			if status != 400 || !strings.Contains(string(body), "不支持的报告步骤") {
				t.Fatalf("非法 step=%s 应 400，得到 %d %s", step, status, body)
			}
		})
	}

	// 存储中的报告非法 JSON → 500
	t.Run("corrupt stored report", func(t *testing.T) {
		seedCollectNode(t, base, "m3")
		if err := s.store.SaveDeliveryReport("m3", "collect", "OK{not json"); err != nil {
			t.Fatalf("SaveDeliveryReport: %v", err)
		}
		status, body := doAs(t, "GET", base+"/api/v1/nodes/m3/report?step=collect", admin, nil)
		if status != 500 || !strings.Contains(string(body), "报告解析失败") {
			t.Fatalf("损坏报告应 500，得到 %d %s", status, body)
		}
	})
}

func TestCollectReportHandlerPermissions(t *testing.T) {
	fixed := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, true, func() time.Time { return fixed })
	mustCreateUser(t, s, "viewer1", "pw123456", server.RoleViewer)
	mustCreateUser(t, s, "operator1", "pw123456", server.RoleOperator)
	mustCreateUser(t, s, "reviewer1", "pw123456", server.RoleReviewer)
	viewer := loginAs(t, base, "viewer1", "pw123456")
	operator := loginAs(t, base, "operator1", "pw123456")
	reviewer := loginAs(t, base, "reviewer1", "pw123456")
	seedCollectNode(t, base, "m1")
	raw, err := json.Marshal(sampleCollectReport())
	if err != nil {
		t.Fatalf("序列化报告失败: %v", err)
	}
	if err := s.store.SaveDeliveryReport("m1", "collect", string(raw)); err != nil {
		t.Fatalf("SaveDeliveryReport: %v", err)
	}

	url := base + "/api/v1/nodes/m1/report?step=collect"
	// 未登录 → 401
	if status, body := doAs(t, "GET", url, "", nil); status != 401 {
		t.Fatalf("未登录应 401，得到 %d %s", status, body)
	}
	// viewer / reviewer 不在 admin/operator 之列 → 403
	for _, c := range []struct {
		role  string
		token string
	}{
		{"viewer", viewer},
		{"reviewer", reviewer},
	} {
		if status, body := doAs(t, "GET", url, c.token, nil); status != 403 {
			t.Fatalf("%s 应 403，得到 %d %s", c.role, status, body)
		}
	}
	// operator 与 admin 放行 → 200
	for _, c := range []struct {
		role  string
		token string
	}{
		{"operator", operator},
		{"admin", loginAs(t, base, "admin", "admin123")},
	} {
		if status, body := doAs(t, "GET", url, c.token, nil); status != 200 {
			t.Fatalf("%s 应 200，得到 %d %s", c.role, status, body)
		}
	}
}
