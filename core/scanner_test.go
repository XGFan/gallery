package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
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

func (fs *fakeStorage) OpenOrMkdir(name string) storage.Storage { return fs }
func (fs *fakeStorage) Save(name string, reader io.ReadCloser) error {
	if reader != nil {
		_ = reader.Close()
	}
	return nil
}
func (fs *fakeStorage) Rename(oldName, newName string) error { return nil }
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
func (fs *fakeStorage) Read(name string) ([]byte, error) { return nil, os.ErrNotExist }
func (fs *fakeStorage) Join(s ...string) string          { return path.Join(s...) }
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

type countingFile struct {
	http.File
	statCount *atomic.Int64
}

func (cf *countingFile) Stat() (os.FileInfo, error) {
	cf.statCount.Add(1)
	return cf.File.Stat()
}

type countingStorage struct {
	inner        storage.Storage
	openCount    atomic.Int64
	existCount   atomic.Int64
	readDirCount atomic.Int64
	statCount    atomic.Int64
}

func newCountingStorage(inner storage.Storage) *countingStorage {
	return &countingStorage{inner: inner}
}

func (cs *countingStorage) reset() {
	cs.openCount.Store(0)
	cs.existCount.Store(0)
	cs.readDirCount.Store(0)
	cs.statCount.Store(0)
}

func (cs *countingStorage) totalOriginCalls() int64 {
	return cs.openCount.Load() + cs.existCount.Load() + cs.readDirCount.Load() + cs.statCount.Load()
}

func (cs *countingStorage) OpenOrMkdir(name string) storage.Storage {
	return newCountingStorage(cs.inner.OpenOrMkdir(name))
}
func (cs *countingStorage) Save(name string, reader io.ReadCloser) error {
	return cs.inner.Save(name, reader)
}
func (cs *countingStorage) Rename(oldName, newName string) error {
	return cs.inner.Rename(oldName, newName)
}
func (cs *countingStorage) Exist(name string) bool {
	cs.existCount.Add(1)
	return cs.inner.Exist(name)
}
func (cs *countingStorage) ReadDir(name string) ([]os.FileInfo, error) {
	cs.readDirCount.Add(1)
	return cs.inner.ReadDir(name)
}
func (cs *countingStorage) Open(name string) (http.File, error) {
	cs.openCount.Add(1)
	f, err := cs.inner.Open(name)
	if err != nil {
		return nil, err
	}
	return &countingFile{File: f, statCount: &cs.statCount}, nil
}
func (cs *countingStorage) Read(name string) ([]byte, error) { return cs.inner.Read(name) }
func (cs *countingStorage) Join(s ...string) string          { return cs.inner.Join(s...) }
func (cs *countingStorage) Create(fileName string) (storage.FileInf, error) {
	return cs.inner.Create(fileName)
}
func (cs *countingStorage) GetPath() string { return cs.inner.GetPath() }

func writeTestFile(tb testing.TB, baseDir, relPath string, content []byte) os.FileInfo {
	tb.Helper()
	full := filepath.Join(baseDir, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
		tb.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, content, 0644); err != nil {
		tb.Fatalf("write %s: %v", full, err)
	}
	info, err := os.Stat(full)
	if err != nil {
		tb.Fatalf("stat %s: %v", full, err)
	}
	return info
}

func writeJSONCache(tb testing.TB, cacheDir, fileName string, v interface{}) {
	tb.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		tb.Fatalf("marshal %s: %v", fileName, err)
	}
	writeTestFile(tb, cacheDir, fileName, data)
}

func TestScanItemJSONOmitsRuntimeMetadata(t *testing.T) {
	item := ScanItem{
		Type:         ItemVideo,
		Path:         "dir/video.mp4",
		Name:         "video.mp4",
		Width:        1920,
		Height:       1080,
		DurationSec:  12.5,
		SizeBytes:    4096,
		ModTime:      time.Unix(1700000000, 0),
		HasFileInfo:  true,
		HasCover:     true,
		CoverChecked: true,
	}

	raw, err := json.Marshal(item)
	if err != nil {
		t.Fatalf("marshal ScanItem: %v", err)
	}

	var decodedMap map[string]interface{}
	if err := json.Unmarshal(raw, &decodedMap); err != nil {
		t.Fatalf("unmarshal map: %v", err)
	}
	for _, forbidden := range []string{"SizeBytes", "ModTime", "HasFileInfo", "HasCover", "CoverChecked"} {
		if _, exists := decodedMap[forbidden]; exists {
			t.Fatalf("expected runtime field %q to be omitted from JSON, got %s", forbidden, string(raw))
		}
	}

	var roundTrip ScanItem
	if err := json.Unmarshal(raw, &roundTrip); err != nil {
		t.Fatalf("unmarshal ScanItem: %v", err)
	}
	if roundTrip.HasFileInfo || roundTrip.HasCover || roundTrip.CoverChecked || roundTrip.SizeBytes != 0 || !roundTrip.ModTime.IsZero() {
		t.Fatalf("expected runtime metadata to remain zero after JSON round-trip, got %+v", roundTrip)
	}
}

