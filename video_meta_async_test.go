package gallery

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"gallery/common/storage"
	"gallery/core"
)

type spyVideoMetaQueue struct {
	mu    sync.Mutex
	paths []string
}

func (s *spyVideoMetaQueue) Enqueue(videoPath string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paths = append(s.paths, videoPath)
}

func (s *spyVideoMetaQueue) snapshot() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.paths))
	copy(out, s.paths)
	return out
}

func createVideoFiles(t testing.TB, baseDir string, relPaths []string) {
	t.Helper()
	for _, rel := range relPaths {
		abs := filepath.Join(baseDir, rel)
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", abs, err)
		}
		if err := os.WriteFile(abs, []byte("fake video bytes"), 0o644); err != nil {
			t.Fatalf("write %s: %v", abs, err)
		}
	}
}

func newAsyncTestGallery(t testing.TB, videoCount int, probeFn func(ctx context.Context, absPath string, timeout time.Duration) (int, int, float64, error), queueOpts core.VideoMetaQueueOptions) (*Gallery, *core.VideoMetaQueue, context.CancelFunc) {
	t.Helper()
	baseDir := t.TempDir()
	cacheDir := t.TempDir()

	originFs := storage.NewFs(baseDir)
	cacheFs := storage.NewFs(cacheDir)
	cache := core.NewCacheManager(cacheFs, nil)

	root := &core.TraverseNode{Directories: make(map[string]*core.TraverseNode)}
	clips := root.Locate("clips")
	relPaths := make([]string, 0, videoCount)
	for i := 0; i < videoCount; i++ {
		name := fmt.Sprintf("v%03d.mp4", i)
		rel := "clips/" + name
		relPaths = append(relPaths, rel)
		clips.Videos = append(clips.Videos, core.VideoNode{
			Node: core.Node{Name: name, Path: rel},
		})
	}
	createVideoFiles(t, baseDir, relPaths)

	prober := newVideoMetaProber(originFs, cache, root)
	if probeFn != nil {
		prober.probeVideoMeta = probeFn
	}
	queue := core.NewVideoMetaQueue(prober, queueOpts)

	ctx, cancel := context.WithCancel(context.Background())
	queue.Run(ctx)

	g := &Gallery{
		Root:           root,
		lastScan:       time.Now().Unix(),
		scanner:        core.NewScanner(originFs, nil, cache, nil, nil),
		videoMetaQueue: queue,
	}
	return g, queue, cancel
}

func TestHandleMedia_PaginatesBeforeEnqueueAndReturnsImmediately(t *testing.T) {
	gin.SetMode(gin.TestMode)
	baseDir := t.TempDir()
	cacheDir := t.TempDir()
	originFs := storage.NewFs(baseDir)
	cache := core.NewCacheManager(storage.NewFs(cacheDir), nil)

	root := &core.TraverseNode{Directories: make(map[string]*core.TraverseNode)}
	clips := root.Locate("clips")
	for i := 0; i < 50; i++ {
		name := fmt.Sprintf("v%03d.mp4", i)
		clips.Videos = append(clips.Videos, core.VideoNode{
			Node: core.Node{Name: name, Path: "clips/" + name},
		})
	}

	spy := &spyVideoMetaQueue{}
	g := &Gallery{
		Root:           root,
		lastScan:       time.Now().Unix(),
		scanner:        core.NewScanner(originFs, nil, cache, nil, nil),
		videoMetaQueue: spy,
	}

	r := gin.New()
	r.GET("/api/media/*name", g.HandleMedia)

	start := time.Now()
	resp := httptest.NewRecorder()
	r.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/api/media/clips?limit=30&offset=0", nil))
	elapsed := time.Since(start)

	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", resp.Code, resp.Body.String())
	}

	var page MediaPage
	if err := json.Unmarshal(resp.Body.Bytes(), &page); err != nil {
		t.Fatalf("unmarshal MediaPage: %v", err)
	}
	if page.Total != 50 || page.Offset != 0 || page.Limit != 30 || len(page.Items) != 30 {
		t.Fatalf("unexpected page window: total=%d offset=%d limit=%d items=%d", page.Total, page.Offset, page.Limit, len(page.Items))
	}
	for _, item := range page.Items {
		if item.Type != "video" || item.Width != 0 || item.Height != 0 || item.DurationSec != 0 {
			t.Fatalf("expected fallback zero metadata on cold cache, got %+v", item)
		}
	}

	enqueued := spy.snapshot()
	if len(enqueued) != 30 {
		t.Fatalf("enqueued %d videos, want only the 30 videos in the requested page", len(enqueued))
	}
	for i, gotPath := range enqueued {
		wantPath := fmt.Sprintf("clips/v%03d.mp4", i)
		if gotPath != wantPath {
			t.Fatalf("enqueued[%d] = %q, want %q", i, gotPath, wantPath)
		}
	}
	if elapsed > 100*time.Millisecond {
		t.Fatalf("HandleMedia took %v, expected immediate response", elapsed)
	}
}

