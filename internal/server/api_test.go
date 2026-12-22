package server

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"aisuan/internal/contract"
)

// ---------------- 可注入假实现 ----------------

type fakeDialer struct {
	mu     sync.Mutex
	calls  int
	target Target
	conn   SSHConn
	err    error
	fn     func(ctx context.Context, target Target) (SSHConn, error)
}

func (d *fakeDialer) Dial(ctx context.Context, target Target) (SSHConn, error) {
	d.mu.Lock()
	d.calls++
	d.target = target
	fn, conn, err := d.fn, d.conn, d.err
	d.mu.Unlock()
	if fn != nil {
		return fn(ctx, target)
	}
	if err != nil {
		return nil, err
	}
	return conn, nil
}

type shellCall struct {
	term string
	rows int
	cols int
}

type fakeConn struct {
	mu         sync.Mutex
	shellCalls []shellCall
	execCalls  []string
	execFn     func(ctx context.Context, cmd string) (SSHExec, error)
	sftp       SFTPClient
	sftpErr    error
	shellHook  func(*fakeShell)
	lastShell  *fakeShell
	closed     bool
}

func (c *fakeConn) Shell(term string, rows, cols int) (ShellSession, error) {
	c.mu.Lock()
	c.shellCalls = append(c.shellCalls, shellCall{term: term, rows: rows, cols: cols})
	hook := c.shellHook
	c.mu.Unlock()
	sh := newFakeShell()
	sh.onWrite = func(data []byte) {
		if hook != nil {
			hook(sh)
		}
	}
	c.mu.Lock()
	c.lastShell = sh
	c.mu.Unlock()
	return sh, nil
}

func (c *fakeConn) Exec(ctx context.Context, cmd string) (SSHExec, error) {
	c.mu.Lock()
	c.execCalls = append(c.execCalls, cmd)
	fn := c.execFn
	c.mu.Unlock()
	if fn != nil {
		return fn(ctx, cmd)
	}
	return SSHExec{ExitCode: 0, Stdout: "ok\n"}, nil
}

func (c *fakeConn) SFTP() (SFTPClient, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sftpErr != nil {
		return nil, c.sftpErr
	}
	if c.sftp == nil {
		return nil, errors.New("测试未配置 SFTP")
	}
	return c.sftp, nil
}

func (c *fakeConn) Close() error {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	return nil
}

func (c *fakeConn) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

// fakeShell 是内存 PTY 会话：Write 记录输入；Push 注入远端输出。
type fakeShell struct {
	mu        sync.Mutex
	writes    bytes.Buffer
	resizes   [][2]int
	out       chan []byte
	leftover  []byte
	closedCh  chan struct{}
	closeOnce sync.Once
	onWrite   func([]byte)
	closed    bool
}

func newFakeShell() *fakeShell {
	return &fakeShell{out: make(chan []byte, 128), closedCh: make(chan struct{})}
}

func (s *fakeShell) Read(p []byte) (int, error) {
	for {
		if len(s.leftover) > 0 {
			n := copy(p, s.leftover)
			s.leftover = s.leftover[n:]
			return n, nil
		}
		select {
		case b := <-s.out:
			s.leftover = b
		case <-s.closedCh:
			return 0, io.EOF
		}
	}
}

func (s *fakeShell) Write(p []byte) (int, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return 0, io.ErrClosedPipe
	}
	s.writes.Write(p)
	hook := s.onWrite
	s.mu.Unlock()
	if hook != nil {
		hook(p)
	}
	return len(p), nil
}

func (s *fakeShell) Resize(rows, cols int) error {
	s.mu.Lock()
	s.resizes = append(s.resizes, [2]int{rows, cols})
	s.mu.Unlock()
	return nil
}

func (s *fakeShell) Close() error {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		s.mu.Unlock()
		close(s.closedCh)
	})
	return nil
}

// Push 注入一段远端输出（缓冲满时丢弃，仅测试用）。
func (s *fakeShell) Push(b []byte) {
	select {
	case s.out <- append([]byte(nil), b...):
	default:
	}
}

func (s *fakeShell) written() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writes.String()
}

func (s *fakeShell) getResizes() [][2]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([][2]int, len(s.resizes))
	copy(out, s.resizes)
	return out
}

// fakeFileInfo 实现 os.FileInfo。
type fakeFileInfo struct {
	name  string
	size  int64
	isDir bool
	mode  os.FileMode
}

func (f fakeFileInfo) Name() string       { return f.name }
func (f fakeFileInfo) Size() int64        { return f.size }
func (f fakeFileInfo) Mode() os.FileMode  { return f.mode }
func (f fakeFileInfo) ModTime() time.Time { return time.Unix(0, 0) }
func (f fakeFileInfo) IsDir() bool        { return f.isDir }
func (f fakeFileInfo) Sys() any           { return nil }

