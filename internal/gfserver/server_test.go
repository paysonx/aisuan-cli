package gfserver

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/glog"

	"aisuan/internal/server"
)

// TestMain 在本包测试期间静默 Go 标准日志与 GoFrame 默认 glog，保证 -v 输出只有测试结果。
func TestMain(m *testing.M) {
	oldLogOutput := log.Writer()
	oldGlogLevel := glog.GetLevel()
	log.SetOutput(io.Discard)
	glog.SetLevel(glog.LEVEL_NONE)
	code := m.Run()
	log.SetOutput(oldLogOutput)
	glog.SetLevel(oldGlogLevel)
	os.Exit(code)
}

var testServerSeq atomic.Uint64

// testAuthToken 保存最近一次 startTestServer 创建的 admin 会话令牌，
// doReq/doRaw/doHTTP 在请求未显式带 Authorization 时自动附带。
// 测试均为串行执行；需要测试未登录/低权限场景时显式设置 Authorization 即可覆盖。
var testAuthToken string

// startTestServer 启动一个真实的 GoFrame ghttp 回环服务端用于集成测试。
func startTestServer(t *testing.T, seed bool, now func() time.Time) (*Server, string) {
	t.Helper()
	st, err := server.OpenStore(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	s := New(st, Config{}, false)
	if now != nil {
		s.now = now
		s.startedAt = now().UTC()
	}
	if seed {
		s.seed()
	}

	name := fmt.Sprintf("aisuan-test-%d", testServerSeq.Add(1))
	gs := g.Server(name)
	gs.SetAddr("127.0.0.1:0")
	gs.SetAccessLogEnabled(false)
	gs.SetErrorLogEnabled(false)
	gs.SetDumpRouterMap(false)
	serverLogger := glog.NewWithWriter(io.Discard)
	serverLogger.SetStdoutPrint(false)
	serverLogger.SetLevel(glog.LEVEL_NONE)
	gs.SetLogger(serverLogger)
	s.routes(gs)
	token, err := s.sessions.create("admin", server.RoleAdmin, s.now())
	if err != nil {
		t.Fatalf("创建测试 admin 会话失败: %v", err)
	}
	testAuthToken = token
	if err := gs.Start(); err != nil {
		t.Fatalf("启动测试服务端失败: %v", err)
	}
	t.Cleanup(func() { _ = gs.Shutdown() })

	deadline := time.Now().Add(2 * time.Second)
	var lastErr error
	for {
		port := gs.GetListenedPort()
		if port > 0 {
			url := fmt.Sprintf("http://127.0.0.1:%d/api/v1/health", port)
			resp, err := http.Get(url)
			if err == nil {
				_ = resp.Body.Close()
				if resp.StatusCode == 200 {
					break
				}
				lastErr = fmt.Errorf("健康检查状态码 %d", resp.StatusCode)
			} else {
				lastErr = err
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待测试服务端就绪超时: %v", lastErr)
		}
		time.Sleep(20 * time.Millisecond)
	}
	return s, fmt.Sprintf("http://127.0.0.1:%d", gs.GetListenedPort())
}

// doReq 以 JSON 编码 body（nil 表示无请求体）发起请求。
func doReq(t *testing.T, method, url string, body any) (int, []byte, http.Header) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("序列化请求体失败: %v", err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("构造请求失败: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return doHTTP(t, req)
}

// doRaw 直接发送原始字符串请求体（Content-Type: application/json）。
func doRaw(t *testing.T, method, url, body string) (int, []byte, http.Header) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatalf("构造请求失败: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	return doHTTP(t, req)
}

func doHTTP(t *testing.T, req *http.Request) (int, []byte, http.Header) {
	t.Helper()
	if req.Header.Get("Authorization") == "" && testAuthToken != "" {
		req.Header.Set("Authorization", "Bearer "+testAuthToken)
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s 请求失败: %v", req.Method, req.URL, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("读取响应失败: %v", err)
	}
	return resp.StatusCode, b, resp.Header
}

// decodeBody 将响应体解码为指定类型。
func decodeBody[T any](t *testing.T, b []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("解析响应失败: %v (%s)", err, string(b))
	}
	return v
}

func TestConfigGetUpdatePersistAndValidate(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })

	// GET 默认值与新增字段
	status, body, _ := doReq(t, "GET", base+"/api/v1/config", nil)
	if status != 200 {
		t.Fatalf("GET config = %d %s", status, body)
	}
	cfg := decodeBody[configView](t, body)
	if cfg.OnlineWindowS != 90 || cfg.ExecTimeoutS != 60 || cfg.Version != version {
		t.Fatalf("默认配置 = %+v", cfg)
	}
	if cfg.UptimeS != 0 || !cfg.ServerTime.Equal(fixed) {
		t.Fatalf("运行信息 = %+v", cfg)
	}

	// 合法更新
	status, body, _ = doReq(t, "PUT", base+"/api/v1/config", map[string]any{"online_window_s": 604800, "exec_timeout_s": 5})
	if status != 200 {
		t.Fatalf("PUT config = %d %s", status, body)
	}
	cfg = decodeBody[configView](t, body)
	if cfg.OnlineWindowS != 604800 || cfg.ExecTimeoutS != 5 {
		t.Fatalf("更新后配置 = %+v", cfg)
	}

	// 部分更新保留未提供字段；显式越界 400
	status, body, _ = doReq(t, "PUT", base+"/api/v1/config", map[string]any{"exec_timeout_s": 30})
	if status != 200 || decodeBody[configView](t, body).OnlineWindowS != 604800 {
		t.Fatalf("部分更新 = %d %s", status, body)
	}
	for _, payload := range []map[string]any{
		{"online_window_s": 0}, {"online_window_s": 9}, {"online_window_s": 604801},
		{"exec_timeout_s": 0}, {"exec_timeout_s": 4}, {"exec_timeout_s": 3601},
	} {
		status, body, _ = doReq(t, "PUT", base+"/api/v1/config", payload)
		if status != 400 || !strings.Contains(string(body), `"error"`) {
			t.Fatalf("越界 %v 期望 400，得到 %d %s", payload, status, body)
		}
	}
	status, body, _ = doRaw(t, "PUT", base+"/api/v1/config", `{"online_window_s":"abc"}`)
	if status != 400 || !strings.Contains(string(body), `"error"`) {
		t.Fatalf("类型错误期望 400，得到 %d %s", status, body)
	}
	status, body, _ = doRaw(t, "PUT", base+"/api/v1/config", `{not json`)
	if status != 400 || !strings.Contains(string(body), "JSON 解析失败") {
		t.Fatalf("非法 JSON 期望 400，得到 %d %s", status, body)
	}

	// 重启后仍在（New 复用同一 Store）
	s2 := New(s.store, Config{}, false)
	if s2.snapshotConfig().OnlineWindowS != 604800 || s2.snapshotConfig().ExecTimeoutS != 30 {
		t.Fatalf("重启后配置 = %+v", s2.snapshotConfig())
	}
}

