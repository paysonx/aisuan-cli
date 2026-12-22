package server

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aisuan/internal/contract"
)

func testStore(t *testing.T) (*Store, *fakeClock) {
	t.Helper()
	clock := &fakeClock{t: time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)}
	st, err := OpenStore(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	st.now = clock.Now
	t.Cleanup(func() { _ = st.Close() })
	return st, clock
}

type fakeClock struct {
	t time.Time
}

func (c *fakeClock) Now() time.Time { return c.t }
func (c *fakeClock) Advance(d time.Duration) {
	c.t = c.t.Add(d)
}

func TestOpenStoreCreatesDirWith0700(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "aisuan-data")
	st, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer st.Close()

	fi, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("stat data dir: %v", err)
	}
	if fi.Mode().Perm() != 0700 {
		t.Fatalf("数据目录权限 = %o，期望 0700", fi.Mode().Perm())
	}
	if _, err := os.Stat(filepath.Join(dir, "server.db")); err != nil {
		t.Fatalf("数据库文件不存在: %v", err)
	}
}

func TestBeaconUpsertIdempotentAndListOrder(t *testing.T) {
	st, clock := testStore(t)

	if err := st.UpsertNode(contract.NodeReport{
		MachineID: "m-001", Hostname: "gpu-a", IPs: []string{"192.168.1.10"}, OS: "Ubuntu 24.04",
	}); err != nil {
		t.Fatalf("UpsertNode m-001: %v", err)
	}
	clock.Advance(time.Minute)
	if err := st.UpsertNode(contract.NodeReport{
		MachineID: "m-002", Hostname: "gpu-b", IPs: []string{"192.168.1.11"}, OS: "Ubuntu 24.04",
	}); err != nil {
		t.Fatalf("UpsertNode m-002: %v", err)
	}
	clock.Advance(time.Minute)
	if err := st.UpsertNode(contract.NodeReport{
		MachineID: "m-001", Hostname: "gpu-a2", IPs: []string{"192.168.1.10", "10.0.0.5"}, OS: "Ubuntu 24.04",
	}); err != nil {
		t.Fatalf("UpsertNode m-001 再次: %v", err)
	}

	nodes, err := st.ListNodes()
	if err != nil {
		t.Fatalf("ListNodes: %v", err)
	}
	if len(nodes) != 2 {
		t.Fatalf("节点数 = %d，期望 2（同一 machine_id 不得重复）", len(nodes))
	}
	if nodes[0].MachineID != "m-001" || nodes[1].MachineID != "m-002" {
		t.Fatalf("节点顺序 = [%s, %s]，期望 [m-001, m-002]", nodes[0].MachineID, nodes[1].MachineID)
	}
	n, err := st.GetNode("m-001")
	if err != nil {
		t.Fatalf("GetNode: %v", err)
	}
	if n.Hostname != "gpu-a2" || len(n.IPs) != 2 || n.IPs[1] != "10.0.0.5" {
		t.Fatalf("更新后的节点字段不对: %+v", n)
	}
	if !n.LastSeen.Equal(clock.Now()) {
		t.Fatalf("last_seen = %v，期望 %v", n.LastSeen, clock.Now())
	}
	if !n.CreatedAt.Equal(time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("created_at 应保持首次上报时间，实际 %v", n.CreatedAt)
	}
}

func TestGetNodeNotFound(t *testing.T) {
	st, _ := testStore(t)
	if _, err := st.GetNode("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v，期望 ErrNotFound", err)
	}
}

func TestCredentialsSaveUpdateAndFetch(t *testing.T) {
	st, clock := testStore(t)
	if _, err := st.GetCredentials("m-001"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("无凭据时应 ErrNotFound，实际 %v", err)
	}
	if err := st.SaveCredentials(Credentials{
		MachineID: "m-001", Username: "root", AuthType: "password", Password: "secret",
	}); err != nil {
		t.Fatalf("SaveCredentials: %v", err)
	}
	cred, err := st.GetCredentials("m-001")
	if err != nil {
		t.Fatalf("GetCredentials: %v", err)
	}
	if cred.Username != "root" || cred.AuthType != "password" || cred.Password != "secret" {
		t.Fatalf("凭据字段不对: %+v", cred)
	}
	if !cred.UpdatedAt.Equal(clock.Now()) {
		t.Fatalf("updated_at = %v，期望 %v", cred.UpdatedAt, clock.Now())
	}

	clock.Advance(time.Minute)
	if err := st.SaveCredentials(Credentials{
		MachineID: "m-001", Username: "admin", AuthType: "key", PrivateKey: "PRIVATE-KEY-DATA",
	}); err != nil {
		t.Fatalf("SaveCredentials 覆盖: %v", err)
	}
	cred, err = st.GetCredentials("m-001")
	if err != nil {
		t.Fatalf("GetCredentials 覆盖后: %v", err)
	}
	if cred.Username != "admin" || cred.AuthType != "key" || cred.PrivateKey != "PRIVATE-KEY-DATA" || cred.Password != "" {
		t.Fatalf("覆盖后的凭据不对: %+v", cred)
	}
	if !cred.UpdatedAt.Equal(clock.Now()) {
		t.Fatalf("updated_at 未更新: %v", cred.UpdatedAt)
	}
}

