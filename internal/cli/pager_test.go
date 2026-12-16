package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestPaginatePromptsAndQuits(t *testing.T) {
	var buf bytes.Buffer
	paginate(&buf, strings.NewReader("\nq\n"), "L1\nL2\nL3\nL4\nL5\nL6\n", 2)
	out := buf.String()
	for _, want := range []string{"L1", "L2", "L3", "L4", "按 Enter 下一页"} {
		if !strings.Contains(out, want) {
			t.Errorf("paginate output missing %q:\n%s", want, out)
		}
	}
	for _, forbid := range []string{"L5", "L6"} {
		if strings.Contains(out, forbid) {
			t.Errorf("paginate should stop after q, but found %q:\n%s", forbid, out)
		}
	}
	if got := strings.Count(out, "按 Enter 下一页"); got != 2 {
		t.Errorf("prompt count = %d, want 2:\n%s", got, out)
	}
}

func TestPaginateFitsSinglePage(t *testing.T) {
	var buf bytes.Buffer
	text := "L1\nL2\n"
	paginate(&buf, strings.NewReader(""), text, 5)
	if buf.String() != text {
		t.Errorf("single-page output = %q, want %q", buf.String(), text)
	}
	if strings.Contains(buf.String(), "按 Enter 下一页") {
		t.Errorf("single-page output should not show a prompt:\n%s", buf.String())
	}
}

func TestPaginateContinuesWithEnter(t *testing.T) {
	var buf bytes.Buffer
	paginate(&buf, strings.NewReader("\n\n"), "L1\nL2\nL3\nL4\nL5\n", 2)
	out := buf.String()
	for _, want := range []string{"L1", "L2", "L3", "L4", "L5"} {
		if !strings.Contains(out, want) {
			t.Errorf("paginate output missing %q:\n%s", want, out)
		}
	}
	if got := strings.Count(out, "按 Enter 下一页"); got != 2 {
		t.Errorf("prompt count = %d, want 2 (not after last page):\n%s", got, out)
	}
}

func TestWritePagedOutputNonTTY(t *testing.T) {
	var buf bytes.Buffer
	text := "L1\nL2\nL3\n"
	writePagedOutput(&buf, strings.NewReader("q\n"), text, false)
	if buf.String() != text {
		t.Errorf("non-TTY output = %q, want full text %q", buf.String(), text)
	}
}
