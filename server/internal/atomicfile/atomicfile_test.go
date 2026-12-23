package atomicfile

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteFileCreatesAndReplaces(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "dir", "file.json")

	if err := WriteFile(path, []byte("first"), 0o644); err != nil {
		t.Fatalf("WriteFile first: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !bytes.Equal(got, []byte("first")) {
		t.Fatalf("content = %q, want first", got)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o644 {
		t.Fatalf("perm = %o, want 644", perm)
	}

	if err := WriteFile(path, []byte("second"), 0o644); err != nil {
		t.Fatalf("WriteFile second: %v", err)
	}
	got, _ = os.ReadFile(path)
	if !bytes.Equal(got, []byte("second")) {
		t.Fatalf("content = %q, want second", got)
	}

	// No temp files may remain next to the destination.
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "file.json" {
		t.Fatalf("unexpected directory entries: %v", entries)
	}
}

func TestWriteFileDoesNotClobberOnFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(path, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A path whose parent is a file cannot be created; the original must
	// stay intact.
	bad := filepath.Join(path, "child")
	if err := WriteFile(bad, []byte("x"), 0o644); err == nil {
		t.Fatal("expected error writing below a regular file")
	}
	got, _ := os.ReadFile(path)
	if string(got) != "original" {
		t.Fatalf("original changed: %q", got)
	}
}

func TestSyncAndClose(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "upload.part")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("payload")); err != nil {
		t.Fatal(err)
	}
	if err := SyncAndClose(f, 0o644); err != nil {
		t.Fatalf("SyncAndClose: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("perm = %o, want 644", info.Mode().Perm())
	}
	if err := SyncAndClose(nil, 0o644); err == nil {
		t.Fatal("expected error for nil file")
	}
}
