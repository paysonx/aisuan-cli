package gfserver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"aisuan/internal/contract"
	"aisuan/internal/server"
)

// fakeDialer 记录最近一次拨号目标与上下文；dial 为空时返回 not implemented 错误。
type fakeDialer struct {
	lastTarget server.Target
	lastCtx    context.Context
	dial       func(context.Context, server.Target) (server.SSHConn, error)
}

func (f *fakeDialer) Dial(ctx context.Context, target server.Target) (server.SSHConn, error) {
	f.lastTarget = target
	f.lastCtx = ctx
	if f.dial == nil {
		return nil, errors.New("not implemented")
	}
	return f.dial(ctx, target)
}

// fakeSSHConn 仅实现 Exec；exec 为空时返回 not implemented 错误。
type fakeSSHConn struct {
	exec   func(context.Context, string) (server.SSHExec, error)
	closed bool
}

func (f *fakeSSHConn) Shell(string, int, int) (server.ShellSession, error) {
	return nil, errors.New("not implemented")
}

func (f *fakeSSHConn) Exec(ctx context.Context, cmd string) (server.SSHExec, error) {
	if f.exec == nil {
		return server.SSHExec{}, errors.New("not implemented")
	}
	return f.exec(ctx, cmd)
}

func (f *fakeSSHConn) SFTP() (server.SFTPClient, error) {
	return nil, errors.New("not implemented")
}

func (f *fakeSSHConn) Close() error {
	f.closed = true
	return nil
}

type execListResp struct {
	Results  []server.ExecResult `json:"results"`
	Total    int                 `json:"total"`
	Page     int                 `json:"page"`
	PageSize int                 `json:"page_size"`
}

