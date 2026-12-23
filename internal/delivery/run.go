// Package delivery 管理交付运行目录：按机器分目录、run 序号递增，
// 并负责 JSON 读写与证据包（tar.gz）打包。
package delivery

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const (
	// StageCollect1 首次采集阶段目录名。
	StageCollect1 = "collect-1"
	// StageCollect2 二次采集阶段目录名。
	StageCollect2 = "collect-2"
	// StressDirName 压测产物子目录名。
	StressDirName = "stress"
	// RawDirName 原始输出子目录名。
	RawDirName = "raw"
	// EvidenceArchiveName 证据包归档文件名。
	EvidenceArchiveName = "evidence-package.tar.gz"
)

// ErrNoRun 表示该机器尚不存在任何交付运行目录。
var ErrNoRun = errors.New("该机器尚未创建交付运行目录")

// ErrRunNotFound 表示 --run 指定的运行目录不存在。
var ErrRunNotFound = errors.New("指定的运行目录不存在")

// sanitizeID 清洗用于路径的标识：只保留字母、数字、点、下划线与连字符。
func sanitizeID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return "unknown"
	}
	var b strings.Builder
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), ".")
	if out == "" {
		return "unknown"
	}
	return out
}

// DeliveryBase 返回某机器的交付运行根目录：<root>/delivery/<machineID>。
func DeliveryBase(root, machineID string) string {
	return filepath.Join(root, "delivery", sanitizeID(machineID))
}

// runNumbers 列出某机器目录下所有纯数字 run 目录的编号。
func runNumbers(base string) ([]int, error) {
	entries, err := os.ReadDir(base)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var nums []int
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		for _, r := range name {
			if r < '0' || r > '9' {
				name = ""
				break
			}
		}
		if name == "" {
			continue
		}
		n, err := strconv.Atoi(name)
		if err != nil || n <= 0 {
			continue
		}
		nums = append(nums, n)
	}
	return nums, nil
}

// parseRunNumber 返回纯数字目录名的数值；非纯数字或非正整数返回 ok=false。
func parseRunNumber(name string) (int, bool) {
	if name == "" {
		return 0, false
	}
	for _, r := range name {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(name)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

// ListRunDirs 列出 DeliveryBase(root, machineID) 下所有纯数字 run 目录的绝对路径，
// 按数字编号降序返回。base 不存在返回空切片、nil；读取错误返回含路径的错误。
// 只读：不创建目录、不调用 NewRunDir/LatestRun。
func ListRunDirs(root, machineID string) ([]string, error) {
	base := DeliveryBase(root, machineID)
	entries, err := os.ReadDir(base)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []string{}, nil
		}
		return nil, fmt.Errorf("读取交付目录 %s 失败: %w", base, err)
	}
	dirs := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if _, ok := parseRunNumber(name); !ok {
			continue
		}
		dirs = append(dirs, filepath.Join(base, name))
	}
	sort.Slice(dirs, func(i, j int) bool {
		ni, _ := parseRunNumber(filepath.Base(dirs[i]))
		nj, _ := parseRunNumber(filepath.Base(dirs[j]))
		if ni != nj {
			return ni > nj
		}
		return dirs[i] > dirs[j]
	})
	return dirs, nil
}

// NewRunDir 在 <root>/delivery/<machineID>/ 下创建下一个递增序号的 run 目录
// （如 001、002），并初始化 raw/、stress/、collect-1/、collect-2/ 等子目录。
func NewRunDir(root, machineID string) (string, error) {
	base := DeliveryBase(root, machineID)
	if err := os.MkdirAll(base, 0o755); err != nil {
		return "", fmt.Errorf("创建交付目录 %s 失败: %w", base, err)
	}
	nums, err := runNumbers(base)
	if err != nil {
		return "", fmt.Errorf("读取交付目录 %s 失败: %w", base, err)
	}
	next := 1
	for _, n := range nums {
		if n >= next {
			next = n + 1
		}
	}
	for {
		dir := filepath.Join(base, fmt.Sprintf("%03d", next))
		err := os.Mkdir(dir, 0o755)
		if err == nil {
			for _, sub := range []string{
				RawDirName, StressDirName,
				filepath.Join(StageCollect1, RawDirName),
				filepath.Join(StageCollect2, RawDirName),
			} {
				if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
					return "", fmt.Errorf("初始化运行目录 %s 失败: %w", dir, err)
				}
			}
			return dir, nil
		}
		if errors.Is(err, os.ErrExist) {
			// 并发创建冲突：顺延序号重试。
			next++
			continue
		}
		return "", fmt.Errorf("创建运行目录 %s 失败: %w", dir, err)
	}
}

// LatestRun 返回该机器序号最大的 run 目录；不存在时返回 ErrNoRun。
func LatestRun(root, machineID string) (string, error) {
	base := DeliveryBase(root, machineID)
	nums, err := runNumbers(base)
	if err != nil {
		return "", fmt.Errorf("读取交付目录 %s 失败: %w", base, err)
	}
	if len(nums) == 0 {
		return "", ErrNoRun
	}
	max := 0
	for _, n := range nums {
		if n > max {
			max = n
		}
	}
	return filepath.Join(base, fmt.Sprintf("%03d", max)), nil
}

// ResolveRun 解析用户指定的运行目录：
//   - 空串：返回最近一次运行目录（见 LatestRun）；
//   - 纯数字（如 "2"、"002"）：返回该机器下对应编号的运行目录；
//   - 已存在的目录路径：直接使用；
//   - 相对名称（如 "002" 已由数字分支覆盖，其他名称按 base/<name> 查找）。
//
// 均要求目标目录真实存在，否则返回包装 ErrRunNotFound 的错误。
func ResolveRun(root, machineID, spec string) (string, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return LatestRun(root, machineID)
	}
	if filepath.IsAbs(spec) {
		info, err := os.Stat(spec)
		if err != nil || !info.IsDir() {
			return "", fmt.Errorf("运行目录 %q 不存在或不是目录: %w", spec, ErrRunNotFound)
		}
		return filepath.Clean(spec), nil
	}
	base := DeliveryBase(root, machineID)
	if n, err := strconv.Atoi(spec); err == nil {
		if n <= 0 {
			return "", fmt.Errorf("运行编号 %q 无效（必须为正整数）: %w", spec, ErrRunNotFound)
		}
		dir := filepath.Join(base, fmt.Sprintf("%03d", n))
		if info, serr := os.Stat(dir); serr == nil && info.IsDir() {
			return dir, nil
		}
		return "", fmt.Errorf("运行编号 %q 不存在: %w", spec, ErrRunNotFound)
	}
	if name := sanitizeID(spec); name == spec {
		dir := filepath.Join(base, name)
		if info, serr := os.Stat(dir); serr == nil && info.IsDir() {
			return dir, nil
		}
	}
	return "", fmt.Errorf("无法定位运行目录 %q: %w", spec, ErrRunNotFound)
}

// CollectDir 返回 run 目录下指定采集阶段的路径；stage 只允许 collect-1/collect-2。
func CollectDir(run, stage string) string {
	if stage != StageCollect1 && stage != StageCollect2 {
		return ""
	}
	return filepath.Join(run, stage)
}
