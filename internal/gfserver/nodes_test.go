package gfserver

import (
	"errors"
	"strings"
	"testing"
	"time"

	"aisuan/internal/contract"
	"aisuan/internal/server"
)

type nodesListResp struct {
	Nodes    []nodeView `json:"nodes"`
	Total    int        `json:"total"`
	Page     int        `json:"page"`
	PageSize int        `json:"page_size"`
}

func TestNodesListFilterSortPaginate(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	now := fixed
	nodes := []server.Node{
		{MachineID: "srv-gpu-001", Hostname: "gpu-a", IPs: []string{"10.0.0.11"}, OS: "Ubuntu 22.04", LastSeen: now.Add(-10 * time.Second)},
		{MachineID: "srv-cpu-001", Hostname: "cpu-b", IPs: []string{"10.0.0.21"}, OS: "Rocky Linux 9.2", LastSeen: now.Add(-5 * time.Minute)},
		{MachineID: "srv-gpu-002", Hostname: "gpu-c", IPs: []string{"10.0.0.12"}, OS: "Ubuntu 24.04", LastSeen: now.Add(-20 * time.Second)},
	}
	for _, n := range nodes {
		if err := s.store.UpsertNodeAt(contract.NodeReport{MachineID: n.MachineID, Hostname: n.Hostname, IPs: n.IPs, OS: n.OS}, n.LastSeen); err != nil {
			t.Fatal(err)
		}
	}

	get := func(query string) (int, nodesListResp) {
		st, body, _ := doReq(t, "GET", base+"/api/v1/nodes"+query, nil)
		return st, decodeBody[nodesListResp](t, body)
	}
	// 默认按最近心跳倒序 + 分页默认 10
	st, c := get("")
	if st != 200 || c.Total != 3 || c.Page != 1 || c.PageSize != 10 ||
		c.Nodes[0].MachineID != "srv-gpu-001" || !c.Nodes[0].Online ||
		c.Nodes[1].MachineID != "srv-gpu-002" ||
		c.Nodes[2].MachineID != "srv-cpu-001" || c.Nodes[2].Online {
		t.Fatalf("默认列表 = %d %+v", st, c)
	}
	// q 匹配 hostname / IP / OS
	_, c = get("?q=GPU-A")
	if c.Total != 1 || c.Nodes[0].MachineID != "srv-gpu-001" {
		t.Fatalf("q hostname = %+v", c)
	}
	_, c = get("?q=10.0.0.21")
	if c.Total != 1 || c.Nodes[0].MachineID != "srv-cpu-001" {
		t.Fatalf("q ip = %+v", c)
	}
	_, c = get("?q=rocky")
	if c.Total != 1 || c.Nodes[0].MachineID != "srv-cpu-001" {
		t.Fatalf("q os = %+v", c)
	}
	// status
	_, c = get("?status=online")
	if c.Total != 2 {
		t.Fatalf("online = %+v", c)
	}
	_, c = get("?status=offline")
	if c.Total != 1 || c.Nodes[0].MachineID != "srv-cpu-001" {
		t.Fatalf("offline = %+v", c)
	}
	// sort
	_, c = get("?sort=machine_id_asc")
	if c.Nodes[0].MachineID != "srv-cpu-001" || c.Nodes[1].MachineID != "srv-gpu-001" || c.Nodes[2].MachineID != "srv-gpu-002" {
		t.Fatalf("machine_id_asc = %+v", c.Nodes)
	}
	_, c = get("?sort=last_seen_asc")
	if c.Nodes[0].MachineID != "srv-cpu-001" {
		t.Fatalf("last_seen_asc = %+v", c.Nodes)
	}
	// 分页 + 垃圾参数兜底
	_, c = get("?page=2&page_size=1&sort=last_seen_desc")
	if c.Total != 3 || len(c.Nodes) != 1 || c.Nodes[0].MachineID != "srv-gpu-002" || c.Page != 2 || c.PageSize != 1 {
		t.Fatalf("分页 = %+v", c)
	}
	_, c = get("?page=0&page_size=9999&sort=bogus&status=bogus")
	if c.Page != 1 || c.PageSize != 100 || c.Total != 3 {
		t.Fatalf("兜底 = %+v", c)
	}
	_, c = get("?page=99")
	if len(c.Nodes) != 0 || c.Nodes == nil {
		t.Fatalf("越界页应返回空数组非 null: %+v", c.Nodes)
	}
	_, c = get("?page=9223372036854775807&page_size=100")
	if len(c.Nodes) != 0 || c.Nodes == nil {
		t.Fatalf("极大页码应返回空数组非 null: %+v", c.Nodes)
	}
	// 非法 page 类型
	_, c = get("?page=abc&page_size=xyz")
	if c.Page != 1 || c.PageSize != 10 {
		t.Fatalf("非数字兜底 = %+v", c)
	}
}