func TestExecListFilterSortPaginate(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	// 3 条：成功 120ms/15s 前，失败 30ms/10s 前，成功 2000ms/5s 前
	mk := func(id, cmd string, code int, ms int64, ago time.Duration) server.ExecResult {
		r, err := s.store.SaveExecResultAt(id, cmd, code, "out", "", ms, fixed.Add(-ago))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	mk("srv-gpu-001", "nvidia-smi -q", 0, 120, 15*time.Second)
	mk("srv-cpu-001", "dmesg | grep ecc", 1, 30, 10*time.Second)
	mk("srv-gpu-002", "nvbandwidth", 0, 2000, 5*time.Second)

	get := func(q string) execListResp {
		st, body, _ := doReq(t, "GET", base+"/api/v1/exec"+q, nil)
		if st != 200 {
			t.Fatalf("GET exec%s = %d %s", q, st, body)
		}
		return decodeBody[execListResp](t, body)
	}
	if out := get(""); out.Total != 3 || out.PageSize != 10 || out.Page != 1 || out.Results[0].Cmd != "nvbandwidth" {
		t.Fatalf("默认 %+v", out)
	}
	if out := get("?status=failed"); out.Total != 1 || out.Results[0].ExitCode != 1 {
		t.Fatalf("failed %+v", out)
	}
	if out := get("?status=success"); out.Total != 2 {
		t.Fatalf("success %+v", out)
	}
	if out := get("?q=GPU-002"); out.Total != 1 || out.Results[0].Cmd != "nvbandwidth" {
		t.Fatalf("q %+v", out)
	}
	if out := get("?machine_id=srv-cpu-001"); out.Total != 1 {
		t.Fatalf("machine %+v", out)
	}
	if out := get("?sort=duration_desc"); out.Results[0].DurationMs != 2000 {
		t.Fatalf("duration_desc %+v", out.Results)
	}
	if out := get("?sort=created_asc"); out.Results[0].Cmd != "nvidia-smi -q" {
		t.Fatalf("created_asc %+v", out.Results)
	}
	if out := get("?page=2&page_size=1"); len(out.Results) != 1 || out.Page != 2 || out.Results[0].Cmd != "dmesg | grep ecc" {
		t.Fatalf("分页 %+v", out)
	}
	if out := get("?page=0&page_size=500&sort=weird&status=weird"); out.Page != 1 || out.PageSize != 100 || out.Total != 3 {
		t.Fatalf("兜底 %+v", out)
	}
	if out := get("?page=9"); out.Results == nil {
		t.Fatalf("空页应为 [] 非 null")
	}
}

func TestExecGetAndDelete(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	exec, _ := s.store.SaveExecResult("m-1", "cmd", 0, "o", "", 1)
	st, body, _ := doReq(t, "GET", fmt.Sprintf("%s/api/v1/exec/%d", base, exec.ID), nil)
	if st != 200 || decodeBody[server.ExecResult](t, body).Cmd != "cmd" {
		t.Fatalf("GET exec = %d %s", st, body)
	}
	st, _, _ = doReq(t, "GET", base+"/api/v1/exec/9999", nil)
	if st != 404 {
		t.Fatalf("缺失 GET = %d", st)
	}
	st, _, _ = doReq(t, "DELETE", fmt.Sprintf("%s/api/v1/exec/%d", base, exec.ID), nil)
	if st != 200 {
		t.Fatalf("DELETE = %d", st)
	}
	st, _, _ = doReq(t, "DELETE", fmt.Sprintf("%s/api/v1/exec/%d", base, exec.ID), nil)
	if st != 404 {
		t.Fatalf("重复 DELETE = %d", st)
	}
	st, _, _ = doReq(t, "GET", fmt.Sprintf("%s/api/v1/exec/%d", base, exec.ID), nil)
	if st != 404 {
		t.Fatalf("删后 GET = %d", st)
	}
}

func TestRetryExecRequiresCredentials(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	_ = s.store.UpsertNodeAt(contract.NodeReport{MachineID: "m-1", Hostname: "h", IPs: []string{"10.0.0.9"}, OS: "Ubuntu"}, fixed)
	exec, _ := s.store.SaveExecResult("m-1", "uptime", 0, "", "", 1)
	st, body, _ := doReq(t, "POST", fmt.Sprintf("%s/api/v1/exec/%d/retry", base, exec.ID), nil)
	if st != 400 || !strings.Contains(string(body), "该节点尚未登记 SSH 凭据，无法重跑") {
		t.Fatalf("无凭据重跑 = %d %s", st, body)
	}
	st, _, _ = doReq(t, "POST", base+"/api/v1/exec/9999/retry", nil)
	if st != 404 {
		t.Fatalf("缺失执行重跑 = %d", st)
	}
	// 节点不存在
	_ = s.store.SaveCredentials(server.Credentials{MachineID: "m-gone", Username: "root", AuthType: "password", Password: "p"})
	orphan, _ := s.store.SaveExecResult("m-gone", "uptime", 0, "", "", 1)
	st, body, _ = doReq(t, "POST", fmt.Sprintf("%s/api/v1/exec/%d/retry", base, orphan.ID), nil)
	if st != 404 || !strings.Contains(string(body), "节点不存在") {
		t.Fatalf("节点不存在重跑 = %d %s", st, body)
	}
}

func TestRetryExecRunsSSHAndTreatsNonZeroAsResult(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	_ = s.store.UpsertNodeAt(contract.NodeReport{MachineID: "m-1", Hostname: "h", IPs: []string{"10.0.0.9", "10.0.0.10"}, OS: "Ubuntu"}, fixed)
	_ = s.store.SaveCredentials(server.Credentials{MachineID: "m-1", Username: "ubuntu", AuthType: "key", PrivateKey: "KEY"})
	orig, _ := s.store.SaveExecResult("m-1", "dmesg | grep ecc", 0, "old", "", 10)

	var gotTarget server.Target
	var gotCmd string
	conn := &fakeSSHConn{exec: func(ctx context.Context, cmd string) (server.SSHExec, error) {
		gotCmd = cmd
		return server.SSHExec{ExitCode: 2, Stdout: "", Stderr: "grep: no match", Duration: 87 * time.Millisecond}, nil
	}}
	s.dialer = &fakeDialer{dial: func(ctx context.Context, target server.Target) (server.SSHConn, error) {
		gotTarget = target
		return conn, nil
	}}

	st, body, _ := doReq(t, "POST", fmt.Sprintf("%s/api/v1/exec/%d/retry", base, orig.ID), nil)
	if st != 200 {
		t.Fatalf("重跑非零退出码应为 200，得到 %d %s", st, body)
	}
	newExec := decodeBody[server.ExecResult](t, body)
	if newExec.ExitCode != 2 || newExec.Stderr != "grep: no match" || newExec.DurationMs != 87 || newExec.ID == orig.ID || newExec.Cmd != orig.Cmd {
		t.Fatalf("新结果 = %+v", newExec)
	}
	if gotTarget.MachineID != "m-1" || gotTarget.Host != "10.0.0.9" || gotTarget.Port != 22 || gotTarget.Username != "ubuntu" || gotTarget.Credentials.PrivateKey != "KEY" || gotCmd != orig.Cmd {
		t.Fatalf("目标/命令 = %+v / %q", gotTarget, gotCmd)
	}
	if !conn.closed {
		t.Fatalf("重跑后应关闭 SSH 连接")
	}
	// 原记录未变
	still, _ := s.store.GetExecResult(orig.ID)
	if still.ExitCode != 0 || still.Stderr != "" || still.Stdout != "old" {
		t.Fatalf("原记录被修改：%+v", still)
	}
	// 新记录可列出（最新在前）
	st, listBody, _ := doReq(t, "GET", base+"/api/v1/exec", nil)
	if got := decodeBody[execListResp](t, listBody).Results; st != 200 || len(got) != 2 || got[0].ID != newExec.ID {
		t.Fatalf("列表 = %d %s", st, listBody)
	}
}

func TestRetryExecErrorMappingAndTimeoutFromConfig(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	_ = s.store.UpsertNodeAt(contract.NodeReport{MachineID: "m-1", Hostname: "h", IPs: []string{"10.0.0.9"}, OS: "Ubuntu"}, fixed)
	_ = s.store.SaveCredentials(server.Credentials{MachineID: "m-1", Username: "root", AuthType: "password", Password: "p"})
	exec, _ := s.store.SaveExecResult("m-1", "cmd", 0, "", "", 1)
	// 先把执行超时设为最小 5 秒并验证重跑使用它
	doReq(t, "PUT", base+"/api/v1/config", map[string]any{"exec_timeout_s": 5})

	retry := func() (int, string) {
		st, body, _ := doReq(t, "POST", fmt.Sprintf("%s/api/v1/exec/%d/retry", base, exec.ID), nil)
		return st, string(body)
	}
	cases := []struct {
		name    string
		dial    func(context.Context, server.Target) (server.SSHConn, error)
		want    int
		wantSub string
	}{
		{"dial error", func(context.Context, server.Target) (server.SSHConn, error) {
			return nil, errors.New("connection refused")
		}, 502, "SSH 连接失败"},
		{"dial timeout", func(ctx context.Context, _ server.Target) (server.SSHConn, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}, 504, "重跑超时"},
		{"exec error", func(context.Context, server.Target) (server.SSHConn, error) {
			return &fakeSSHConn{exec: func(context.Context, string) (server.SSHExec, error) {
				return server.SSHExec{}, errors.New("channel closed")
			}}, nil
		}, 502, "SSH 执行失败"},
		{"exec timeout", func(context.Context, server.Target) (server.SSHConn, error) {
			return &fakeSSHConn{exec: func(context.Context, string) (server.SSHExec, error) {
				return server.SSHExec{}, server.ErrExecTimeout
			}}, nil
		}, 504, "重跑超时"},
	}
	for _, tc := range cases {
		s.dialer = &fakeDialer{dial: func(ctx context.Context, target server.Target) (server.SSHConn, error) {
			if dl, ok := ctx.Deadline(); !ok || time.Until(dl) > 5*time.Second+time.Second {
				t.Errorf("超时未取自配置 5s: %v", dl)
			}
			return tc.dial(ctx, target)
		}}
		st, body := retry()
		if st != tc.want || !strings.Contains(body, tc.wantSub) {
			t.Fatalf("%s: 期望 %d/%s，得到 %d %s", tc.name, tc.want, tc.wantSub, st, body)
		}
	}
}

func TestRetryExecHostFallbackAndNoCredentialLeak(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	_ = s.store.UpsertNodeAt(contract.NodeReport{MachineID: "m-fb", Hostname: "node-fallback.local", IPs: []string{"", "  "}, OS: "Ubuntu"}, fixed)
	const secret = "s3cr3t-retry-pass"
	_ = s.store.SaveCredentials(server.Credentials{MachineID: "m-fb", Username: "root", AuthType: "password", Password: secret})
	orig, _ := s.store.SaveExecResult("m-fb", "hostname", 0, "", "", 1)

	d := &fakeDialer{dial: func(ctx context.Context, target server.Target) (server.SSHConn, error) {
		return &fakeSSHConn{exec: func(context.Context, string) (server.SSHExec, error) {
			return server.SSHExec{ExitCode: 0, Stdout: "node-fallback.local", Duration: 12 * time.Millisecond}, nil
		}}, nil
	}}
	s.dialer = d

	st, body, _ := doReq(t, "POST", fmt.Sprintf("%s/api/v1/exec/%d/retry", base, orig.ID), nil)
	if st != 200 {
		t.Fatalf("重跑 = %d %s", st, body)
	}
	if d.lastTarget.Host != "node-fallback.local" || d.lastTarget.Port != 22 || d.lastTarget.Username != "root" || d.lastTarget.Credentials.Password != secret {
		t.Fatalf("主机回退/凭据传递 = %+v", d.lastTarget)
	}
	if strings.Contains(string(body), secret) {
		t.Fatalf("重跑响应泄漏凭据：%s", body)
	}
	st, logsBody, _ := doReq(t, "GET", base+"/api/v1/logs", nil)
	if st != 200 || strings.Contains(string(logsBody), secret) {
		t.Fatalf("日志泄漏凭据或查询失败：%d %s", st, logsBody)
	}
}