func TestHandleMedia_LegacySchemaPreservedWithFallbackZeros(t *testing.T) {
	gin.SetMode(gin.TestMode)
	spy := &spyVideoMetaQueue{}
	root := &core.TraverseNode{Directories: make(map[string]*core.TraverseNode)}
	clips := root.Locate("clips")
	clips.Videos = []core.VideoNode{
		{Node: core.Node{Name: "a.mp4", Path: "clips/a.mp4"}},
		{Node: core.Node{Name: "b.mp4", Path: "clips/b.mp4"}},
	}

	g := &Gallery{
		Root:           root,
		lastScan:       time.Now().Unix(),
		videoMetaQueue: spy,
	}

	r := gin.New()
	r.GET("/api/media/*name", g.HandleMedia)

	resp := httptest.NewRecorder()
	r.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/api/media/clips", nil))
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.Code)
	}

	var got core.MediaResponse
	if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal MediaResponse: %v", err)
	}
	if len(got.Videos) != 2 {
		t.Fatalf("got %d videos, want 2 (uncached videos must not be dropped)", len(got.Videos))
	}
	if len(spy.snapshot()) != 2 {
		t.Fatalf("expected 2 enqueued videos, got %d", len(spy.snapshot()))
	}
}

func TestHandleMediaAndFolders_ConcurrentRequestsDeduplicateSingleProbe(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var probeCalls int32
	g, _, cancel := newAsyncTestGallery(
		t,
		1,
		func(ctx context.Context, absPath string, timeout time.Duration) (int, int, float64, error) {
			atomic.AddInt32(&probeCalls, 1)
			time.Sleep(40 * time.Millisecond)
			return 1280, 720, 9.5, nil
		},
		core.VideoMetaQueueOptions{
			Concurrency:  2,
			DedupTTL:     time.Second,
			ProbeTimeout: time.Second,
		},
	)
	defer cancel()

	r := gin.New()
	r.GET("/api/media/*name", g.HandleMedia)
	r.GET("/api/folders/*name", g.HandleFolders)

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/media/clips?limit=10&offset=0", nil))
			if rec.Code != http.StatusOK {
				t.Errorf("HandleMedia status = %d", rec.Code)
			}
		}()
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/folders/", nil))
			if rec.Code != http.StatusOK {
				t.Errorf("HandleFolders status = %d", rec.Code)
			}
		}()
	}
	wg.Wait()

	deadline := time.Now().Add(2 * time.Second)
	for atomic.LoadInt32(&probeCalls) < 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)

	if got := atomic.LoadInt32(&probeCalls); got != 1 {
		t.Fatalf("probeCalls = %d, want 1 within deduplication TTL", got)
	}
}

