package contract

import (
	"strings"
	"testing"
)

func TestPhasesOrderedAndLabeled(t *testing.T) {
	ps := Phases()
	if len(ps) != 6 {
		t.Fatalf("期望 6 个分区，得到 %d", len(ps))
	}
	for i, p := range ps {
		if strings.Contains(string(p), "z") && p.Label() == string(p) {
			t.Errorf("分区 %s 缺少中文标签", p)
		}
		if i > 0 && p == ps[i-1] {
			t.Errorf("分区 %s 重复", p)
		}
	}
}

func TestDefaultTempGuard(t *testing.T) {
	g := DefaultTempGuard()
	if g.MaxCelsius != 85 || g.SampleSec != 2 {
		t.Fatalf("默认温度保护不符: %+v", g)
	}
}

func TestDefaultStressProfileSingleTool(t *testing.T) {
	p := DefaultStressProfile()
	if len(p.Tools) != 1 {
		t.Fatalf("默认组合必须只含单工具，得到 %d 个", len(p.Tools))
	}
	if p.Tools[0].Name != "gpuburn" || p.Tools[0].Duration != 1800 {
		t.Fatalf("默认工具不符: %+v", p.Tools[0])
	}
}

func TestVerdictValid(t *testing.T) {
	if !VerdictPass.Valid() || !VerdictFail.Valid() || !VerdictHold.Valid() {
		t.Fatal("合法结论被拒绝")
	}
	if Verdict("maybe").Valid() {
		t.Fatal("非法结论被接受")
	}
}
