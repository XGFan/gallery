package core

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path"
	"sync"
	"testing"
	"time"

	"gallery/common/storage"
)

type fakeFileInfo struct {
	name    string
	size    int64
	modTime time.Time
}

func (fi fakeFileInfo) Name() string       { return fi.name }
func (fi fakeFileInfo) Size() int64        { return fi.size }
func (fi fakeFileInfo) Mode() os.FileMode  { return 0644 }
func (fi fakeFileInfo) ModTime() time.Time { return fi.modTime }
func (fi fakeFileInfo) IsDir() bool        { return false }
func (fi fakeFileInfo) Sys() interface{}   { return nil }

type fakeFile struct {
	*bytes.Reader
	info os.FileInfo
}

func (f *fakeFile) Close() error               { return nil }
func (f *fakeFile) Stat() (os.FileInfo, error) { return f.info, nil }
func (f *fakeFile) Readdir(count int) ([]os.FileInfo, error) {
	return nil, nil
}

type fakeStorage struct {
	files map[string]*fakeFileInfo
}

func newFakeStorage(files map[string]*fakeFileInfo) *fakeStorage {
	if files == nil {
		files = make(map[string]*fakeFileInfo)
	}
	return &fakeStorage{files: files}
}

func (fs *fakeStorage) Save(name string, reader io.ReadCloser) error {
	if reader != nil {
		_ = reader.Close()
	}
	return nil
}
func (fs *fakeStorage) Exist(name string) bool {
	_, ok := fs.files[name]
	return ok
}
func (fs *fakeStorage) ReadDir(name string) ([]os.FileInfo, error) {
	return []os.FileInfo{}, nil
}
func (fs *fakeStorage) Open(name string) (http.File, error) {
	info, ok := fs.files[name]
	if !ok {
		return nil, os.ErrNotExist
	}
	return &fakeFile{Reader: bytes.NewReader(nil), info: info}, nil
}
func (fs *fakeStorage) Join(s ...string) string { return path.Join(s...) }
func (fs *fakeStorage) Create(fileName string) (storage.FileInf, error) {
	return nil, os.ErrNotExist
}
func (fs *fakeStorage) GetPath() string { return "/fake" }

type mockPosterQueue struct {
	mu      sync.Mutex
	sources []string
}

func (mq *mockPosterQueue) Enqueue(source string) {
	mq.mu.Lock()
	mq.sources = append(mq.sources, source)
	mq.mu.Unlock()
}

func (mq *mockPosterQueue) Count() int {
	mq.mu.Lock()
	defer mq.mu.Unlock()
	return len(mq.sources)
}

func TestScanEnqueuePoster_MissingPoster(t *testing.T) {
	modTime := time.Now()
	originFs := newFakeStorage(map[string]*fakeFileInfo{
		"video.mp4": {name: "video.mp4", size: 1024, modTime: modTime},
	})
	cacheFs := newFakeStorage(nil)
	cache := NewCacheManager(cacheFs, nil)
	cache.UpsertVideoMeta("video.mp4", VideoMeta{
		Path:            "video.mp4",
		DurationSec:     12,
		Width:           1920,
		Height:          1080,
		SizeBytes:       1024,
		ModTimeUnixNano: modTime.UnixNano(),
	})

	queue := &mockPosterQueue{}
	scanner := NewScanner(originFs, nil, cache, nil, queue)
	root := &TraverseNode{Directories: make(map[string]*TraverseNode)}

	source := make(chan ScanItem, 1)
	source <- ScanItem{Type: ItemVideo, Path: "video.mp4", Name: "video.mp4"}
	close(source)

	scanner.RunPipeline(root, source)

	if queue.Count() != 1 {
		t.Fatalf("expected enqueue for missing poster, got %d", queue.Count())
	}
}

func TestScanEnqueuePoster_NoChange_NoEnqueue(t *testing.T) {
	modTime := time.Now()
	originFs := newFakeStorage(map[string]*fakeFileInfo{
		"video.mp4": {name: "video.mp4", size: 2048, modTime: modTime},
	})
	cacheFs := newFakeStorage(map[string]*fakeFileInfo{
		"video.mp4.poster.jpg": {name: "video.mp4.poster.jpg", size: 100, modTime: modTime},
	})
	cache := NewCacheManager(cacheFs, nil)
	cache.UpsertVideoMeta("video.mp4", VideoMeta{
		Path:            "video.mp4",
		DurationSec:     8,
		Width:           1280,
		Height:          720,
		SizeBytes:       2048,
		ModTimeUnixNano: modTime.UnixNano(),
	})

	queue := &mockPosterQueue{}
	scanner := NewScanner(originFs, nil, cache, nil, queue)
	root := &TraverseNode{Directories: make(map[string]*TraverseNode)}

	source := make(chan ScanItem, 1)
	source <- ScanItem{Type: ItemVideo, Path: "video.mp4", Name: "video.mp4"}
	close(source)

	scanner.RunPipeline(root, source)

	if queue.Count() != 0 {
		t.Fatalf("expected no enqueue when poster exists and unchanged, got %d", queue.Count())
	}
}

