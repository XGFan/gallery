package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gallery/common/storage"
)

type stubFile struct {
	*bytes.Reader
}

func (f *stubFile) Close() error                       { return nil }
func (f *stubFile) Readdir(int) ([]os.FileInfo, error) { return nil, nil }
func (f *stubFile) Stat() (os.FileInfo, error)         { return nil, nil }

type stubCacheStorage struct {
	mu       sync.Mutex
	files    map[string][]byte
	saves    map[string]int
	saveHook func(name string, data []byte) error
}

func newStubCacheStorage() *stubCacheStorage {
	return &stubCacheStorage{
		files: make(map[string][]byte),
		saves: make(map[string]int),
	}
}

func (s *stubCacheStorage) OpenOrMkdir(string) storage.Storage { return s }
func (s *stubCacheStorage) Rename(string, string) error        { return nil }
func (s *stubCacheStorage) Exist(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.files[name]
	return ok
}
func (s *stubCacheStorage) ReadDir(string) ([]os.FileInfo, error) { return nil, nil }
func (s *stubCacheStorage) Open(name string) (http.File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, ok := s.files[name]
	if !ok {
		return nil, os.ErrNotExist
	}
	cp := append([]byte(nil), data...)
	return &stubFile{bytes.NewReader(cp)}, nil
}
func (s *stubCacheStorage) Read(name string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, ok := s.files[name]
	if !ok {
		return nil, os.ErrNotExist
	}
	return append([]byte(nil), data...), nil
}
func (s *stubCacheStorage) Join(parts ...string) string { return "" }
func (s *stubCacheStorage) Create(string) (storage.FileInf, error) {
	return nil, errors.New("not implemented")
}
func (s *stubCacheStorage) GetPath() string { return "" }
func (s *stubCacheStorage) Save(name string, reader io.ReadCloser) error {
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil {
		return err
	}

	s.mu.Lock()
	hook := s.saveHook
	s.mu.Unlock()

	if hook != nil {
		if err := hook(name, data); err != nil {
			return err
		}
	}

	s.mu.Lock()
	s.files[name] = data
	s.saves[name]++
	s.mu.Unlock()
	return nil
}

func (s *stubCacheStorage) saveCount(name string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saves[name]
}

func (s *stubCacheStorage) decodeVideoMeta(t *testing.T) map[string]VideoMeta {
	t.Helper()
	data, err := s.Read(VideoMetaCache)
	if err != nil {
		t.Fatalf("read %s: %v", VideoMetaCache, err)
	}
	var meta map[string]VideoMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		t.Fatalf("unmarshal %s: %v", VideoMetaCache, err)
	}
	return meta
}

func videoTree(paths ...string) *TraverseNode {
	root := &TraverseNode{Directories: make(map[string]*TraverseNode)}
	for _, p := range paths {
		root.Videos = append(root.Videos, VideoNode{Node: Node{Path: p}})
	}
	return root
}

func TestCacheManagerSave_DoesNotBlockVideoMetaOpsDuringDiskIO(t *testing.T) {
	fs := newStubCacheStorage()
	saveStarted := make(chan struct{})
	releaseSave := make(chan struct{})
	fs.saveHook = func(name string, _ []byte) error {
		if name == VideoMetaCache {
			close(saveStarted)
			<-releaseSave
		}
		return nil
	}

	cache := NewCacheManager(fs, nil)
	modTime := time.Unix(1700000000, 123456789)
	initialMeta := VideoMeta{
		Path:            "v1.mp4",
		DurationSec:     12.5,
		Width:           1920,
		Height:          1080,
		SizeBytes:       4096,
		ModTimeUnixNano: modTime.UnixNano(),
	}
	cache.UpsertVideoMeta("v1.mp4", initialMeta)
	root := videoTree("v1.mp4", "v2.mp4")

	saveDone := make(chan error, 1)
	go func() {
		saveDone <- cache.Save(root)
	}()

	select {
	case <-saveStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Save to enter Fs.Save")
	}

	opsDone := make(chan struct{})
	go func() {
		defer close(opsDone)
		got, ok := cache.GetVideoMeta("v1.mp4")
		if !ok || got != initialMeta {
			t.Errorf("GetVideoMeta = (%+v, %v), want (%+v, true)", got, ok, initialMeta)
		}
		if cache.NeedsVideoMetaRefresh("v1.mp4", modTime, initialMeta.SizeBytes) {
			t.Error("NeedsVideoMetaRefresh = true, want false")
		}
		cache.UpsertVideoMeta("v2.mp4", VideoMeta{Path: "v2.mp4", DurationSec: 5, Width: 1280, Height: 720})
	}()

	select {
	case <-opsDone:
	case <-time.After(2 * time.Second):
		close(releaseSave)
		t.Fatal("video metadata operations blocked while CacheManager.Save was inside Fs.Save")
	}

	close(releaseSave)
	if err := <-saveDone; err != nil {
		t.Fatalf("Save returned error: %v", err)
	}
}

