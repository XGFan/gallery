package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"testing"
)

func countOpenFDs(t *testing.T) int {
	t.Helper()
	for _, fdDir := range []string{"/proc/self/fd", "/dev/fd"} {
		entries, err := os.ReadDir(fdDir)
		if err == nil {
			return len(entries)
		}
	}
	t.Skip("neither /proc/self/fd nor /dev/fd is available on this platform")
	return 0
}

func TestLocalFsReadDir_ClosesFileDescriptors(t *testing.T) {
	rootDir := t.TempDir()
	const subDirCount = 64
	for i := 0; i < subDirCount; i++ {
		subDir := filepath.Join(rootDir, fmt.Sprintf("dir_%02d", i))
		if err := os.MkdirAll(subDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(subDir, "item.txt"), []byte("ok"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	fs := NewLocalFs(rootDir).(*LocalFs)
	t.Cleanup(func() { _ = fs.Close() })

	// Warm up and settle any pending finalizers before disabling GC.
	if _, err := fs.ReadDir(""); err != nil {
		t.Fatalf("warmup ReadDir failed: %v", err)
	}
	runtime.GC()

	prevGC := debug.SetGCPercent(-1)
	defer debug.SetGCPercent(prevGC)

	before := countOpenFDs(t)
	for i := 0; i < subDirCount; i++ {
		entries, err := fs.ReadDir(fmt.Sprintf("dir_%02d", i))
		if err != nil {
			t.Fatalf("ReadDir(dir_%02d) failed: %v", i, err)
		}
		if len(entries) != 1 {
			t.Fatalf("ReadDir(dir_%02d) returned %d entries, want 1", i, len(entries))
		}
	}
	after := countOpenFDs(t)

	if after > before {
		t.Fatalf("ReadDir leaked file descriptors: before=%d after=%d (delta=+%d across %d calls)", before, after, after-before, subDirCount)
	}
}

func TestLocalFsReadDir_MissingDir(t *testing.T) {
	rootDir := t.TempDir()
	fs := NewLocalFs(rootDir).(*LocalFs)
	t.Cleanup(func() { _ = fs.Close() })

	entries, err := fs.ReadDir("does-not-exist")
	if err == nil {
		t.Fatalf("expected error for missing directory, got entries=%v", entries)
	}
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist, got %v", err)
	}
}
