package webui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEmbeddedAssets(t *testing.T) {
	h := Handler()
	cases := []struct {
		path string
		want []byte
		text string
	}{
		{path: "/", text: "机器列表"},
		{path: "/node.html", text: "credentials"},
		{path: "/terminal.html", text: "FitAddon"},
		{path: "/files.html", text: "files/upload"},
		{path: "/reports.html", text: "/api/v1/reports"},
		{path: "/style.css", text: "table"},
		{path: "/xterm.js", text: "Terminal"},
		{path: "/xterm.css", text: "xterm"},
		{path: "/addon-fit.js", text: "FitAddon"},
		{path: "/common.js", text: "fetch"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s 返回 %d", tc.path, rec.Code)
		}
		body, _ := io.ReadAll(rec.Body)
		if !strings.Contains(string(body), tc.text) {
			t.Fatalf("%s 内容缺少 %q", tc.path, tc.text)
		}
	}
}

func TestIndexHTMLRedirect(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/index.html", nil)
	rec := httptest.NewRecorder()
	Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "./" {
		t.Fatalf("/index.html 应重定向到 ./，得到 %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestHandlerNoCDN(t *testing.T) {
	h := Handler()
	for _, p := range []string{"/", "/node.html", "/terminal.html", "/files.html", "/reports.html"} {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		body := rec.Body.String()
		for _, bad := range []string{"cdn.jsdelivr", "unpkg.com", "cdnjs", "https://fonts."} {
			if strings.Contains(body, bad) {
				t.Fatalf("%s 引用了外部 CDN %q", p, bad)
			}
		}
	}
}
