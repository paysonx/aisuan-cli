package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// ErrExecTimeout 表示远程命令执行超时（ctx 截止被触发）。
var ErrExecTimeout = errors.New("SSH 命令执行超时")

// ErrExecOutputTruncated 仅作为提示：输出超过上限时截断，不视为传输错误。
const maxExecOutputBytes = 2 << 20 // 单次 exec 的 stdout/stderr 各自最多保留 2 MiB

// Target 描述一次 SSH 连接目标；由 handler 根据节点与已登记凭据组装，便于测试注入。
type Target struct {
	MachineID   string
	Host        string
	Port        int
	Username    string
	Credentials Credentials
}

// Addr 返回 host:port。
func (t Target) Addr() string {
	port := t.Port
	if port <= 0 {
		port = 22
	}
	return net.JoinHostPort(t.Host, fmt.Sprintf("%d", port))
}

// SSHExec 是底层 SSH 执行结果。
type SSHExec struct {
	ExitCode int
	Stdout   string
	Stderr   string
	Duration time.Duration
}

// ShellSession 抽象一个带 PTY 的交互式远程 Shell 会话。
type ShellSession interface {
	io.ReadWriteCloser
	// Resize 调整 PTY 尺寸；rows/cols 与 SSH WindowChange(h, w) 对应。
	Resize(rows, cols int) error
}

// SFTPClient 抽象文件传输所需的最小 SFTP 能力，便于注入内存实现做路由测试。
type SFTPClient interface {
	Getwd() (string, error)
	ReadDir(path string) ([]os.FileInfo, error)
	Stat(path string) (os.FileInfo, error)
	MkdirAll(path string) error
	Upload(path string, r io.Reader) (int64, error)
	Download(path string, w io.Writer) (int64, error)
	Close() error
}

// SSHConn 抽象一条已认证的 SSH 连接。
type SSHConn interface {
	// Shell 在连接上打开带 PTY 的交互式 Shell（term 为 TERM 名，rows/cols 为初始尺寸）。
	Shell(term string, rows, cols int) (ShellSession, error)
	// Exec 执行单条远程命令；ctx 取消或超时时应中断并返回 ErrExecTimeout（或 ctx.Err()）。
	Exec(ctx context.Context, cmd string) (SSHExec, error)
	// SFTP 在连接上打开 SFTP 子系统。
	SFTP() (SFTPClient, error)
	Close() error
}

// Dialer 抽象 SSH 拨号，路由层只依赖该接口；真实实现为 RealDialer。
type Dialer interface {
	Dial(ctx context.Context, target Target) (SSHConn, error)
}

// RealDialer 基于 golang.org/x/crypto/ssh 的真实拨号器。
type RealDialer struct {
	// HostKeyCallback 为空时使用 ssh.InsecureIgnoreHostKey()（内网第一版，
	// 不校验主机指纹，README 中已说明安全边界）。
	HostKeyCallback ssh.HostKeyCallback
	DialTimeout     time.Duration
}

// Dial 建立 SSH 连接并使用节点凭据认证（密码优先；auth_type=key 时解析私钥）。
func (d RealDialer) Dial(ctx context.Context, target Target) (SSHConn, error) {
	if strings.TrimSpace(target.Host) == "" {
		return nil, errors.New("节点没有可用 IP 或主机名")
	}
	if strings.TrimSpace(target.Username) == "" {
		return nil, errors.New("SSH 用户名不能为空")
	}
	var auths []ssh.AuthMethod
	switch target.Credentials.AuthType {
	case "password":
		auths = append(auths, ssh.Password(target.Credentials.Password))
	case "key":
		signer, err := ssh.ParsePrivateKey([]byte(target.Credentials.PrivateKey))
		if err != nil {
			return nil, fmt.Errorf("解析 SSH 私钥失败: %w", err)
		}
		auths = append(auths, ssh.PublicKeys(signer))
	default:
		return nil, fmt.Errorf("不支持的认证方式: %s", target.Credentials.AuthType)
	}

	cfg := &ssh.ClientConfig{
		User:            target.Username,
		Auth:            auths,
		HostKeyCallback: d.HostKeyCallback,
		Timeout:         d.DialTimeout,
	}
	if cfg.HostKeyCallback == nil {
		cfg.HostKeyCallback = ssh.InsecureIgnoreHostKey()
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}

	dialer := &net.Dialer{Timeout: cfg.Timeout}
	rawConn, err := dialer.DialContext(ctx, "tcp", target.Addr())
	if err != nil {
		return nil, fmt.Errorf("连接 %s 失败: %w", target.Addr(), err)
	}
	// 握手阶段可能阻塞，用定时器响应 ctx 取消。
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = rawConn.Close()
		case <-done:
		}
	}()
	sshConn, chans, reqs, err := ssh.NewClientConn(rawConn, target.Addr(), cfg)
	close(done)
	if err != nil {
		_ = rawConn.Close()
		return nil, fmt.Errorf("SSH 握手失败: %w", err)
	}
	return &realConn{client: ssh.NewClient(sshConn, chans, reqs)}, nil
}

type realConn struct {
	client *ssh.Client
}

func (c *realConn) Close() error { return c.client.Close() }

