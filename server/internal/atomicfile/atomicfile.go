// Package atomicfile provides crash-safe file replacement: write to a
// temporary file in the same directory, fsync it, then rename it over the
// destination and fsync the directory. Readers therefore never observe a
// partially written file.
package atomicfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// WriteFile atomically replaces path with data. Parent directories are
// created if needed. The temporary file lives in the destination directory
// so the final rename is atomic on POSIX filesystems.
func WriteFile(path string, data []byte, perm os.FileMode) (err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create directory %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file in %s: %w", dir, err)
	}
	tmpName := tmp.Name()
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()

	if _, err = tmp.Write(data); err != nil {
		return fmt.Errorf("write temp file: %w", err)
	}
	if err = tmp.Sync(); err != nil {
		return fmt.Errorf("fsync temp file: %w", err)
	}
	if err = tmp.Chmod(perm); err != nil {
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err = os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("rename temp file into place: %w", err)
	}
	// Best effort directory fsync so the rename itself is durable.
	_ = SyncDir(dir)
	return nil
}

// WriteFileString is a convenience wrapper around WriteFile.
func WriteFileString(path, data string, perm os.FileMode) error {
	return WriteFile(path, []byte(data), perm)
}

// SyncDir fsyncs a directory so that a preceding rename is durable. Some
// filesystems do not support fsync on directories; callers may treat the
// error as advisory.
func SyncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	if err := d.Sync(); err != nil {
		if errors.Is(err, os.ErrInvalid) {
			return nil
		}
		return err
	}
	return nil
}

// SyncAndClose flushes a file's contents to stable storage and closes it.
// It is intended for streamed uploads that are later renamed into place.
func SyncAndClose(f *os.File, perm os.FileMode) error {
	if f == nil {
		return errors.New("nil file")
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("fsync: %w", err)
	}
	if err := f.Chmod(perm); err != nil {
		_ = f.Close()
		return fmt.Errorf("chmod: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close: %w", err)
	}
	return nil
}