func TestExecResultHistory(t *testing.T) {
	st, clock := testStore(t)
	r1, err := st.SaveExecResult("m-001", "aisuan collect --json", 0, "{\"ok\":true}", "", 120)
	if err != nil {
		t.Fatalf("SaveExecResult r1: %v", err)
	}
	clock.Advance(time.Second)
	r2, err := st.SaveExecResult("m-001", "uname -a", 1, "", "boom", 30)
	if err != nil {
		t.Fatalf("SaveExecResult r2: %v", err)
	}
	clock.Advance(time.Second)
	if _, err := st.SaveExecResult("m-002", "hostname", 0, "gpu-b", "", 10); err != nil {
		t.Fatalf("SaveExecResult m-002: %v", err)
	}
	list, err := st.ListExecResults("m-001", 10)
	if err != nil {
		t.Fatalf("ListExecResults: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("m-001 执行历史条数 = %d，期望 2", len(list))
	}
	if list[0].ID != r2.ID || list[1].ID != r1.ID {
		t.Fatalf("历史顺序不对: %+v", list)
	}
	if list[0].ExitCode != 1 || list[0].Stderr != "boom" || list[1].Stdout != "{\"ok\":true}" {
		t.Fatalf("历史字段不对: %+v", list)
	}
	if r2.Cmd != "uname -a" || r2.DurationMs != 30 {
		t.Fatalf("r2 字段不对: %+v", r2)
	}
}

func TestReportCreateListGetAndManifest(t *testing.T) {
	st, clock := testStore(t)
	manifest := []byte(`{"entries":[{"name":"evidence-package.json","size":12}],"file_count":1}`)
	rep, err := st.SaveReport("m-001", "evidence.tar.gz", 2048, manifest, "/tmp/whatever.tar.gz")
	if err != nil {
		t.Fatalf("SaveReport: %v", err)
	}
	if rep.ID <= 0 {
		t.Fatalf("报告 ID 应大于 0: %d", rep.ID)
	}
	if !rep.UploadedAt.Equal(clock.Now()) {
		t.Fatalf("uploaded_at = %v，期望 %v", rep.UploadedAt, clock.Now())
	}

	clock.Advance(time.Minute)
	rep2, err := st.SaveReport("m-002", "second.tar.gz", 10, []byte(`{"file_count":0}`), "/tmp/second.tar.gz")
	if err != nil {
		t.Fatalf("SaveReport second: %v", err)
	}
	list, err := st.ListReports()
	if err != nil {
		t.Fatalf("ListReports: %v", err)
	}
	if len(list) != 2 || list[0].ID != rep2.ID || list[1].ID != rep.ID {
		t.Fatalf("报告列表顺序不对: %+v", list)
	}
	got, err := st.GetReport(rep.ID)
	if err != nil {
		t.Fatalf("GetReport: %v", err)
	}
	if got.Filename != "evidence.tar.gz" || got.Size != 2048 || got.MachineID != "m-001" {
		t.Fatalf("报告字段不对: %+v", got)
	}
	if string(got.Manifest) != string(manifest) {
		t.Fatalf("manifest = %s，期望 %s", got.Manifest, manifest)
	}
	if got.StoredPath != "/tmp/whatever.tar.gz" {
		t.Fatalf("stored path = %q", got.StoredPath)
	}
	if _, err := st.GetReport(9999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("不存在的报告应 ErrNotFound，实际 %v", err)
	}

	recent, err := st.RecentReports("m-001", 5)
	if err != nil {
		t.Fatalf("RecentReports: %v", err)
	}
	if len(recent) != 1 || recent[0].ID != rep.ID {
		t.Fatalf("最近报告不对: %+v", recent)
	}
}

func TestSaveReportManifestMustBeValidJSON(t *testing.T) {
	st, _ := testStore(t)
	if _, err := st.SaveReport("m-001", "x.tar.gz", 1, json.RawMessage(`not-json`), "/tmp/x"); err != nil {
		t.Fatalf("SaveReport: %v", err)
	}
}
