package delivery

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewRunDirSequenceAndLayout(t *testing.T) {
	root := t.TempDir()
	r1, err := NewRunDir(root, "node-01")
	if err != nil {
		t.Fatal(err)
	}
	want1 := filepath.Join(root, "delivery", "node-01", "001")
	if r1 != want1 {
		t.Fatalf("first run = %s, want %s", r1, want1)
	}
	for _, sub := range []string{"raw", "stress", "collect-1", "collect-1/raw", "collect-2", "collect-2/raw"} {
		info, err := os.Stat(filepath.Join(r1, sub))
		if err != nil || !info.IsDir() {
			t.Errorf("run 目录缺少子目录 %s: %v", sub, err)
		}
	}
	r2, err := NewRunDir(root, "node-01")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, "delivery", "node-01", "002"); r2 != want {
		t.Fatalf("second run = %s, want %s", r2, want)
	}
	// 其它机器独立编号。
	other, err := NewRunDir(root, "node-02")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, "delivery", "node-02", "001"); other != want {
		t.Fatalf("other machine run = %s, want %s", other, want)
	}
	// 最近 run 应为 002。
	latest, err := LatestRun(root, "node-01")
	if err != nil {
		t.Fatal(err)
	}
	if latest != r2 {
		t.Fatalf("LatestRun = %s, want %s", latest, r2)
	}
}

func TestNewRunDirSanitizesMachineIDAndIgnoresNonNumericDirs(t *testing.T) {
	root := t.TempDir()
	// 预先放置非数字目录与嵌套垃圾，不应影响编号。
	base := filepath.Join(root, "delivery", "node-x")
	if err := os.MkdirAll(filepath.Join(base, "tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(base, "abc"), 0o755); err != nil {
		t.Fatal(err)
	}
	run, err := NewRunDir(root, "node/x")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(run, filepath.Join("delivery", "node_x", "001")) {
		t.Fatalf("machineID 未清洗或编号异常: %s", run)
	}
	// 已存在 001 时继续 002（通过已建数字目录判断）。
	run2, err := NewRunDir(root, "node/x")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(run2) != "002" {
		t.Fatalf("second run basename = %s, want 002", filepath.Base(run2))
	}
}

func TestLatestRunNoRuns(t *testing.T) {
	root := t.TempDir()
	if _, err := LatestRun(root, "fresh"); !errors.Is(err, ErrNoRun) {
		t.Fatalf("LatestRun error = %v, want ErrNoRun", err)
	}
}

func TestCollectDir(t *testing.T) {
	if got := CollectDir("/run/001", StageCollect1); got != filepath.Join("/run/001", "collect-1") {
		t.Errorf("CollectDir collect-1 = %s", got)
	}
	if got := CollectDir("/run/001", StageCollect2); got != filepath.Join("/run/001", "collect-2") {
		t.Errorf("CollectDir collect-2 = %s", got)
	}
	if got := CollectDir("/run/001", "bogus"); got != "" {
		t.Errorf("CollectDir invalid stage = %q, want empty", got)
	}
}

func TestWriteReadJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "data.json")
	type payload struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	}
	in := payload{Name: "硬件", Count: 9}
	if err := WriteJSON(path, in); err != nil {
		t.Fatal(err)
	}
	var out payload
	if err := ReadJSON(path, &out); err != nil {
		t.Fatal(err)
	}
	if out != in {
		t.Fatalf("roundtrip = %+v, want %+v", out, in)
	}
	// 不存在的文件返回错误。
	if err := ReadJSON(filepath.Join(dir, "nope.json"), &out); err == nil {
		t.Error("读取不存在文件应返回错误")
	}
	// 损坏 JSON 返回错误。
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ReadJSON(bad, &out); err == nil {
		t.Error("读取损坏 JSON 应返回错误")
	}
}

