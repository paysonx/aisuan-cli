package delivery

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
)

// PackageEvidence 将 run 目录打包为 <run>/evidence-package.tar.gz，
// 包含 config-sheet.json、report.pdf、evidence-package.json、raw/、stress/ 等全部内容。
// 打包前校验三个核心文件与 raw/、stress/ 目录存在。
func PackageEvidence(run string) (string, error) {
	requiredFiles := []string{"config-sheet.json", "report.pdf", "evidence-package.json"}
	for _, name := range requiredFiles {
		p := filepath.Join(run, name)
		if !fileExists(p) {
			return "", fmt.Errorf("打包证据失败：%s 缺少必需文件 %s", run, name)
		}
	}
	for _, dir := range []string{RawDirName, StressDirName} {
		info, err := os.Stat(filepath.Join(run, dir))
		if err != nil || !info.IsDir() {
			return "", fmt.Errorf("打包证据失败：%s 缺少必需的 %s/ 目录", run, dir)
		}
	}
	if err := os.MkdirAll(filepath.Join(run, RawDirName), 0o755); err != nil {
		return "", err
	}

	archive := filepath.Join(run, EvidenceArchiveName)
	tmp, err := os.CreateTemp(run, ".evidence-*.tar.gz.tmp")
	if err != nil {
		return "", fmt.Errorf("创建证据包临时文件失败: %w", err)
	}
	tmpName := tmp.Name()
	defer func() {
		tmp.Close()
		os.Remove(tmpName)
	}()

	if err := writeTarGz(run, archive, tmpName, tmp); err != nil {
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("关闭证据包临时文件失败: %w", err)
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return "", fmt.Errorf("设置证据包权限失败: %w", err)
	}
	if err := os.Rename(tmpName, archive); err != nil {
		return "", fmt.Errorf("生成证据包 %s 失败: %w", archive, err)
	}
	return archive, nil
}

// writeTarGz 把 run 目录树写入 tar.gz，跳过证据包自身与临时文件。
func writeTarGz(run, archive, skipTemp string, w io.Writer) error {
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)

	err := filepath.Walk(run, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == archive || path == run || path == skipTemp {
			return nil
		}
		if filepath.Dir(path) == run && filepath.Base(path) == EvidenceArchiveName {
			return nil
		}
		rel, err := filepath.Rel(run, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "." || rel == "" {
			return nil
		}
		// 跳过正在写入的临时文件。
		if filepath.Dir(rel) == "." && filepath.Base(rel) == "." {
			return nil
		}
		mode := info.Mode()
		if !mode.IsRegular() && !mode.IsDir() {
			return nil // 跳过符号链接等特殊文件，避免逃逸。
		}
		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		hdr.Name = rel
		if mode.IsDir() {
			hdr.Name += "/"
		}
		hdr.Uid, hdr.Gid = 0, 0
		hdr.Uname, hdr.Gname = "", ""
		hdr.ModTime = info.ModTime().UTC().Truncate(1e9)
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if mode.IsRegular() {
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			_, err = io.Copy(tw, f)
			closeErr := f.Close()
			if err != nil {
				return err
			}
			if closeErr != nil {
				return closeErr
			}
		}
		return nil
	})
	if err != nil {
		tw.Close()
		gz.Close()
		return fmt.Errorf("打包证据失败: %w", err)
	}
	if err := tw.Close(); err != nil {
		gz.Close()
		return fmt.Errorf("关闭 tar 写入失败: %w", err)
	}
	if err := gz.Close(); err != nil {
		return fmt.Errorf("关闭 gzip 写入失败: %w", err)
	}
	return nil
}

// sortedKeys 返回 map 的有序键，供需要稳定输出的调用方使用。
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
