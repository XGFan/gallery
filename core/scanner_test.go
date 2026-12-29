package core

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"reflect"
	"sync"
	"testing"
	"time"

	"gallery/common/storage"
)

type fakeFileInfo struct {
	name    string
	size    int64
	modTime time.Time
	statErr error
}

func (fi fakeFileInfo) Name() string       { return fi.name }
func (fi fakeFileInfo) Size() int64        { return fi.size }
func (fi fakeFileInfo) Mode() os.FileMode  { return 0644 }
func (fi fakeFileInfo) ModTime() time.Time { return fi.modTime }
func (fi fakeFileInfo) IsDir() bool        { return false }
func (fi fakeFileInfo) Sys() interface{}   { return nil }

type fakeFile struct {
	*bytes.Reader
	info    os.FileInfo
	statErr error
}

func (f *fakeFile) Close() error { return nil }
func (f *fakeFile) Stat() (os.FileInfo, error) {
	if f.statErr != nil {
		return nil, f.statErr
	}
	return f.info, nil
}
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
	return &fakeFile{Reader: bytes.NewReader(nil), info: info, statErr: info.statErr}, nil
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

type recordingPosterQueue struct {
	onEnqueue func(source string)
}

func (q *recordingPosterQueue) Enqueue(source string) {
	if q.onEnqueue != nil {
		q.onEnqueue(source)
	}
}

