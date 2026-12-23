package gallery

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"gallery/common/storage"
	"gallery/thumbnail"
)

type mockPosterQueue struct {
	items []string
}

func (mq *mockPosterQueue) Enqueue(source string) {
	mq.items = append(mq.items, source)
}

func (mq *mockPosterQueue) Count() int {
	return len(mq.items)
}

func TestPosterHandler_Pending_ReturnsPlaceholderAndHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)
	originDir := t.TempDir()
	cacheDir := t.TempDir()
	resolver := NewStaticImageResolver(storage.NewFs(originDir), storage.NewFs(cacheDir), nil, context.Background())
	queue := &mockPosterQueue{}
	resolver.PosterQueue = queue

	r := gin.New()
	r.GET("/poster/*name", resolver.HandlePoster)

	req, err := http.NewRequest(http.MethodGet, "/poster/videos/clip.mp4", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp := httptest.NewRecorder()
	r.ServeHTTP(resp, req)

	if resp.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", resp.Code)
	}
	if got := resp.Header().Get("X-Poster-Status"); got != "pending" {
		t.Fatalf("expected pending status header, got %q", got)
	}
	if got := resp.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("expected no-store cache header, got %q", got)
	}
	if !bytes.Contains(resp.Body.Bytes(), []byte("Generating")) {
		t.Fatalf("expected placeholder body, got %q", resp.Body.String())
	}
	if queue.Count() != 1 {
		t.Fatalf("expected enqueue once, got %d", queue.Count())
	}
	if queue.items[0] != "videos/clip.mp4" {
		t.Fatalf("expected enqueue source videos/clip.mp4, got %q", queue.items[0])
	}
}

func TestPosterHandler_Ready_ReturnsRealPosterAndHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)
	originDir := t.TempDir()
	cacheDir := t.TempDir()

	coverPath := filepath.Join(originDir, "videos", "cover.jpg")
	if err := os.MkdirAll(filepath.Dir(coverPath), 0o755); err != nil {
		t.Fatalf("mkdir cover dir: %v", err)
	}
	if err := os.WriteFile(coverPath, []byte("ready"), 0o644); err != nil {
		t.Fatalf("write cover: %v", err)
	}

	resolver := NewStaticImageResolver(storage.NewFs(originDir), storage.NewFs(cacheDir), nil, context.Background())
	queue := &mockPosterQueue{}
	resolver.PosterQueue = queue

	r := gin.New()
	r.GET("/poster/*name", resolver.HandlePoster)

	req, err := http.NewRequest(http.MethodGet, "/poster/videos/clip.mp4", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp := httptest.NewRecorder()
	r.ServeHTTP(resp, req)

	if resp.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", resp.Code)
	}
	if got := resp.Header().Get("X-Poster-Status"); got != "ready" {
		t.Fatalf("expected ready status header, got %q", got)
	}
	if got := resp.Body.String(); got != "ready" {
		t.Fatalf("expected poster body, got %q", got)
	}
	if queue.Count() != 0 {
		t.Fatalf("expected no enqueue for ready poster, got %d", queue.Count())
	}
}

type blockingThumbWorker struct {
	started chan struct{}
	release chan struct{}
}

func (w *blockingThumbWorker) Thumbnail(src string) {
	select {
	case w.started <- struct{}{}:
	default:
	}
	<-w.release
}

