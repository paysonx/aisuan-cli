package server

import (
	"database/sql"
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

func TestStoreAtMethodsUseGivenTimestamps(t *testing.T) {
	st, _ := testStore(t)
	at := time.Date(2026, 12, 1, 8, 30, 0, 0, time.FixedZone("CST", 8*3600))
	if err := st.UpsertNodeAt(contract.NodeReport{MachineID: "m-1", Hostname: "h", OS: "Ubuntu"}, at); err != nil {
		t.Fatalf("UpsertNodeAt: %v", err)
	}
	exec, err := st.SaveExecResultAt("m-1", "echo hi", 0, "hi\n", "", 12, at)
	if err != nil || !exec.CreatedAt.Equal(at.UTC()) {
		t.Fatalf("SaveExecResultAt CreatedAt = %v, err = %v", exec.CreatedAt, err)
	}
	rep, err := st.SaveReportAt("m-1", "r.json", 3, []byte(`{"a":1}`), "/tmp/r.json", at)
	if err != nil || !rep.UploadedAt.Equal(at.UTC()) {
		t.Fatalf("SaveReportAt UploadedAt = %v, err = %v", rep.UploadedAt, err)
	}
	n, _ := st.GetNode("m-1")
	if !n.LastSeen.Equal(at.UTC()) || !n.CreatedAt.Equal(at.UTC()) {
		t.Fatalf("node 时间 = %v / %v，期望 %v", n.LastSeen, n.CreatedAt, at.UTC())
	}
}

func TestStoreExecAndReportDelete(t *testing.T) {
	st, _ := testStore(t)
	exec, _ := st.SaveExecResult("m-1", "cmd", 0, "", "", 5)
	got, err := st.GetExecResult(exec.ID)
	if err != nil || got.Cmd != "cmd" {
		t.Fatalf("GetExecResult = %+v, err = %v", got, err)
	}
	if _, err := st.GetExecResult(999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("缺失 exec 期望 ErrNotFound，得到 %v", err)
	}
	if err := st.DeleteExecResult(exec.ID); err != nil {
		t.Fatalf("DeleteExecResult: %v", err)
	}
	if err := st.DeleteExecResult(exec.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("重复删除 exec 期望 ErrNotFound，得到 %v", err)
	}
	rep, _ := st.SaveReport("m-1", "a.json", 10, []byte(`{}`), "/tmp/a.json")
	if err := st.DeleteReport(rep.ID); err != nil {
		t.Fatalf("DeleteReport: %v", err)
	}
	if _, err := st.GetReport(rep.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("删除后 GetReport 期望 ErrNotFound，得到 %v", err)
	}
	if err := st.DeleteReport(rep.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("重复删除 report 期望 ErrNotFound，得到 %v", err)
	}
}

func TestStoreDeleteNodeCascadesCredentialsOnly(t *testing.T) {
	st, _ := testStore(t)
	_ = st.UpsertNode(contract.NodeReport{MachineID: "m-1", Hostname: "h", OS: "Ubuntu"})
	_ = st.SaveCredentials(Credentials{MachineID: "m-1", Username: "root", AuthType: "password", Password: "p"})
	exec, _ := st.SaveExecResult("m-1", "cmd", 0, "", "", 1)
	rep, _ := st.SaveReport("m-1", "a.json", 1, []byte(`{}`), "/tmp/a.json")
	if err := st.DeleteNode("m-1"); err != nil {
		t.Fatalf("DeleteNode: %v", err)
	}
	if _, err := st.GetNode("m-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("删除后节点期望 ErrNotFound，得到 %v", err)
	}
	if _, err := st.GetCredentials("m-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("删除后凭据期望 ErrNotFound，得到 %v", err)
	}
	if _, err := st.GetExecResult(exec.ID); err != nil {
		t.Fatalf("执行历史应保留: %v", err)
	}
	if _, err := st.GetReport(rep.ID); err != nil {
		t.Fatalf("报告应保留: %v", err)
	}
	if err := st.DeleteNode("m-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("重复删除节点期望 ErrNotFound，得到 %v", err)
	}
}

func TestStoreSettingsRoundTrip(t *testing.T) {
	st, _ := testStore(t)
	if _, err := st.GetSetting("online_window_s"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("缺失设置期望 ErrNotFound，得到 %v", err)
	}
	if err := st.SetSetting("online_window_s", "90"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if err := st.SetSetting("online_window_s", "600"); err != nil {
		t.Fatalf("SetSetting overwrite: %v", err)
	}
	got, err := st.GetSetting("online_window_s")
	if err != nil || got != "600" {
		t.Fatalf("GetSetting = %q, err = %v", got, err)
	}
}

func TestStoreUsersCRUD(t *testing.T) {
	st, clock := testStore(t)

	if _, err := st.GetUserByUsername("nobody"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("缺失用户名期望 ErrNotFound，得到 %v", err)
	}
	if _, err := st.GetUser(1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("缺失用户 id 期望 ErrNotFound，得到 %v", err)
	}

	admin, err := st.CreateUser("admin", "hash-admin", RoleAdmin)
	if err != nil {
		t.Fatalf("CreateUser admin: %v", err)
	}
	if admin.ID <= 0 || admin.Username != "admin" || admin.PasswordHash != "hash-admin" || admin.Role != RoleAdmin {
		t.Fatalf("CreateUser 返回值不对: %+v", admin)
	}
	if !admin.CreatedAt.Equal(clock.Now()) || !admin.UpdatedAt.Equal(clock.Now()) {
		t.Fatalf("用户时间戳不对: %+v", admin)
	}
	if _, err := st.CreateUser("admin", "other", RoleViewer); err == nil {
		t.Fatalf("重复用户名应报错")
	}

	clock.Advance(time.Minute)
	op, err := st.CreateUser("op", "hash-op", RoleOperator)
	if err != nil {
		t.Fatalf("CreateUser op: %v", err)
	}

	users, err := st.ListUsers()
	if err != nil {
		t.Fatalf("ListUsers: %v", err)
	}
	if len(users) != 2 || users[0].ID != admin.ID || users[1].ID != op.ID {
		t.Fatalf("用户列表不对: %+v", users)
	}

	byName, err := st.GetUserByUsername("op")
	if err != nil {
		t.Fatalf("GetUserByUsername: %v", err)
	}
	if byName.ID != op.ID || byName.Role != RoleOperator || byName.PasswordHash != "hash-op" {
		t.Fatalf("GetUserByUsername 字段不对: %+v", byName)
	}
	byID, err := st.GetUser(admin.ID)
	if err != nil || byID.Username != "admin" {
		t.Fatalf("GetUser = %+v, err = %v", byID, err)
	}

	// 仅改角色，密码不变。
	clock.Advance(time.Minute)
	newRole := RoleReviewer
	upd, err := st.UpdateUser(op.ID, nil, &newRole)
	if err != nil {
		t.Fatalf("UpdateUser role: %v", err)
	}
	if upd.Role != RoleReviewer || upd.PasswordHash != "hash-op" {
		t.Fatalf("仅改角色结果不对: %+v", upd)
	}
	if !upd.UpdatedAt.Equal(clock.Now()) || !upd.CreatedAt.Equal(op.CreatedAt) {
		t.Fatalf("改角色后时间戳不对: %+v", upd)
	}

	// 仅改密码，角色不变。
	clock.Advance(time.Minute)
	newHash := "hash-op-2"
	upd, err = st.UpdateUser(op.ID, &newHash, nil)
	if err != nil {
		t.Fatalf("UpdateUser password: %v", err)
	}
	if upd.Role != RoleReviewer || upd.PasswordHash != "hash-op-2" {
		t.Fatalf("仅改密码结果不对: %+v", upd)
	}

	// 同时改密码和角色。
	clock.Advance(time.Minute)
	newHash = "hash-op-3"
	viewer := RoleViewer
	upd, err = st.UpdateUser(op.ID, &newHash, &viewer)
	if err != nil {
		t.Fatalf("UpdateUser both: %v", err)
	}
	if upd.Role != RoleViewer || upd.PasswordHash != "hash-op-3" {
		t.Fatalf("同时更新结果不对: %+v", upd)
	}
	reloaded, err := st.GetUser(op.ID)
	if err != nil || reloaded.Role != RoleViewer || reloaded.PasswordHash != "hash-op-3" {
		t.Fatalf("更新后重新读取不对: %+v, err = %v", reloaded, err)
	}

	if _, err := st.UpdateUser(9999, &newHash, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("更新不存在用户期望 ErrNotFound，得到 %v", err)
	}

	if err := st.DeleteUser(op.ID); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}
	if _, err := st.GetUser(op.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("删除后 GetUser 期望 ErrNotFound，得到 %v", err)
	}
	if err := st.DeleteUser(op.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("重复删除用户期望 ErrNotFound，得到 %v", err)
	}
}

func TestStoreAuditAppendOnlyAndFilter(t *testing.T) {
	st, clock := testStore(t)

	first, err := st.AppendAudit(AuditEntry{
		Actor: "admin", Action: "login", Target: "web", MachineID: "m-1", Detail: "ok", Result: "success",
	})
	if err != nil {
		t.Fatalf("AppendAudit first: %v", err)
	}
	if first.ID <= 0 || !first.CreatedAt.Equal(clock.Now()) {
		t.Fatalf("AppendAudit 返回值不对: %+v", first)
	}

	clock.Advance(time.Second)
	second, err := st.AppendAudit(AuditEntry{Actor: "admin", Action: "preset_update", Target: "burn-30m", Result: "success"})
	if err != nil {
		t.Fatalf("AppendAudit second: %v", err)
	}
	clock.Advance(time.Second)
	third, err := st.AppendAudit(AuditEntry{Actor: "operator", Action: "login", Result: "failed", Detail: "bad password"})
	if err != nil {
		t.Fatalf("AppendAudit third: %v", err)
	}

	all, err := st.ListAudit(10, "", "")
	if err != nil {
		t.Fatalf("ListAudit all: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("审计条数 = %d，期望 3", len(all))
	}
	if all[0].ID != third.ID || all[1].ID != second.ID || all[2].ID != first.ID {
		t.Fatalf("审计应按时间倒序: %+v", all)
	}
	if all[2].Detail != "ok" || all[2].MachineID != "m-1" || all[2].Target != "web" || all[2].Result != "success" {
		t.Fatalf("审计字段不对: %+v", all[2])
	}

	byActor, err := st.ListAudit(10, "admin", "")
	if err != nil {
		t.Fatalf("ListAudit actor: %v", err)
	}
	if len(byActor) != 2 || byActor[0].Action != "preset_update" || byActor[1].Action != "login" {
		t.Fatalf("按 actor 过滤不对: %+v", byActor)
	}
	byAction, err := st.ListAudit(10, "", "login")
	if err != nil {
		t.Fatalf("ListAudit action: %v", err)
	}
	if len(byAction) != 2 || byAction[0].Actor != "operator" || byAction[1].Actor != "admin" {
		t.Fatalf("按 action 过滤不对: %+v", byAction)
	}
	both, err := st.ListAudit(10, "admin", "login")
	if err != nil {
		t.Fatalf("ListAudit both: %v", err)
	}
	if len(both) != 1 || both[0].ID != first.ID {
		t.Fatalf("按 actor+action 过滤不对: %+v", both)
	}
	limited, err := st.ListAudit(1, "", "")
	if err != nil {
		t.Fatalf("ListAudit limit: %v", err)
	}
	if len(limited) != 1 || limited[0].ID != third.ID {
		t.Fatalf("limit=1 应返回最新一条: %+v", limited)
	}
	none, err := st.ListAudit(10, "ghost", "")
	if err != nil {
		t.Fatalf("ListAudit ghost: %v", err)
	}
	if len(none) != 0 {
		t.Fatalf("无匹配应返回空列表，实际 %+v", none)
	}

	if _, err := st.AppendAudit(AuditEntry{Actor: "", Action: "login"}); err == nil {
		t.Fatalf("空 actor 应报错")
	}
	if _, err := st.AppendAudit(AuditEntry{Actor: "admin", Action: ""}); err == nil {
		t.Fatalf("空 action 应报错")
	}
}

func TestStoreDeliveryStepsUpsertOverwrite(t *testing.T) {
	st, clock := testStore(t)

	if _, err := st.GetStep("m-1", StepPrecheck); !errors.Is(err, ErrNotFound) {
		t.Fatalf("缺失步骤期望 ErrNotFound，得到 %v", err)
	}
	if err := st.UpsertStep(DeliveryStepState{MachineID: "", Step: StepPrecheck, Status: StepPending}); err == nil {
		t.Fatalf("空 machine_id 应报错")
	}

	started := clock.Now()
	if err := st.UpsertStep(DeliveryStepState{
		MachineID: "m-1", Step: StepPrecheck, Status: StepRunning, Detail: "开工", StartedAt: &started,
	}); err != nil {
		t.Fatalf("UpsertStep precheck: %v", err)
	}
	clock.Advance(time.Minute)
	if err := st.UpsertStep(DeliveryStepState{
		MachineID: "m-1", Step: StepPrecheck, Status: StepSuccess, Detail: "通过",
	}); err != nil {
		t.Fatalf("UpsertStep precheck 覆盖: %v", err)
	}

	got, err := st.GetStep("m-1", StepPrecheck)
	if err != nil {
		t.Fatalf("GetStep: %v", err)
	}
	if got.Status != StepSuccess || got.Detail != "通过" {
		t.Fatalf("覆盖后状态/详情不对: %+v", got)
	}
	if got.StartedAt == nil || !got.StartedAt.Equal(started) {
		t.Fatalf("覆盖时未传 StartedAt 应保留原开始时间: %+v", got.StartedAt)
	}
	if !got.UpdatedAt.Equal(clock.Now()) {
		t.Fatalf("updated_at = %v，期望 %v", got.UpdatedAt, clock.Now())
	}

	// 不同机器同一步互不影响；顺序按交付流程。
	if err := st.UpsertStep(DeliveryStepState{MachineID: "m-1", Step: StepCollect, Status: StepPending}); err != nil {
		t.Fatalf("UpsertStep collect: %v", err)
	}
	if err := st.UpsertStep(DeliveryStepState{MachineID: "m-1", Step: StepReview, Status: StepReviewPending}); err != nil {
		t.Fatalf("UpsertStep review: %v", err)
	}
	if err := st.UpsertStep(DeliveryStepState{MachineID: "m-1", Step: StepStress, Status: StepRunning, Detail: "压测中"}); err != nil {
		t.Fatalf("UpsertStep stress: %v", err)
	}
	if err := st.UpsertStep(DeliveryStepState{MachineID: "m-2", Step: StepPrecheck, Status: StepFailed}); err != nil {
		t.Fatalf("UpsertStep m-2: %v", err)
	}

	steps, err := st.ListSteps("m-1")
	if err != nil {
		t.Fatalf("ListSteps: %v", err)
	}
	if len(steps) != 4 {
		t.Fatalf("m-1 步骤数 = %d，期望 4", len(steps))
	}
	wantOrder := []DeliveryStep{StepPrecheck, StepCollect, StepStress, StepReview}
	for i, want := range wantOrder {
		if steps[i].Step != want {
			t.Fatalf("步骤顺序[%d] = %s，期望 %s（全部 %+v）", i, steps[i].Step, want, steps)
		}
	}
	other, err := st.ListSteps("m-2")
	if err != nil {
		t.Fatalf("ListSteps m-2: %v", err)
	}
	if len(other) != 1 || other[0].Step != StepPrecheck || other[0].Status != StepFailed {
		t.Fatalf("m-2 步骤不对: %+v", other)
	}
}

func TestStoreListAllSteps(t *testing.T) {
	st, _ := testStore(t)
	// 空库返回空切片
	empty, err := st.ListAllSteps()
	if err != nil {
		t.Fatalf("ListAllSteps empty: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("空库 len=%d, 期望 0", len(empty))
	}
	// 两台机器，每台两步；m-1 的步骤按固定顺序返回
	for _, step := range []DeliveryStepState{
		{MachineID: "m-2", Step: StepPrecheck, Status: StepPending},
		{MachineID: "m-1", Step: StepCollect, Status: StepSuccess},
		{MachineID: "m-1", Step: StepPrecheck, Status: StepSuccess},
		{MachineID: "m-1", Step: StepReview, Status: StepReviewPending},
	} {
		if err := st.UpsertStep(step); err != nil {
			t.Fatalf("UpsertStep %s/%s: %v", step.MachineID, step.Step, err)
		}
	}
	all, err := st.ListAllSteps()
	if err != nil {
		t.Fatalf("ListAllSteps: %v", err)
	}
	if len(all) != 4 {
		t.Fatalf("len(all)=%d, 期望 4", len(all))
	}
	want := []struct {
		machine string
		step    DeliveryStep
	}{
		{"m-1", StepPrecheck},
		{"m-1", StepCollect},
		{"m-1", StepReview},
		{"m-2", StepPrecheck},
	}
	for i, w := range want {
		if all[i].MachineID != w.machine || all[i].Step != w.step {
			t.Fatalf("第 %d 行 = %s/%s, 期望 %s/%s", i, all[i].MachineID, all[i].Step, w.machine, w.step)
		}
	}
}

func TestStoreTasksCreateUpdateList(t *testing.T) {
	st, clock := testStore(t)

	if _, err := st.GetTask(1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("缺失任务期望 ErrNotFound，得到 %v", err)
	}
	if _, err := st.CreateTask(Task{MachineID: "", Kind: "precheck"}); err == nil {
		t.Fatalf("空 machine_id 应报错")
	}
	if _, err := st.CreateTask(Task{MachineID: "m-1", Kind: ""}); err == nil {
		t.Fatalf("空 kind 应报错")
	}

	t1, err := st.CreateTask(Task{MachineID: "m-1", Kind: "precheck"})
	if err != nil {
		t.Fatalf("CreateTask t1: %v", err)
	}
	if t1.ID <= 0 || t1.Status != TaskPending {
		t.Fatalf("CreateTask 默认值不对: %+v", t1)
	}
	if !t1.CreatedAt.Equal(clock.Now()) || !t1.UpdatedAt.Equal(clock.Now()) {
		t.Fatalf("任务时间戳不对: %+v", t1)
	}

	clock.Advance(time.Second)
	t2, err := st.CreateTask(Task{MachineID: "m-1", Kind: "stress", Status: TaskRunning, RemoteID: "r-123"})
	if err != nil {
		t.Fatalf("CreateTask t2: %v", err)
	}
	clock.Advance(time.Second)
	t3, err := st.CreateTask(Task{MachineID: "m-2", Kind: "collect"})
	if err != nil {
		t.Fatalf("CreateTask t3: %v", err)
	}

	// 更新 t2 状态与日志。
	clock.Advance(time.Minute)
	t2.Status = TaskSuccess
	t2.Log = "压测完成"
	if err := st.UpdateTask(t2); err != nil {
		t.Fatalf("UpdateTask t2: %v", err)
	}
	got, err := st.GetTask(t2.ID)
	if err != nil {
		t.Fatalf("GetTask t2: %v", err)
	}
	if got.Status != TaskSuccess || got.Log != "压测完成" || got.RemoteID != "r-123" || got.CreatedAt != t2.CreatedAt {
		t.Fatalf("t2 更新后字段不对: %+v", got)
	}
	if !got.UpdatedAt.Equal(clock.Now()) {
		t.Fatalf("t2 updated_at = %v，期望 %v", got.UpdatedAt, clock.Now())
	}

	if err := st.UpdateTask(Task{ID: 9999, MachineID: "m-x", Kind: "precheck", Status: TaskFailed}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("更新不存在任务期望 ErrNotFound，得到 %v", err)
	}

	all, err := st.ListTasks("", 10)
	if err != nil {
		t.Fatalf("ListTasks all: %v", err)
	}
	if len(all) != 3 || all[0].ID != t3.ID || all[1].ID != t2.ID || all[2].ID != t1.ID {
		t.Fatalf("任务列表应按创建时间倒序: %+v", all)
	}
	byMachine, err := st.ListTasks("m-1", 10)
	if err != nil {
		t.Fatalf("ListTasks m-1: %v", err)
	}
	if len(byMachine) != 2 || byMachine[0].ID != t2.ID || byMachine[1].ID != t1.ID {
		t.Fatalf("按机器过滤不对: %+v", byMachine)
	}
	limited, err := st.ListTasks("m-1", 1)
	if err != nil {
		t.Fatalf("ListTasks limit: %v", err)
	}
	if len(limited) != 1 || limited[0].ID != t2.ID {
		t.Fatalf("limit=1 应返回最新任务: %+v", limited)
	}
}

func TestStoreTaskResultRoundTripAndLegacyMigration(t *testing.T) {
	// 旧库 tasks 表没有 result_json，OpenStore 必须补列且不丢历史任务。
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "server.db")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath))
	if err != nil {
		t.Fatalf("打开旧库: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE tasks (
		id INTEGER PRIMARY KEY AUTOINCREMENT, machine_id TEXT NOT NULL, kind TEXT NOT NULL,
		status TEXT NOT NULL, remote_id TEXT NOT NULL DEFAULT '', log TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL)`); err != nil {
		t.Fatalf("创建旧表: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO tasks(machine_id, kind, status, created_at, updated_at) VALUES('m-old','precheck','success',1,1)`); err != nil {
		t.Fatalf("插入旧任务: %v", err)
	}
	_ = db.Close()

	st, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("迁移旧库失败: %v", err)
	}
	defer st.Close()
	old, err := st.GetTask(1)
	if err != nil || old.Result != nil {
		t.Fatalf("旧任务应保留且 result 为空: %+v err=%v", old, err)
	}

	res := json.RawMessage(`{"ok":true,"count":3}`)
	created, err := st.CreateTask(Task{MachineID: "m-1", Kind: "precheck", Result: res})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	got, err := st.GetTask(created.ID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if string(got.Result) != string(res) {
		t.Fatalf("Result 未持久化: %s", got.Result)
	}
	got.Result = json.RawMessage(`{"ok":false}`)
	if err := st.UpdateTask(got); err != nil {
		t.Fatalf("UpdateTask: %v", err)
	}
	got2, err := st.GetTask(created.ID)
	if err != nil || string(got2.Result) != `{"ok":false}` {
		t.Fatalf("Result 更新失败: %+v err=%v", got2, err)
	}
	list, err := st.ListTasks("m-1", 10)
	if err != nil || len(list) != 1 || string(list[0].Result) != `{"ok":false}` {
		t.Fatalf("ListTasks result: %+v err=%v", list, err)
	}
}