// fakeSFTP 是内存 SFTP 客户端。
type fakeSFTP struct {
	mu     sync.Mutex
	home   string
	files  map[string][]byte
	dirs   map[string]bool
	closed bool
}

func newFakeSFTP() *fakeSFTP {
	return &fakeSFTP{home: "/home/tester", files: map[string][]byte{}, dirs: map[string]bool{"/home/tester": true}}
}

func (f *fakeSFTP) Getwd() (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.home, nil
}

func notExist(path string) error {
	return &os.PathError{Op: "stat", Path: path, Err: fs.ErrNotExist}
}

func (f *fakeSFTP) ReadDir(dir string) ([]os.FileInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.dirs[dir] {
		return nil, notExist(dir)
	}
	prefix := strings.TrimSuffix(dir, "/") + "/"
	seen := map[string]os.FileInfo{}
	for p, data := range f.files {
		if !strings.HasPrefix(p, prefix) {
			continue
		}
		rest := strings.TrimPrefix(p, prefix)
		if strings.Contains(rest, "/") {
			continue
		}
		seen[rest] = fakeFileInfo{name: rest, size: int64(len(data)), mode: 0o644}
	}
	for d := range f.dirs {
		if d == dir || !strings.HasPrefix(d, prefix) {
			continue
		}
		rest := strings.TrimPrefix(d, prefix)
		if strings.Contains(rest, "/") {
			continue
		}
		seen[rest] = fakeFileInfo{name: rest, isDir: true, mode: os.ModeDir | 0o755}
	}
	out := make([]os.FileInfo, 0, len(seen))
	for _, fi := range seen {
		out = append(out, fi)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out, nil
}

func (f *fakeSFTP) Stat(p string) (os.FileInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if data, ok := f.files[p]; ok {
		return fakeFileInfo{name: baseName(p), size: int64(len(data)), mode: 0o644}, nil
	}
	if f.dirs[p] {
		return fakeFileInfo{name: baseName(p), isDir: true, mode: os.ModeDir | 0o755}, nil
	}
	return nil, notExist(p)
}

func baseName(p string) string {
	p = strings.TrimSuffix(p, "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

func (f *fakeSFTP) MkdirAll(p string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for p != "/" && p != "." && p != "" {
		f.dirs[p] = true
		p = parentOf(p)
	}
	return nil
}

func parentOf(p string) string {
	i := strings.LastIndex(p, "/")
	if i <= 0 {
		return "/"
	}
	return p[:i]
}

func (f *fakeSFTP) Upload(p string, r io.Reader) (int64, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return 0, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.dirs[parentOf(p)] {
		return 0, notExist(parentOf(p))
	}
	f.files[p] = data
	return int64(len(data)), nil
}

func (f *fakeSFTP) Download(p string, w io.Writer) (int64, error) {
	f.mu.Lock()
	data, ok := f.files[p]
	f.mu.Unlock()
	if !ok {
		return 0, notExist(p)
	}
	n, err := w.Write(data)
	return int64(n), err
}

func (f *fakeSFTP) Close() error {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
	return nil
}

// beaconReport 构造一条心跳上报。
func beaconReport(machineID, ip string, at time.Time) contract.NodeReport {
	return contract.NodeReport{
		MachineID: machineID, Hostname: "host-" + machineID, IPs: []string{ip},
		OS: "Linux", SentinelAt: at.UTC().Format(time.RFC3339),
	}
}

// ---------------- 测试辅助 ----------------

type tp struct {
	t     *testing.T
	srv   *httptest.Server
	s     *Server
	store *Store
	clock *fakeClock
	dial  *fakeDialer
	conn  *fakeConn
	sftp  *fakeSFTP
}

func newTestServer(t *testing.T, dialer Dialer) *tp {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	clock := &fakeClock{t: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)}
	store.now = clock.Now
	s := New(store, dialer, WithClock(clock.Now), WithOnlineWindow(90*time.Second))
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(func() {
		srv.Close()
		_ = store.Close()
	})
	return &tp{t: t, srv: srv, s: s, store: store, clock: clock}
}

func newFakeTP(t *testing.T) *tp {
	t.Helper()
	conn := &fakeConn{}
	sftp := newFakeSFTP()
	conn.sftp = sftp
	dial := &fakeDialer{conn: conn}
	p := newTestServer(t, dial)
	p.dial = dial
	p.conn = conn
	p.sftp = sftp
	return p
}

func (p *tp) do(method, path string, body []byte, contentType string) *http.Response {
	p.t.Helper()
	req, err := http.NewRequest(method, p.srv.URL+path, bytes.NewReader(body))
	if err != nil {
		p.t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		p.t.Fatalf("%s %s: %v", method, path, err)
	}
	return resp
}

func (p *tp) doJSON(method, path, body string) (*http.Response, map[string]any) {
	p.t.Helper()
	resp := p.do(method, path, []byte(body), "application/json")
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp, out
}

func (p *tp) errorMsg(resp *http.Response) string {
	p.t.Helper()
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]string
	_ = json.Unmarshal(raw, &out)
	return out["error"]
}

func (p *tp) addNodeAndCreds(id, ip string) {
	p.t.Helper()
	if err := p.store.UpsertNode(beaconReport(id, ip, p.clock.Now())); err != nil {
		p.t.Fatal(err)
	}
	if err := p.store.SaveCredentials(Credentials{MachineID: id, Username: "tester", AuthType: "password", Password: "secret"}); err != nil {
		p.t.Fatal(err)
	}
}

func multipartBody(t *testing.T, fields map[string]string, fileField, fileName string, fileData []byte) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if fileField != "" {
		fw, err := mw.CreateFormFile(fileField, fileName)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(fileData); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), mw.FormDataContentType()
}