func TestRestoreCachedVideos_ZeroOriginAndCacheExistCalls(t *testing.T) {
	originDir := t.TempDir()
	cacheDir := t.TempDir()

	info1 := writeTestFile(t, originDir, "album1/a.mp4", []byte("video-a"))
	info2 := writeTestFile(t, originDir, "album2/b.mp4", []byte("video-b"))

	writeJSONCache(t, cacheDir, ImgStructureCache, []ScanItem{
		{Type: ItemDir, Path: "album1", Name: "album1"},
		{Type: ItemVideo, Path: "album1/a.mp4", Name: "a.mp4", Width: 1920, Height: 1080, DurationSec: 15.5},
		{Type: ItemDir, Path: "album2", Name: "album2"},
		{Type: ItemVideo, Path: "album2/b.mp4", Name: "b.mp4", Width: 1280, Height: 720, DurationSec: 9.25},
	})
	writeJSONCache(t, cacheDir, VideoMetaCache, map[string]VideoMeta{
		"album1/a.mp4": {Path: "album1/a.mp4", Width: 1920, Height: 1080, DurationSec: 15.5, SizeBytes: info1.Size(), ModTimeUnixNano: info1.ModTime().UnixNano()},
		"album2/b.mp4": {Path: "album2/b.mp4", Width: 1280, Height: 720, DurationSec: 9.25, SizeBytes: info2.Size(), ModTimeUnixNano: info2.ModTime().UnixNano()},
	})

	originFs := newCountingStorage(storage.NewLocalFs(originDir))
	cacheFs := newCountingStorage(storage.NewLocalFs(cacheDir))
	cache := NewCacheManager(cacheFs, nil)
	queue := &mockPosterQueue{}
	scanner := NewScanner(originFs, nil, cache, nil, queue)
	root := &TraverseNode{Directories: make(map[string]*TraverseNode)}

	count, err := scanner.Restore(root)
	if err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if count != 4 {
		t.Fatalf("expected 4 restored items, got %d", count)
	}

	if got := originFs.totalOriginCalls(); got != 0 {
		t.Fatalf("expected 0 OriginFs calls on cached Restore, got %d (open=%d stat=%d exist=%d readdir=%d)",
			got, originFs.openCount.Load(), originFs.statCount.Load(), originFs.existCount.Load(), originFs.readDirCount.Load())
	}
	if got := cacheFs.existCount.Load(); got != 0 {
		t.Fatalf("expected 0 Cache.Fs.Exist calls on cached Restore, got %d", got)
	}
	if queue.Count() != 0 {
		t.Fatalf("expected 0 poster enqueues on cached Restore, got %d", queue.Count())
	}

	videos := root.Video()
	if len(videos) != 2 {
		t.Fatalf("expected 2 restored videos, got %d", len(videos))
	}
	byPath := make(map[string]VideoNode, len(videos))
	for _, v := range videos {
		byPath[v.Path] = v
	}
	if v := byPath["album1/a.mp4"]; v.Width != 1920 || v.Height != 1080 || v.DurationSec != 15.5 {
		t.Fatalf("unexpected album1/a.mp4 video node: %+v", v)
	}
	if v := byPath["album2/b.mp4"]; v.Width != 1280 || v.Height != 720 || v.DurationSec != 9.25 {
		t.Fatalf("unexpected album2/b.mp4 video node: %+v", v)
	}
}