func TestStorePresetsJSONRoundTripAndCRUD(t *testing.T) {
	st, clock := testStore(t)

	if _, err := st.GetPreset("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("缺失档位期望 ErrNotFound，得到 %v", err)
	}
	if err := st.UpsertPreset(StressPreset{Name: ""}); err == nil {
		t.Fatalf("空名称应报错")
	}

	full := StressPreset{
		Name: "full-delivery",
		Profile: contract.StressProfile{
			Name: "full-delivery",
			Tools: []contract.StressTool{
				{Name: "gpuburn", Duration: 1800},
				{Name: "nvbandwidth"},
				{Name: "dcgm", Args: []string{"--level", "4"}},
				{Name: "nccl-test"},
				{Name: "fieldiag"},
			},
		},
		Builtin: true,
	}
	if err := st.UpsertPreset(full); err != nil {
		t.Fatalf("UpsertPreset full: %v", err)
	}
	got, err := st.GetPreset("full-delivery")
	if err != nil {
		t.Fatalf("GetPreset full: %v", err)
	}
	if got.Name != "full-delivery" || !got.Builtin {
		t.Fatalf("档位元数据不对: %+v", got)
	}
	if got.Profile.Name != "full-delivery" || len(got.Profile.Tools) != 5 {
		t.Fatalf("profile 往返丢失: %+v", got.Profile)
	}
	if got.Profile.Tools[0].Name != "gpuburn" || got.Profile.Tools[0].Duration != 1800 {
		t.Fatalf("tool[0] 不对: %+v", got.Profile.Tools[0])
	}
	if got.Profile.Tools[2].Name != "dcgm" || len(got.Profile.Tools[2].Args) != 2 || got.Profile.Tools[2].Args[1] != "4" {
		t.Fatalf("tool[2] 参数丢失: %+v", got.Profile.Tools[2])
	}
	if got.Profile.Tools[1].Duration != 0 || got.Profile.Tools[1].Args != nil {
		t.Fatalf("tool[1] 默认字段不应变化: %+v", got.Profile.Tools[1])
	}
	if !got.CreatedAt.Equal(clock.Now()) || !got.UpdatedAt.Equal(clock.Now()) {
		t.Fatalf("档位时间戳不对: %+v", got)
	}

	clock.Advance(time.Minute)
	if err := st.UpsertPreset(StressPreset{
		Name:    "burn-30m",
		Profile: contract.StressProfile{Name: "burn-30m", Tools: []contract.StressTool{{Name: "gpuburn", Duration: 1800}}},
	}); err != nil {
		t.Fatalf("UpsertPreset burn: %v", err)
	}

	// 覆盖已有 builtin 档位：profile 更新、created_at 保留、builtin 不被清除。
	clock.Advance(time.Minute)
	updatedAt := clock.Now()
	if err := st.UpsertPreset(StressPreset{
		Name:    "full-delivery",
		Profile: contract.StressProfile{Name: "full-delivery-v2", Tools: []contract.StressTool{{Name: "gpuburn", Duration: 600}}},
	}); err != nil {
		t.Fatalf("UpsertPreset 覆盖: %v", err)
	}
	got, err = st.GetPreset("full-delivery")
	if err != nil {
		t.Fatalf("GetPreset 覆盖后: %v", err)
	}
	if got.Profile.Name != "full-delivery-v2" || len(got.Profile.Tools) != 1 || got.Profile.Tools[0].Duration != 600 {
		t.Fatalf("覆盖后 profile 不对: %+v", got.Profile)
	}
	if !got.CreatedAt.Equal(time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("覆盖后 created_at 应保留: %v", got.CreatedAt)
	}
	if !got.UpdatedAt.Equal(updatedAt) {
		t.Fatalf("覆盖后 updated_at = %v，期望 %v", got.UpdatedAt, updatedAt)
	}
	if !got.Builtin {
		t.Fatalf("覆盖时未传 Builtin 不应清除内置标记")
	}

	list, err := st.ListPresets()
	if err != nil {
		t.Fatalf("ListPresets: %v", err)
	}
	if len(list) != 2 || list[0].Name != "full-delivery" || list[1].Name != "burn-30m" {
		t.Fatalf("档位列表顺序/内容不对: %+v", list)
	}

	if err := st.DeletePreset("burn-30m"); err != nil {
		t.Fatalf("DeletePreset: %v", err)
	}
	if _, err := st.GetPreset("burn-30m"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("删除后 GetPreset 期望 ErrNotFound，得到 %v", err)
	}
	if err := st.DeletePreset("burn-30m"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("重复删除档位期望 ErrNotFound，得到 %v", err)
	}
}