func (p *tp) uploadMultipart(path string, fields map[string]string, fileField, fileName string, fileData []byte) *http.Response {
	p.t.Helper()
	body, ct := multipartBody(p.t, fields, fileField, fileName, fileData)
	return p.do(http.MethodPost, path, body, ct)
}

func makeTarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		data := []byte(files[n])
		if err := tw.WriteHeader(&tar.Header{Name: n, Mode: 0o644, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func evidenceGz(t *testing.T) []byte {
	return makeTarGz(t, map[string]string{
		"evidence-package.json": `{"schema":"aisuan.evidence.v1","machine_id":"m1","checks":[{"id":"c1","status":"pass"}]}`,
		"report.txt":            "hello report\n",
		"nested/data.json":      `{"a":1}`,
	})
}

// ---------------- API 测试 ----------------

func TestAPIBeaconNodesAndCredentials(t *testing.T) {
	p := newFakeTP(t)
	// 心跳：缺 machine_id → 400
	resp, out := p.doJSON(http.MethodPost, "/api/v1/beacon", `{"hostname":"x"}`)
	if resp.StatusCode != http.StatusBadRequest || out["error"] == "" {
		t.Fatalf("缺 machine_id 应 400，得到 %d %v", resp.StatusCode, out)
	}
	// 合法心跳
	body := fmt.Sprintf(`{"machine_id":"m1","hostname":"h1","ips":["10.0.0.5"],"os":"linux","sentinel_at":"%s"}`, p.clock.Now().Format(time.RFC3339))
	resp, out = p.doJSON(http.MethodPost, "/api/v1/beacon", body)
	if resp.StatusCode != http.StatusOK || out["ok"] != true {
		t.Fatalf("beacon 失败: %d %v", resp.StatusCode, out)
	}
	// 重复心跳幂等
	resp, _ = p.doJSON(http.MethodPost, "/api/v1/beacon", body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("重复 beacon 应 200，得到 %d", resp.StatusCode)
	}
	// 节点列表：在线
	resp, out = p.doJSON(http.MethodGet, "/api/v1/nodes", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("nodes 失败: %d", resp.StatusCode)
	}
	nodes, _ := out["nodes"].([]any)
	if len(nodes) != 1 {
		t.Fatalf("期望 1 个节点，得到 %v", out)
	}
	n0 := nodes[0].(map[string]any)
	if n0["machine_id"] != "m1" || n0["online"] != true || n0["has_credentials"] != false {
		t.Fatalf("节点视图不符合预期: %v", n0)
	}
	// 超过 90 秒 → 离线
	p.clock.Advance(91 * time.Second)
	_, out = p.doJSON(http.MethodGet, "/api/v1/nodes", "")
	if out["nodes"].([]any)[0].(map[string]any)["online"] != false {
		t.Fatalf("心跳超时后应离线")
	}
	// 详情：404
	resp, _ = p.doJSON(http.MethodGet, "/api/v1/nodes/nope", "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("不存在节点应 404，得到 %d", resp.StatusCode)
	}
	// 登记凭据：缺字段
	for _, bad := range []string{`{}`, `{"username":"u","auth_type":"password"}`, `{"username":"u","auth_type":"key"}`, `{"username":"u","auth_type":"bogus","password":"x"}`} {
		resp, _ = p.doJSON(http.MethodPost, "/api/v1/nodes/m1/credentials", bad)
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("非法凭据 %s 应 400，得到 %d", bad, resp.StatusCode)
		}
	}
	// 登记密码凭据
	resp, out = p.doJSON(http.MethodPost, "/api/v1/nodes/m1/credentials", `{"username":"root","auth_type":"password","password":"pw"}`)
	if resp.StatusCode != http.StatusOK || out["ok"] != true {
		t.Fatalf("保存凭据失败: %d %v", resp.StatusCode, out)
	}
	// 详情应显示凭据已登记且不泄露密码
	resp = p.do(http.MethodGet, "/api/v1/nodes/m1", nil, "")
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("节点详情失败: %d", resp.StatusCode)
	}
	if !strings.Contains(string(raw), `"has_credentials":true`) || !strings.Contains(string(raw), `"credential_username":"root"`) {
		t.Fatalf("详情未反映凭据状态: %s", raw)
	}
	if strings.Contains(string(raw), `"pw"`) {
		t.Fatalf("详情不应返回凭据密码: %s", raw)
	}
	// 切换为密钥认证会清空旧密码
	resp, out = p.doJSON(http.MethodPost, "/api/v1/nodes/m1/credentials", `{"username":"root","auth_type":"key","password":"leak","private_key":"KEYDATA"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("保存密钥凭据失败: %d %v", resp.StatusCode, out)
	}
	cred, err := p.store.GetCredentials("m1")
	if err != nil {
		t.Fatal(err)
	}
	if cred.AuthType != "key" || cred.Password != "" || cred.PrivateKey != "KEYDATA" {
		t.Fatalf("密钥凭据保存不正确: %+v", cred)
	}
	// 未知节点登记 → 404
	resp, _ = p.doJSON(http.MethodPost, "/api/v1/nodes/nope/credentials", `{"username":"u","auth_type":"password","password":"p"}`)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("未知节点登记凭据应 404，得到 %d", resp.StatusCode)
	}
	// 健康检查
	resp, out = p.doJSON(http.MethodGet, "/api/v1/health", "")
	if resp.StatusCode != http.StatusOK || out["ok"] != true {
		t.Fatalf("health 失败: %d %v", resp.StatusCode, out)
	}
}

func TestAPIExec(t *testing.T) {
	p := newFakeTP(t)
	p.addNodeAndCreds("m1", "10.0.0.5")

	// 未登记凭据的节点 → 400 提示
	_ = p.store.UpsertNode(beaconReport("m2", "10.0.0.6", p.clock.Now()))
	resp, out := p.doJSON(http.MethodPost, "/api/v1/nodes/m2/exec", `{"cmd":"id"}`)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(out["error"].(string), "登记") {
		t.Fatalf("无凭据 exec 应 400 并提示登记: %d %v", resp.StatusCode, out)
	}
	// 缺失命令 → 400
	resp, _ = p.doJSON(http.MethodPost, "/api/v1/nodes/m1/exec", `{"cmd":"  "}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("空 cmd 应 400，得到 %d", resp.StatusCode)
	}
	// 非法 JSON → 400
	resp, _ = p.doJSON(http.MethodPost, "/api/v1/nodes/m1/exec", `{bad`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("非法 JSON 应 400，得到 %d", resp.StatusCode)
	}
	// 正常执行并入库
	p.conn.execFn = func(ctx context.Context, cmd string) (SSHExec, error) {
		return SSHExec{ExitCode: 0, Stdout: "collected\n", Stderr: "", Duration: 1200 * time.Millisecond}, nil
	}
	resp, out = p.doJSON(http.MethodPost, "/api/v1/nodes/m1/exec", `{"cmd":"aisuan collect --json","timeout_s":30}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("exec 失败: %d %v", resp.StatusCode, out)
	}
	if out["cmd"] != "aisuan collect --json" || out["exit_code"].(float64) != 0 || out["stdout"] != "collected\n" {
		t.Fatalf("exec 响应不符合预期: %v", out)
	}
	// 非零退出码照常入库
	p.conn.execFn = func(ctx context.Context, cmd string) (SSHExec, error) {
		return SSHExec{ExitCode: 2, Stdout: "out", Stderr: "err", Duration: 10 * time.Millisecond}, nil
	}
	resp, out = p.doJSON(http.MethodPost, "/api/v1/nodes/m1/exec", `{"cmd":"false"}`)
	if resp.StatusCode != http.StatusOK || out["exit_code"].(float64) != 2 || out["stderr"] != "err" {
		t.Fatalf("非零退出码应 200 并保留结果: %d %v", resp.StatusCode, out)
	}
	// 历史
	resp, out = p.doJSON(http.MethodGet, "/api/v1/nodes/m1/exec", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("exec 历史失败: %d", resp.StatusCode)
	}
	results := out["results"].([]any)
	if len(results) != 2 || results[0].(map[string]any)["cmd"] != "false" {
		t.Fatalf("exec 历史应为 2 条且最新在前: %v", out)
	}
	// 执行超时 → 504 且不入库
	p.conn.execFn = func(ctx context.Context, cmd string) (SSHExec, error) {
		return SSHExec{}, ErrExecTimeout
	}
	resp, _ = p.doJSON(http.MethodPost, "/api/v1/nodes/m1/exec", `{"cmd":"sleep 100","timeout_s":1}`)
	if resp.StatusCode != http.StatusGatewayTimeout {
		t.Fatalf("执行超时应 504，得到 %d", resp.StatusCode)
	}
	// 拨号失败 → 502
	p.dial.err = errors.New("connection refused")
	resp, _ = p.doJSON(http.MethodPost, "/api/v1/nodes/m1/exec", `{"cmd":"id"}`)
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("拨号失败应 502，得到 %d", resp.StatusCode)
	}
	// 历史仍为 2 条
	resp, out = p.doJSON(http.MethodGet, "/api/v1/nodes/m1/exec", "")
	if len(out["results"].([]any)) != 2 {
		t.Fatalf("超时/失败不应入库: %v", out)
	}
	// 未知节点
	resp, _ = p.doJSON(http.MethodGet, "/api/v1/nodes/nope/exec", "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("未知节点 exec 历史应 404，得到 %d", resp.StatusCode)
	}
}

func TestAPIFiles(t *testing.T) {
	p := newFakeTP(t)
	p.addNodeAndCreds("m1", "10.0.0.5")

	// 上传（显式 path，嵌套目录自动创建）
	resp := p.uploadMultipart("/api/v1/nodes/m1/files/upload", map[string]string{"path": "docs/a.txt"}, "file", "a.txt", []byte("hello file"))
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"size":10`) {
		t.Fatalf("上传失败: %d %s", resp.StatusCode, raw)
	}
	if string(p.sftp.files["/home/tester/docs/a.txt"]) != "hello file" {
		t.Fatalf("远端文件内容不符: %q", p.sftp.files["/home/tester/docs/a.txt"])
	}
	// 上传（缺省 path 使用文件名，根目录）
	resp = p.uploadMultipart("/api/v1/nodes/m1/files/upload", map[string]string{}, "file", "root.txt", []byte("r"))
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("缺省 path 上传失败: %d", resp.StatusCode)
	}
	if _, ok := p.sftp.files["/home/tester/root.txt"]; !ok {
		t.Fatalf("缺省 path 应落在 home 下: %v", p.sftp.files)
	}
	// 路径越界与绝对路径拒绝
	for _, bad := range []string{"../evil", "/etc/passwd", "a/../../evil"} {
		body, ct := multipartBody(t, map[string]string{"path": bad}, "file", "x", []byte("x"))
		resp = p.do(http.MethodPost, "/api/v1/nodes/m1/files/upload", body, ct)
		msg := p.errorMsg(resp)
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("越界上传 %q 应 400，得到 %d %s", bad, resp.StatusCode, msg)
		}
	}
	// 缺文件字段 → 400
	resp = p.uploadMultipart("/api/v1/nodes/m1/files/upload", map[string]string{"path": "a.txt"}, "", "", nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("缺 file 字段应 400，得到 %d", resp.StatusCode)
	}
	// 列表
	resp, out := p.doJSON(http.MethodGet, "/api/v1/nodes/m1/files?path=docs", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("列目录失败: %d %v", resp.StatusCode, out)
	}
	entries := out["entries"].([]any)
	if len(entries) != 1 || entries[0].(map[string]any)["name"] != "a.txt" || entries[0].(map[string]any)["is_dir"] != false {
		t.Fatalf("目录列表不符: %v", out)
	}
	// 根目录：docs 是目录且排在前
	resp, out = p.doJSON(http.MethodGet, "/api/v1/nodes/m1/files", "")
	entries = out["entries"].([]any)
	if len(entries) != 2 || entries[0].(map[string]any)["name"] != "docs" || entries[0].(map[string]any)["is_dir"] != true {
		t.Fatalf("根目录列表不符: %v", out)
	}
	// 列表越界 → 400
	resp, _ = p.doJSON(http.MethodGet, "/api/v1/nodes/m1/files?path=../", "")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("越界列表应 400，得到 %d", resp.StatusCode)
	}
	// 列表不存在目录 → 404
	resp, _ = p.doJSON(http.MethodGet, "/api/v1/nodes/m1/files?path=nope", "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("不存在目录应 404，得到 %d", resp.StatusCode)
	}
	// 下载
	resp = p.do(http.MethodGet, "/api/v1/nodes/m1/files/download?path=docs/a.txt", nil, "")
	data, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(data) != "hello file" {
		t.Fatalf("下载失败: %d %q", resp.StatusCode, data)
	}
	if cd := resp.Header.Get("Content-Disposition"); !strings.Contains(cd, `filename=a.txt`) {
		t.Fatalf("Content-Disposition 不符: %q", cd)
	}
	// 下载目录或缺失 → 400/404
	resp, _ = p.doJSON(http.MethodGet, "/api/v1/nodes/m1/files/download?path=docs", "")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("下载目录应 400，得到 %d", resp.StatusCode)
	}
	resp, _ = p.doJSON(http.MethodGet, "/api/v1/nodes/m1/files/download?path=missing.txt", "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("下载缺失文件应 404，得到 %d", resp.StatusCode)
	}
	// 缺 path → 400
	resp, _ = p.doJSON(http.MethodGet, "/api/v1/nodes/m1/files/download", "")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("缺 path 应 400，得到 %d", resp.StatusCode)
	}
	// 无凭据节点 → 400
	_ = p.store.UpsertNode(beaconReport("m2", "10.0.0.6", p.clock.Now()))
	resp, out = p.doJSON(http.MethodGet, "/api/v1/nodes/m2/files", "")
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(out["error"].(string), "登记") {
		t.Fatalf("无凭据文件列表应 400: %d %v", resp.StatusCode, out)
	}
	// SFTP 关闭确认
	if !p.sftp.closed {
		t.Fatalf("SFTP 会话应在请求结束后关闭")
	}
}