func TestStartDiscovery_NormalizedExcludeAndHiddenDirs(t *testing.T) {
	originDir := t.TempDir()
	cacheDir := t.TempDir()

	touch(t, originDir,
		"public/ok.jpg",
		"excluded/marker.jpg",
		"excluded_public/ok.jpg",
		"nested/private/secret.jpg",
		"nested/public/ok.jpg",
		".hidden/marker.jpg",
		"@eaDir/marker.jpg",
		"~temp/marker.jpg",
	)

	cache := NewCacheManager(storage.NewLocalFs(cacheDir), nil)
	scanner := NewScanner(storage.NewLocalFs(originDir), []string{"./excluded/", "nested/private/"}, cache, nil, nil)

	seen := make(map[string]bool)
	for item := range scanner.StartDiscovery(2) {
		seen[item.Path] = true
	}

	wantPresent := []string{
		"public",
		"public/ok.jpg",
		"excluded_public",
		"excluded_public/ok.jpg",
		"nested",
		"nested/public",
		"nested/public/ok.jpg",
	}
	for _, p := range wantPresent {
		if !seen[p] {
			t.Errorf("expected discovered path %q, but it was missing", p)
		}
	}

	wantAbsent := []string{
		"excluded",
		"excluded/marker.jpg",
		"nested/private",
		"nested/private/secret.jpg",
		".hidden",
		".hidden/marker.jpg",
		"@eaDir",
		"@eaDir/marker.jpg",
		"~temp",
		"~temp/marker.jpg",
	}
	for _, p := range wantAbsent {
		if seen[p] {
			t.Errorf("expected excluded/hidden path %q to be skipped, but it was discovered", p)
		}
	}
}

func runMutatorItems(scanner *Scanner, root *TraverseNode, workerSize int, scanID int64, items []ScanItem) {
	in := make(chan ScanItem, len(items))
	for _, item := range items {
		in <- item
	}
	close(in)
	<-scanner.runMutator(in, workerSize, root, scanID)
}

