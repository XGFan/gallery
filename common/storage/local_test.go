package storage

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalFs_RejectsTraversalAndOutOfRoot(t *testing.T) {
	parent := t.TempDir()
	rootDir := filepath.Join(parent, "root")
	outsideFile := filepath.Join(parent, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("top-secret"), 0o644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}

	fs := NewLocalFs(rootDir)

	invalidPaths := []string{
		"../secret.txt",
		"sub/../../secret.txt",
		"..",
		"/etc/passwd",
		outsideFile,
		`..\secret.txt`,
		`sub\..\..\secret.txt`,
		"bad\x00name.txt",
	}

	for _, p := range invalidPaths {
		t.Run("Open/"+p, func(t *testing.T) {
			f, err := fs.Open(p)
			if err == nil {
				f.Close()
				t.Fatalf("expected Open(%q) to fail", p)
			}
			if !errors.Is(err, ErrPathOutsideRoot) {
				t.Fatalf("expected ErrPathOutsideRoot for Open(%q), got %v", p, err)
			}
		})

		if fs.Exist(p) {
			t.Fatalf("expected Exist(%q) to be false", p)
		}

		if _, err := fs.Read(p); !errors.Is(err, ErrPathOutsideRoot) {
			t.Fatalf("expected ErrPathOutsideRoot for Read(%q), got %v", p, err)
		}

		if _, err := fs.ReadDir(p); !errors.Is(err, ErrPathOutsideRoot) {
			t.Fatalf("expected ErrPathOutsideRoot for ReadDir(%q), got %v", p, err)
		}

		if err := fs.Save(p, io.NopCloser(strings.NewReader("pwned"))); !errors.Is(err, ErrPathOutsideRoot) {
			t.Fatalf("expected ErrPathOutsideRoot for Save(%q), got %v", p, err)
		}

		if f, err := fs.Create(p); err == nil {
			f.Close()
			t.Fatalf("expected Create(%q) to fail", p)
		} else if !errors.Is(err, ErrPathOutsideRoot) {
			t.Fatalf("expected ErrPathOutsideRoot for Create(%q), got %v", p, err)
		}

		if err := fs.Rename(p, "inside.txt"); !errors.Is(err, ErrPathOutsideRoot) {
			t.Fatalf("expected ErrPathOutsideRoot for Rename(%q, inside.txt), got %v", p, err)
		}

		if err := fs.Rename("inside.txt", p); !errors.Is(err, ErrPathOutsideRoot) {
			t.Fatalf("expected ErrPathOutsideRoot for Rename(inside.txt, %q), got %v", p, err)
		}
	}

	// Verify outside file was not modified and no outside directories were created.
	data, err := os.ReadFile(outsideFile)
	if err != nil {
		t.Fatalf("read outside file: %v", err)
	}
	if string(data) != "top-secret" {
		t.Fatalf("outside file was modified: %q", string(data))
	}
	if _, err := os.Stat(filepath.Join(parent, "escape")); !os.IsNotExist(err) {
		t.Fatalf("unexpected directory created outside root")
	}
}

func TestLocalFs_CreateDoesNotCreateDirOutsideRoot(t *testing.T) {
	parent := t.TempDir()
	rootDir := filepath.Join(parent, "root")
	fs := NewLocalFs(rootDir)

	if f, err := fs.Create("../outside-dir/file.txt"); err == nil {
		f.Close()
		t.Fatalf("expected Create traversal to fail")
	}

	if _, err := os.Stat(filepath.Join(parent, "outside-dir")); !os.IsNotExist(err) {
		t.Fatalf("expected no directory created outside root, got err=%v", err)
	}
}

func TestSafetyCreateDirectoryByFileName_RejectsTraversalAndOutOfRoot(t *testing.T) {
	parent := t.TempDir()
	rootDir := filepath.Join(parent, "root")
	if err := os.MkdirAll(rootDir, 0o755); err != nil {
		t.Fatalf("mkdir root: %v", err)
	}

	traversalTarget := filepath.Join(rootDir, "..", "escaped", "file.jpg")
	if err := SafetyCreateDirectoryByFileName(rootDir + "/../escaped/file.jpg"); !errors.Is(err, ErrPathOutsideRoot) {
		t.Fatalf("expected ErrPathOutsideRoot, got %v", err)
	}
	if err := SafetyCreateDirectoryByFileNameInRoot(rootDir, traversalTarget); !errors.Is(err, ErrPathOutsideRoot) {
		t.Fatalf("expected ErrPathOutsideRoot for out-of-root target, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(parent, "escaped")); !os.IsNotExist(err) {
		t.Fatalf("directory should not have been created outside root")
	}

	validTarget := filepath.Join(rootDir, "nested", "clip..v2.mp4.poster.jpg")
	if err := SafetyCreateDirectoryByFileNameInRoot(rootDir, validTarget); err != nil {
		t.Fatalf("expected valid target to succeed, got %v", err)
	}
	if info, err := os.Stat(filepath.Join(rootDir, "nested")); err != nil || !info.IsDir() {
		t.Fatalf("expected nested directory to be created, err=%v", err)
	}
}

func TestLocalFs_ValidRelativePathsAndDoubleDotFilenamesAndSymlinks(t *testing.T) {
	parent := t.TempDir()
	rootDir := filepath.Join(parent, "root")
	symlinkTarget := filepath.Join(parent, "nas-media")
	if err := os.MkdirAll(symlinkTarget, 0o755); err != nil {
		t.Fatalf("mkdir symlink target: %v", err)
	}
	if err := os.WriteFile(filepath.Join(symlinkTarget, "clip..v2.mp4"), []byte("video"), 0o644); err != nil {
		t.Fatalf("write symlinked file: %v", err)
	}

	fs := NewLocalFs(rootDir)

	// Create and read a nested file with double dots in its filename.
	f, err := fs.Create("videos/clip..v2.mp4")
	if err != nil {
		t.Fatalf("Create valid file: %v", err)
	}
	if _, err := f.Write([]byte("content")); err != nil {
		f.Close()
		t.Fatalf("Write valid file: %v", err)
	}
	f.Close()

	if !fs.Exist("videos/clip..v2.mp4") {
		t.Fatalf("expected Exist to return true for videos/clip..v2.mp4")
	}
	data, err := fs.Read("videos/clip..v2.mp4")
	if err != nil {
		t.Fatalf("Read valid file: %v", err)
	}
	if string(data) != "content" {
		t.Fatalf("unexpected content: %q", string(data))
	}

	// ReadDir("") must continue to read the root directory.
	entries, err := fs.ReadDir("")
	if err != nil {
		t.Fatalf("ReadDir(\"\"): %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "videos" {
		t.Fatalf("unexpected root ReadDir entries: %v", entries)
	}

	// Symlinked directory inside root must continue to work.
	if err := os.Symlink(symlinkTarget, filepath.Join(rootDir, "linked")); err != nil {
		t.Fatalf("create symlink: %v", err)
	}
	opened, err := fs.Open("linked/clip..v2.mp4")
	if err != nil {
		t.Fatalf("Open via symlinked dir: %v", err)
	}
	opened.Close()
}