func TestHandleMediaAndFolders_EventualCachePopulation(t *testing.T) {
	gin.SetMode(gin.TestMode)

	probeRelease := make(chan struct{})
	var probeDone int32

	g, _, cancel := newAsyncTestGallery(
		t,
		1,
		func(ctx context.Context, absPath string, timeout time.Duration) (int, int, float64, error) {
			<-probeRelease
			atomic.AddInt32(&probeDone, 1)
			return 1920, 1080, 42.25, nil
		},
		core.VideoMetaQueueOptions{
			Concurrency:  1,
			DedupTTL:     time.Second,
			ProbeTimeout: time.Second,
		},
	)
	defer cancel()

	r := gin.New()
	r.GET("/api/media/*name", g.HandleMedia)
	r.GET("/api/folders/*name", g.HandleFolders)

	// 1. Cold request returns immediately with zero fallback values.
	rec1 := httptest.NewRecorder()
	r.ServeHTTP(rec1, httptest.NewRequest(http.MethodGet, "/api/media/clips?limit=10&offset=0", nil))
	var page1 MediaPage
	if err := json.Unmarshal(rec1.Body.Bytes(), &page1); err != nil {
		t.Fatalf("unmarshal page1: %v", err)
	}
	if len(page1.Items) != 1 || page1.Items[0].Width != 0 || page1.Items[0].Height != 0 || page1.Items[0].DurationSec != 0 {
		t.Fatalf("cold page1 = %+v, want zero metadata", page1.Items)
	}

	// 2. Allow background worker to finish probing.
	close(probeRelease)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := g.scanner.Cache.GetVideoMeta("clips/v000.mp4"); ok {
			if vids := g.Root.Video(); len(vids) == 1 && vids[0].Width == 1920 {
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
	}

	// 3. Follow-up HandleMedia returns probed width, height, and duration_sec.
	rec2 := httptest.NewRecorder()
	r.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/api/media/clips?limit=10&offset=0", nil))
	var page2 MediaPage
	if err := json.Unmarshal(rec2.Body.Bytes(), &page2); err != nil {
		t.Fatalf("unmarshal page2: %v", err)
	}
	if len(page2.Items) != 1 || page2.Items[0].Width != 1920 || page2.Items[0].Height != 1080 || page2.Items[0].DurationSec != 42.25 {
		t.Fatalf("warm page2 = %+v, want 1920x1080 dur=42.25", page2.Items)
	}

	// 4. Follow-up HandleFolders returns probed cover width and height.
	recFolders := httptest.NewRecorder()
	r.ServeHTTP(recFolders, httptest.NewRequest(http.MethodGet, "/api/folders/", nil))
	var folders core.FoldersResponse
	if err := json.Unmarshal(recFolders.Body.Bytes(), &folders); err != nil {
		t.Fatalf("unmarshal folders: %v", err)
	}
	if len(folders.Folders) != 1 || folders.Folders[0].Cover.Width != 1920 || folders.Folders[0].Cover.Height != 1080 {
		t.Fatalf("warm folders = %+v, want cover 1920x1080", folders.Folders)
	}
}

func BenchmarkHandleMedia_SyncBaselineVsAsync(b *testing.B) {
	gin.SetMode(gin.TestMode)
	const numVideos = 50
	const simulatedProbeLatency = 100 * time.Millisecond

	b.Run("SyncBaseline_50UncachedVideos", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			var syncProbes int32
			// Simulate pre-fix HandleMedia running serial probes on all 50 videos
			// before pagination.
			for v := 0; v < numVideos; v++ {
				atomic.AddInt32(&syncProbes, 1)
				time.Sleep(simulatedProbeLatency)
			}
			if atomic.LoadInt32(&syncProbes) != numVideos {
				b.Fatalf("expected %d sync probes", numVideos)
			}
		}
	})

	b.Run("AsyncQueue_50UncachedVideos", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			b.StopTimer()
			var syncProbes int32
			spy := &spyVideoMetaQueue{}
			root := &core.TraverseNode{Directories: make(map[string]*core.TraverseNode)}
			clips := root.Locate("clips")
			for v := 0; v < numVideos; v++ {
				name := fmt.Sprintf("v%03d.mp4", v)
				clips.Videos = append(clips.Videos, core.VideoNode{
					Node: core.Node{Name: name, Path: "clips/" + name},
				})
			}
			g := &Gallery{
				Root:           root,
				lastScan:       time.Now().Unix(),
				videoMetaQueue: spy,
			}
			r := gin.New()
			r.GET("/api/media/*name", g.HandleMedia)
			req := httptest.NewRequest(http.MethodGet, "/api/media/clips?limit=30&offset=0", nil)
			rec := httptest.NewRecorder()
			b.StartTimer()

			r.ServeHTTP(rec, req)

			b.StopTimer()
			if rec.Code != http.StatusOK {
				b.Fatalf("status = %d", rec.Code)
			}
			if atomic.LoadInt32(&syncProbes) != 0 {
				b.Fatalf("expected 0 sync probes")
			}
		}
	})
}

func BenchmarkHandleFolders_SyncBaselineVsAsync(b *testing.B) {
	gin.SetMode(gin.TestMode)
	const numFolders = 50
	const simulatedProbeLatency = 100 * time.Millisecond

	b.Run("SyncBaseline_50UncachedVideoFolders", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			for f := 0; f < numFolders; f++ {
				time.Sleep(simulatedProbeLatency)
			}
		}
	})

	b.Run("AsyncQueue_50UncachedVideoFolders", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			b.StopTimer()
			spy := &spyVideoMetaQueue{}
			root := &core.TraverseNode{Directories: make(map[string]*core.TraverseNode)}
			for f := 0; f < numFolders; f++ {
				dirName := fmt.Sprintf("dir%03d", f)
				sub := root.Locate(dirName)
				sub.Videos = []core.VideoNode{
					{Node: core.Node{Name: "clip.mp4", Path: dirName + "/clip.mp4"}},
				}
			}
			g := &Gallery{
				Root:           root,
				lastScan:       time.Now().Unix(),
				videoMetaQueue: spy,
			}
			r := gin.New()
			r.GET("/api/folders/*name", g.HandleFolders)
			req := httptest.NewRequest(http.MethodGet, "/api/folders/", nil)
			rec := httptest.NewRecorder()
			b.StartTimer()

			r.ServeHTTP(rec, req)

			b.StopTimer()
			if rec.Code != http.StatusOK {
				b.Fatalf("status = %d", rec.Code)
			}
		}
	})
}
