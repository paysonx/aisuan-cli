package gfserver

import (
	"aisuan/internal/contract"
	"aisuan/internal/server"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Local SSH server only accepts a PTY and echoes bytes. No OS commands are run.
func TestTerminalLoopbackSSH(t *testing.T) {
	ln, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer ln.Close()
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	signer, e := ssh.NewSignerFromKey(key)
	if e != nil {
		t.Fatal(e)
	}
	cfg := &ssh.ServerConfig{PasswordCallback: func(c ssh.ConnMetadata, b []byte) (*ssh.Permissions, error) {
		if c.User() == "fixture" && string(b) == "temporary" {
			return nil, nil
		}
		return nil, fmt.Errorf("auth")
	}}
	cfg.AddHostKey(signer)
	size := make(chan string, 1)
	go func() {
		raw, e := ln.Accept()
		if e != nil {
			return
		}
		defer raw.Close()
		conn, chans, reqs, e := ssh.NewServerConn(raw, cfg)
		if e != nil {
			return
		}
		defer conn.Close()
		go ssh.DiscardRequests(reqs)
		c := <-chans
		if c == nil {
			return
		}
		ch, rs, e := c.Accept()
		if e != nil {
			return
		}
		defer ch.Close()
		for r := range rs {
			switch r.Type {
			case "pty-req":
				r.Reply(true, nil)
			case "shell":
				r.Reply(true, nil)
				go io.Copy(ch, ch)
			case "window-change":
				var v struct{ Cols, Rows, W, H uint32 }
				if ssh.Unmarshal(r.Payload, &v) == nil {
					size <- fmt.Sprintf("%dx%d", v.Cols, v.Rows)
				}
			default:
				r.Reply(false, nil)
			}
		}
	}()
	s, base := startTestServer(t, false, time.Now)
	const id = "terminal-fixture"
	const host = "127.0.0.1"
	if e = s.store.UpsertNode(contract.NodeReport{MachineID: id, IPs: []string{"127.0.0.2", host}}); e != nil {
		t.Fatal(e)
	}
	if e = s.store.SaveCredentials(server.Credentials{MachineID: id, Username: "fixture", Password: "temporary", AuthType: "password"}); e != nil {
		t.Fatal(e)
	}
	pin := &terminalDialer{store: s.store}
	s.terminalDialer = &fakeDialer{dial: func(ctx context.Context, target server.Target) (server.SSHConn, error) {
		if target.Host != host {
			return nil, fmt.Errorf("目标错误")
		}
		target.Port = ln.Addr().(*net.TCPAddr).Port
		return pin.Dial(ctx, target)
	}}
	url := "ws" + strings.TrimPrefix(base, "http") + "/api/v1/terminal"
	if c, _, e := websocket.DefaultDialer.Dial(url, http.Header{"Origin": []string{"http://different.invalid"}}); e == nil {
		c.Close()
		t.Fatal("跨站连接未拦截")
	}
	dial := func(token, address string) *websocket.Conn {
		c, _, e := websocket.DefaultDialer.Dial(url, http.Header{"Origin": []string{base}})
		if e != nil {
			t.Fatal(e)
		}
		c.SetReadDeadline(time.Now().Add(4 * time.Second))
		if e = c.WriteJSON(termFrame{Type: "connect", Machine: id, Host: address, Token: token, Rows: 24, Cols: 80}); e != nil {
			t.Fatal(e)
		}
		return c
	}
	viewer, _ := s.sessions.create("view", server.RoleViewer, s.now())
	for _, token := range []string{viewer, "expired"} {
		c := dial(token, host)
		_, b, e := c.ReadMessage()
		c.Close()
		if e != nil || !strings.Contains(string(b), "无权") {
			t.Fatalf("权限校验 %s %v", b, e)
		}
	}
	denied := dial(testAuthToken, "127.0.0.3")
	_, deniedMessage, err := denied.ReadMessage()
	denied.Close()
	if err != nil || !strings.Contains(string(deniedMessage), "核对目标") {
		t.Fatalf("未拦截未登记地址 %s %v", deniedMessage, err)
	}
	ws := dial(testAuthToken, host)
	defer ws.Close()
	_, b, e := ws.ReadMessage()
	if e != nil || !strings.Contains(string(b), "connected") {
		t.Fatalf("connect %s %v", b, e)
	}
	in := "中文测试\x1b[B"
	ws.WriteJSON(termFrame{Type: "input", Data: in})
	ws.WriteJSON(termFrame{Type: "resize", Rows: 30, Cols: 120})
	_, b, e = ws.ReadMessage()
	if e != nil || string(b) != in {
		t.Fatalf("输入回显 %q %v", b, e)
	}
	select {
	case got := <-size:
		if got != "120x30" {
			t.Fatal(got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("未收到终端大小变化")
	}
	if pin.checkHostKey(id, ssh.FingerprintSHA256(signer.PublicKey())) != nil || pin.checkHostKey(id, "changed") == nil {
		t.Fatal("未拦截指纹变化")
	}
	t.Log("loopback SSH + WebSocket 80x24 -> 120x30, UTF-8 + ArrowDown, viewer/expired/origin/key change blocked")
}
