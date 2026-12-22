// Package flow 维护交付流程的共享状态文件（CLI 与 TUI 共用）。
// 这是 Track B 开发期按冻结接口约定提供的同签名实现，集成时以 Track A 版本为准。
package flow

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"aisuan/internal/contract"
)

// schemaVersion 是交付状态文件的格式版本。
const schemaVersion = "1"

// StatePath 返回交付状态文件路径：<root>/state/delivery-<machineID>.json。
func StatePath(root, machineID string) string {
	return filepath.Join(root, "state", "delivery-"+machineID+".json")
}

// initial 构造全分区 pending 的初始状态。
func initial(machineID string) *contract.DeliveryState {
	st := &contract.DeliveryState{
		SchemaVersion: schemaVersion,
		MachineID:     machineID,
		Phases:        make(map[contract.Phase]contract.PhaseRecord, len(contract.Phases())),
	}
	for _, p := range contract.Phases() {
		st.Phases[p] = contract.PhaseRecord{Status: contract.PhasePending}
	}
	return st
}

// ensure 补齐 schema 版本、机器标识与缺失分区，保证旧文件可读。
func ensure(st *contract.DeliveryState, machineID string) {
	if st.SchemaVersion == "" {
		st.SchemaVersion = schemaVersion
	}
	if st.MachineID == "" {
		st.MachineID = machineID
	}
	if st.Phases == nil {
		st.Phases = map[contract.Phase]contract.PhaseRecord{}
	}
	for _, p := range contract.Phases() {
		if rec, ok := st.Phases[p]; !ok || rec.Status == "" {
			rec.Status = contract.PhasePending
			st.Phases[p] = rec
		}
	}
}

// LoadState 读取机器交付状态；状态文件不存在时返回初始空状态（全部分区 pending）。
// 文件存在但无法解析时返回错误，不静默覆盖坏文件。
func LoadState(root, machineID string) (*contract.DeliveryState, error) {
	path := StatePath(root, machineID)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return initial(machineID), nil
		}
		return nil, fmt.Errorf("读取交付状态文件 %s 失败: %w", path, err)
	}
	var st contract.DeliveryState
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, fmt.Errorf("解析交付状态文件 %s 失败: %w", path, err)
	}
	ensure(&st, machineID)
	return &st, nil
}

// SaveState 以同目录临时文件 + rename 原子写入交付状态文件。
func SaveState(root string, s *contract.DeliveryState) error {
	if s == nil {
		return errors.New("交付状态不能为空")
	}
	if s.MachineID == "" {
		return errors.New("交付状态缺少机器标识")
	}
	if s.SchemaVersion == "" {
		s.SchemaVersion = schemaVersion
	}
	ensure(s, s.MachineID)
	path := StatePath(root, s.MachineID)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建交付状态目录 %s 失败: %w", dir, err)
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
	cleanup := func() { _ = os.Remove(tmpName) }
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("写入交付状态临时文件失败: %w", err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("设置交付状态文件权限失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return fmt.Errorf("关闭交付状态临时文件失败: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return fmt.Errorf("原子替换交付状态文件 %s 失败: %w", path, err)
	}
	return nil
}

// NextPhase 返回按顺序的第一个未完成分区（pending/in_progress）；done 与 skipped 视为已走过。
// 全部分区完成时返回 ("", false)。
func NextPhase(s *contract.DeliveryState) (contract.Phase, bool) {
	if s == nil {
		return "", false
	}
	for _, p := range contract.Phases() {
		rec, ok := s.Phases[p]
		if !ok || (rec.Status != contract.PhaseDone && rec.Status != contract.PhaseSkipped) {
			return p, true
		}
	}
	return "", false
}

// MarkPhase 记录分区状态与说明并刷新时间戳：
// 首次进入非 pending 时写 started_at，done/skipped 时写 ended_at；更新 updated_at。
func MarkPhase(s *contract.DeliveryState, p contract.Phase, st contract.PhaseStatus, detail string) {
	if s == nil {
		return
	}
	if s.Phases == nil {
		s.Phases = map[contract.Phase]contract.PhaseRecord{}
	}
	now := time.Now().Format(time.RFC3339)
	rec := s.Phases[p]
	if rec.Status == "" && st != contract.PhasePending && rec.StartedAt == "" {
		rec.StartedAt = now
	}
	if st != contract.PhasePending && rec.StartedAt == "" {
		rec.StartedAt = now
	}
	rec.Status = st
	rec.Detail = detail
	if st == contract.PhaseDone || st == contract.PhaseSkipped {
		rec.EndedAt = now
	}
	s.Phases[p] = rec
	s.Touch(time.Now())
}

// SetReview 写入人工复核记录（保存副本）并刷新 updated_at。
func SetReview(s *contract.DeliveryState, r contract.ReviewRecord) {
	if s == nil {
		return
	}
	cp := r
	s.Review = &cp
	s.Touch(time.Now())
}
