package gallery

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"gallery/common/storage"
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
	videoPath := filepath.Join(originDir, "videos", "clip.mp4")
	if err := os.MkdirAll(filepath.Dir(videoPath), 0o755); err != nil {
		t.Fatalf("mkdir video dir: %v", err)
	}
	if err := os.WriteFile(videoPath, []byte("video"), 0o644); err != nil {
		t.Fatalf("write video: %v", err)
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

func TestPosterHandler_MissingVideo_Returns404WithoutEnqueueOrCacheDir(t *testing.T) {
	gin.SetMode(gin.TestMode)
	originDir := t.TempDir()
	cacheDir := t.TempDir()
	resolver := NewStaticImageResolver(storage.NewFs(originDir), storage.NewFs(cacheDir), nil, context.Background())
	queue := &mockPosterQueue{}
	resolver.PosterQueue = queue

	r := gin.New()
	r.GET("/poster/*name", resolver.HandlePoster)

	req, err := http.NewRequest(http.MethodGet, "/poster/canary-dir-1/canary-sub/missing-1.mp4", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp := httptest.NewRecorder()
	r.ServeHTTP(resp, req)

	if resp.Code != http.StatusNotFound {
		t.Fatalf("expected status 404, got %d", resp.Code)
	}
	if got := resp.Header().Get("X-Poster-Status"); got != "" {
		t.Fatalf("expected empty X-Poster-Status header, got %q", got)
	}
	if queue.Count() != 0 {
		t.Fatalf("expected zero enqueued tasks, got %d", queue.Count())
	}
	if _, err := os.Stat(filepath.Join(cacheDir, "canary-dir-1")); !os.IsNotExist(err) {
		t.Fatalf("expected no cache directory created, stat err=%v", err)
	}
}

func TestPosterHandler_DirectoryAsVideo_Returns404WithoutEnqueue(t *testing.T) {
	gin.SetMode(gin.TestMode)
	originDir := t.TempDir()
	cacheDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(originDir, "videos", "dir.mp4"), 0o755); err != nil {
		t.Fatalf("mkdir video dir: %v", err)
	}
	resolver := NewStaticImageResolver(storage.NewFs(originDir), storage.NewFs(cacheDir), nil, context.Background())
	queue := &mockPosterQueue{}
	resolver.PosterQueue = queue

	r := gin.New()
	r.GET("/poster/*name", resolver.HandlePoster)

	req, err := http.NewRequest(http.MethodGet, "/poster/videos/dir.mp4", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp := httptest.NewRecorder()
	r.ServeHTTP(resp, req)

	if resp.Code != http.StatusNotFound {
		t.Fatalf("expected status 404, got %d", resp.Code)
	}
	if queue.Count() != 0 {
		t.Fatalf("expected zero enqueued tasks, got %d", queue.Count())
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

func TestPosterHandler_PathTraversal_DoesNotEscapeRoot(t *testing.T) {
	gin.SetMode(gin.TestMode)
	parent := t.TempDir()
	originDir := filepath.Join(parent, "origin")
	cacheDir := filepath.Join(parent, "cache")
	outsideCover := filepath.Join(parent, "private", "cover.jpg")

	if err := os.MkdirAll(originDir, 0o755); err != nil {
		t.Fatalf("mkdir origin dir: %v", err)
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatalf("mkdir cache dir: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(outsideCover), 0o755); err != nil {
		t.Fatalf("mkdir outside dir: %v", err)
	}
	if err := os.WriteFile(outsideCover, []byte("outside-secret-cover"), 0o644); err != nil {
		t.Fatalf("write outside cover: %v", err)
	}

	resolver := NewStaticImageResolver(storage.NewFs(originDir), storage.NewFs(cacheDir), nil, context.Background())
	queue := &mockPosterQueue{}
	resolver.PosterQueue = queue

	r := gin.New()
	r.GET("/poster/*name", resolver.HandlePoster)

	urls := []string{
		"/poster/../private/x.mp4",
		"/poster/%2e%2e/private/x.mp4",
		"/poster/../other/y.mp4",
		"/poster/%2e%2e/other/y.mp4",
	}

	for _, rawURL := range urls {
		t.Run(rawURL, func(t *testing.T) {
			before := queue.Count()
			req, err := http.NewRequest(http.MethodGet, rawURL, nil)
			if err != nil {
				t.Fatalf("new request: %v", err)
			}
			resp := httptest.NewRecorder()
			r.ServeHTTP(resp, req)

			if bytes.Contains(resp.Body.Bytes(), []byte("outside-secret-cover")) {
				t.Fatalf("request %s leaked cover outside root", rawURL)
			}
			if got := resp.Header().Get("X-Poster-Status"); got == "ready" {
				t.Fatalf("request %s unexpectedly returned ready status", rawURL)
			}
			for _, item := range queue.items[before:] {
				if strings.Contains(item, "..") {
					t.Fatalf("request %s enqueued path with traversal segment: %q", rawURL, item)
				}
			}
		})
	}
}