func TestAPIReports(t *testing.T) {
	p := newFakeTP(t)
	if err := p.store.UpsertNode(beaconReport("m1", "10.0.0.5", p.clock.Now())); err != nil {
		t.Fatal(err)
	}
	gz := evidenceGz(t)

	// 缺失 machine_id → 400
	resp := p.uploadMultipart("/api/v1/reports", map[string]string{}, "file", "ev.tar.gz", gz)
	msg := p.errorMsg(resp)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(msg, "machine_id") {
		t.Fatalf("缺 machine_id 应 400: %d %s", resp.StatusCode, msg)
	}
	// 缺失 file → 400
	body, ct := multipartBody(t, map[string]string{"machine_id": "m1"}, "", "", nil)
	resp = p.do(http.MethodPost, "/api/v1/reports", body, ct)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("缺 file 应 400，得到 %d", resp.StatusCode)
	}
	// 非 gzip → 400
	resp = p.uploadMultipart("/api/v1/reports", map[string]string{"machine_id": "m1"}, "file", "bad.tar.gz", []byte("not gzip"))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("非法 gzip 应 400，得到 %d", resp.StatusCode)
	}
	// tar 路径越界 → 400
	evilGz := makeTarGz(t, map[string]string{"../evil.txt": "x"})
	resp = p.uploadMultipart("/api/v1/reports", map[string]string{"machine_id": "m1"}, "file", "evil.tar.gz", evilGz)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("越界 tar 应 400，得到 %d", resp.StatusCode)
	}
	// evidence-package.json 非法 JSON → 400
	badManifest := makeTarGz(t, map[string]string{"evidence-package.json": "{not json"})
	resp = p.uploadMultipart("/api/v1/reports", map[string]string{"machine_id": "m1"}, "file", "bad.tar.gz", badManifest)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("非法 evidence-package.json 应 400，得到 %d", resp.StatusCode)
	}
	// 合法上传
	resp = p.uploadMultipart("/api/v1/reports", map[string]string{"machine_id": "m1"}, "file", "证据 包.tar.gz", gz)
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("报告上传失败: %d %s", resp.StatusCode, raw)
	}
	var rep Report
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatal(err)
	}
	if rep.ID <= 0 || rep.MachineID != "m1" || rep.Filename != "证据 包.tar.gz" || rep.Size != int64(len(gz)) {
		t.Fatalf("报告元数据不符: %+v", rep)
	}
	var man reportManifest
	if err := json.Unmarshal(rep.Manifest, &man); err != nil {
		t.Fatalf("manifest 非法: %v", err)
	}
	if man.FileCount != 3 || !man.HasEvidencePackage || len(man.Entries) != 3 {
		t.Fatalf("manifest 摘要不符: %+v", man)
	}
	// 列表
	resp, out := p.doJSON(http.MethodGet, "/api/v1/reports", "")
	if resp.StatusCode != http.StatusOK || len(out["reports"].([]any)) != 1 {
		t.Fatalf("报告列表不符: %d %v", resp.StatusCode, out)
	}
	// 详情
	resp, out = p.doJSON(http.MethodGet, fmt.Sprintf("/api/v1/reports/%d", rep.ID), "")
	if resp.StatusCode != http.StatusOK || out["machine_id"] != "m1" {
		t.Fatalf("报告详情不符: %d %v", resp.StatusCode, out)
	}
	if _, ok := out["manifest"].(map[string]any); !ok {
		t.Fatalf("详情应包含 manifest 对象: %v", out)
	}
	if _, leaked := out["stored_path"]; leaked {
		t.Fatalf("详情不应泄露服务端存储路径: %v", out)
	}
	// 下载
	resp = p.do(http.MethodGet, fmt.Sprintf("/api/v1/reports/%d/download", rep.ID), nil, "")
	down, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !bytes.Equal(down, gz) {
		t.Fatalf("报告下载内容不一致: %d %d bytes", resp.StatusCode, len(down))
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/gzip" {
		t.Fatalf("下载 Content-Type 不符: %q", ct)
	}
	// 非法 ID / 不存在 ID
	resp, _ = p.doJSON(http.MethodGet, "/api/v1/reports/abc", "")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("非法报告 ID 应 400，得到 %d", resp.StatusCode)
	}
	resp, _ = p.doJSON(http.MethodGet, "/api/v1/reports/99999", "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("不存在报告应 404，得到 %d", resp.StatusCode)
	}
	resp, _ = p.doJSON(http.MethodGet, "/api/v1/reports/99999/download", "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("不存在报告下载应 404，得到 %d", resp.StatusCode)
	}
	// 无 evidence-package.json 的归档也允许
	plain := makeTarGz(t, map[string]string{"report.txt": "plain"})
	resp = p.uploadMultipart("/api/v1/reports", map[string]string{"machine_id": "m2"}, "file", "plain.tar.gz", plain)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("无 manifest 的归档应允许: %d", resp.StatusCode)
	}
	// 节点详情含最近报告摘要
	resp, out = p.doJSON(http.MethodGet, "/api/v1/nodes/m1", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("节点详情失败: %d", resp.StatusCode)
	}
	recent, _ := out["recent_reports"].([]any)
	if len(recent) != 1 {
		t.Fatalf("节点详情应包含 1 条最近报告: %v", out)
	}
}