func TestPackageEvidenceRoundtrip(t *testing.T) {
	run := filepath.Join(t.TempDir(), "001")
	if err := os.MkdirAll(filepath.Join(run, "raw"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(run, "stress"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"config-sheet.json":     `{"schema_version":"1.0"}`,
		"report.pdf":            "%PDF-1.4 fake",
		"evidence-package.json": `{"dir":"."}`,
		"raw/cpu.json":          `{"module":"cpu"}`,
		"stress/temp-t1.csv":    "time,temp\n0,30\n",
		"stress/xid-t1.txt":     "无 NVRM Xid\n",
	}
	for rel, content := range files {
		p := filepath.Join(run, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	archive, err := PackageEvidence(run)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(run, EvidenceArchiveName); archive != want {
		t.Fatalf("archive = %s, want %s", archive, want)
	}
	// 解包比对内容与路径。
	f, err := os.Open(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	got := map[string]string{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(hdr.Name, "/") || strings.Contains(hdr.Name, "..") {
			t.Errorf("归档路径不安全: %s", hdr.Name)
		}
		if hdr.Typeflag == tar.TypeReg {
			data, err := io.ReadAll(tr)
			if err != nil {
				t.Fatal(err)
			}
			got[hdr.Name] = string(data)
		}
	}
	for rel, want := range files {
		if got[rel] != want {
			t.Errorf("归档文件 %s 内容 = %q, want %q", rel, got[rel], want)
		}
	}
	for _, required := range []string{"config-sheet.json", "report.pdf", "evidence-package.json"} {
		if _, ok := got[required]; !ok {
			t.Errorf("归档缺少必需文件 %s", required)
		}
	}
	if len(got) != len(files) {
		t.Errorf("归档文件数 = %d, want %d: %v", len(got), len(files), got)
	}
}

func TestPackageEvidenceRejectsIncompleteDir(t *testing.T) {
	run := t.TempDir()
	if _, err := PackageEvidence(run); err == nil {
		t.Error("缺少报告文件时 PackageEvidence 应报错")
	}
}

func TestResolveRunEmptyFallsBackToLatest(t *testing.T) {
	root := t.TempDir()
	if _, err := ResolveRun(root, "node-01", ""); !errors.Is(err, ErrNoRun) {
		t.Fatalf("空 spec 且无 run 应返回 ErrNoRun，got %v", err)
	}
	if _, err := NewRunDir(root, "node-01"); err != nil {
		t.Fatal(err)
	}
	r2, err := NewRunDir(root, "node-01")
	if err != nil {
		t.Fatal(err)
	}
	got, err := ResolveRun(root, "node-01", "")
	if err != nil || got != r2 {
		t.Fatalf("ResolveRun(空) = %q, %v; want latest %q", got, err, r2)
	}
}

func TestResolveRunByNumberNameAndPath(t *testing.T) {
	root := t.TempDir()
	r1, err := NewRunDir(root, "node-01")
	if err != nil {
		t.Fatal(err)
	}
	r2, err := NewRunDir(root, "node-01")
	if err != nil {
		t.Fatal(err)
	}
	for _, spec := range []string{"1", "001", "01", r1} {
		got, err := ResolveRun(root, "node-01", spec)
		if err != nil || got != r1 {
			t.Errorf("ResolveRun(%q) = %q, %v; want %q", spec, got, err, r1)
		}
	}
	if got, err := ResolveRun(root, "node-01", "2"); err != nil || got != r2 {
		t.Errorf("ResolveRun(2) = %q, %v; want %q", got, err, r2)
	}
}

func TestResolveRunRejectsMissingOrInvalid(t *testing.T) {
	root := t.TempDir()
	r1, err := NewRunDir(root, "node-01")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []string{"999", "0", "-1", "abc", file, filepath.Join(root, "missing-run"), "../node-01"}
	for _, spec := range cases {
		got, err := ResolveRun(root, "node-01", spec)
		if !errors.Is(err, ErrRunNotFound) {
			t.Errorf("ResolveRun(%q) = %q, %v; want ErrRunNotFound", spec, got, err)
		}
	}
	if got, err := ResolveRun(root, "node-01", "1"); err != nil || got != r1 {
		t.Errorf("合法编号解析被误伤: %q, %v", got, err)
	}
}
