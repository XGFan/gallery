package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"runtime/debug"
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

type countingStorage struct {
	storage.Storage
	openCalls atomic.Int64
}

func (cs *countingStorage) Open(name string) (http.File, error) {
	cs.openCalls.Add(1)
	return cs.Storage.Open(name)
}

func countOpenFDs(tb testing.TB) (int, bool) {
	tb.Helper()
	for _, fdDir := range []string{"/proc/self/fd", "/dev/fd"} {
		entries, err := os.ReadDir(fdDir)
		if err == nil {
			return len(entries), true
		}
	}
	return 0, false
}

func setupCachedVideoTree(tb testing.TB, dirCount, videosPerDir int) (*countingStorage, *CacheManager) {
	tb.Helper()
	rootDir := tb.TempDir()
	cacheFiles := make(map[string]*fakeFileInfo, dirCount*videosPerDir)
	cacheFs := newFakeStorage(cacheFiles)
	cache := NewCacheManager(cacheFs, nil)

	for d := 0; d < dirCount; d++ {
		subRel := fmt.Sprintf("dir_%03d", d)
		subAbs := filepath.Join(rootDir, subRel)
		if err := os.MkdirAll(subAbs, 0o755); err != nil {
			tb.Fatal(err)
		}
		for v := 0; v < videosPerDir; v++ {
			name := fmt.Sprintf("video_%02d.mp4", v)
			rel := path.Join(subRel, name)
			abs := filepath.Join(subAbs, name)
			content := fmt.Sprintf("fake-video-payload-%d-%d", d, v)
			if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
				tb.Fatal(err)
			}
			info, err := os.Stat(abs)
			if err != nil {
				tb.Fatal(err)
			}
			cache.UpsertVideoMeta(rel, VideoMeta{
				Path:            rel,
				DurationSec:     15.5,
				Width:           1920,
				Height:          1080,
				SizeBytes:       info.Size(),
				ModTimeUnixNano: info.ModTime().UnixNano(),
			})
			posterPath := rel + ".poster.jpg"
			cacheFiles[posterPath] = &fakeFileInfo{
				name:    path.Base(posterPath),
				size:    100,
				modTime: info.ModTime(),
			}
		}
	}

	localFs := storage.NewLocalFs(rootDir)
	if closer, ok := localFs.(io.Closer); ok {
		tb.Cleanup(func() { _ = closer.Close() })
	}
	return &countingStorage{Storage: localFs}, cache
}

func TestScanner_CachedRegularVideosSkipOriginOpen(t *testing.T) {
	originFs, cache := setupCachedVideoTree(t, 4, 3)
	queue := &mockPosterQueue{}
	scanner := NewScanner(originFs, nil, cache, nil, queue)
	root := &TraverseNode{Directories: make(map[string]*TraverseNode)}

	scanner.Scan(root)

	if got := len(root.Video()); got != 12 {
		t.Fatalf("expected 12 videos, got %d", got)
	}
	if got := originFs.openCalls.Load(); got != 0 {
		t.Fatalf("expected 0 OriginFs.Open calls for cached regular videos, got %d", got)
	}
	if got := queue.Count(); got != 0 {
		t.Fatalf("expected 0 poster enqueues for cached videos with posters, got %d", got)
	}
}

func TestScanner_SymlinkVideoFallsBackToOriginOpen(t *testing.T) {
	targetDir := t.TempDir()
	targetPath := filepath.Join(targetDir, "real_video.mp4")
	targetPayload := bytes.Repeat([]byte("v"), 4096)
	if err := os.WriteFile(targetPath, targetPayload, 0o644); err != nil {
		t.Fatal(err)
	}
	targetInfo, err := os.Stat(targetPath)
	if err != nil {
		t.Fatal(err)
	}

	rootDir := t.TempDir()
	linkPath := filepath.Join(rootDir, "linked.mp4")
	if err := os.Symlink(targetPath, linkPath); err != nil {
		t.Skipf("symlinks unsupported in this environment: %v", err)
	}

	cacheFs := newFakeStorage(map[string]*fakeFileInfo{
		"linked.mp4.poster.jpg": {name: "linked.mp4.poster.jpg", size: 100, modTime: targetInfo.ModTime()},
	})
	cache := NewCacheManager(cacheFs, nil)
	cache.UpsertVideoMeta("linked.mp4", VideoMeta{
		Path:            "linked.mp4",
		DurationSec:     21.5,
		Width:           1280,
		Height:          720,
		SizeBytes:       targetInfo.Size(),
		ModTimeUnixNano: targetInfo.ModTime().UnixNano(),
	})

	localFs := storage.NewLocalFs(rootDir)
	if closer, ok := localFs.(io.Closer); ok {
		t.Cleanup(func() { _ = closer.Close() })
	}
	originFs := &countingStorage{Storage: localFs}

	scanner := NewScanner(originFs, nil, cache, nil, &mockPosterQueue{})
	root := &TraverseNode{Directories: make(map[string]*TraverseNode)}

	scanner.Scan(root)

	videos := root.Video()
	if len(videos) != 1 {
		t.Fatalf("expected 1 symlinked video, got %d", len(videos))
	}
	if videos[0].Width != 1280 || videos[0].Height != 720 || videos[0].DurationSec != 21.5 {
		t.Fatalf("unexpected video metadata: %+v", videos[0])
	}
	if got := originFs.openCalls.Load(); got != 1 {
		t.Fatalf("expected 1 OriginFs.Open fallback call for symlinked video, got %d", got)
	}
}