func TestCacheManagerSave_ConcurrentUpsertDuringSavePersistsOnNextSave(t *testing.T) {
	fs := newStubCacheStorage()
	firstSaveStarted := make(chan struct{})
	releaseFirstSave := make(chan struct{})
	var videoSaves atomic.Int32
	fs.saveHook = func(name string, _ []byte) error {
		if name == VideoMetaCache && videoSaves.Add(1) == 1 {
			close(firstSaveStarted)
			<-releaseFirstSave
		}
		return nil
	}

	cache := NewCacheManager(fs, nil)
	v1Old := VideoMeta{Path: "v1.mp4", DurationSec: 10, Width: 1280, Height: 720, SizeBytes: 100, ModTimeUnixNano: 1000}
	v1New := VideoMeta{Path: "v1.mp4", DurationSec: 20, Width: 1920, Height: 1080, SizeBytes: 200, ModTimeUnixNano: 2000}
	v2 := VideoMeta{Path: "v2.mp4", DurationSec: 30, Width: 640, Height: 480, SizeBytes: 300, ModTimeUnixNano: 3000}

	cache.UpsertVideoMeta("v1.mp4", v1Old)
	root := videoTree("v1.mp4", "v2.mp4")

	saveDone := make(chan error, 1)
	go func() {
		saveDone <- cache.Save(root)
	}()

	<-firstSaveStarted

	// Mutate existing entry and insert new entry while the first Save is writing to disk.
	cache.UpsertVideoMeta("v1.mp4", v1New)
	cache.UpsertVideoMeta("v2.mp4", v2)

	close(releaseFirstSave)
	if err := <-saveDone; err != nil {
		t.Fatalf("first Save error: %v", err)
	}

	firstPersisted := fs.decodeVideoMeta(t)
	if len(firstPersisted) != 1 || firstPersisted["v1.mp4"] != v1Old {
		t.Fatalf("first persisted video meta = %+v, want only v1Old", firstPersisted)
	}

	if err := cache.Save(root); err != nil {
		t.Fatalf("second Save error: %v", err)
	}

	secondPersisted := fs.decodeVideoMeta(t)
	if len(secondPersisted) != 2 || secondPersisted["v1.mp4"] != v1New || secondPersisted["v2.mp4"] != v2 {
		t.Fatalf("second persisted video meta = %+v, want v1New and v2", secondPersisted)
	}
	if fs.saveCount(VideoMetaCache) != 2 {
		t.Fatalf("video meta save count = %d, want 2", fs.saveCount(VideoMetaCache))
	}
}

