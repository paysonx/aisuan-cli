package collector

import (
	"context"
	"testing"
)

func TestAllOrderAndCount(t *testing.T) {
	all := All()
	if len(all) != 9 {
		t.Fatalf("All() returned %d collectors, want 9", len(all))
	}
	want := []string{"cpu", "memory", "disk", "network", "gpu", "bmc", "raid", "motherboard", "psu"}
	for i, name := range want {
		if all[i].Name() != name {
			t.Errorf("All()[%d].Name() = %q, want %q", i, all[i].Name(), name)
		}
	}
}

func TestByName(t *testing.T) {
	c, ok := ByName("cpu")
	if !ok || c.Name() != "cpu" {
		t.Errorf("ByName(cpu) = %v, %v; want ok=true, Name=cpu", c, ok)
	}
	if _, ok := ByName("nope"); ok {
		t.Errorf("ByName(nope) ok = true, want false")
	}
}

func TestRequiredTools(t *testing.T) {
	tools := RequiredTools()
	if !contains(tools, "lscpu") {
		t.Errorf("RequiredTools() missing lscpu")
	}
	seen := map[string]bool{}
	for _, x := range tools {
		if seen[x] {
			t.Errorf("RequiredTools() has duplicate %q", x)
		}
		seen[x] = true
	}
}

func TestRun(t *testing.T) {
	out, err := run(context.Background(), "echo", "hello")
	if err != nil || out != "hello" {
		t.Errorf("run(echo hello) = %q, %v; want hello, nil", out, err)
	}
	if _, err := run(context.Background(), "definitely-not-a-real-command-xyz"); err == nil {
		t.Errorf("run(missing) err = nil, want non-nil")
	}
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
