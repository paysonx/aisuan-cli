package pdf

import (
	"strings"
	"testing"
)

func TestWrapLinesKeepsLatinWordsAndReconstructs(t *testing.T) {
	d, err := newPageDoc()
	if err != nil {
		t.Fatal(err)
	}
	// 型号词不可从中间折断。
	lines := d.wrapLines("NVIDIA GeForce RTX 5060 Ti", 7.0, 60)
	if len(lines) != 2 {
		t.Fatalf("want 2 lines, got %q", lines)
	}
	for _, ln := range lines {
		if strings.Contains(ln, "GeFor ") || strings.Contains(ln, "RTX 50") && strings.HasSuffix(ln, "RTX 50") {
			t.Fatalf("word split mid-token: %q", lines)
		}
	}
	if got := strings.Join(lines, " "); got != "NVIDIA GeForce RTX 5060 Ti" {
		t.Fatalf("tokens lost: %q", got)
	}
	// 不可分词整词保留（如物料号）。
	lines = d.wrapLines("VAM5UH64C32DG-CVARWM", 8.0, 200)
	if len(lines) != 1 || lines[0] != "VAM5UH64C32DG-CVARWM" {
		t.Fatalf("part number unexpectedly split: %q", lines)
	}
	// 超宽长版本号在点号处折行且不丢字符。
	lines = d.wrapLines("G005.0000.98.01", 7.0, 38)
	if got := strings.Join(lines, ""); got != "G005.0000.98.01" {
		t.Fatalf("version lost chars: %q", lines)
	}
	for _, ln := range lines {
		if d.measureWidth(ln, 7.0) > 38.5 {
			t.Fatalf("line overflow: %q width=%.1f", ln, d.measureWidth(ln, 7.0))
		}
	}
}

func TestWrapLinesBalancedAvoidsOrphansAndKeepsSpaces(t *testing.T) {
	d, err := newPageDoc()
	if err != nil {
		t.Fatal(err)
	}
	lines := d.wrapLinesBalanced("核心总数", 7.5, 22.5)
	if len(lines) != 2 || lines[0] != "核心" || lines[1] != "总数" {
		t.Fatalf("want balanced 核心/总数, got %q", lines)
	}
	lines = d.wrapLinesBalanced("不正常关机次数", 8.0, 20)
	if len(lines) != 4 {
		t.Fatalf("want 4 lines at width 20, got %q", lines)
	}
	for i, ln := range lines {
		if len([]rune(ln)) <= 1 && i == len(lines)-1 {
			t.Fatalf("orphan last line: %q", lines)
		}
	}
	lines = d.wrapLinesBalanced("AB CD EF", 8.0, 30)
	if got := strings.Join(lines, " "); got != "AB CD EF" {
		t.Fatalf("spaces lost: %q", lines)
	}
	lines = d.wrapLinesBalanced("SMART 测试结果", 8.0, 40)
	if got := strings.Join(lines, ""); got != "SMART测试结果" {
		t.Fatalf("tokens lost: %q", lines)
	}
	// 宽度充足时应原样返回单行。
	lines = d.wrapLinesBalanced("PCIe 最大", 7.0, 100)
	if len(lines) != 1 || lines[0] != "PCIe 最大" {
		t.Fatalf("single line unexpected: %q", lines)
	}
}
