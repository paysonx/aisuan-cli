package stress

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

// DefaultConfigPath 是 aisuan 配置文件的默认路径。
const DefaultConfigPath = "/etc/aisuan/config.json"

// Config 是配置文件 JSON 的结构。
type Config struct {
	Tools map[string]string `json:"tools"`
}

// LoadConfig 读取并解析配置文件。
// 显式指定的配置文件不存在或内容非法时返回错误；
// 非显式（默认路径）配置文件不存在时忽略并返回空配置，但存在且内容非法时报错。
func LoadConfig(path string, explicit bool) (Config, error) {
	var cfg Config
	if path == "" {
		path = DefaultConfigPath
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if !explicit && errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return Config{}, fmt.Errorf("读取配置文件 %s 失败: %w", path, err)
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("解析配置文件 %s 失败: %w", path, err)
	}
	return cfg, nil
}