func (c *realConn) Shell(term string, rows, cols int) (ShellSession, error) {
	if term == "" {
		term = "xterm-256color"
	}
	if rows <= 0 {
		rows = 24
	}
	if cols <= 0 {
		cols = 80
	}
	sess, err := c.client.NewSession()
	if err != nil {
		return nil, fmt.Errorf("创建 SSH 会话失败: %w", err)
	}
	// ECHO=1：本地 xterm 回显由远端 PTY 负责，PTY 下 stderr 并入 stdout。
	modes := ssh.TerminalModes{ssh.ECHO: 1, ssh.TTY_OP_OSPEED: 14400}
	if err := sess.RequestPty(term, rows, cols, modes); err != nil {
		_ = sess.Close()
		return nil, fmt.Errorf("申请 PTY 失败: %w", err)
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		_ = sess.Close()
		return nil, fmt.Errorf("获取标准输入失败: %w", err)
	}
	stdout, err := sess.StdoutPipe()
	if err != nil {
		_ = sess.Close()
		return nil, fmt.Errorf("获取标准输出失败: %w", err)
	}
	// 合并 stderr：PTY 下远端通常已合并，这里仍接管以防重复阻塞。
	if stderr, err := sess.StderrPipe(); err == nil {
		stdout = io.MultiReader(stdout, stderr)
	}
	if err := sess.Shell(); err != nil {
		_ = sess.Close()
		return nil, fmt.Errorf("启动 Shell 失败: %w", err)
	}
	return &realShell{sess: sess, stdin: stdin, stdout: stdout}, nil
}

type realShell struct {
	sess   *ssh.Session
	stdin  io.WriteCloser
	stdout io.Reader
	once   sync.Once
}

func (s *realShell) Read(p []byte) (int, error)  { return s.stdout.Read(p) }
func (s *realShell) Write(p []byte) (int, error) { return s.stdin.Write(p) }
func (s *realShell) Resize(rows, cols int) error {
	return s.sess.WindowChange(rows, cols)
}
func (s *realShell) Close() error {
	var err error
	s.once.Do(func() {
		_ = s.stdin.Close()
		err = s.sess.Close()
	})
	return err
}

func (c *realConn) Exec(ctx context.Context, cmd string) (SSHExec, error) {
	sess, err := c.client.NewSession()
	if err != nil {
		return SSHExec{}, fmt.Errorf("创建 SSH 会话失败: %w", err)
	}
	defer sess.Close()
	var stdout, stderr limitedBuffer
	stdout.limit = maxExecOutputBytes
	stderr.limit = maxExecOutputBytes
	sess.Stdout = &stdout
	sess.Stderr = &stderr

	start := time.Now()
	if err := sess.Start(cmd); err != nil {
		return SSHExec{}, fmt.Errorf("启动远程命令失败: %w", err)
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- sess.Wait() }()

	var waitErr error
	select {
	case waitErr = <-waitCh:
	case <-ctx.Done():
		_ = sess.Close()
		waitErr = <-waitCh
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return SSHExec{}, ErrExecTimeout
		}
		return SSHExec{}, ctx.Err()
	}
	res := SSHExec{
		Stdout:   stdout.String(),
		Stderr:   stderr.String(),
		Duration: time.Since(start),
	}
	if waitErr != nil {
		var exitErr *ssh.ExitError
		if errors.As(waitErr, &exitErr) {
			res.ExitCode = exitErr.ExitStatus()
			return res, nil
		}
		return res, fmt.Errorf("等待远程命令结束失败: %w", waitErr)
	}
	return res, nil
}

// limitedBuffer 是带容量上限的字节缓冲：写满后静默丢弃后续字节并追加截断提示。
type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
	trunc bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.limit <= 0 {
		return len(p), nil
	}
	remain := b.limit - b.buf.Len()
	if remain > 0 {
		if len(p) <= remain {
			b.buf.Write(p)
		} else {
			b.buf.Write(p[:remain])
			b.trunc = true
		}
	}
	if len(p) > remain && remain >= 0 {
		b.trunc = true
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string {
	s := b.buf.String()
	if b.trunc {
		s += "\n...[输出过长已截断]"
	}
	return s
}

func (c *realConn) SFTP() (SFTPClient, error) {
	client, err := sftp.NewClient(c.client)
	if err != nil {
		return nil, fmt.Errorf("打开 SFTP 子系统失败: %w", err)
	}
	return &realSFTP{client: client}, nil
}

type realSFTP struct {
	client *sftp.Client
}

func (r *realSFTP) Getwd() (string, error)                  { return r.client.Getwd() }
func (r *realSFTP) ReadDir(p string) ([]os.FileInfo, error) { return r.client.ReadDir(p) }
func (r *realSFTP) Stat(p string) (os.FileInfo, error)      { return r.client.Stat(p) }
func (r *realSFTP) MkdirAll(p string) error                 { return r.client.MkdirAll(p) }
func (r *realSFTP) Close() error                            { return r.client.Close() }

func (r *realSFTP) Upload(p string, src io.Reader) (int64, error) {
	f, err := r.client.Create(p)
	if err != nil {
		return 0, err
	}
	n, copyErr := io.Copy(f, src)
	closeErr := f.Close()
	if copyErr != nil {
		return n, copyErr
	}
	return n, closeErr
}

func (r *realSFTP) Download(p string, dst io.Writer) (int64, error) {
	f, err := r.client.Open(p)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	// 使用 sftp.File.WriteTo 最大化吞吐（见 pkg/sftp 文档推荐）。
	if w, ok := dst.(io.ReaderFrom); ok {
		_ = w
	}
	n, err := f.WriteTo(dst)
	if err != nil {
		return n, err
	}
	return n, nil
}