func TestRunMutator_AllItemTypesRootAndNested(t *testing.T) {
	scanner := &Scanner{}
	root := &TraverseNode{Directories: make(map[string]*TraverseNode)}
	const scanID int64 = 100

	items := []ScanItem{
		{Type: ItemDir, Path: ".", Name: ""},
		{Type: ItemDir, Path: "", Name: ""},
		{Type: ItemDir, Path: "albums", Name: "albums"},
		{Type: ItemDir, Path: "albums/2026", Name: "2026"},
		{Type: ItemFile, Path: "note.txt", Name: "note.txt"},
		{
			Type:    ItemImage,
			Path:    "cover.jpg",
			Name:    "cover.jpg",
			Width:   800,
			Height:  600,
			Tags:    []TagInfo{{Tag: "landscape", Value: 90}},
			Caption: "root cover",
		},
		{
			Type:        ItemVideo,
			Path:        "intro.mp4",
			Name:        "intro.mp4",
			Width:       1920,
			Height:      1080,
			DurationSec: 12.5,
			Tags:        []TagInfo{{Tag: "clip", Value: 80}},
			Caption:     "root intro",
		},
		{Type: ItemFile, Path: "albums/2026/readme.txt", Name: "readme.txt"},
		{
			Type:    ItemImage,
			Path:    "albums/2026/photo.jpg",
			Name:    "photo.jpg",
			Width:   1200,
			Height:  900,
			Tags:    []TagInfo{{Tag: "trip", Value: 95}},
			Caption: "nested photo",
		},
		{
			Type:        ItemVideo,
			Path:        "albums/2026/clip.mp4",
			Name:        "clip.mp4",
			Width:       1280,
			Height:      720,
			DurationSec: 5.25,
			Tags:        []TagInfo{{Tag: "vlog", Value: 75}},
			Caption:     "nested clip",
		},
		{Type: ScanItemType(99), Path: "ignored/sub/file.bin", Name: "file.bin"},
	}

	runMutatorItems(scanner, root, 4, scanID, items)

	if root.LastScanID != scanID {
		t.Fatalf("root.LastScanID = %d, want %d", root.LastScanID, scanID)
	}
	if len(root.Others) != 1 || root.Others[0].Name != "note.txt" || root.Others[0].Path != "note.txt" {
		t.Fatalf("unexpected root.Others: %+v", root.Others)
	}
	if len(root.Images) != 1 {
		t.Fatalf("len(root.Images) = %d, want 1", len(root.Images))
	}
	if img := root.Images[0]; img.Name != "cover.jpg" || img.Path != "cover.jpg" || img.LastScanID != scanID ||
		img.Width != 800 || img.Height != 600 || img.Caption != "root cover" || len(img.Tags) != 1 || img.Tags[0].Tag != "landscape" {
		t.Fatalf("unexpected root image: %+v", img)
	}
	if len(root.Videos) != 1 {
		t.Fatalf("len(root.Videos) = %d, want 1", len(root.Videos))
	}
	if vid := root.Videos[0]; vid.Name != "intro.mp4" || vid.Path != "intro.mp4" || vid.LastScanID != scanID ||
		vid.Width != 1920 || vid.Height != 1080 || vid.DurationSec != 12.5 || vid.Caption != "root intro" || len(vid.Tags) != 1 || vid.Tags[0].Tag != "clip" {
		t.Fatalf("unexpected root video: %+v", vid)
	}

	nested, ok := root.Find("albums/2026")
	if !ok {
		t.Fatal("expected nested directory albums/2026 to exist")
	}
	if nested.LastScanID != scanID {
		t.Fatalf("nested.LastScanID = %d, want %d", nested.LastScanID, scanID)
	}
	if len(nested.Others) != 1 || nested.Others[0].Name != "readme.txt" || nested.Others[0].Path != "albums/2026/readme.txt" {
		t.Fatalf("unexpected nested.Others: %+v", nested.Others)
	}
	if len(nested.Images) != 1 {
		t.Fatalf("len(nested.Images) = %d, want 1", len(nested.Images))
	}
	if img := nested.Images[0]; img.Name != "photo.jpg" || img.Path != "albums/2026/photo.jpg" || img.LastScanID != scanID ||
		img.Width != 1200 || img.Height != 900 || img.Caption != "nested photo" || len(img.Tags) != 1 || img.Tags[0].Tag != "trip" {
		t.Fatalf("unexpected nested image: %+v", img)
	}
	if len(nested.Videos) != 1 {
		t.Fatalf("len(nested.Videos) = %d, want 1", len(nested.Videos))
	}
	if vid := nested.Videos[0]; vid.Name != "clip.mp4" || vid.Path != "albums/2026/clip.mp4" || vid.LastScanID != scanID ||
		vid.Width != 1280 || vid.Height != 720 || vid.DurationSec != 5.25 || vid.Caption != "nested clip" || len(vid.Tags) != 1 || vid.Tags[0].Tag != "vlog" {
		t.Fatalf("unexpected nested video: %+v", vid)
	}

	if _, found := root.Find("ignored"); found {
		t.Fatal("unhandled ScanItemType should not locate or create directories")
	}
}