func TestRestoreUncachedVideoDimensions_FallsBackToOriginStat(t *testing.T) {
	originDir := t.TempDir()
	cacheDir := t.TempDir()

	info := writeTestFile(t, originDir, "clip.mp4", []byte("video-data"))
	writeJSONCache(t, cacheDir, ImgStructureCache, []ScanItem{
		{Type: ItemVideo, Path: "clip.mp4", Name: "clip.mp4", Width: 0, Height: 0},
	})
	writeJSONCache(t, cacheDir, VideoMetaCache, map[string]VideoMeta{
		"clip.mp4": {Path: "clip.mp4", Width: 1920, Height: 1080, DurationSec: 20, SizeBytes: info.Size(), ModTimeUnixNano: info.ModTime().UnixNano()},
	})

	originFs := newCountingStorage(storage.NewLocalFs(originDir))
	cacheFs := newCountingStorage(storage.NewLocalFs(cacheDir))
	cache := NewCacheManager(cacheFs, nil)
	queue := &mockPosterQueue{}
	scanner := NewScanner(originFs, nil, cache, nil, queue)
	root := &TraverseNode{Directories: make(map[string]*TraverseNode)}

	if _, err := scanner.Restore(root); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}

	if originFs.openCount.Load() != 1 || originFs.statCount.Load() != 1 {
		t.Fatalf("expected fallback Open/Stat for zero-dimension cached video, got open=%d stat=%d",
			originFs.openCount.Load(), originFs.statCount.Load())
	}
	if queue.Count() != 1 {
		t.Fatalf("expected missing poster to be enqueued on fallback restore, got %d", queue.Count())
	}
	videos := root.Video()
	if len(videos) != 1 || videos[0].Width != 1920 || videos[0].Height != 1080 || videos[0].DurationSec != 20 {
		t.Fatalf("expected fallback video metadata to be restored, got %+v", videos)
	}
}

func TestScanCachedVideos_ReusesReadDirMetadata(t *testing.T) {
	originDir := t.TempDir()
	cacheDir := t.TempDir()

	info1 := writeTestFile(t, originDir, "dir1/v1.mp4", []byte("video-1"))
	info2 := writeTestFile(t, originDir, "dir2/v2.mp4", []byte("video-2"))
	writeTestFile(t, cacheDir, posterCachePath("dir1/v1.mp4"), []byte("poster-1"))
	writeTestFile(t, cacheDir, posterCachePath("dir2/v2.mp4"), []byte("poster-2"))

	originFs := newCountingStorage(storage.NewLocalFs(originDir))
	cacheFs := newCountingStorage(storage.NewLocalFs(cacheDir))
	cache := NewCacheManager(cacheFs, nil)
	cache.UpsertVideoMeta("dir1/v1.mp4", VideoMeta{
		Path: "dir1/v1.mp4", Width: 1920, Height: 1080, DurationSec: 10,
		SizeBytes: info1.Size(), ModTimeUnixNano: info1.ModTime().UnixNano(),
	})
	cache.UpsertVideoMeta("dir2/v2.mp4", VideoMeta{
		Path: "dir2/v2.mp4", Width: 1280, Height: 720, DurationSec: 5,
		SizeBytes: info2.Size(), ModTimeUnixNano: info2.ModTime().UnixNano(),
	})

	queue := &mockPosterQueue{}
	scanner := NewScanner(originFs, nil, cache, nil, queue)
	root := &TraverseNode{Directories: make(map[string]*TraverseNode)}

	scanner.Scan(root)

	if originFs.openCount.Load() != 0 {
		t.Fatalf("expected 0 OriginFs.Open calls on cached Scan, got %d", originFs.openCount.Load())
	}
	if originFs.statCount.Load() != 0 {
		t.Fatalf("expected 0 f.Stat calls on cached Scan, got %d", originFs.statCount.Load())
	}
	if originFs.existCount.Load() != 0 {
		t.Fatalf("expected 0 OriginFs.Exist calls on cached Scan, got %d", originFs.existCount.Load())
	}
	if originFs.readDirCount.Load() != 3 {
		t.Fatalf("expected 3 OriginFs.ReadDir calls (root + 2 subdirs), got %d", originFs.readDirCount.Load())
	}
	if cacheFs.existCount.Load() != 2 {
		t.Fatalf("expected 2 Cache.Fs.Exist calls (1 per video without cover), got %d", cacheFs.existCount.Load())
	}
	if queue.Count() != 0 {
		t.Fatalf("expected 0 poster enqueues when posters exist, got %d", queue.Count())
	}
	if got := len(root.Video()); got != 2 {
		t.Fatalf("expected 2 videos in tree, got %d", got)
	}
}

