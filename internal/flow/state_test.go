package flow

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"aisuan/internal/contract"
)

func TestStatePath(t *testing.T) {
	got := StatePath("/var/lib/aisuan", "node-01")
	want := filepath.Join("/var/lib/aisuan", "state", "delivery-node-01.json")
	if got != want {
		t.Fatalf("StatePath = %q, want %q", got, want)
	}
	// 非法字符不得逃出 state 目录。
	bad := StatePath("/var/lib/aisuan", "../../etc/passwd")
	if filepath.Dir(bad) != filepath.Join("/var/lib/aisuan", "state") {
		t.Fatalf("StatePath 未限制在 state 目录: %q", bad)
	}
}

func TestLoadStateMissingInitializes(t *testing.T) {
	root := t.TempDir()
	s, err := LoadState(root, "node-01")
	if err != nil {
		t.Fatalf("LoadState: %v", err)
	}
	if s.MachineID != "node-01" {
		t.Errorf("MachineID = %q, want node-01", s.MachineID)
	}
	if s.SchemaVersion == "" {
		t.Error("SchemaVersion 不应为空")
	}
	for _, p := range contract.Phases() {
		rec, ok := s.Phases[p]
		if !ok {
			t.Fatalf("缺少分区 %s", p)
		}
		if rec.Status != contract.PhasePending {
			t.Errorf("分区 %s 初始状态 = %q, want pending", p, rec.Status)
		}
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	root := t.TempDir()
	s, _ := LoadState(root, "node-02")
	MarkPhase(s, contract.PhasePrecheck, contract.PhaseDone, "工具齐全")
	MarkPhase(s, contract.PhaseCollect, contract.PhaseInProgress, "采集中")
	SetReview(s, contract.ReviewRecord{Verdict: contract.VerdictPass, Reviewer: "张三", Reason: "人工复核通过", ReviewedAt: "2026-12-22T12:00:00Z"})
	if err := SaveState(root, s); err != nil {
		t.Fatalf("SaveState: %v", err)
	}
	// 不应残留临时文件。
	entries, err := os.ReadDir(filepath.Join(root, "state"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "delivery-node-02.json" {
			t.Errorf("state 目录出现多余文件 %q", e.Name())
		}
	}
	got, err := LoadState(root, "node-02")
	if err != nil {
		t.Fatalf("LoadState: %v", err)
	}
	if got.Phases[contract.PhasePrecheck].Status != contract.PhaseDone {
		t.Errorf("precheck status = %q, want done", got.Phases[contract.PhasePrecheck].Status)
	}
	if got.Phases[contract.PhasePrecheck].Detail != "工具齐全" {
		t.Errorf("precheck detail = %q", got.Phases[contract.PhasePrecheck].Detail)
	}
	if got.Phases[contract.PhasePrecheck].EndedAt == "" {
		t.Error("done 分区应记录 EndedAt")
	}
	if got.Phases[contract.PhaseCollect].Status != contract.PhaseInProgress {
		t.Errorf("collect status = %q, want in_progress", got.Phases[contract.PhaseCollect].Status)
	}
	if got.Review == nil || got.Review.Reviewer != "张三" || got.Review.Verdict != contract.VerdictPass {
		t.Errorf("Review 往返不一致: %+v", got.Review)
	}
}

func TestNextPhase(t *testing.T) {
	s := NewState("node")
	// 空状态第一步是预检。
	p, ok := NextPhase(s)
	if !ok || p != contract.PhasePrecheck {
		t.Fatalf("NextPhase = %q,%v, want precheck,true", p, ok)
	}
	MarkPhase(s, contract.PhasePrecheck, contract.PhaseDone, "")
	p, ok = NextPhase(s)
	if !ok || p != contract.PhaseCollect {
		t.Fatalf("NextPhase = %q,%v, want collect,true", p, ok)
	}
	// 跳过后面的分区不影响：只看顺序上的第一个未完成分区。
	MarkPhase(s, contract.PhaseStressPrep, contract.PhaseDone, "")
	p, ok = NextPhase(s)
	if !ok || p != contract.PhaseCollect {
		t.Fatalf("NextPhase = %q,%v, want collect,true", p, ok)
	}
	for _, phase := range contract.Phases() {
		MarkPhase(s, phase, contract.PhaseDone, "")
	}
	if p, ok := NextPhase(s); ok || p != "" {
		t.Fatalf("全部完成时 NextPhase = %q,%v, want \"\",false", p, ok)
	}
	if p, ok := NextPhase(nil); ok || p != "" {
		t.Fatalf("nil 状态 NextPhase = %q,%v, want \"\",false", p, ok)
	}
}

func TestMarkPhaseOverrideAndRevert(t *testing.T) {
	s := NewState("node")
	MarkPhase(s, contract.PhaseCollect, contract.PhaseDone, "第一次")
	if s.Phases[contract.PhaseCollect].EndedAt == "" {
		t.Fatal("done 应写 EndedAt")
	}
	// 覆盖为 in_progress：清除结束时间，保留开始时间。
	started := s.Phases[contract.PhaseCollect].StartedAt
	MarkPhase(s, contract.PhaseCollect, contract.PhaseInProgress, "重跑")
	rec := s.Phases[contract.PhaseCollect]
	if rec.Status != contract.PhaseInProgress || rec.Detail != "重跑" {
		t.Fatalf("覆盖失败: %+v", rec)
	}
	if rec.EndedAt != "" {
		t.Errorf("in_progress 不应保留 EndedAt: %q", rec.EndedAt)
	}
	if rec.StartedAt != started {
		t.Errorf("StartedAt 被改写: %q -> %q", started, rec.StartedAt)
	}
	// 回退为 pending：清空时间与说明。
	MarkPhase(s, contract.PhaseCollect, contract.PhasePending, "")
	rec = s.Phases[contract.PhaseCollect]
	if rec.Status != contract.PhasePending || rec.StartedAt != "" || rec.EndedAt != "" || rec.Detail != "" {
		t.Errorf("回退 pending 失败: %+v", rec)
	}
	// 任意分区可标记（含未知分区覆盖）。
	MarkPhase(s, contract.PhaseReport, contract.PhaseSkipped, "人工跳过")
	if s.Phases[contract.PhaseReport].Status != contract.PhaseSkipped {
		t.Errorf("skipped 失败: %+v", s.Phases[contract.PhaseReport])
	}
	// nil 安全。
	MarkPhase(nil, contract.PhaseReport, contract.PhaseDone, "")
	SetReview(nil, contract.ReviewRecord{})
}

func TestLoadStateCorrupt(t *testing.T) {
	root := t.TempDir()
	path := StatePath(root, "node-x")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadState(root, "node-x"); err == nil {
		t.Fatal("损坏状态文件应返回错误")
	}
	if err := SaveState(root, nil); err == nil {
		t.Fatal("SaveState(nil) 应返回错误")
	}
	// 写失败路径（state 是普通文件）返回错误。
	blocked := t.TempDir()
	if err := os.WriteFile(filepath.Join(blocked, "state"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, _ := LoadState(blocked, "m")
	if err := SaveState(blocked, s); err == nil {
		t.Fatal("state 为文件时 SaveState 应失败")
	}
}

func TestLoadStateFillsMissingPhases(t *testing.T) {
	root := t.TempDir()
	path := StatePath(root, "node-y")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(map[string]any{
		"schema_version": "1.0",
		"machine_id":     "node-y",
		"phases":         map[string]any{"z1_precheck": map[string]any{"status": "done"}},
	})
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := LoadState(root, "node-y")
	if err != nil {
		t.Fatal(err)
	}
	if s.Phases[contract.PhasePrecheck].Status != contract.PhaseDone {
		t.Errorf("已有分区状态丢失: %+v", s.Phases[contract.PhasePrecheck])
	}
	for _, p := range contract.Phases() {
		if _, ok := s.Phases[p]; !ok {
			t.Errorf("缺少补全的分区 %s", p)
		}
	}
	if errors.Is(err, os.ErrNotExist) {
		t.Fatal("unexpected")
	}
}