func TestAPIFilesSFTPOpenFailure(t *testing.T) {
	p := newFakeTP(t)
	p.addNodeAndCreds("m1", "10.0.0.5")
	p.conn.sftpErr = errors.New("sftp subsystem disabled")
	resp, out := p.doJSON(http.MethodGet, "/api/v1/nodes/m1/files", "")
	if resp.StatusCode != http.StatusBadGateway || !strings.Contains(out["error"].(string), "SFTP") {
		t.Fatalf("SFTP 不可用应 502: %d %v", resp.StatusCode, out)
	}
	if !p.conn.isClosed() {
		t.Fatalf("SFTP 打开失败后应关闭 SSH 连接")
	}
}

func TestAPIRoutesMethodNotAllowed(t *testing.T) {
	p := newFakeTP(t)
	resp := p.do(http.MethodDelete, "/api/v1/nodes", nil, "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed && resp.StatusCode != http.StatusNotFound {
		t.Fatalf("未支持方法应 405/404，得到 %d", resp.StatusCode)
	}
}

// ---------------- WebSocket 测试 ----------------

func wsURL(srv *httptest.Server, path string) string {
	return "ws" + strings.TrimPrefix(srv.URL, "http") + path
}

func dialWS(t *testing.T, srv *httptest.Server, path, origin string) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	hdr := http.Header{}
	if origin != "" {
		hdr.Set("Origin", origin)
	}
	return websocket.Dial(ctx, wsURL(srv, path), &websocket.DialOptions{HTTPHeader: hdr})
}

