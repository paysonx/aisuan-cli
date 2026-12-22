package server

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const (
	maxReportBytes   = 512 << 20 // 报告证据包上限 512 MiB
	maxManifestBytes = 8 << 20   // evidence-package.json 上限 8 MiB
	maxArchiveFiles  = 200000    // 归档条目数上限，防 tar 炸弹式元数据
)

type reportEntry struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

type reportManifest struct {
	Entries            []reportEntry   `json:"entries"`
	FileCount          int             `json:"file_count"`
	TotalBytes         int64           `json:"total_bytes"`
	HasEvidencePackage bool            `json:"has_evidence_package"`
	EvidencePackage    json.RawMessage `json:"evidence_package,omitempty"`
}

// inspectReportArchive 校验 tar.gz 合法性并生成清单。
// 规则：必须是合法 gzip + tar；条目路径不得为绝对路径或包含 .. 越界；
// 若包含 evidence-package.json，则其内容必须是合法 JSON（并计入清单摘要）。
func inspectReportArchive(filePath string) ([]byte, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("打开归档文件失败: %w", err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, errors.New("不是合法的 gzip/tar.gz 文件")
	}
	defer gz.Close()

	manifest := reportManifest{Entries: []reportEntry{}}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, errors.New("tar.gz 归档损坏：" + err.Error())
		}
		if manifest.FileCount >= maxArchiveFiles {
			return nil, errors.New("归档条目数过多")
		}
		name := hdr.Name
		if name == "" || strings.ContainsRune(name, '\x00') {
			return nil, errors.New("归档包含非法条目名")
		}
		clean := path.Clean(strings.ReplaceAll(name, "\\", "/"))
		if strings.HasPrefix(name, "/") || clean == ".." || strings.HasPrefix(clean, "../") {
			return nil, fmt.Errorf("归档包含越界路径：%s", name)
		}
		if hdr.Typeflag == tar.TypeDir {
			continue
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			// 仅允许普通文件与目录（不跟随链接/设备，避免归档语义歧义）。
			return nil, fmt.Errorf("归档包含不支持的条目类型：%s", name)
		}
		if hdr.Size < 0 {
			return nil, fmt.Errorf("归档条目大小非法：%s", name)
		}
		manifest.FileCount++
		manifest.TotalBytes += hdr.Size
		manifest.Entries = append(manifest.Entries, reportEntry{Name: clean, Size: hdr.Size})

		if path.Base(clean) == "evidence-package.json" {
			if hdr.Size > maxManifestBytes {
				return nil, errors.New("evidence-package.json 过大")
			}
			data, err := io.ReadAll(io.LimitReader(tr, maxManifestBytes+1))
			if err != nil {
				return nil, errors.New("读取 evidence-package.json 失败：" + err.Error())
			}
			if int64(len(data)) > maxManifestBytes {
				return nil, errors.New("evidence-package.json 过大")
			}
			var parsed json.RawMessage
			if err := json.Unmarshal(data, &parsed); err != nil {
				return nil, errors.New("evidence-package.json 不是合法 JSON")
			}
			var probe any
			if err := json.Unmarshal(data, &probe); err != nil {
				return nil, errors.New("evidence-package.json 不是合法 JSON")
			}
			manifest.EvidencePackage = json.RawMessage(compactJSON(data))
			manifest.HasEvidencePackage = true
		}
	}
	out, err := json.Marshal(manifest)
	if err != nil {
		return nil, fmt.Errorf("生成报告清单失败: %w", err)
	}
	return out, nil
}

// compactJSON 压缩 JSON 空白（保留数值原样）。
func compactJSON(b []byte) []byte {
	var buf bytes.Buffer
	if err := json.Compact(&buf, b); err != nil {
		return b
	}
	return buf.Bytes()
}

