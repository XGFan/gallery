package core

import (
	"os"
	"path/filepath"
	"testing"

	"gallery/common/storage"
)

func touch(t *testing.T, base string, rels ...string) {
	t.Helper()
	for _, rel := range rels {
		p := filepath.Join(base, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
	}
}

func exists(base, rel string) bool {
	_, err := os.Stat(filepath.Join(base, rel))
	return err == nil
}

func newPruneScanner(t *testing.T, exclude []string) (*Scanner, string, string) {
	t.Helper()
	originDir, cacheDir := t.TempDir(), t.TempDir()
	cache := NewCacheManager(storage.NewLocalFs(cacheDir), nil)
	return NewScanner(storage.NewLocalFs(originDir), exclude, cache, nil, nil), originDir, cacheDir
}

func TestPruneMediaCache_RemovesCachesWhoseMediaLeftTheLibrary(t *testing.T) {
	scanner, originDir, cacheDir := newPruneScanner(t, []string{"excl"})
	// a/unlisted.jpg is on disk but missing from the tree, as when ReadDir on
	// its directory failed during the scan.
	touch(t, originDir, "a/live.jpg", "a/live.mp4", "a/unlisted.jpg", "excl/x.jpg")
	touch(t, cacheDir,
		"a/live.jpg", "a/live.mp4.poster.jpg", "a/unlisted.jpg",
		"gone/old.jpg", "a/gone.mp4.poster.jpg", "excl/x.jpg",
		".img.json", "a/notes.log",
	)
	root := dir("", func(n *TraverseNode) {
		n.Directories["a"] = dir("a", func(a *TraverseNode) {
			a.Images = []ImageNode{sampleImage("a/live.jpg")}
			a.Videos = []VideoNode{sampleVideo("a/live.mp4", 3)}
		})
	})

	removed, err := scanner.PruneMediaCache(root)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 3 {
		t.Errorf("removed = %d, want 3", removed)
	}
	for _, rel := range []string{"a/live.jpg", "a/live.mp4.poster.jpg", "a/unlisted.jpg", ".img.json", "a/notes.log"} {
		if !exists(cacheDir, rel) {
			t.Errorf("%s was deleted, want kept", rel)
		}
	}
	for _, rel := range []string{"gone", "a/gone.mp4.poster.jpg", "excl"} {
		if exists(cacheDir, rel) {
			t.Errorf("%s still exists, want deleted", rel)
		}
	}
}

func TestPruneMediaCache_RefusesLibraryInsideCache(t *testing.T) {
	cacheDir := t.TempDir()
	originDir := filepath.Join(cacheDir, "lib")
	// Seen from the cache, lib/a/x.jpg is a thumbnail whose source a/x.jpg would
	// be lib/lib/a/x.jpg, which does not exist: without the guard the original
	// gets deleted.
	touch(t, cacheDir, "lib/a/x.jpg", "lib/b/y.jpg")
	cache := NewCacheManager(storage.NewLocalFs(cacheDir), nil)
	scanner := NewScanner(storage.NewLocalFs(originDir), nil, cache, nil, nil)
	root := dir("", func(n *TraverseNode) {
		n.Directories["b"] = dir("b", func(b *TraverseNode) {
			b.Images = []ImageNode{sampleImage("b/y.jpg")}
		})
	})

	if _, err := scanner.PruneMediaCache(root); err == nil {
		t.Error("want an error for a library inside the cache")
	}
	if !exists(cacheDir, "lib/a/x.jpg") {
		t.Error("an original was deleted")
	}
}

func TestPruneMediaCache_EmptyLibraryDeletesNothing(t *testing.T) {
	// An unmounted base scans as an empty library while every cache is still
	// good.
	scanner, _, cacheDir := newPruneScanner(t, nil)
	touch(t, cacheDir, "a/live.jpg", "a/live.mp4.poster.jpg")

	removed, err := scanner.PruneMediaCache(dir("", nil))
	if err != nil {
		t.Fatal(err)
	}
	if removed != 0 || !exists(cacheDir, "a/live.jpg") || !exists(cacheDir, "a/live.mp4.poster.jpg") {
		t.Errorf("removed = %d, want nothing touched", removed)
	}
}