func TestCacheManagerSave_FailedSaveRetriesOnNextSave(t *testing.T) {
	fs := newStubCacheStorage()
	var failVideoMeta atomic.Bool
	failVideoMeta.Store(true)
	fs.saveHook = func(name string, _ []byte) error {
		if name == VideoMetaCache && failVideoMeta.Load() {
			return errors.New("disk full")
		}
		return nil
	}

	cache := NewCacheManager(fs, nil)
	v1 := VideoMeta{Path: "v1.mp4", DurationSec: 15, Width: 1920, Height: 1080}
	cache.UpsertVideoMeta("v1.mp4", v1)
	root := videoTree("v1.mp4")

	if err := cache.Save(root); err != nil {
		t.Fatalf("first Save error: %v", err)
	}
	if fs.saveCount(VideoMetaCache) != 0 {
		t.Fatalf("save count after failed write = %d, want 0", fs.saveCount(VideoMetaCache))
	}

	failVideoMeta.Store(false)
	if err := cache.Save(root); err != nil {
		t.Fatalf("retry Save error: %v", err)
	}
	if fs.saveCount(VideoMetaCache) != 1 {
		t.Fatalf("save count after retry = %d, want 1", fs.saveCount(VideoMetaCache))
	}
	persisted := fs.decodeVideoMeta(t)
	if persisted["v1.mp4"] != v1 {
		t.Fatalf("persisted video meta = %+v, want %+v", persisted["v1.mp4"], v1)
	}

	// Subsequent clean save should skip disk write.
	if err := cache.Save(root); err != nil {
		t.Fatalf("clean Save error: %v", err)
	}
	if fs.saveCount(VideoMetaCache) != 1 {
		t.Fatalf("save count after clean save = %d, want 1", fs.saveCount(VideoMetaCache))
	}
}

func TestCacheManagerSave_CleanSaveSkipBehavior(t *testing.T) {
	fs := newStubCacheStorage()
	initial := map[string]VideoMeta{
		"v1.mp4": {Path: "v1.mp4", DurationSec: 8.5, Width: 1280, Height: 720, SizeBytes: 512, ModTimeUnixNano: 42},
	}
	raw, err := json.Marshal(initial)
	if err != nil {
		t.Fatalf("marshal initial: %v", err)
	}
	fs.files[VideoMetaCache] = raw

	cache := NewCacheManager(fs, nil)
	if _, err := cache.LoadScanItems(); err != nil {
		t.Fatalf("LoadScanItems error: %v", err)
	}

	root := videoTree("v1.mp4")
	// 1. First clean scan after LoadScanItems skips disk write.
	if err := cache.Save(root); err != nil {
		t.Fatalf("Save after LoadScanItems error: %v", err)
	}
	if fs.saveCount(VideoMetaCache) != 0 {
		t.Fatalf("save count after initial clean save = %d, want 0", fs.saveCount(VideoMetaCache))
	}

	// 2. Idempotent UpsertVideoMeta with identical value does not trigger write.
	cache.UpsertVideoMeta("v1.mp4", initial["v1.mp4"])
	if err := cache.Save(root); err != nil {
		t.Fatalf("Save after idempotent upsert error: %v", err)
	}
	if fs.saveCount(VideoMetaCache) != 0 {
		t.Fatalf("save count after idempotent upsert = %d, want 0", fs.saveCount(VideoMetaCache))
	}

	// 3. Changing and reverting back to saved value skips write via maps.Equal.
	modified := initial["v1.mp4"]
	modified.DurationSec = 99
	cache.UpsertVideoMeta("v1.mp4", modified)
	cache.UpsertVideoMeta("v1.mp4", initial["v1.mp4"])
	if err := cache.Save(root); err != nil {
		t.Fatalf("Save after revert error: %v", err)
	}
	if fs.saveCount(VideoMetaCache) != 0 {
		t.Fatalf("save count after revert = %d, want 0", fs.saveCount(VideoMetaCache))
	}

	// 4. Pruning removed video triggers a write, followed by clean skip.
	if err := cache.Save(videoTree()); err != nil {
		t.Fatalf("Save after prune error: %v", err)
	}
	if fs.saveCount(VideoMetaCache) != 1 {
		t.Fatalf("save count after prune = %d, want 1", fs.saveCount(VideoMetaCache))
	}
	if got := fs.decodeVideoMeta(t); len(got) != 0 {
		t.Fatalf("persisted video meta after prune = %+v, want empty", got)
	}
	if err := cache.Save(videoTree()); err != nil {
		t.Fatalf("Save after empty clean scan error: %v", err)
	}
	if fs.saveCount(VideoMetaCache) != 1 {
		t.Fatalf("save count after post-prune clean scan = %d, want 1", fs.saveCount(VideoMetaCache))
	}
}