func TestResolveVideoMeta_CacheHitAndDurationValidation(t *testing.T) {
	modTime := time.Now().Truncate(time.Second)
	originFs := newFakeStorage(map[string]*fakeFileInfo{
		"clip.mp4": {name: "clip.mp4", size: 1024, modTime: modTime},
	})
	cache := NewCacheManager(newFakeStorage(nil), nil)
	cache.UpsertVideoMeta("clip.mp4", VideoMeta{
		Path:            "clip.mp4",
		DurationSec:     0,
		Width:           1920,
		Height:          1080,
		SizeBytes:       1024,
		ModTimeUnixNano: modTime.UnixNano(),
	})

	probeCalls := 0
	scanner := NewScanner(originFs, nil, cache, nil, nil)
	scanner.probeVideoMeta = func(absPath string) (int, int, float64, error) {
		probeCalls++
		return 1920, 1080, 15.5, nil
	}

	// Without RequireDuration, cached width/height is a hit even with DurationSec == 0.
	meta, err := scanner.ResolveVideoMeta("clip.mp4", VideoMetaOptions{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if probeCalls != 0 {
		t.Fatalf("expected cache hit without probe, got %d probe calls", probeCalls)
	}
	if meta.Width != 1920 || meta.Height != 1080 || meta.DurationSec != 0 {
		t.Fatalf("unexpected cached meta: %+v", meta)
	}

	// With RequireDuration, DurationSec == 0 forces a probe and updates cache.
	meta, err = scanner.ResolveVideoMeta("clip.mp4", VideoMetaOptions{RequireDuration: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if probeCalls != 1 {
		t.Fatalf("expected 1 probe call when duration is required, got %d", probeCalls)
	}
	if meta.DurationSec != 15.5 {
		t.Fatalf("expected updated duration 15.5, got %v", meta.DurationSec)
	}

	// Subsequent RequireDuration call hits the updated cache.
	meta, err = scanner.ResolveVideoMeta("clip.mp4", VideoMetaOptions{RequireDuration: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if probeCalls != 1 {
		t.Fatalf("expected cache hit after upsert, got %d probe calls", probeCalls)
	}
	if meta.DurationSec != 15.5 {
		t.Fatalf("expected cached duration 15.5, got %v", meta.DurationSec)
	}
}

func TestResolveVideoMeta_RefreshTriggers(t *testing.T) {
	baseTime := time.Now().Truncate(time.Second)
	tests := []struct {
		name     string
		cached   *VideoMeta
		fileSize int64
		fileTime time.Time
	}{
		{
			name:     "cache miss",
			cached:   nil,
			fileSize: 2048,
			fileTime: baseTime,
		},
		{
			name: "size changed",
			cached: &VideoMeta{
				Path:            "clip.mp4",
				DurationSec:     10,
				Width:           1280,
				Height:          720,
				SizeBytes:       1024,
				ModTimeUnixNano: baseTime.UnixNano(),
			},
			fileSize: 2048,
			fileTime: baseTime,
		},
		{
			name: "modTime changed",
			cached: &VideoMeta{
				Path:            "clip.mp4",
				DurationSec:     10,
				Width:           1280,
				Height:          720,
				SizeBytes:       2048,
				ModTimeUnixNano: baseTime.Add(-time.Minute).UnixNano(),
			},
			fileSize: 2048,
			fileTime: baseTime,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			originFs := newFakeStorage(map[string]*fakeFileInfo{
				"clip.mp4": {name: "clip.mp4", size: tt.fileSize, modTime: tt.fileTime},
			})
			cache := NewCacheManager(newFakeStorage(nil), nil)
			if tt.cached != nil {
				cache.UpsertVideoMeta("clip.mp4", *tt.cached)
			}

			var probedPath string
			scanner := NewScanner(originFs, nil, cache, nil, nil)
			scanner.probeVideoMeta = func(absPath string) (int, int, float64, error) {
				probedPath = absPath
				return 1920, 1080, 42.0, nil
			}

			meta, err := scanner.ResolveVideoMeta("clip.mp4", VideoMetaOptions{RequireDuration: true})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if probedPath != "/fake/clip.mp4" {
				t.Fatalf("expected probe on /fake/clip.mp4, got %q", probedPath)
			}
			if meta.Width != 1920 || meta.Height != 1080 || meta.DurationSec != 42.0 || meta.SizeBytes != tt.fileSize || meta.ModTimeUnixNano != tt.fileTime.UnixNano() {
				t.Fatalf("unexpected resolved meta: %+v", meta)
			}

			cachedMeta, ok := cache.GetVideoMeta("clip.mp4")
			if !ok || cachedMeta != meta {
				t.Fatalf("expected cache upsert %+v, got ok=%v meta=%+v", meta, ok, cachedMeta)
			}
		})
	}
}

func TestResolveVideoMeta_PosterEnqueueOrder(t *testing.T) {
	modTime := time.Now().Truncate(time.Second)

	t.Run("enqueues before probe on miss", func(t *testing.T) {
		originFs := newFakeStorage(map[string]*fakeFileInfo{
			"clip.mp4": {name: "clip.mp4", size: 1024, modTime: modTime},
		})
		cache := NewCacheManager(newFakeStorage(nil), nil)

		var events []string
		queue := &recordingPosterQueue{
			onEnqueue: func(source string) {
				events = append(events, "enqueue:"+source)
			},
		}
		scanner := NewScanner(originFs, nil, cache, nil, queue)
		scanner.probeVideoMeta = func(absPath string) (int, int, float64, error) {
			events = append(events, "probe:"+absPath)
			return 1280, 720, 9.0, nil
		}

		if _, err := scanner.ResolveVideoMeta("clip.mp4", VideoMetaOptions{EnqueuePoster: true}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []string{"enqueue:clip.mp4", "probe:/fake/clip.mp4"}
		if !reflect.DeepEqual(events, want) {
			t.Fatalf("expected events %v, got %v", want, events)
		}
	})

	t.Run("enqueues before cache-hit return when poster is missing", func(t *testing.T) {
		originFs := newFakeStorage(map[string]*fakeFileInfo{
			"clip.mp4": {name: "clip.mp4", size: 1024, modTime: modTime},
		})
		cache := NewCacheManager(newFakeStorage(nil), nil)
		cache.UpsertVideoMeta("clip.mp4", VideoMeta{
			Path:            "clip.mp4",
			DurationSec:     9.0,
			Width:           1280,
			Height:          720,
			SizeBytes:       1024,
			ModTimeUnixNano: modTime.UnixNano(),
		})

		queue := &mockPosterQueue{}
		probeCalled := false
		scanner := NewScanner(originFs, nil, cache, nil, queue)
		scanner.probeVideoMeta = func(absPath string) (int, int, float64, error) {
			probeCalled = true
			return 0, 0, 0, errors.New("should not probe")
		}

		if _, err := scanner.ResolveVideoMeta("clip.mp4", VideoMetaOptions{EnqueuePoster: true}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if probeCalled {
			t.Fatal("expected cache hit without probe")
		}
		if queue.Count() != 1 {
			t.Fatalf("expected 1 poster enqueue on cache hit with missing poster, got %d", queue.Count())
		}
	})

	t.Run("does not enqueue when EnqueuePoster is false", func(t *testing.T) {
		originFs := newFakeStorage(map[string]*fakeFileInfo{
			"clip.mp4": {name: "clip.mp4", size: 1024, modTime: modTime},
		})
		cache := NewCacheManager(newFakeStorage(nil), nil)
		queue := &mockPosterQueue{}
		scanner := NewScanner(originFs, nil, cache, nil, queue)
		scanner.probeVideoMeta = func(absPath string) (int, int, float64, error) {
			return 1280, 720, 9.0, nil
		}

		if _, err := scanner.ResolveVideoMeta("clip.mp4", VideoMetaOptions{RequireDuration: true}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if queue.Count() != 0 {
			t.Fatalf("expected no poster enqueue when EnqueuePoster is false, got %d", queue.Count())
		}
	})
}

func TestResolveVideoMeta_Errors(t *testing.T) {
	statBoom := errors.New("stat failed")
	probeBoom := errors.New("ffprobe boom")
	modTime := time.Now().Truncate(time.Second)

	originFs := newFakeStorage(map[string]*fakeFileInfo{
		"badstat.mp4":  {name: "badstat.mp4", size: 10, modTime: modTime, statErr: statBoom},
		"badprobe.mp4": {name: "badprobe.mp4", size: 10, modTime: modTime},
	})
	cache := NewCacheManager(newFakeStorage(nil), nil)
	scanner := NewScanner(originFs, nil, cache, nil, nil)
	scanner.probeVideoMeta = func(absPath string) (int, int, float64, error) {
		return 0, 0, 0, probeBoom
	}

	if _, err := scanner.ResolveVideoMeta("missing.mp4", VideoMetaOptions{}); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist for missing file, got %v", err)
	} else {
		var probeErr videoProbeError
		if errors.As(err, &probeErr) {
			t.Fatalf("open error should not be wrapped as videoProbeError")
		}
	}

	if _, err := scanner.ResolveVideoMeta("badstat.mp4", VideoMetaOptions{}); !errors.Is(err, statBoom) {
		t.Fatalf("expected stat error, got %v", err)
	} else {
		var probeErr videoProbeError
		if errors.As(err, &probeErr) {
			t.Fatalf("stat error should not be wrapped as videoProbeError")
		}
	}

	if _, err := scanner.ResolveVideoMeta("badprobe.mp4", VideoMetaOptions{}); !errors.Is(err, probeBoom) {
		t.Fatalf("expected probe error, got %v", err)
	} else {
		var probeErr videoProbeError
		if !errors.As(err, &probeErr) {
			t.Fatalf("probe error should be wrapped as videoProbeError")
		}
		if err.Error() != probeBoom.Error() {
			t.Fatalf("expected probe error message %q, got %q", probeBoom.Error(), err.Error())
		}
	}
}