func TestStorePartialSuccessStatusesPersist(t *testing.T) {
	st, clock := testStore(t)

	// StepStatus 的 partial_success 经 UpsertStep 持久化往返。
	if err := st.UpsertStep(DeliveryStepState{
		MachineID: "m-1", Step: StepCollect, Status: StepPartialSuccess, Detail: "3/4 模块正常",
	}); err != nil {
		t.Fatalf("UpsertStep partial_success: %v", err)
	}
	step, err := st.GetStep("m-1", StepCollect)
	if err != nil {
		t.Fatalf("GetStep partial_success: %v", err)
	}
	if step.Status != StepPartialSuccess || step.Detail != "3/4 模块正常" {
		t.Fatalf("partial_success 步骤状态未持久化: %+v", step)
	}
	if !step.UpdatedAt.Equal(clock.Now()) {
		t.Fatalf("partial_success 步骤 updated_at = %v，期望 %v", step.UpdatedAt, clock.Now())
	}

	// TaskStatus 的 partial_success 经 CreateTask 持久化，再经 UpdateTask 写入。
	clock.Advance(time.Second)
	created, err := st.CreateTask(Task{MachineID: "m-1", Kind: "collect", Status: TaskPartialSuccess})
	if err != nil {
		t.Fatalf("CreateTask partial_success: %v", err)
	}
	if created.Status != TaskPartialSuccess {
		t.Fatalf("CreateTask status = %q，期望 %q", created.Status, TaskPartialSuccess)
	}
	got, err := st.GetTask(created.ID)
	if err != nil {
		t.Fatalf("GetTask partial_success: %v", err)
	}
	if got.Status != TaskPartialSuccess {
		t.Fatalf("GetTask status = %q，期望 %q", got.Status, TaskPartialSuccess)
	}

	clock.Advance(time.Second)
	task, err := st.CreateTask(Task{MachineID: "m-2", Kind: "collect", Status: TaskRunning})
	if err != nil {
		t.Fatalf("CreateTask running: %v", err)
	}
	clock.Advance(time.Second)
	task.Status = TaskPartialSuccess
	if err := st.UpdateTask(task); err != nil {
		t.Fatalf("UpdateTask partial_success: %v", err)
	}
	updated, err := st.GetTask(task.ID)
	if err != nil {
		t.Fatalf("GetTask updated partial_success: %v", err)
	}
	if updated.Status != TaskPartialSuccess {
		t.Fatalf("UpdateTask 后 status = %q，期望 %q", updated.Status, TaskPartialSuccess)
	}
	tasks, err := st.ListTasks("m-2", 10)
	if err != nil {
		t.Fatalf("ListTasks partial_success: %v", err)
	}
	if len(tasks) != 1 || tasks[0].Status != TaskPartialSuccess {
		t.Fatalf("ListTasks 未保留 partial_success: %+v", tasks)
	}
}