// sanitizeReportFilename 清理客户端提供的文件名，仅保留基础名与安全字符。
func sanitizeReportFilename(name string) string {
	name = strings.TrimSpace(name)
	name = strings.ReplaceAll(name, "\\", "/")
	name = path.Base(name)
	if name == "" || name == "." || name == "/" {
		return "report.tar.gz"
	}
	var b strings.Builder
	for _, r := range name {
		switch {
		case r < 0x20 || r == 0x7f:
			continue
		case r == '/' || r == '\\' || r == '"' || r == '\'' || r == '\r' || r == '\n':
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" || out == "." || out == ".." {
		return "report.tar.gz"
	}
	rs := []rune(out)
	if len(rs) > 200 {
		out = string(rs[len(rs)-200:])
	}
	return out
}

func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

// handleUploadReport：POST /api/v1/reports（multipart：machine_id, file）
func (s *Server) handleUploadReport(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxReportBytes+8<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		writeErr(w, http.StatusBadRequest, "需要 multipart/form-data 请求："+err.Error())
		return
	}
	var (
		machineID  string
		filename   string
		tempPath   string
		size       int64
		fileSeen   bool
		maxErrSeen bool
	)
	cleanupTemp := func() {
		if tempPath != "" {
			_ = os.Remove(tempPath)
			tempPath = ""
		}
	}
	defer cleanupTemp()

	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeErr(w, http.StatusRequestEntityTooLarge, "报告证据包过大")
				return
			}
			writeErr(w, http.StatusBadRequest, "读取 multipart 请求失败："+err.Error())
			return
		}
		name := part.FormName()
		switch name {
		case "machine_id":
			buf, err := io.ReadAll(io.LimitReader(part, 512))
			_ = part.Close()
			if err != nil {
				writeErr(w, http.StatusBadRequest, "读取 machine_id 失败")
				return
			}
			machineID = strings.TrimSpace(string(buf))
		case "file":
			if fileSeen {
				_ = part.Close()
				writeErr(w, http.StatusBadRequest, "一次只能上传一个报告文件")
				return
			}
			fileSeen = true
			filename = sanitizeReportFilename(part.FileName())
			tmp, err := os.CreateTemp(s.store.ReportsDir(), "upload-*.tmp")
			if err != nil {
				_ = part.Close()
				writeErr(w, http.StatusInternalServerError, "创建归档临时文件失败")
				return
			}
			tempPath = tmp.Name()
			_ = tmp.Chmod(0o600)
			n, copyErr := io.Copy(tmp, io.LimitReader(part, maxReportBytes+1))
			closeErr := tmp.Close()
			_ = part.Close()
			if copyErr != nil {
				var maxErr *http.MaxBytesError
				if errors.As(copyErr, &maxErr) || n > maxReportBytes {
					maxErrSeen = true
				}
				writeErr(w, http.StatusBadRequest, "读取报告文件失败："+copyErr.Error())
				return
			}
			if closeErr != nil {
				writeErr(w, http.StatusInternalServerError, "写入归档临时文件失败")
				return
			}
			if n > maxReportBytes {
				maxErrSeen = true
				writeErr(w, http.StatusRequestEntityTooLarge, "报告证据包过大")
				return
			}
			if n == 0 {
				writeErr(w, http.StatusBadRequest, "报告文件不能为空")
				return
			}
			size = n
		default:
			_, _ = io.Copy(io.Discard, io.LimitReader(part, 1<<20))
			_ = part.Close()
		}
	}
	_ = maxErrSeen
	if !fileSeen || tempPath == "" {
		writeErr(w, http.StatusBadRequest, "缺少报告文件字段 file")
		return
	}
	if machineID == "" {
		writeErr(w, http.StatusBadRequest, "machine_id 不能为空")
		return
	}
	if filename == "" {
		filename = "report.tar.gz"
	}
	manifest, err := inspectReportArchive(tempPath)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	// 归档入库：先落盘为不可猜测的最终文件名，再写 SQLite 记录。
	finalName := "report-" + fmt.Sprintf("%d", time.Now().UnixNano()) + "-" + randomHex(8) + ".tar.gz"
	finalPath := filepath.Join(s.store.ReportsDir(), finalName)
	if err := os.Rename(tempPath, finalPath); err != nil {
		writeErr(w, http.StatusInternalServerError, "归档报告文件失败")
		return
	}
	tempPath = ""
	_ = os.Chmod(finalPath, 0o600)
	rep, err := s.store.SaveReport(machineID, filename, size, manifest, finalPath)
	if err != nil {
		_ = os.Remove(finalPath)
		writeErr(w, http.StatusInternalServerError, "记录报告元数据失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// handleListReports：GET /api/v1/reports
func (s *Server) handleListReports(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListReports()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询报告列表失败："+err.Error())
		return
	}
	if list == nil {
		list = []Report{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"reports": list})
}

// handleGetReport：GET /api/v1/reports/{id}
func (s *Server) handleGetReport(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusBadRequest, "报告 ID 不合法")
		return
	}
	rep, err := s.store.GetReport(id)
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "报告不存在")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询报告失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// handleDownloadReport：GET /api/v1/reports/{id}/download
func (s *Server) handleDownloadReport(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusBadRequest, "报告 ID 不合法")
		return
	}
	rep, err := s.store.GetReport(id)
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "报告不存在")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询报告失败："+err.Error())
		return
	}
	f, err := os.Open(rep.StoredPath)
	if err != nil {
		if os.IsNotExist(err) {
			writeErr(w, http.StatusNotFound, "归档文件已丢失")
			return
		}
		writeErr(w, http.StatusInternalServerError, "打开归档文件失败")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取归档文件信息失败")
		return
	}
	disp := mime.FormatMediaType("attachment", map[string]string{"filename": rep.Filename})
	if disp == "" {
		disp = "attachment"
	}
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", disp)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, rep.Filename, info.ModTime(), f)
}
