package flow

import (
	"os"
	"path/filepath"
	"testing"

	"aisuan/internal/contract"
)

func TestStatePath(t *testing.T) {
	got := StatePath("/var/lib/aisuan", "node-01")
	want := "/var/lib/aisuan/state/delivery-node-01.json"
	if got != want {
		t.Fatalf("StatePath = %q, want %q", got, want)
	}
}

func TestLoadStateMissingReturnsInitial(t *testing.T) {
	root := t.TempDir()
	st, err := LoadState(root, "m1")
	if err != nil {
		t.Fatalf("LoadState 缺文件应返回初始状态: %v", err)
	}
	if st == nil || st.MachineID != "m1" {
		t.Fatalf("初始状态 MachineID 错误: %+v", st)
	}
	phases := contract.Phases()
	if len(st.Phases) != len(phases) {
		t.Fatalf("初始状态应含 %d 个分区，got %d", len(phases), len(st.Phases))
	}
	for _, p := range phases {
		if rec := st.Phases[p]; rec.Status != contract.PhasePending {
			t.Fatalf("分区 %s 初始状态应为 pending，got %q", p, rec.Status)
		}
	}
	next, ok := NextPhase(st)
	if !ok || next != contract.PhasePrecheck {
		t.Fatalf("初始下一分区应为 precheck，got %q %v", next, ok)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	root := t.TempDir()
	st, err := LoadState(root, "m1")
	if err != nil {
		t.Fatal(err)
	}
	MarkPhase(st, contract.PhasePrecheck, contract.PhaseDone, "工具齐全")
	if err := SaveState(root, st); err != nil {
		t.Fatalf("SaveState: %v", err)
	}
	if _, err := os.Stat(StatePath(root, "m1")); err != nil {
		t.Fatalf("状态文件未生成: %v", err)
	}
	// 状态目录下不应残留临时文件。
	entries, err := os.ReadDir(filepath.Join(root, "state"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "delivery-m1.json" {
		t.Fatalf("状态目录内容异常: %v", entries)
	}
	loaded, err := LoadState(root, "m1")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.MachineID != "m1" {
		t.Fatalf("MachineID = %q", loaded.MachineID)
	}
	rec := loaded.Phases[contract.PhasePrecheck]
	if rec.Status != contract.PhaseDone || rec.Detail != "工具齐全" {
		t.Fatalf("往返后分区记录不一致: %+v", rec)
	}
	if rec.StartedAt == "" || rec.EndedAt == "" {
		t.Fatalf("往返后时间戳缺失: %+v", rec)
	}
}

func TestNextPhaseAndMarkPhase(t *testing.T) {
	root := t.TempDir()
	st, _ := LoadState(root, "m1")
	next, ok := NextPhase(st)
	if !ok || next != contract.PhasePrecheck {
		t.Fatalf("next = %q, %v", next, ok)
	}
	MarkPhase(st, contract.PhasePrecheck, contract.PhaseInProgress, "执行中")
	rec := st.Phases[contract.PhasePrecheck]
	if rec.StartedAt == "" || rec.EndedAt != "" {
		t.Fatalf("进行中不应写结束时间: %+v", rec)
	}
	MarkPhase(st, contract.PhasePrecheck, contract.PhaseDone, "完成")
	rec = st.Phases[contract.PhasePrecheck]
	if rec.EndedAt == "" {
		t.Fatalf("done 应写结束时间: %+v", rec)
	}
	if rec.StartedAt == "" {
		t.Fatalf("done 应保留开始时间: %+v", rec)
	}
	next, ok = NextPhase(st)
	if !ok || next != contract.PhaseCollect {
		t.Fatalf("precheck 完成后 next = %q", next)
	}
	// skipped 视为已完成，不阻塞流程。
	MarkPhase(st, contract.PhaseCollect, contract.PhaseSkipped, "无 GPU 跳过")
	next, ok = NextPhase(st)
	if !ok || next != contract.PhaseStressPrep {
		t.Fatalf("skipped 后 next = %q", next)
	}
	for _, p := range []contract.Phase{contract.PhaseStressPrep, contract.PhaseStress, contract.PhaseReview, contract.PhaseReport} {
		MarkPhase(st, p, contract.PhaseDone, "ok")
	}
	if _, ok := NextPhase(st); ok {
		t.Fatal("全部分区完成后 NextPhase 应返回 false")
	}
}

func TestSetReview(t *testing.T) {
	root := t.TempDir()
	st, _ := LoadState(root, "m1")
	r := contract.ReviewRecord{Verdict: contract.VerdictPass, Reviewer: "张三", Reason: "现场确认", ReviewedAt: "2026-12-22T10:00:00+08:00"}
	SetReview(st, r)
	if st.Review == nil || *st.Review != r {
		t.Fatalf("SetReview 未写入: %+v", st.Review)
	}
	r.Reviewer = "被修改"
	if st.Review.Reviewer == "被修改" {
		t.Fatal("SetReview 应保存副本而非引用")
	}
	if st.UpdatedAt == "" {
		t.Fatal("SetReview 应刷新 UpdatedAt")
	}
	if err := SaveState(root, st); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadState(root, "m1")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Review == nil || loaded.Review.Verdict != contract.VerdictPass || loaded.Review.Reviewer != "张三" {
		t.Fatalf("复核记录往返失败: %+v", loaded.Review)
	}
}

func TestLoadStateCorrupt(t *testing.T) {
	root := t.TempDir()
	path := StatePath(root, "m1")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not-json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadState(root, "m1"); err == nil {
		t.Fatal("损坏的状态文件应返回错误")
	}
}
