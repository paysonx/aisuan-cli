package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const (
	wsReadLimit      = 1 << 20 // 单条 WebSocket 消息上限 1 MiB
	wsInitialTimeout = 10 * time.Second
	wsDialTimeout    = 15 * time.Second
	wsDefaultTerm    = "xterm-256color"
	wsDefaultRows    = 24
	wsDefaultCols    = 80
)

// wsClientMsg 是浏览器发往服务端的 JSON 控制/数据消息。
type wsClientMsg struct {
	Type string `json:"type"`
	Data string `json:"data"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}

// sameOrigin 校验浏览器 Origin 与当前 Host 同源；非浏览器请求（无 Origin）放行。
func sameOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

// handleSSHWebSocket：GET /api/v1/ws/ssh?node=<id>&user=&term=
// 流程：校验同源 → 解析节点与凭据 → 先拨 SSH 并建立 PTY Shell → 升级 WebSocket。
// 首条消息约定为 resize（携带初始 cols/rows），确保 Shell 以正确窗口尺寸启动。
func (s *Server) handleSSHWebSocket(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeErr(w, http.StatusForbidden, "不允许跨源建立 WebSocket 连接")
		return
	}
	nodeID := strings.TrimSpace(r.URL.Query().Get("node"))
	if nodeID == "" {
		writeErr(w, http.StatusBadRequest, "缺少 node 参数")
		return
	}
	node, err := s.store.GetNode(nodeID)
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "节点不存在")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询节点失败："+err.Error())
		return
	}
	overrideUser := strings.TrimSpace(r.URL.Query().Get("user"))
	target, err := s.targetFor(node, overrideUser)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	term := strings.TrimSpace(r.URL.Query().Get("term"))
	if term == "" {
		term = wsDefaultTerm
	}

	dialCtx, dialCancel := context.WithTimeout(r.Context(), wsDialTimeout)
	conn, err := s.dialer.Dial(dialCtx, target)
	dialCancel()
	if err != nil {
		writeErr(w, http.StatusBadGateway, "SSH 连接失败："+err.Error())
		return
	}
	// 连接建立后若升级失败也要关闭。

	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		_ = conn.Close()
		// Accept 已写出错误响应（或连接已断开）。
		return
	}
	ws.SetReadLimit(wsReadLimit)
	defer func() {
		_ = conn.Close()
		_ = ws.CloseNow()
	}()

	var (
		wmu     sync.Mutex
		started bool
		pending = make([][]byte, 0, 4)
		rows    = wsDefaultRows
		cols    = wsDefaultCols
	)
	writeMsg := func(data []byte, typ websocket.MessageType) error {
		wmu.Lock()
		defer wmu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return ws.Write(ctx, typ, data)
	}
	// 在首条 resize 到达前，先读取少量控制消息（最多等待 10 秒）。
	// 这样可以把终端初始行列带进 SSH RequestPty，避免先以 80x24 启动。
	firstCtx, firstCancel := context.WithTimeout(r.Context(), wsInitialTimeout)
	for {
		typ, data, err := ws.Read(firstCtx)
		if err != nil {
			firstCancel()
			// 首条消息超时或断开：仍尝试使用默认尺寸，除非连接已关闭。
			break
		}
		if typ == websocket.MessageBinary {
			pending = append(pending, data)
			continue
		}
		var msg wsClientMsg
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		switch msg.Type {
		case "resize":
			if msg.Cols > 0 {
				cols = msg.Cols
			}
			if msg.Rows > 0 {
				rows = msg.Rows
			}
			started = true
		case "data":
			if msg.Data != "" {
				pending = append(pending, []byte(msg.Data))
			}
			started = true
		case "ping":
			_ = writeMsg([]byte(`{"type":"pong"}`), websocket.MessageText)
			continue
		}
		if started {
			break
		}
	}
	firstCancel()

	shell, err := conn.Shell(term, rows, cols)
	if err != nil {
		msg, _ := json.Marshal(map[string]any{"type": "error", "error": "打开远程 Shell 失败：" + err.Error()})
		_ = writeMsg(msg, websocket.MessageText)
		_ = ws.Close(websocket.StatusInternalError, "打开远程 Shell 失败")
		return
	}
	defer func() { _ = shell.Close() }()

	for _, p := range pending {
		if _, err := shell.Write(p); err != nil {
			msg, _ := json.Marshal(map[string]any{"type": "error", "error": "写入远程 Shell 失败：" + err.Error()})
			_ = writeMsg(msg, websocket.MessageText)
			return
		}
	}

	sessCtx, sessCancel := context.WithCancel(context.Background())
	defer sessCancel()

	outDone := make(chan struct{})
	go func() {
		defer close(outDone)
		buf := make([]byte, 32*1024)
		for {
			n, rerr := shell.Read(buf)
			if n > 0 {
				chunk := make([]byte, n)
				copy(chunk, buf[:n])
				if werr := writeMsg(chunk, websocket.MessageBinary); werr != nil {
					return
				}
			}
			if rerr != nil {
				// 远端 Shell 结束：通知前端并关闭连接，让主读循环退出。
				exitMsg, _ := json.Marshal(map[string]any{"type": "exit"})
				_ = writeMsg(exitMsg, websocket.MessageText)
				_ = ws.Close(websocket.StatusNormalClosure, "远端会话已结束")
				return
			}
			select {
			case <-sessCtx.Done():
				return
			default:
			}
		}
	}()

	// 主循环：WebSocket → SSH Shell。
	for {
		typ, data, err := ws.Read(r.Context())
		if err != nil {
			break
		}
		if typ == websocket.MessageBinary {
			if _, err := shell.Write(data); err != nil {
				break
			}
			continue
		}
		var msg wsClientMsg
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		switch msg.Type {
		case "data":
			if msg.Data == "" {
				continue
			}
			if _, err := shell.Write([]byte(msg.Data)); err != nil {
				goto done
			}
		case "resize":
			rr, cc := msg.Rows, msg.Cols
			if rr <= 0 || cc <= 0 {
				continue
			}
			if err := shell.Resize(rr, cc); err != nil {
				// resize 失败不终止会话（部分受限 shell 不支持 SIGWINCH）。
				continue
			}
		case "ping":
			_ = writeMsg([]byte(`{"type":"pong"}`), websocket.MessageText)
		}
	}
done:
	sessCancel()
	_ = shell.Close()
	_ = ws.Close(websocket.StatusNormalClosure, "会话结束")
	// 等待输出协程退出，避免关闭后仍有写入。
	select {
	case <-outDone:
	case <-time.After(2 * time.Second):
	}
}
