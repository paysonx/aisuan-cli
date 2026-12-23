package gfserver

import (
	"embed"
	"io/fs"
	"path"
	"sort"

	"github.com/gogf/gf/v2/net/ghttp"
)

//go:embed dist
var embedded embed.FS

type staticFile struct {
	path        string
	data        []byte
	contentType string
}

var staticFiles = map[string]staticFile{}

func init() {
	_ = fs.WalkDir(embedded, "dist", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		data, rerr := embedded.ReadFile(p)
		if rerr != nil {
			return nil
		}
		rel := p[len("dist/"):]
		staticFiles["/"+rel] = staticFile{
			path:        "/" + rel,
			data:        data,
			contentType: contentTypeFor(rel),
		}
		return nil
	})
}

func contentTypeFor(name string) string {
	switch path.Ext(name) {
	case ".html":
		return "text/html; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".js":
		return "text/javascript; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".json":
		return "application/json; charset=utf-8"
	case ".png":
		return "image/png"
	case ".ico":
		return "image/x-icon"
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	case ".map":
		return "application/json"
	case ".txt":
		return "text/plain; charset=utf-8"
	default:
		return "application/octet-stream"
	}
}

// registerStatic 将 go:embed 的前端静态资源逐文件注册到 GoFrame 服务器（无文件系统依赖）。
func registerStatic(srv *ghttp.Server) {
	names := make([]string, 0, len(staticFiles))
	for name := range staticFiles {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		f := staticFiles[name]
		srv.BindHandler("GET:"+f.path, func(r *ghttp.Request) {
			r.Response.Header().Set("Content-Type", f.contentType)
			r.Response.Write(f.data)
		})
	}
	if idx, ok := staticFiles["/index.html"]; ok {
		srv.BindHandler("GET:/", func(r *ghttp.Request) {
			r.Response.Header().Set("Content-Type", idx.contentType)
			r.Response.Write(idx.data)
		})
	}
}
