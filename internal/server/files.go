package server

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	maxFileUploadBytes = 512 << 20 // 单文件上传上限 512 MiB
	dialTimeout        = 15 * time.Second
)

// fileEntry 是文件列表中的一个条目。
type fileEntry struct {
	Name    string    `json:"name"`
	IsDir   bool      `json:"is_dir"`
	Size    int64     `json:"size"`
	Mode    string    `json:"mode"`
	ModTime time.Time `json:"mod_time"`
}

// cleanRelPath 规范化相对家目录的路径，拒绝绝对路径与越出路径（..）。
// 返回 "." 表示家目录本身。
func cleanRelPath(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" || p == "." {
		return ".", nil
	}
	if strings.ContainsRune(p, '\x00') {
		return "", errors.New("路径包含非法字符")
	}
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, "\\") {
		return "", errors.New("只允许相对路径（相对 SSH 用户家目录），不允许绝对路径")
	}
	clean := path.Clean(strings.ReplaceAll(p, "\\", "/"))
	if clean == "." {
		return ".", nil
	}
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", errors.New("路径不允许越出 SSH 用户家目录")
	}
	return clean, nil
}

// resolveRemote 将相对家目录的路径拼到远端 home 下。
func resolveRemote(home, rel string) string {
	if rel == "" || rel == "." {
		return home
	}
	return path.Join(home, rel)
}

// openSFTP 解析节点与凭据，拨号并打开 SFTP。失败时已写出 HTTP 错误响应。
func (s *Server) openSFTP(w http.ResponseWriter, r *http.Request, nodeID string) (SFTPClient, string, func(), bool) {
	node, err := s.store.GetNode(nodeID)
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "节点不存在")
		return nil, "", nil, false
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询节点失败："+err.Error())
		return nil, "", nil, false
	}
	target, err := s.targetFor(node, "")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return nil, "", nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), dialTimeout)
	conn, err := s.dialer.Dial(ctx, target)
	cancel()
	if err != nil {
		writeErr(w, http.StatusBadGateway, "SSH 连接失败："+err.Error())
		return nil, "", nil, false
	}
	sc, err := conn.SFTP()
	if err != nil {
		_ = conn.Close()
		writeErr(w, http.StatusBadGateway, "打开 SFTP 子系统失败："+err.Error())
		return nil, "", nil, false
	}
	home, err := sc.Getwd()
	if err != nil {
		_ = sc.Close()
		_ = conn.Close()
		writeErr(w, http.StatusBadGateway, "获取远端家目录失败："+err.Error())
		return nil, "", nil, false
	}
	cleanup := func() {
		_ = sc.Close()
		_ = conn.Close()
	}
	return sc, home, cleanup, true
}

// handleListFiles：GET /api/v1/nodes/{id}/files?path=
func (s *Server) handleListFiles(w http.ResponseWriter, r *http.Request) {
	rel, err := cleanRelPath(r.URL.Query().Get("path"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	sc, home, cleanup, ok := s.openSFTP(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	defer cleanup()

	infos, err := sc.ReadDir(resolveRemote(home, rel))
	if err != nil {
		if os.IsNotExist(err) {
			writeErr(w, http.StatusNotFound, "远端目录不存在")
			return
		}
		writeErr(w, http.StatusBadGateway, "读取远端目录失败："+err.Error())
		return
	}
	entries := make([]fileEntry, 0, len(infos))
	for _, info := range infos {
		entries = append(entries, fileEntry{
			Name: info.Name(), IsDir: info.IsDir(), Size: info.Size(),
			Mode: info.Mode().String(), ModTime: info.ModTime(),
		})
	}
	// 目录在前，其后按名称排序，便于浏览。
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return entries[i].Name < entries[j].Name
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"path": rel, "home": home, "entries": entries,
	})
}

// handleUploadFile：POST /api/v1/nodes/{id}/files/upload（multipart：path, file）
func (s *Server) handleUploadFile(w http.ResponseWriter, r *http.Request) {
	sc, home, cleanup, ok := s.openSFTP(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	defer cleanup()

	r.Body = http.MaxBytesReader(w, r.Body, maxFileUploadBytes+4<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeErr(w, http.StatusRequestEntityTooLarge, "上传文件过大")
			return
		}
		writeErr(w, http.StatusBadRequest, "解析 multipart 请求失败："+err.Error())
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "缺少上传文件字段 file")
		return
	}
	defer file.Close()

	relRaw := r.FormValue("path")
	if strings.TrimSpace(relRaw) == "" {
		relRaw = hdr.Filename
	}
	rel, err := cleanRelPath(relRaw)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if rel == "." {
		writeErr(w, http.StatusBadRequest, "path 需要包含文件名")
		return
	}
	remote := resolveRemote(home, rel)
	if parent := path.Dir(remote); parent != "/" && parent != "." {
		if err := sc.MkdirAll(parent); err != nil {
			writeErr(w, http.StatusBadGateway, "创建远端目录失败："+err.Error())
			return
		}
	}
	n, err := sc.Upload(remote, file)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "上传失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": rel, "size": n})
}

// handleDownloadFile：GET /api/v1/nodes/{id}/files/download?path=
func (s *Server) handleDownloadFile(w http.ResponseWriter, r *http.Request) {
	raw := r.URL.Query().Get("path")
	if strings.TrimSpace(raw) == "" {
		writeErr(w, http.StatusBadRequest, "缺少 path 参数")
		return
	}
	rel, err := cleanRelPath(raw)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if rel == "." {
		writeErr(w, http.StatusBadRequest, "不能下载目录")
		return
	}
	sc, home, cleanup, ok := s.openSFTP(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	defer cleanup()

	remote := resolveRemote(home, rel)
	info, err := sc.Stat(remote)
	if err != nil {
		if os.IsNotExist(err) {
			writeErr(w, http.StatusNotFound, "远端文件不存在")
			return
		}
		writeErr(w, http.StatusBadGateway, "查询远端文件失败："+err.Error())
		return
	}
	if info.IsDir() {
		writeErr(w, http.StatusBadRequest, "不能下载目录")
		return
	}
	disp := mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(rel)})
	if disp == "" {
		disp = "attachment"
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", disp)
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// 流式下载：sftp.File.WriteTo 直接写入响应。
	if _, err := sc.Download(remote, w); err != nil {
		// 响应头已发出，无法再改状态码，只能中断连接。
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		return
	}
}