func TestCacheManagerSave_OverlappingSavesNoRace(t *testing.T) {
	fs := newStubCacheStorage()
	fs.saveHook = func(name string, _ []byte) error {
		if name == VideoMetaCache {
			time.Sleep(5 * time.Millisecond)
		}
		return nil
	}

	cache := NewCacheManager(fs, nil)
	root := videoTree("v1.mp4", "v2.mp4")
	cache.UpsertVideoMeta("v1.mp4", VideoMeta{Path: "v1.mp4", DurationSec: 1})

	var wg sync.WaitGroup
	wg.Add(4)
	go func() {
		defer wg.Done()
		_ = cache.Save(root)
	}()
	go func() {
		defer wg.Done()
		cache.UpsertVideoMeta("v2.mp4", VideoMeta{Path: "v2.mp4", DurationSec: 2})
		_ = cache.Save(root)
	}()
	go func() {
		defer wg.Done()
		for i := range 20 {
			cache.UpsertVideoMeta("v1.mp4", VideoMeta{Path: "v1.mp4", DurationSec: float64(i)})
		}
	}()
	go func() {
		defer wg.Done()
		for range 20 {
			_, _ = cache.GetVideoMeta("v1.mp4")
		}
	}()
	wg.Wait()

	// Final save ensures the latest state is persisted.
	if err := cache.Save(root); err != nil {
		t.Fatalf("final Save error: %v", err)
	}
	persisted := fs.decodeVideoMeta(t)
	if persisted["v1.mp4"].DurationSec != 19 || persisted["v2.mp4"].DurationSec != 2 {
		t.Fatalf("final persisted video meta = %+v, want v1=19 and v2=2", persisted)
	}
}

func BenchmarkCacheSaveGetVideoMetaStall(b *testing.B) {
	const numVideos = 10000
	delays := []time.Duration{0, 50 * time.Millisecond}

	for _, delay := range delays {
		b.Run(fmt.Sprintf("delay=%s", delay), func(b *testing.B) {
			fs := newStubCacheStorage()
			fs.saveHook = func(name string, _ []byte) error {
				if name == VideoMetaCache && delay > 0 {
					time.Sleep(delay)
				}
				return nil
			}

			cache := NewCacheManager(fs, nil)
			root := &TraverseNode{Directories: make(map[string]*TraverseNode)}
			root.Videos = make([]VideoNode, numVideos)
			for i := range numVideos {
				path := fmt.Sprintf("dir/%05d.mp4", i)
				root.Videos[i] = VideoNode{Node: Node{Path: path}}
				cache.UpsertVideoMeta(path, VideoMeta{
					Path:            path,
					DurationSec:     float64(i) + 0.5,
					Width:           1920,
					Height:          1080,
					SizeBytes:       int64(i+1) * 1024,
					ModTimeUnixNano: int64(i + 1),
				})
			}

			var maxStall atomic.Int64
			stop := make(chan struct{})
			done := make(chan struct{})
			go func() {
				defer close(done)
				for {
					select {
					case <-stop:
						return
					default:
						start := time.Now()
						_, _ = cache.GetVideoMeta("dir/00000.mp4")
						elapsed := time.Since(start).Nanoseconds()
						for {
							cur := maxStall.Load()
							if elapsed <= cur || maxStall.CompareAndSwap(cur, elapsed) {
								break
							}
						}
					}
				}
			}()

			b.ResetTimer()
			for i := range b.N {
				cache.UpsertVideoMeta("dir/00000.mp4", VideoMeta{
					Path:            "dir/00000.mp4",
					DurationSec:     float64(i + 1),
					Width:           1920,
					Height:          1080,
					SizeBytes:       1024,
					ModTimeUnixNano: int64(i + 1),
				})
				if err := cache.Save(root); err != nil {
					b.Fatalf("Save error: %v", err)
				}
			}
			b.StopTimer()
			close(stop)
			<-done

			b.ReportMetric(float64(maxStall.Load())/float64(time.Millisecond), "max-stall-ms")
		})
	}
}