func TestWebSocketSSH(t *testing.T) {
	p := newFakeTP(t)
	p.addNodeAndCreds("m1", "10.0.0.5")
	shCh := make(chan *fakeShell, 1)
	p.conn.shellHook = func(sh *fakeShell) {
		select {
		case shCh <- sh:
		default:
		}
	}
	orig := "http://" + strings.TrimPrefix(p.srv.URL, "http://")
	conn, resp, err := dialWS(t, p.srv, "/api/v1/ws/ssh?node=m1", orig)
	if err != nil {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		t.Fatalf("ws 连接失败: %v (status %d)", err, status)
	}
	defer conn.CloseNow()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 首条消息必须携带初始 resize，先于 Shell 启动。
	if err := conn.Write(ctx, websocket.MessageText, []byte(`{"type":"resize","cols":120,"rows":40}`)); err != nil {
		t.Fatal(err)
	}
	if err := conn.Write(ctx, websocket.MessageText, []byte(`{"type":"data","data":"echo hi\n"}`)); err != nil {
		t.Fatal(err)
	}
	// 等待服务端建立 Shell
	var sh *fakeShell
	select {
	case sh = <-shCh:
	case <-time.After(3 * time.Second):
		t.Fatal("等待 fake shell 超时")
	}
	p.conn.mu.Lock()
	calls := append([]shellCall(nil), p.conn.shellCalls...)
	p.conn.mu.Unlock()
	if len(calls) != 1 || calls[0].term != "xterm-256color" || calls[0].rows != 40 || calls[0].cols != 120 {
		t.Fatalf("Shell 初始参数不符（应先收到 resize）: %+v", calls)
	}
	// onWrite 钩子触发时 shell 尚未赋值，因此由测试轮询写内容后推送输出。
	deadline := time.Now().Add(2 * time.Second)
	for sh.written() == "" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := sh.written(); got != "echo hi\n" {
		t.Fatalf("远端应收到输入 %q，得到 %q", "echo hi\n", got)
	}
	sh.Push([]byte("OUT:echo hi\r\n"))
	typ, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("读取输出失败: %v", err)
	}
	if typ != websocket.MessageBinary || string(data) != "OUT:echo hi\r\n" {
		t.Fatalf("远端输出转发不符: typ=%v data=%q", typ, data)
	}
	// 运行期 resize 传到 Shell（WindowChange）
	if err := conn.Write(ctx, websocket.MessageText, []byte(`{"type":"resize","cols":200,"rows":50}`)); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		rs := sh.getResizes()
		if len(rs) == 1 && rs[0] == [2]int{50, 200} {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if rs := sh.getResizes(); len(rs) != 1 || rs[0] != [2]int{50, 200} {
		t.Fatalf("resize 未传到 Shell: %+v", rs)
	}
	// ping → pong
	if err := conn.Write(ctx, websocket.MessageText, []byte(`{"type":"ping"}`)); err != nil {
		t.Fatal(err)
	}
	typ, data, err = conn.Read(ctx)
	if err != nil || typ != websocket.MessageText || string(data) != `{"type":"pong"}` {
		t.Fatalf("ping 响应不符: typ=%v data=%q err=%v", typ, data, err)
	}
	// 客户端关闭 → 服务端关闭 SSH 连接
	_ = conn.Close(websocket.StatusNormalClosure, "bye")
	deadline = time.Now().Add(2 * time.Second)
	for !p.conn.isClosed() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !p.conn.isClosed() {
		t.Fatalf("WebSocket 结束后应关闭 SSH 连接")
	}
}

