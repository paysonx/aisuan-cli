// Package webui 提供内嵌的前端静态资源（go:embed），不依赖任何 CDN。
// xterm.js 与 addon-fit 以 UMD 形式 vendored 在 static/ 目录中，浏览器全局对象为
// Terminal 与 FitAddon.FitAddon。
package webui

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed static
var embedded embed.FS

// Handler 返回服务内嵌前端页面的 http.Handler。
// 根路径 / 对应机器列表 index.html，其余页面为 /node.html、/terminal.html、
// /files.html、/reports.html，静态资源（xterm.js/css、app.js、style.css）位于 / 下。
func Handler() http.Handler {
	sub, err := fs.Sub(embedded, "static")
	if err != nil {
		// static 目录由 go:embed 保证存在，这里只做兜底。
		panic("webui: 内嵌静态资源缺失: " + err.Error())
	}
	mux := http.NewServeMux()
	fileServer := http.FileServer(http.FS(sub))
	mux.Handle("GET /", fileServer)
	return mux
}