func TestScanCachedVideos_CoverPresentAndWebpExcluded(t *testing.T) {
	originDir := t.TempDir()
	cacheDir := t.TempDir()

	// a_before_cover.mp4 sorts before cover.jpg; z_after_cover.mp4 sorts after cover.jpg.
	infoBefore := writeTestFile(t, originDir, "with_cover/a_before_cover.mp4", []byte("vid-a"))
	writeTestFile(t, originDir, "with_cover/cover.jpg", []byte("not-opened-because-size-cached"))
	infoAfter := writeTestFile(t, originDir, "with_cover/z_after_cover.mp4", []byte("vid-z"))

	// cover.webp is excluded by storage.IsValidPic, so poster check must still run.
	infoWebp := writeTestFile(t, originDir, "webp_cover/clip.mp4", []byte("vid-w"))
	writeTestFile(t, originDir, "webp_cover/cover.webp", []byte("webp"))

	writeJSONCache(t, cacheDir, ImgSizeCache, map[string]Size{
		"with_cover/cover.jpg": {Width: 800, Height: 600},
	})
	writeJSONCache(t, cacheDir, VideoMetaCache, map[string]VideoMeta{
		"with_cover/a_before_cover.mp4": {Path: "with_cover/a_before_cover.mp4", Width: 1920, Height: 1080, DurationSec: 11, SizeBytes: infoBefore.Size(), ModTimeUnixNano: infoBefore.ModTime().UnixNano()},
		"with_cover/z_after_cover.mp4":  {Path: "with_cover/z_after_cover.mp4", Width: 1920, Height: 1080, DurationSec: 12, SizeBytes: infoAfter.Size(), ModTimeUnixNano: infoAfter.ModTime().UnixNano()},
		"webp_cover/clip.mp4":           {Path: "webp_cover/clip.mp4", Width: 1280, Height: 720, DurationSec: 13, SizeBytes: infoWebp.Size(), ModTimeUnixNano: infoWebp.ModTime().UnixNano()},
	})

	originFs := newCountingStorage(storage.NewLocalFs(originDir))
	cacheFs := newCountingStorage(storage.NewLocalFs(cacheDir))
	cache := NewCacheManager(cacheFs, nil)
	if _, err := cache.LoadScanItems(); err != nil {
		t.Fatalf("LoadScanItems: %v", err)
	}
	originFs.reset()
	cacheFs.reset()

	queue := &mockPosterQueue{}
	scanner := NewScanner(originFs, nil, cache, nil, queue)
	root := &TraverseNode{Directories: make(map[string]*TraverseNode)}

	scanner.Scan(root)

	if originFs.openCount.Load() != 0 || originFs.statCount.Load() != 0 || originFs.existCount.Load() != 0 {
		t.Fatalf("expected 0 OriginFs Open/Stat/Exist calls, got open=%d stat=%d exist=%d",
			originFs.openCount.Load(), originFs.statCount.Load(), originFs.existCount.Load())
	}
	if cacheFs.existCount.Load() != 1 {
		t.Fatalf("expected 1 Cache.Fs.Exist call (only for webp_cover/clip.mp4), got %d", cacheFs.existCount.Load())
	}
	if queue.Count() != 1 || queue.sources[0] != "webp_cover/clip.mp4" {
		t.Fatalf("expected only webp_cover/clip.mp4 enqueued, got %v", queue.sources)
	}
}

func TestScanCachedVideos_MissingPosterAndModifiedVideoEnqueue(t *testing.T) {
	originDir := t.TempDir()
	cacheDir := t.TempDir()

	infoUnchanged := writeTestFile(t, originDir, "unchanged_no_poster.mp4", []byte("unchanged"))
	infoModified := writeTestFile(t, originDir, "modified.mp4", []byte("modified-content-longer"))
	// Poster already exists for modified.mp4, but file size changed so it must still re-enqueue.
	writeTestFile(t, cacheDir, posterCachePath("modified.mp4"), []byte("stale-poster"))

	originFs := newCountingStorage(storage.NewLocalFs(originDir))
	cacheFs := newCountingStorage(storage.NewLocalFs(cacheDir))
	cache := NewCacheManager(cacheFs, nil)
	cache.UpsertVideoMeta("unchanged_no_poster.mp4", VideoMeta{
		Path: "unchanged_no_poster.mp4", Width: 1920, Height: 1080, DurationSec: 10,
		SizeBytes: infoUnchanged.Size(), ModTimeUnixNano: infoUnchanged.ModTime().UnixNano(),
	})
	cache.UpsertVideoMeta("modified.mp4", VideoMeta{
		Path: "modified.mp4", Width: 1920, Height: 1080, DurationSec: 10,
		SizeBytes: infoModified.Size() - 5, ModTimeUnixNano: infoModified.ModTime().UnixNano(),
	})

	queue := &mockPosterQueue{}
	scanner := NewScanner(originFs, nil, cache, nil, queue)
	root := &TraverseNode{Directories: make(map[string]*TraverseNode)}

	scanner.Scan(root)

	if originFs.openCount.Load() != 0 || originFs.statCount.Load() != 0 || originFs.existCount.Load() != 0 {
		t.Fatalf("expected 0 OriginFs Open/Stat/Exist calls, got open=%d stat=%d exist=%d",
			originFs.openCount.Load(), originFs.statCount.Load(), originFs.existCount.Load())
	}

	got := append([]string(nil), queue.sources...)
	sort.Strings(got)
	want := []string{"modified.mp4", "unchanged_no_poster.mp4"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("expected enqueued posters %v, got %v", want, got)
	}
}