func TestWebSocketSSHErrors(t *testing.T) {
	p := newFakeTP(t)
	p.addNodeAndCreds("m1", "10.0.0.5")
	_ = p.store.UpsertNode(beaconReport("m2", "10.0.0.6", p.clock.Now()))

	// 跨源 → 403
	conn, resp, err := dialWS(t, p.srv, "/api/v1/ws/ssh?node=m1", "http://evil.example")
	if err == nil {
		conn.CloseNow()
		t.Fatal("跨源连接应被拒绝")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("跨源应 403，得到 resp=%v err=%v", resp, err)
	}
	// 缺 node → 400
	_, resp, err = dialWS(t, p.srv, "/api/v1/ws/ssh", "")
	if err == nil || resp == nil || resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("缺 node 应 400: resp=%v err=%v", resp, err)
	}
	// 未知节点 → 404
	_, resp, err = dialWS(t, p.srv, "/api/v1/ws/ssh?node=nope", "")
	if err == nil || resp == nil || resp.StatusCode != http.StatusNotFound {
		t.Fatalf("未知节点应 404: resp=%v err=%v", resp, err)
	}
	// 无凭据 → 400 并提示登记
	_, resp, err = dialWS(t, p.srv, "/api/v1/ws/ssh?node=m2", "")
	if err == nil || resp == nil || resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("无凭据应 400: resp=%v err=%v", resp, err)
	}
	if resp != nil {
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if !strings.Contains(string(b), "登记") {
			t.Fatalf("无凭据错误应提示登记: %s", b)
		}
	}
	// user 覆盖已登记用户名
	orig := "http://" + strings.TrimPrefix(p.srv.URL, "http://")
	conn, _, err = dialWS(t, p.srv, "/api/v1/ws/ssh?node=m1&user=other&term=vt100", orig)
	if err != nil {
		t.Fatalf("带 user 参数连接失败: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"resize","cols":90,"rows":30}`))
	deadline := time.Now().Add(2 * time.Second)
	okTarget := false
	for time.Now().Before(deadline) {
		p.dial.mu.Lock()
		tgt, calls := p.dial.target, p.dial.calls
		p.dial.mu.Unlock()
		p.conn.mu.Lock()
		sc := len(p.conn.shellCalls)
		var last shellCall
		if sc > 0 {
			last = p.conn.shellCalls[sc-1]
		}
		p.conn.mu.Unlock()
		if calls >= 1 && sc >= 1 {
			if tgt.Username != "other" {
				t.Fatalf("user 参数应覆盖用户名，得到 %q", tgt.Username)
			}
			if last.term != "vt100" || last.rows != 30 || last.cols != 90 {
				t.Fatalf("term/尺寸参数不符: %+v", last)
			}
			okTarget = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !okTarget {
		t.Fatalf("user/term 参数未传到 Shell")
	}
	_ = conn.Close(websocket.StatusNormalClosure, "bye")
}
