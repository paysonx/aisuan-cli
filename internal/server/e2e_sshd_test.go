package server

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// TestE2ELocalSSHD 是可选的端到端闭环测试：真实 HTTP API + 真实 SQLite + 真实 SSH/SFTP
// 连接本机 sshd（22 端口），覆盖 beacon → nodes → credentials → exec → files → reports。
//
// 由于该测试需要在系统上创建并删除一个临时用户，默认被显式开关 AISUAN_E2E_SSH=1 门控；
// 若本机没有 sshd、22 端口不可达、非 root、缺少 useradd 或 sshd 禁止公钥登录，则跳过。
// 运行方式：AISUAN_E2E_SSH=1 go test ./internal/server -run TestE2ELocalSSHD -v
func TestE2ELocalSSHD(t *testing.T) {
	if os.Getenv("AISUAN_E2E_SSH") != "1" {
		t.Skip("端到端测试默认跳过（需设置 AISUAN_E2E_SSH=1；会创建临时系统用户）")
	}
	if os.Geteuid() != 0 {
		t.Skip("需要 root 权限创建临时系统用户")
	}
	if _, err := os.Stat("/usr/sbin/sshd"); err != nil {
		t.Skipf("本机无 sshd: %v", err)
	}
	conn, err := net.DialTimeout("tcp", "127.0.0.1:22", 2*time.Second)
	if err != nil {
		t.Skipf("本机 22 端口不可达: %v", err)
	}
	_ = conn.Close()
	for _, bin := range []string{"useradd", "userdel"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("缺少 %s 命令: %v", bin, err)
		}
	}

	suffix := randomHex(4)
	username := "aisuan-e2e-" + suffix
	home := filepath.Join(os.TempDir(), username)

	if out, err := exec.Command("useradd", "-M", "-d", home, "-s", "/bin/sh", username).CombinedOutput(); err != nil {
		t.Skipf("创建临时用户失败（环境不满足）: %v: %s", err, out)
	}
	t.Cleanup(func() {
		if out, err := exec.Command("userdel", "-f", username).CombinedOutput(); err != nil {
			t.Logf("清理临时用户 %s 失败: %v: %s", username, err, out)
		}
	})
	// 临时用户的 home 与授权公钥（仅用于本机回环测试）。
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatalf("创建临时用户家目录失败: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	privDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	privPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER})
	authorized := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub))) + " " + username + "\n"
	authKeysPath := filepath.Join(home, ".ssh", "authorized_keys")
	if err := os.WriteFile(authKeysPath, []byte(authorized), 0o600); err != nil {
		t.Fatal(err)
	}
	u, err := user.Lookup(username)
	if err != nil {
		t.Fatal(err)
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	for _, p := range []struct {
		path string
		mode os.FileMode
	}{{home, 0o755}, {filepath.Join(home, ".ssh"), 0o700}, {authKeysPath, 0o600}} {
		if err := os.Chmod(p.path, p.mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chown(p.path, uid, gid); err != nil {
			t.Fatal(err)
		}
	}

	// 预检：用真实 RealDialer 拨号，确认本机 sshd 允许该临时用户公钥登录。
	real := RealDialer{DialTimeout: 5 * time.Second}
	tctx, tcancel := context.WithTimeout(context.Background(), 10*time.Second)
	pre, err := real.Dial(tctx, Target{
		Host: "127.0.0.1", Port: 22, Username: username,
		Credentials: Credentials{AuthType: "key", PrivateKey: string(privPEM)},
	})
	tcancel()
	if err != nil {
		t.Skipf("本机 sshd 不可用于端到端测试（可能禁止公钥登录或 sshd 拒绝该用户）: %v", err)
	}
	_ = pre.Close()

	// 启动真实服务端（真实 RealDialer + 真实 SQLite）。
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	clock := &fakeClock{t: time.Now()}
	store.now = clock.Now
	srv := httptest.NewServer(New(store, real, WithClock(clock.Now)).Handler())
	t.Cleanup(srv.Close)

	client := srv.Client()
	do := func(method, path, body, ctype string) (int, []byte) {
		t.Helper()
		req, err := http.NewRequest(method, srv.URL+path, bytes.NewReader([]byte(body)))
		if err != nil {
			t.Fatal(err)
		}
		if ctype != "" {
			req.Header.Set("Content-Type", ctype)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, raw
	}
	// 1. beacon 上报
	beacon := fmt.Sprintf(`{"machine_id":"e2e-%s","hostname":"localhost","ips":["127.0.0.1"],"os":"linux","sentinel_at":"%s"}`,
		suffix, time.Now().UTC().Format(time.RFC3339))
	if code, raw := do(http.MethodPost, "/api/v1/beacon", beacon, "application/json"); code != http.StatusOK {
		t.Fatalf("beacon 失败: %d %s", code, raw)
	}
	// 2. 节点列表
	code, raw := do(http.MethodGet, "/api/v1/nodes", "", "")
	if code != http.StatusOK || !strings.Contains(string(raw), "e2e-"+suffix) {
		t.Fatalf("nodes 列表不符: %d %s", code, raw)
	}
	// 3. 凭据登记（密钥）
	credBody := fmt.Sprintf(`{"username":%q,"auth_type":"key","private_key":%q}`, username, string(privPEM))
	if code, raw := do(http.MethodPost, "/api/v1/nodes/e2e-"+suffix+"/credentials", credBody, "application/json"); code != http.StatusOK {
		t.Fatalf("凭据登记失败: %d %s", code, raw)
	}
	// 4. SSH 下发执行
	code, raw = do(http.MethodPost, "/api/v1/nodes/e2e-"+suffix+"/exec", `{"cmd":"echo e2e-ok","timeout_s":15}`, "application/json")
	if code != http.StatusOK {
		t.Fatalf("exec 失败: %d %s", code, raw)
	}
	var execRes ExecResult
	if err := json.Unmarshal(raw, &execRes); err != nil {
		t.Fatal(err)
	}
	if execRes.ExitCode != 0 || !strings.Contains(execRes.Stdout, "e2e-ok") {
		t.Fatalf("exec 结果不符: %+v", execRes)
	}
	// 5. SFTP 上传 / 列表 / 下载
	upBody, upCT := multipartBody(t, map[string]string{"path": "e2e-dir/hello.txt"}, "file", "hello.txt", []byte("e2e file content"))
	if code, raw := do(http.MethodPost, "/api/v1/nodes/e2e-"+suffix+"/files/upload", string(upBody), upCT); code != http.StatusOK {
		t.Fatalf("文件上传失败: %d %s", code, raw)
	}
	code, raw = do(http.MethodGet, "/api/v1/nodes/e2e-"+suffix+"/files?path=e2e-dir", "", "")
	if code != http.StatusOK || !strings.Contains(string(raw), "hello.txt") {
		t.Fatalf("文件列表不符: %d %s", code, raw)
	}
	code, raw = do(http.MethodGet, "/api/v1/nodes/e2e-"+suffix+"/files/download?path=e2e-dir/hello.txt", "", "")
	if code != http.StatusOK || string(raw) != "e2e file content" {
		t.Fatalf("文件下载不符: %d %q", code, raw)
	}
	// 6. 报告归档上传 / 列表 / 详情 / 下载
	gz := makeTarGz(t, map[string]string{
		"evidence-package.json": `{"schema":"aisuan.evidence.v1","machine_id":"e2e-` + suffix + `"}`,
		"report.txt":            "e2e report\n",
	})
	repBody, repCT := multipartBody(t, map[string]string{"machine_id": "e2e-" + suffix}, "file", "e2e.tar.gz", gz)
	code, raw = do(http.MethodPost, "/api/v1/reports", string(repBody), repCT)
	if code != http.StatusOK {
		t.Fatalf("报告上传失败: %d %s", code, raw)
	}
	var rep Report
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatal(err)
	}
	code, raw = do(http.MethodGet, fmt.Sprintf("/api/v1/reports/%d", rep.ID), "", "")
	if code != http.StatusOK || !strings.Contains(string(raw), `"has_evidence_package":true`) {
		t.Fatalf("报告详情不符: %d %s", code, raw)
	}
	code, raw = do(http.MethodGet, fmt.Sprintf("/api/v1/reports/%d/download", rep.ID), "", "")
	if code != http.StatusOK || !bytes.Equal(raw, gz) {
		t.Fatalf("报告下载内容不一致: %d %d bytes", code, len(raw))
	}
	// 7. 执行历史可查
	code, raw = do(http.MethodGet, "/api/v1/nodes/e2e-"+suffix+"/exec", "", "")
	if code != http.StatusOK || !strings.Contains(string(raw), "echo e2e-ok") {
		t.Fatalf("执行历史不符: %d %s", code, raw)
	}
}
