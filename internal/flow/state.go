// Package flow 管理六分区交付状态：加载、原子保存、下一步计算与分区标记。
// CLI 与 TUI 共用同一份 DeliveryState 文件（见 contract.Phase）。
package flow

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"aisuan/internal/contract"
)

// SchemaVersion 是交付状态文件当前的结构版本。
const SchemaVersion = "1.0"

// StatePath 返回交付状态文件路径：
// <root>/state/delivery-<machineID>.json。machineID 会被规范化，避免路径穿越。
func StatePath(root, machineID string) string {
	return filepath.Join(root, "state", "delivery-"+sanitizeMachineID(machineID)+".json")
}

// sanitizeMachineID 仅保留字母、数字、点、下划线与连字符，其余替换为下划线。
func sanitizeMachineID(id string) string {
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

// NewState 返回已初始化的空交付状态：六分区全部 pending。
func NewState(machineID string) *contract.DeliveryState {
	phases := make(map[contract.Phase]contract.PhaseRecord, len(contract.Phases()))
	for _, p := range contract.Phases() {
		phases[p] = contract.PhaseRecord{Status: contract.PhasePending}
	}
	return &contract.DeliveryState{
		SchemaVersion: SchemaVersion,
		MachineID:     machineID,
		Phases:        phases,
		UpdatedAt:     nowRFC3339(),
	}
}

// nowRFC3339 是当前时间的 RFC3339 文本（测试可替换）。
var nowRFC3339 = func() string { return time.Now().Format(time.RFC3339) }

// LoadState 读取并校验交付状态。
// 状态文件不存在时返回已初始化的空状态（Phases 全 pending，MachineID 填 machineID）；
// 文件损坏或不可读时返回错误。
func LoadState(root, machineID string) (*contract.DeliveryState, error) {
	path := StatePath(root, machineID)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return NewState(machineID), nil
		}
		return nil, fmt.Errorf("读取交付状态 %s 失败: %w", path, err)
	}
	var s contract.DeliveryState
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("交付状态文件 %s 损坏: %w", path, err)
	}
	if s.SchemaVersion == "" {
		s.SchemaVersion = SchemaVersion
	}
	if s.MachineID == "" {
		s.MachineID = machineID
	}
	if s.Phases == nil {
		s.Phases = map[contract.Phase]contract.PhaseRecord{}
	}
	// 补全缺失分区为 pending，保证读取后六分区齐全。
	for _, p := range contract.Phases() {
		rec := s.Phases[p]
		if rec.Status == "" {
			rec.Status = contract.PhasePending
		}
		s.Phases[p] = rec
	}
	return &s, nil
}

// SaveState 以同目录临时文件 + rename 原子写入交付状态。
func SaveState(root string, s *contract.DeliveryState) error {
	if s == nil {
		return errors.New("保存交付状态失败：状态不能为空")
	}
	if s.SchemaVersion == "" {
		s.SchemaVersion = SchemaVersion
	}
	if s.Phases == nil {
		s.Phases = map[contract.Phase]contract.PhaseRecord{}
	}
	for _, p := range contract.Phases() {
		rec := s.Phases[p]
		if rec.Status == "" {
			rec.Status = contract.PhasePending
		}
		s.Phases[p] = rec
	}
	s.Touch(time.Now())

	dir := filepath.Join(root, "state")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建状态目录 %s 失败: %w", dir, err)
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化交付状态失败: %w", err)
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".delivery-*.tmp")
	if err != nil {
		return fmt.Errorf("创建交付状态临时文件失败: %w", err)
	}
	tmpName := tmp.Name()
	defer func() {
		tmp.Close()
		os.Remove(tmpName)
	}()
	if err := tmp.Chmod(0o644); err != nil {
		return fmt.Errorf("设置交付状态文件权限失败: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf("写入交付状态临时文件失败: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("同步交付状态临时文件失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("关闭交付状态临时文件失败: %w", err)
	}
	target := StatePath(root, s.MachineID)
	if err := os.Rename(tmpName, target); err != nil {
		return fmt.Errorf("替换交付状态文件 %s 失败: %w", target, err)
	}
	return nil
}

// NextPhase 返回按契约顺序的第一个未完成分区（状态不是 done）。
// 六分区全部 done 时返回 ("", false)。
func NextPhase(s *contract.DeliveryState) (contract.Phase, bool) {
	if s == nil {
		return "", false
	}
	for _, p := range contract.Phases() {
		if s.Phases[p].Status != contract.PhaseDone {
			return p, true
		}
	}
	return "", false
}

// MarkPhase 标记一个分区的状态与说明，允许回退或覆盖任意分区。
// 首次进入非 pending 状态时记录 StartedAt；done/skipped 记录 EndedAt；
// 回退为 pending 时清空时间与说明。
func MarkPhase(s *contract.DeliveryState, p contract.Phase, st contract.PhaseStatus, detail string) {
	if s == nil {
		return
	}
	if s.Phases == nil {
		s.Phases = map[contract.Phase]contract.PhaseRecord{}
	}
	rec := s.Phases[p]
	now := nowRFC3339()
	switch st {
	case contract.PhasePending:
		rec.StartedAt = ""
		rec.EndedAt = ""
	case contract.PhaseDone, contract.PhaseSkipped:
		if rec.StartedAt == "" {
			rec.StartedAt = now
		}
		rec.EndedAt = now
	default:
		if rec.StartedAt == "" {
			rec.StartedAt = now
		}
		rec.EndedAt = ""
	}
	rec.Status = st
	rec.Detail = detail
	s.Phases[p] = rec
	s.Touch(time.Now())
}

// SetReview 写入人工复核结论，并刷新状态更新时间。
func SetReview(s *contract.DeliveryState, r contract.ReviewRecord) {
	if s == nil {
		return
	}
	s.Review = &r
	s.Touch(time.Now())
}