func TestScanner_CacheRestoredVideoFallsBackToOriginOpen(t *testing.T) {
	modTime := time.Now()
	originBase := newFakeStorage(map[string]*fakeFileInfo{
		"album/clip.mp4": {name: "clip.mp4", size: 2048, modTime: modTime},
	})
	originFs := &countingStorage{Storage: originBase}
	cacheFs := newFakeStorage(map[string]*fakeFileInfo{
		"album/clip.mp4.poster.jpg": {name: "clip.mp4.poster.jpg", size: 100, modTime: modTime},
	})
	cache := NewCacheManager(cacheFs, nil)
	cache.UpsertVideoMeta("album/clip.mp4", VideoMeta{
		Path:            "album/clip.mp4",
		DurationSec:     9.5,
		Width:           1920,
		Height:          1080,
		SizeBytes:       2048,
		ModTimeUnixNano: modTime.UnixNano(),
	})

	scanner := NewScanner(originFs, nil, cache, nil, &mockPosterQueue{})
	root := &TraverseNode{Directories: make(map[string]*TraverseNode)}

	source := scanner.StartCacheStream([]ScanItem{
		{Type: ItemVideo, Path: "album/clip.mp4", Name: "clip.mp4"},
	})
	scanner.RunPipeline(root, source)

	videos := root.Video()
	if len(videos) != 1 {
		t.Fatalf("expected 1 restored video, got %d", len(videos))
	}
	if got := originFs.openCalls.Load(); got != 1 {
		t.Fatalf("expected 1 OriginFs.Open fallback call for cache-restored video, got %d", got)
	}
}

func TestScanItem_TransientMetaOmittedFromJSON(t *testing.T) {
	item := ScanItem{
		Type:        ItemVideo,
		Path:        "a/video.mp4",
		Name:        "video.mp4",
		Width:       1920,
		Height:      1080,
		DurationSec: 10,
		FileSize:    4096,
		ModTime:     time.Now(),
		HasFileMeta: true,
	}
	raw, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"FileSize", "ModTime", "HasFileMeta", "file_size", "mod_time", "has_file_meta"} {
		if _, exists := decoded[forbidden]; exists {
			t.Fatalf("transient field %q leaked into JSON: %s", forbidden, string(raw))
		}
	}
}

func BenchmarkScanner_CachedVideoTree(b *testing.B) {
	const (
		dirCount     = 200
		videosPerDir = 2
	)
	originFs, cache := setupCachedVideoTree(b, dirCount, videosPerDir)
	scanner := NewScanner(originFs, nil, cache, nil, &mockPosterQueue{})

	prevLogOut := log.Writer()
	log.SetOutput(io.Discard)
	defer log.SetOutput(prevLogOut)

	// Warm up once so CacheManager's steady-state diff maps are populated.
	warmupRoot := &TraverseNode{Directories: make(map[string]*TraverseNode)}
	scanner.Scan(warmupRoot)

	prevGC := debug.SetGCPercent(-1)
	defer debug.SetGCPercent(prevGC)

	var totalFDDelta int64
	var totalOpenCalls int64
	fdSupported := true

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		runtime.GC()
		fdBefore, ok := countOpenFDs(b)
		if !ok {
			fdSupported = false
		}
		originFs.openCalls.Store(0)
		root := &TraverseNode{Directories: make(map[string]*TraverseNode)}
		b.StartTimer()

		scanner.Scan(root)

		b.StopTimer()
		totalOpenCalls += originFs.openCalls.Load()
		if fdSupported {
			if fdAfter, ok := countOpenFDs(b); ok {
				totalFDDelta += int64(fdAfter - fdBefore)
			}
		}
		if got := len(root.Video()); got != dirCount*videosPerDir {
			b.Fatalf("expected %d videos, got %d", dirCount*videosPerDir, got)
		}
		b.StartTimer()
	}
	b.StopTimer()

	b.ReportMetric(float64(totalOpenCalls)/float64(b.N), "open_calls/op")
	if fdSupported {
		b.ReportMetric(float64(totalFDDelta)/float64(b.N), "fd_delta/op")
	}
}
