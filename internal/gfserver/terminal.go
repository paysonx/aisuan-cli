package gfserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"aisuan/internal/server"

	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"
)

// terminalDialer records the first host key for each node and checks it on reconnect.
type terminalDialer struct {
	store *server.Store
	mu    sync.Mutex
}

func (d *terminalDialer) checkHostKey(machineID, fingerprint string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	key := "hostkey/" + machineID
	saved, err := d.store.GetSetting(key)
	if errors.Is(err, server.ErrNotFound) {
		return d.store.SetSetting(key, fingerprint)
	}
	if err != nil {
		return err
	}
	if saved != fingerprint {
		return fmt.Errorf("SSH 主机指纹变化，请核对设备身份。当前指纹 %s", fingerprint)
	}
	return nil
}

func (d *terminalDialer) Dial(ctx context.Context, target server.Target) (server.SSHConn, error) {
	dialer := server.RealDialer{HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
		return d.checkHostKey(target.MachineID, ssh.FingerprintSHA256(key))
	}}
	return dialer.Dial(ctx, target)
}

type termFrame struct {
	Type, Token, Machine, Host, Data string
	Rows, Cols                       int
}

func (f termFrame) sizeOK() bool { return f.Rows > 0 && f.Cols > 0 && f.Rows <= 500 && f.Cols <= 1000 }
func (s *Server) handleTerminal(r *ghttp.Request) {
	u, e := url.Parse(r.Header.Get("Origin"))
	if e != nil || !strings.EqualFold(u.Host, r.Host) || (u.Scheme != "http" && u.Scheme != "https") {
		writeErr(r, 403, "禁止跨站连接")
		return
	}
	ws, e := r.WebSocket()
	if e != nil {
		return
	}
	defer ws.Close()
	ws.SetReadLimit(128 << 10)
	ws.SetReadDeadline(time.Now().Add(10 * time.Second))
	var hello termFrame
	fail := func(msg string) {
		_ = ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
		_ = ws.WriteJSON(map[string]string{"error": msg})
	}
	if ws.ReadJSON(&hello) != nil || hello.Type != "connect" || !hello.sizeOK() {
		fail("无效连接参数")
		return
	}
	sess, ok := s.sessions.lookup(hello.Token, s.now())
	if !ok || !slices.Contains(rolesAdminOperator, sess.Role) {
		fail("登录失效或无权操作")
		return
	}
	id := hello.Machine
	host := hello.Host
	audit := func(result string) { s.auditWith(sess.Username, "ssh.terminal", host, id, "", result) }
	n, e := s.store.GetNode(id)
	creds, ce := s.store.GetCredentials(id)
	if e != nil || ce != nil || net.ParseIP(host) == nil || !slices.Contains(n.IPs, host) {
		audit("failed")
		fail("请核对目标 IP 和已登记凭据")
		return
	}
	target := sshTarget(n, creds)
	target.Host = host
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	conn, e := s.terminalDialer.Dial(ctx, target)
	cancel()
	if e != nil {
		audit("failed")
		fail(e.Error())
		return
	}
	defer conn.Close()
	sh, e := conn.Shell("xterm-256color", hello.Rows, hello.Cols)
	if e != nil {
		audit("failed")
		fail(e.Error())
		return
	}
	defer sh.Close()
	audit("connected")
	defer audit("disconnected")
	_ = ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if ws.WriteJSON(map[string]bool{"connected": true}) != nil {
		return
	}
	ws.SetReadDeadline(time.Time{})
	done := make(chan struct{})
	defer close(done)
	go func() {
		defer ws.Close()
		buf := make([]byte, 32768)
		for {
			n, e := sh.Read(buf)
			if n > 0 {
				ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if ws.WriteMessage(websocket.BinaryMessage, buf[:n]) != nil {
					return
				}
			}
			if e != nil {
				return
			}
		}
	}()
	go func() {
		t := time.NewTicker(20 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if _, ok := s.sessions.lookup(hello.Token, s.now()); !ok {
					ws.Close()
					return
				}
			}
		}
	}()
	for {
		var f termFrame
		if ws.ReadJSON(&f) != nil {
			return
		}
		if _, ok := s.sessions.lookup(hello.Token, s.now()); !ok {
			return
		}
		switch f.Type {
		case "input":
			_, e = io.WriteString(sh, f.Data)
		case "resize":
			if !f.sizeOK() {
				return
			}
			e = sh.Resize(f.Rows, f.Cols)
		default:
			return
		}
		if e != nil {
			return
		}
	}
}
