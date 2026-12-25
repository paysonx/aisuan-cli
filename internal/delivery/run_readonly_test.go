package delivery

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestListRunDirsMissingBaseReturnsEmptyAndDoesNotCreate(t *testing.T) {
	root := t.TempDir()
	base := DeliveryBase(root, "node-01")

	dirs, err := ListRunDirs(root, "node-01")
	if err != nil {
		t.Fatalf("ListRunDirs() error = %v", err)
	}
	if dirs == nil {
		t.Errorf("ListRunDirs() = nil, want non-nil empty slice")
	}
	if len(dirs) != 0 {
		t.Errorf("len(ListRunDirs()) = %d, want 0", len(dirs))
	}
	if _, err := os.Stat(base); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stat base = %v, want os.ErrNotExist (read-only must not create)", err)
	}
}

func TestListRunDirsFiltersNonNumericAndSortsNumericDesc(t *testing.T) {
	root := t.TempDir()
	base := DeliveryBase(root, "node-01")
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"002", "010", "7", "abc", "1a", "run-9"} {
		if err := os.Mkdir(filepath.Join(base, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// 数字但非目录的文件应被忽略。
	if err := os.WriteFile(filepath.Join(base, "999"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	dirs, err := ListRunDirs(root, "node-01")
	if err != nil {
		t.Fatalf("ListRunDirs() error = %v", err)
	}
	want := []string{
		filepath.Join(base, "010"), // 10
		filepath.Join(base, "7"),   // 7
		filepath.Join(base, "002"), // 2
	}
	if !reflect.DeepEqual(dirs, want) {
		t.Errorf("ListRunDirs() = %v, want %v", dirs, want)
	}
}

func TestListRunDirsBaseIsFileReturnsPathError(t *testing.T) {
	root := t.TempDir()
	base := DeliveryBase(root, "node-01")
	if err := os.MkdirAll(filepath.Dir(base), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(base, []byte("not a dir"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := ListRunDirs(root, "node-01")
	if err == nil {
		t.Fatal("ListRunDirs() error = nil, want error for file base")
	}
	if !strings.Contains(err.Error(), base) {
		t.Errorf("error = %q, want it to contain base path %q", err, base)
	}
}

func TestListRunDirsUnreadableBaseReturnsPathError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root; permission denied is not enforced")
	}
	root := t.TempDir()
	base := DeliveryBase(root, "node-01")
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(base, 0o000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(base, 0o755)
	_, err := ListRunDirs(root, "node-01")
	if err == nil {
		t.Fatal("ListRunDirs() error = nil, want unreadable base error")
	}
	if !strings.Contains(err.Error(), base) {
		t.Errorf("error = %q, want it to contain base path %q", err, base)
	}
}
