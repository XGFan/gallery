package gallery

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

func TestPosterHandler_RejectsTraversalAndInvalidPaths(t *testing.T) {
	gin.SetMode(gin.TestMode)
	parent := t.TempDir()
	originDir := filepath.Join(parent, "origin")
	cacheDir := filepath.Join(parent, "cache")

	// Place files outside originDir and cacheDir that a traversal could try to read.
	if err := os.WriteFile(filepath.Join(parent, "cover.jpg"), []byte("outside-cover"), 0o644); err != nil {
		t.Fatalf("write outside cover: %v", err)
	}
	if err := os.WriteFile(filepath.Join(parent, "secret.mp4.poster.jpg"), []byte("outside-poster"), 0o644); err != nil {
		t.Fatalf("write outside poster: %v", err)
	}

	resolver := NewStaticImageResolver(storage.NewFs(originDir), storage.NewFs(cacheDir), nil, context.Background())
	queue := &mockPosterQueue{}
	resolver.PosterQueue = queue

	r := gin.New()
	r.GET("/poster/*name", resolver.HandlePoster)

	tests := []struct {
		name string
		url  string
	}{
		{name: "encoded-parent-traversal", url: "/poster/..%2Fsecret.mp4"},
		{name: "encoded-nested-traversal", url: "/poster/videos/..%2F..%2Fsecret.mp4"},
		{name: "encoded-dotdot-inside-path", url: "/poster/videos/..%2Fclip.mp4"},
		{name: "double-leading-slash-absolute", url: "/poster//etc/passwd.mp4"},
		{name: "encoded-backslash-traversal", url: "/poster/videos%5C..%5C..%5Csecret.mp4"},
		{name: "empty-path", url: "/poster/"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, tt.url, nil)
			if err != nil {
				t.Fatalf("new request: %v", err)
			}
			resp := httptest.NewRecorder()
			r.ServeHTTP(resp, req)

			if resp.Code != http.StatusNotFound {
				t.Fatalf("expected status 404 for %s, got %d (body=%q)", tt.url, resp.Code, resp.Body.String())
			}
			if bytes.Contains(resp.Body.Bytes(), []byte("outside-")) {
				t.Fatalf("leaked outside file content for %s", tt.url)
			}
		})
	}

	if queue.Count() != 0 {
		t.Fatalf("expected no poster jobs enqueued for invalid paths, got %v", queue.items)
	}
}

func TestPosterHandler_AllowsDoubleDotsInFilename(t *testing.T) {
	gin.SetMode(gin.TestMode)
	originDir := t.TempDir()
	cacheDir := t.TempDir()

	cachedPoster := filepath.Join(cacheDir, "videos", "clip..v2.mp4.poster.jpg")
	if err := os.MkdirAll(filepath.Dir(cachedPoster), 0o755); err != nil {
		t.Fatalf("mkdir cache dir: %v", err)
	}
	if err := os.WriteFile(cachedPoster, []byte("double-dot-poster"), 0o644); err != nil {
		t.Fatalf("write cached poster: %v", err)
	}

	resolver := NewStaticImageResolver(storage.NewFs(originDir), storage.NewFs(cacheDir), nil, context.Background())
	queue := &mockPosterQueue{}
	resolver.PosterQueue = queue

	r := gin.New()
	r.GET("/poster/*name", resolver.HandlePoster)

	req, err := http.NewRequest(http.MethodGet, "/poster/videos/clip..v2.mp4", nil)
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
	if got := resp.Body.String(); got != "double-dot-poster" {
		t.Fatalf("expected cached poster body, got %q", got)
	}
	if queue.Count() != 0 {
		t.Fatalf("expected no enqueue, got %d", queue.Count())
	}
}

func TestOpenPosterFile_RejectsTraversal(t *testing.T) {
	parent := t.TempDir()
	originDir := filepath.Join(parent, "origin")
	cacheDir := filepath.Join(parent, "cache")

	if err := os.WriteFile(filepath.Join(parent, "cover.jpg"), []byte("outside-cover"), 0o644); err != nil {
		t.Fatalf("write outside cover: %v", err)
	}
	if err := os.WriteFile(filepath.Join(parent, "secret.mp4.poster.jpg"), []byte("outside-poster"), 0o644); err != nil {
		t.Fatalf("write outside poster: %v", err)
	}

	resolver := NewStaticImageResolver(storage.NewFs(originDir), storage.NewFs(cacheDir), nil, context.Background())

	invalidSources := []string{
		"",
		"../secret.mp4",
		"videos/../../secret.mp4",
		"/etc/passwd.mp4",
		`videos\..\..\secret.mp4`,
		".",
		"..",
	}

	for _, src := range invalidSources {
		f, err := resolver.openPosterFile(src)
		if err == nil {
			f.Close()
			t.Fatalf("expected openPosterFile(%q) to fail", src)
		}
	}
}

func TestPosterGenerator_Generate_RejectsTraversal(t *testing.T) {
	parent := t.TempDir()
	originDir := filepath.Join(parent, "origin")
	cacheDir := filepath.Join(parent, "cache")

	pg := newPosterGenerator(storage.NewFs(originDir), storage.NewFs(cacheDir), nil)
	invoked := false
	pg.runPosterAttempt = func(ctx context.Context, source string, args []string, label string) error {
		invoked = true
		return nil
	}

	invalidSources := []string{
		"",
		"../escape/secret.mp4",
		"videos/../../escape/secret.mp4",
		"/etc/passwd.mp4",
		`videos\..\..\escape\secret.mp4`,
	}

	for _, src := range invalidSources {
		if err := pg.Generate(context.Background(), src); err == nil {
			t.Fatalf("expected Generate(%q) to fail", src)
		}
	}

	if invoked {
		t.Fatalf("expected ffmpeg runner not to be invoked for invalid sources")
	}
	if _, err := os.Stat(filepath.Join(parent, "escape")); !os.IsNotExist(err) {
		t.Fatalf("expected no directory created outside cacheDir, err=%v", err)
	}
}