func TestInvalidStoredSettingsFallbackToDefaults(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, _ := startTestServer(t, false, func() time.Time { return fixed })
	_ = s.store.SetSetting(settingOnlineWindowS, "999999999")
	_ = s.store.SetSetting(settingExecTimeoutS, "abc")
	s2 := New(s.store, Config{}, false)
	got := s2.snapshotConfig()
	if got.OnlineWindowS != 90 || got.ExecTimeoutS != 60 {
		t.Fatalf("脏设置应回退默认，得到 %+v", got)
	}
}

func TestConfigPersistsAcrossStoredValidSettings(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, _ := startTestServer(t, false, func() time.Time { return fixed })
	_ = s.store.SetSetting(settingOnlineWindowS, "3600")
	_ = s.store.SetSetting(settingExecTimeoutS, "120")
	s2 := New(s.store, Config{}, false)
	got := s2.snapshotConfig()
	if got.OnlineWindowS != 3600 || got.ExecTimeoutS != 120 {
		t.Fatalf("合法设置应覆盖默认，得到 %+v", got)
	}
}

func TestConcurrentConfigUpdatesStayConsistent(t *testing.T) {
	fixed := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, base := startTestServer(t, false, func() time.Time { return fixed })
	client := &http.Client{Timeout: 10 * time.Second}

	for round := 0; round < 5; round++ {
		var wg sync.WaitGroup
		errCh := make(chan string, 16)
		put := func(payload map[string]any) {
			defer wg.Done()
			body, err := json.Marshal(payload)
			if err != nil {
				errCh <- err.Error()
				return
			}
			req, err := http.NewRequest("PUT", base+"/api/v1/config", bytes.NewReader(body))
			if err != nil {
				errCh <- err.Error()
				return
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+testAuthToken)
			resp, err := client.Do(req)
			if err != nil {
				errCh <- err.Error()
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != 200 {
				b, _ := io.ReadAll(resp.Body)
				errCh <- fmt.Sprintf("PUT %v = %d %s", payload, resp.StatusCode, b)
			}
		}
		for i := 0; i < 8; i++ {
			wg.Add(2)
			go put(map[string]any{"online_window_s": 1000 + round*100 + i})
			go put(map[string]any{"exec_timeout_s": 100 + round*10 + i})
		}
		wg.Wait()
		close(errCh)
		for msg := range errCh {
			t.Fatal(msg)
		}

		status, body, _ := doReq(t, "GET", base+"/api/v1/config", nil)
		if status != 200 {
			t.Fatalf("round %d GET config = %d %s", round, status, body)
		}
		got := decodeBody[configView](t, body)
		rawOnline, err := s.store.GetSetting(settingOnlineWindowS)
		if err != nil {
			t.Fatalf("round %d 读取 online 设置失败: %v", round, err)
		}
		rawTimeout, err := s.store.GetSetting(settingExecTimeoutS)
		if err != nil {
			t.Fatalf("round %d 读取 exec_timeout 设置失败: %v", round, err)
		}
		dbOnline, err := strconv.Atoi(rawOnline)
		if err != nil {
			t.Fatalf("round %d 解析 online 设置失败: %v", round, err)
		}
		dbTimeout, err := strconv.Atoi(rawTimeout)
		if err != nil {
			t.Fatalf("round %d 解析 exec_timeout 设置失败: %v", round, err)
		}
		if got.OnlineWindowS != dbOnline || got.ExecTimeoutS != dbTimeout {
			t.Fatalf("round %d 内存配置 (%d,%d) 与落库 (%d,%d) 不一致",
				round, got.OnlineWindowS, got.ExecTimeoutS, dbOnline, dbTimeout)
		}
		if got.OnlineWindowS < 1000+round*100 || got.OnlineWindowS > 1000+round*100+7 ||
			got.ExecTimeoutS < 100+round*10 || got.ExecTimeoutS > 100+round*10+7 {
			t.Fatalf("round %d 配置值不是本轮提交值: %+v", round, got)
		}
	}
}