func TestThumbAdapterAndOriginForceThumbNonBlockingWhenWorkersStalled(t *testing.T) {
	originDir := t.TempDir()
	cacheDir := t.TempDir()

	const totalImages = 120
	for i := 0; i < totalImages; i++ {
		rel := filepath.Join("forced", fmt.Sprintf("img-%03d.jpg", i))
		abs := filepath.Join(originDir, rel)
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatalf("mkdir origin: %v", err)
		}
		if err := os.WriteFile(abs, []byte(fmt.Sprintf("origin-%03d", i)), 0o644); err != nil {
			t.Fatalf("write origin %d: %v", i, err)
		}
	}

	worker := &blockingThumbWorker{
		started: make(chan struct{}, 2),
		release: make(chan struct{}),
	}
	queue := thumbnail.NewThumbnailQueue(worker, thumbnail.ThumbnailQueueOptions{
		Concurrency:   2,
		DedupTTL:      time.Second,
		QueueCapacity: 8,
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer func() {
		close(worker.release)
		cancel()
		queue.Wait()
	}()
	queue.Run(ctx)

	resolver := NewStaticImageResolver(
		storage.NewFs(originDir),
		storage.NewFs(cacheDir),
		[]string{"forced"},
		ctx,
	)
	resolver.ThumbQueue = queue

	runConcurrentOpens := func(t *testing.T, adapter http.FileSystem, label string) {
		t.Helper()
		done := make(chan error, 1)
		go func() {
			var wg sync.WaitGroup
			errCh := make(chan error, totalImages)
			for i := 0; i < totalImages; i++ {
				idx := i
				wg.Add(1)
				go func() {
					defer wg.Done()
					name := fmt.Sprintf("/forced/img-%03d.jpg", idx)
					f, err := adapter.Open(name)
					if err != nil {
						errCh <- fmt.Errorf("%s open %s: %w", label, name, err)
						return
					}
					defer f.Close()
					data, err := io.ReadAll(f)
					if err != nil {
						errCh <- fmt.Errorf("%s read %s: %w", label, name, err)
						return
					}
					want := fmt.Sprintf("origin-%03d", idx)
					if string(data) != want {
						errCh <- fmt.Errorf("%s body %s: want %q, got %q", label, name, want, string(data))
					}
				}()
			}
			wg.Wait()
			close(errCh)
			for err := range errCh {
				done <- err
				return
			}
			done <- nil
		}()

		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s blocked on %d concurrent cache misses while workers were stalled", label, totalImages)
		}
	}

	runConcurrentOpens(t, resolver.ThumbAdapter, "ThumbAdapter")
	runConcurrentOpens(t, resolver.OriginAdapter, "OriginAdapter(forceThumb)")
}

type mockThumbQueue struct {
	mu    sync.Mutex
	items []string
}

func (mq *mockThumbQueue) Enqueue(source string) bool {
	mq.mu.Lock()
	defer mq.mu.Unlock()
	mq.items = append(mq.items, source)
	return true
}

func TestOriginAdapterForceThumbRouting(t *testing.T) {
	originDir := t.TempDir()
	cacheDir := t.TempDir()

	writeFile := func(dir, rel, body string) {
		abs := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", abs, err)
		}
		if err := os.WriteFile(abs, []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", abs, err)
		}
	}

	writeFile(originDir, "forced/cached.jpg", "origin-cached")
	writeFile(cacheDir, "forced/cached.jpg", "thumb-cached")
	writeFile(originDir, "forced/miss.jpg", "origin-miss")
	writeFile(originDir, "normal/pic.jpg", "origin-normal")

	resolver := NewStaticImageResolver(
		storage.NewFs(originDir),
		storage.NewFs(cacheDir),
		[]string{"forced"},
		context.Background(),
	)
	mq := &mockThumbQueue{}
	resolver.ThumbQueue = mq

	readAdapter := func(name string) string {
		f, err := resolver.OriginAdapter.Open(name)
		if err != nil {
			t.Fatalf("open %s: %v", name, err)
		}
		defer f.Close()
		b, err := io.ReadAll(f)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		return string(b)
	}

	if got := readAdapter("/forced/cached.jpg"); got != "thumb-cached" {
		t.Fatalf("expected cached thumbnail for forceThumb hit, got %q", got)
	}
	if got := readAdapter("/forced/miss.jpg"); got != "origin-miss" {
		t.Fatalf("expected origin fallback for forceThumb miss, got %q", got)
	}
	if got := readAdapter("/normal/pic.jpg"); got != "origin-normal" {
		t.Fatalf("expected origin file for non-forced path, got %q", got)
	}

	if len(mq.items) != 1 || mq.items[0] != "forced/miss.jpg" {
		t.Fatalf("expected only forced/miss.jpg to be enqueued, got %v", mq.items)
	}
}