func TestSaveCredentialsPrivacyAndValidation(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	_ = s.store.UpsertNodeAt(contract.NodeReport{MachineID: "srv-gpu-001", Hostname: "gpu-a", OS: "Ubuntu 22.04"}, fixed)

	// 不存在节点
	st, body, _ := doReq(t, "POST", base+"/api/v1/nodes/nope/credentials", map[string]any{"username": "root", "auth_type": "password", "password": "x"})
	if st != 404 || !strings.Contains(string(body), "节点不存在") {
		t.Fatalf("不存在节点 = %d %s", st, body)
	}
	// 校验表
	cases := []struct {
		payload map[string]any
		wantSub string
	}{
		{map[string]any{"username": "  ", "auth_type": "password", "password": "x"}, "username 不能为空"},
		{map[string]any{"username": "root", "auth_type": "token", "password": "x"}, "auth_type 仅支持"},
		{map[string]any{"username": "root", "auth_type": "password"}, "密码不能为空"},
		{map[string]any{"username": "root", "auth_type": "key"}, "私钥不能为空"},
	}
	for _, tc := range cases {
		st, body, _ := doReq(t, "POST", base+"/api/v1/nodes/srv-gpu-001/credentials", tc.payload)
		if st != 400 || !strings.Contains(string(body), tc.wantSub) {
			t.Fatalf("校验 %v 期望 400/%q，得到 %d %s", tc.payload, tc.wantSub, st, body)
		}
	}
	// 非法 JSON
	st, body, _ = doRaw(t, "POST", base+"/api/v1/nodes/srv-gpu-001/credentials", "{not json")
	if st != 400 || !strings.Contains(string(body), "JSON 解析失败") {
		t.Fatalf("非法 JSON = %d %s", st, body)
	}

	// 合法保存（密码认证）且不回显密码
	secret := "s3cr3t-pass"
	st, body, _ = doReq(t, "POST", base+"/api/v1/nodes/srv-gpu-001/credentials", map[string]any{"username": " root ", "auth_type": "password", "password": secret})
	if st != 200 || strings.Contains(string(body), secret) || !strings.Contains(string(body), `"username":"root"`) || !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("合法保存 = %d %s", st, body)
	}
	// 节点视图出现 has_credentials 且不泄漏
	st, body, _ = doReq(t, "GET", base+"/api/v1/nodes/srv-gpu-001", nil)
	if st != 200 || !strings.Contains(string(body), `"has_credentials":true`) || strings.Contains(string(body), secret) {
		t.Fatalf("节点详情 = %d %s", st, body)
	}

	// 密码认证只保存密码；key 认证覆盖后清空密码
	_, _, _ = doReq(t, "POST", base+"/api/v1/nodes/srv-gpu-001/credentials", map[string]any{"username": "root", "auth_type": "key", "private_key": "-----BEGIN KEY-----\nabc\n-----END KEY-----"})
	creds, err := s.store.GetCredentials("srv-gpu-001")
	if err != nil || creds.AuthType != "key" || creds.Password != "" || creds.PrivateKey == "" {
		t.Fatalf("凭据保存 = %+v, err = %v", creds, err)
	}
}

func TestDeleteNodeKeepsHistory(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	_ = s.store.UpsertNodeAt(contract.NodeReport{MachineID: "m-1", Hostname: "h", OS: "Ubuntu"}, fixed)
	_ = s.store.SaveCredentials(server.Credentials{MachineID: "m-1", Username: "root", AuthType: "password", Password: "p"})
	exec, _ := s.store.SaveExecResult("m-1", "cmd", 0, "", "", 1)
	rep, _ := s.store.SaveReport("m-1", "a.json", 1, []byte(`{}`), "")

	st, _, _ := doReq(t, "DELETE", base+"/api/v1/nodes/m-1", nil)
	if st != 200 {
		t.Fatalf("DELETE node = %d", st)
	}
	st, _, _ = doReq(t, "DELETE", base+"/api/v1/nodes/m-1", nil)
	if st != 404 {
		t.Fatalf("重复 DELETE node = %d", st)
	}
	st, _, _ = doReq(t, "GET", base+"/api/v1/nodes/m-1", nil)
	if st != 404 {
		t.Fatalf("已删节点 GET = %d", st)
	}
	if _, err := s.store.GetExecResult(exec.ID); err != nil {
		t.Fatalf("历史执行应保留: %v", err)
	}
	if _, err := s.store.GetReport(rep.ID); err != nil {
		t.Fatalf("历史报告应保留: %v", err)
	}
	if _, err := s.store.GetCredentials("m-1"); !errors.Is(err, server.ErrNotFound) {
		t.Fatalf("节点凭据应随节点删除，err = %v", err)
	}
}