func TestStoreDeliveryReportSaveGet(t *testing.T) {
	st, clock := testStore(t)

	// 不存在的报告返回 ErrNotFound。
	if _, err := st.GetDeliveryReport("m-1", "collect"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("缺失报告期望 ErrNotFound，得到 %v", err)
	}
	if err := st.SaveDeliveryReport("", "collect", `{}`); err == nil {
		t.Fatalf("空 machine_id 应报错")
	}
	if err := st.SaveDeliveryReport("m-1", "", `{}`); err == nil {
		t.Fatalf("空 step 应报错")
	}

	// 首次写入。
	first := `{"schema_version":1,"modules":[{"name":"gpu","status":"ok"}]}`
	if err := st.SaveDeliveryReport("m-1", "collect", first); err != nil {
		t.Fatalf("SaveDeliveryReport first: %v", err)
	}
	got, err := st.GetDeliveryReport("m-1", "collect")
	if err != nil {
		t.Fatalf("GetDeliveryReport first: %v", err)
	}
	if got != first {
		t.Fatalf("GetDeliveryReport first = %q，期望 %q", got, first)
	}

	// 同 (machine_id, step) 覆盖写。
	clock.Advance(time.Minute)
	second := `{"schema_version":1,"modules":[]}`
	if err := st.SaveDeliveryReport("m-1", "collect", second); err != nil {
		t.Fatalf("SaveDeliveryReport overwrite: %v", err)
	}
	got, err = st.GetDeliveryReport("m-1", "collect")
	if err != nil {
		t.Fatalf("GetDeliveryReport overwrite: %v", err)
	}
	if got != second {
		t.Fatalf("覆盖后 GetDeliveryReport = %q，期望 %q", got, second)
	}

	// 不同 (machine_id, step) 互不影响；不存在的组合仍返回 ErrNotFound。
	if err := st.SaveDeliveryReport("m-2", "collect", `{"machine":"m-2"}`); err != nil {
		t.Fatalf("SaveDeliveryReport m-2 collect: %v", err)
	}
	if err := st.SaveDeliveryReport("m-1", "second-collect", `{"step":"second"}`); err != nil {
		t.Fatalf("SaveDeliveryReport m-1 second-collect: %v", err)
	}
	if v, err := st.GetDeliveryReport("m-1", "collect"); err != nil || v != second {
		t.Fatalf("m-1 collect 被其他键影响: %q, %v", v, err)
	}
	if v, err := st.GetDeliveryReport("m-2", "collect"); err != nil || v != `{"machine":"m-2"}` {
		t.Fatalf("m-2 collect 不对: %q, %v", v, err)
	}
	if v, err := st.GetDeliveryReport("m-1", "second-collect"); err != nil || v != `{"step":"second"}` {
		t.Fatalf("m-1 second-collect 不对: %q, %v", v, err)
	}
	if _, err := st.GetDeliveryReport("m-2", "second-collect"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("不同 (machine_id, step) 不应命中，得到 %v", err)
	}
}