func setupCachedVideosFixture(b *testing.B, numDirs, videosPerDir int) (*countingStorage, *countingStorage, *CacheManager) {
	b.Helper()
	originDir := b.TempDir()
	cacheDir := b.TempDir()

	items := make([]ScanItem, 0, numDirs*(videosPerDir+1))
	videoMeta := make(map[string]VideoMeta, numDirs*videosPerDir)

	for d := 0; d < numDirs; d++ {
		dirName := fmt.Sprintf("dir_%02d", d)
		items = append(items, ScanItem{Type: ItemDir, Path: dirName, Name: dirName})
		for v := 0; v < videosPerDir; v++ {
			name := fmt.Sprintf("video_%03d.mp4", v)
			relPath := path.Join(dirName, name)
			info := writeTestFile(b, originDir, relPath, []byte("stub-video"))
			writeTestFile(b, cacheDir, posterCachePath(relPath), []byte("stub-poster"))
			items = append(items, ScanItem{
				Type:        ItemVideo,
				Path:        relPath,
				Name:        name,
				Width:       1920,
				Height:      1080,
				DurationSec: 30,
			})
			videoMeta[relPath] = VideoMeta{
				Path:            relPath,
				Width:           1920,
				Height:          1080,
				DurationSec:     30,
				SizeBytes:       info.Size(),
				ModTimeUnixNano: info.ModTime().UnixNano(),
			}
		}
	}

	writeJSONCache(b, cacheDir, ImgStructureCache, items)
	writeJSONCache(b, cacheDir, VideoMetaCache, videoMeta)

	originFs := newCountingStorage(storage.NewLocalFs(originDir))
	cacheFs := newCountingStorage(storage.NewLocalFs(cacheDir))
	cache := NewCacheManager(cacheFs, nil)
	return originFs, cacheFs, cache
}

func BenchmarkRestoreCachedVideos(b *testing.B) {
	originFs, cacheFs, cache := setupCachedVideosFixture(b, 20, 50)
	queue := &mockPosterQueue{}
	scanner := NewScanner(originFs, nil, cache, nil, queue)

	var totalOriginCalls, totalCacheExist int64
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		originFs.reset()
		cacheFs.reset()
		root := &TraverseNode{Directories: make(map[string]*TraverseNode)}
		if _, err := scanner.Restore(root); err != nil {
			b.Fatalf("Restore failed: %v", err)
		}
		totalOriginCalls += originFs.totalOriginCalls()
		totalCacheExist += cacheFs.existCount.Load()
	}
	b.StopTimer()

	b.ReportMetric(float64(totalOriginCalls)/float64(b.N), "origin_calls/op")
	b.ReportMetric(float64(totalCacheExist)/float64(b.N), "cache_exist/op")
}

func BenchmarkScanCachedVideos(b *testing.B) {
	originFs, cacheFs, cache := setupCachedVideosFixture(b, 20, 50)
	if _, err := cache.LoadScanItems(); err != nil {
		b.Fatalf("LoadScanItems failed: %v", err)
	}
	queue := &mockPosterQueue{}
	scanner := NewScanner(originFs, nil, cache, nil, queue)

	var totalOriginCalls, totalOriginOpen, totalOriginExist, totalOriginReadDir, totalCacheExist int64
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		originFs.reset()
		cacheFs.reset()
		root := &TraverseNode{Directories: make(map[string]*TraverseNode)}
		scanner.Scan(root)
		totalOriginCalls += originFs.totalOriginCalls()
		totalOriginOpen += originFs.openCount.Load()
		totalOriginExist += originFs.existCount.Load()
		totalOriginReadDir += originFs.readDirCount.Load()
		totalCacheExist += cacheFs.existCount.Load()
	}
	b.StopTimer()

	b.ReportMetric(float64(totalOriginCalls)/float64(b.N), "origin_calls/op")
	b.ReportMetric(float64(totalOriginOpen)/float64(b.N), "origin_open/op")
	b.ReportMetric(float64(totalOriginExist)/float64(b.N), "origin_exist/op")
	b.ReportMetric(float64(totalOriginReadDir)/float64(b.N), "origin_readdir/op")
	b.ReportMetric(float64(totalCacheExist)/float64(b.N), "cache_exist/op")
}
