package report

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// humanizeBytes 把字节数值人性化为 1000 进制单位（B/KB/MB/GB/TB）。
// 接受 float64、json.Number、int64 或数字字符串；解析失败时回退为 %v 文本。
func humanizeBytes(value any) string {
	var n float64
	switch v := value.(type) {
	case float64:
		n = v
	case json.Number:
		f, err := v.Float64()
		if err != nil {
			return fmt.Sprintf("%v", value)
		}
		n = f
	case int64:
		n = float64(v)
	case int:
		n = float64(v)
	case string:
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return fmt.Sprintf("%v", value)
		}
		n = f
	default:
		return fmt.Sprintf("%v", value)
	}
	units := []struct {
		threshold float64
		suffix    string
	}{
		{1e12, "TB"},
		{1e9, "GB"},
		{1e6, "MB"},
		{1e3, "KB"},
		{0, "B"},
	}
	for _, u := range units {
		if n >= u.threshold {
			if u.suffix == "B" {
				return fmt.Sprintf("%.0f B", n)
			}
			text := fmt.Sprintf("%.2f", n/u.threshold)
			text = strings.TrimRight(strings.TrimRight(text, "0"), ".")
			return text + " " + u.suffix
		}
	}
	return fmt.Sprintf("%.0f B", n)
}

// FormatTimeCN 把 RFC3339 时间字符串格式化为中文时间（保持原时区偏移，不转本地时区）。
// 解析失败或空串时原样返回。
func FormatTimeCN(s string) string {
	if strings.TrimSpace(s) == "" {
		return s
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s
	}
	return t.Format("2006年01月02日 15:04:05")
}