func TestStoreHasActiveTask(t *testing.T) {
	st, _ := testStore(t)

	// 无任务时没有任何进行中任务。
	active, err := st.HasActiveTask("m-1", "collect")
	if err != nil {
		t.Fatalf("HasActiveTask empty: %v", err)
	}
	if active {
		t.Fatalf("无任务时不应有进行中任务")
	}

	// running 的 collect 命中；不同 kind、不同 machine 不命中。
	running, err := st.CreateTask(Task{MachineID: "m-1", Kind: "collect", Status: TaskRunning})
	if err != nil {
		t.Fatalf("CreateTask running: %v", err)
	}
	if active, err := st.HasActiveTask("m-1", "collect"); err != nil || !active {
		t.Fatalf("running collect 应命中: active=%v err=%v", active, err)
	}
	if active, err := st.HasActiveTask("m-1", "stress"); err != nil || active {
		t.Fatalf("不同 kind 不应命中: active=%v err=%v", active, err)
	}
	if active, err := st.HasActiveTask("m-2", "collect"); err != nil || active {
		t.Fatalf("不同 machine 不应命中: active=%v err=%v", active, err)
	}

	// 更新为 success 后不再命中。
	running.Status = TaskSuccess
	if err := st.UpdateTask(running); err != nil {
		t.Fatalf("UpdateTask success: %v", err)
	}
	if active, err := st.HasActiveTask("m-1", "collect"); err != nil || active {
		t.Fatalf("success 不应命中: active=%v err=%v", active, err)
	}

	// pending 也命中。
	pending, err := st.CreateTask(Task{MachineID: "m-1", Kind: "collect", Status: TaskPending})
	if err != nil {
		t.Fatalf("CreateTask pending: %v", err)
	}
	if active, err := st.HasActiveTask("m-1", "collect"); err != nil || !active {
		t.Fatalf("pending 应命中: active=%v err=%v", active, err)
	}

	// 所有已结束状态都不阻塞。
	for _, status := range []TaskStatus{TaskSuccess, TaskFailed, TaskCanceled, TaskPartialSuccess} {
		pending.Status = status
		if err := st.UpdateTask(pending); err != nil {
			t.Fatalf("UpdateTask %s: %v", status, err)
		}
		if active, err := st.HasActiveTask("m-1", "collect"); err != nil || active {
			t.Fatalf("%s 不应命中: active=%v err=%v", status, active, err)
		}
	}
}