func TestRunMutator_MultiScanResetsOncePerScanID(t *testing.T) {
	scanner := &Scanner{}
	root := &TraverseNode{Directories: make(map[string]*TraverseNode)}

	scan1 := []ScanItem{
		{Type: ItemDir, Path: ".", Name: ""},
		{Type: ItemFile, Path: "stale.txt", Name: "stale.txt"},
		{Type: ItemImage, Path: "stale.jpg", Name: "stale.jpg", Width: 640, Height: 480},
		{Type: ItemVideo, Path: "stale.mp4", Name: "stale.mp4", Width: 640, Height: 480, DurationSec: 3},
		{Type: ItemDir, Path: "sub", Name: "sub"},
		{Type: ItemFile, Path: "sub/old.txt", Name: "old.txt"},
		{Type: ItemImage, Path: "sub/old.jpg", Name: "old.jpg", Width: 640, Height: 480},
		{Type: ItemVideo, Path: "sub/old.mp4", Name: "old.mp4", Width: 640, Height: 480, DurationSec: 4},
	}
	runMutatorItems(scanner, root, 4, 100, scan1)

	scan2 := []ScanItem{
		{Type: ItemDir, Path: ".", Name: ""},
		{Type: ItemDir, Path: "", Name: ""},
		{Type: ItemFile, Path: "new1.txt", Name: "new1.txt"},
		{Type: ItemFile, Path: "new2.txt", Name: "new2.txt"},
		{Type: ItemImage, Path: "new1.jpg", Name: "new1.jpg", Width: 800, Height: 600},
		{Type: ItemImage, Path: "new2.jpg", Name: "new2.jpg", Width: 800, Height: 600},
		{Type: ItemVideo, Path: "new1.mp4", Name: "new1.mp4", Width: 1280, Height: 720, DurationSec: 6},
		{Type: ItemVideo, Path: "new2.mp4", Name: "new2.mp4", Width: 1280, Height: 720, DurationSec: 7},
		{Type: ItemDir, Path: "sub", Name: "sub"},
	}
	runMutatorItems(scanner, root, 4, 200, scan2)

	if root.LastScanID != 200 {
		t.Fatalf("root.LastScanID = %d, want 200", root.LastScanID)
	}

	gotOthers := make(map[string]bool, len(root.Others))
	for _, f := range root.Others {
		gotOthers[f.Path] = true
	}
	if len(root.Others) != 2 || !gotOthers["new1.txt"] || !gotOthers["new2.txt"] {
		t.Fatalf("expected only scan 2 files on root, got %+v", root.Others)
	}

	gotImages := make(map[string]bool, len(root.Images))
	for _, img := range root.Images {
		gotImages[img.Path] = true
	}
	if len(root.Images) != 2 || !gotImages["new1.jpg"] || !gotImages["new2.jpg"] {
		t.Fatalf("expected only scan 2 images on root, got %+v", root.Images)
	}

	gotVideos := make(map[string]bool, len(root.Videos))
	for _, vid := range root.Videos {
		gotVideos[vid.Path] = true
	}
	if len(root.Videos) != 2 || !gotVideos["new1.mp4"] || !gotVideos["new2.mp4"] {
		t.Fatalf("expected only scan 2 videos on root, got %+v", root.Videos)
	}

	sub, ok := root.Find("sub")
	if !ok {
		t.Fatal("expected sub directory to remain after scan 2")
	}
	if sub.LastScanID != 200 {
		t.Fatalf("sub.LastScanID = %d, want 200", sub.LastScanID)
	}
	if sub.Images == nil || len(sub.Images) != 0 {
		t.Fatalf("expected non-nil empty sub.Images after reset, got %#v", sub.Images)
	}
	if sub.Videos == nil || len(sub.Videos) != 0 {
		t.Fatalf("expected non-nil empty sub.Videos after reset, got %#v", sub.Videos)
	}
	if sub.Others == nil || len(sub.Others) != 0 {
		t.Fatalf("expected non-nil empty sub.Others after reset, got %#v", sub.Others)
	}
}

func TestRunMutator_ItemDirPreservesMaxInt64LastScanID(t *testing.T) {
	const (
		maxScanID     int64 = 1<<63 - 1
		currentScanID int64 = 500
	)

	scanner := &Scanner{}
	root := &TraverseNode{
		Node: Node{LastScanID: maxScanID},
		Images: []ImageNode{
			{Node: Node{Name: "keep.jpg", Path: "keep.jpg", LastScanID: currentScanID}, Size: Size{Width: 100, Height: 100}},
		},
		Videos: []VideoNode{
			{Node: Node{Name: "keep.mp4", Path: "keep.mp4", LastScanID: currentScanID}, Size: Size{Width: 100, Height: 100}},
		},
		Others: []Node{
			{Name: "keep.txt", Path: "keep.txt"},
		},
		Directories: make(map[string]*TraverseNode),
	}

	runMutatorItems(scanner, root, 2, currentScanID, []ScanItem{
		{Type: ItemDir, Path: ".", Name: ""},
		{Type: ItemDir, Path: "", Name: ""},
	})

	if root.LastScanID != maxScanID {
		t.Fatalf("root.LastScanID = %d, want %d (must not downgrade)", root.LastScanID, maxScanID)
	}
	if len(root.Images) != 1 || root.Images[0].Path != "keep.jpg" {
		t.Fatalf("expected root.Images to be preserved, got %+v", root.Images)
	}
	if len(root.Videos) != 1 || root.Videos[0].Path != "keep.mp4" {
		t.Fatalf("expected root.Videos to be preserved, got %+v", root.Videos)
	}
	if len(root.Others) != 1 || root.Others[0].Path != "keep.txt" {
		t.Fatalf("expected root.Others to be preserved, got %+v", root.Others)
	}
}
