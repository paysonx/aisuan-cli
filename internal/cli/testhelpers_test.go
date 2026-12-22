package cli

import (
	"os"
	"path/filepath"
)

// writeJSONFile 在测试中写入临时文件（自动创建父目录）。
func writeJSONFile(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}
