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
	"time"

	"github.com/gin-gonic/gin"

	"gallery/common/storage"
	"gallery/config"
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
	resolver := NewStaticImageResolver(storage.NewFs(originDir), storage.NewFs(cacheDir), nil, nil, context.Background())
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
	resolver := NewStaticImageResolver(storage.NewFs(originDir), storage.NewFs(cacheDir), nil, nil, context.Background())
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

	resolver := NewStaticImageResolver(storage.NewFs(originDir), storage.NewFs(cacheDir), nil, nil, context.Background())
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

	resolver := NewStaticImageResolver(storage.NewFs(originDir), storage.NewFs(cacheDir), nil, nil, context.Background())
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

func writeTestMediaFile(t *testing.T, baseDir, relPath, content string) {
	t.Helper()
	fullPath := filepath.Join(baseDir, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", fullPath, err)
	}
	if err := os.WriteFile(fullPath, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", fullPath, err)
	}
}

func TestStaticImageResolver_EnforcesExcludeAndHiddenPathPolicy(t *testing.T) {
	gin.SetMode(gin.TestMode)
	originDir := t.TempDir()
	cacheDir := t.TempDir()

	// Normal and prefix-collision media files that MUST remain accessible.
	writeTestMediaFile(t, originDir, "public/ok.jpg", "public-jpg")
	writeTestMediaFile(t, originDir, "public/clip.mp4", "public-mp4")
	writeTestMediaFile(t, originDir, "public/cover.jpg", "public-cover")
	writeTestMediaFile(t, originDir, "excluded_public/ok.jpg", "prefix-collision-jpg")
	writeTestMediaFile(t, originDir, "excluded_public/clip.mp4", "prefix-collision-mp4")
	writeTestMediaFile(t, originDir, "excluded_public/cover.jpg", "prefix-collision-cover")
	writeTestMediaFile(t, originDir, "nested/public.jpg", "nested-public-jpg")

	// Excluded and hidden media files (plus cached thumbnails/posters) that MUST be blocked.
	blockedDirs := []string{
		"excluded",
		"excluded/sub",
		"nested/private",
		".hidden",
		".cache",
		"public/.hidden",
		"public/@eaDir",
		"public/~temp",
	}
	for _, dir := range blockedDirs {
		writeTestMediaFile(t, originDir, dir+"/marker.jpg", "secret-jpg")
		writeTestMediaFile(t, originDir, dir+"/clip.mp4", "secret-mp4")
		writeTestMediaFile(t, originDir, dir+"/cover.jpg", "secret-cover")
		writeTestMediaFile(t, cacheDir, dir+"/marker.jpg", "cached-secret-thumb")
		writeTestMediaFile(t, cacheDir, dir+"/clip.mp4.poster.jpg", "cached-secret-poster")
	}

	// Cancel context immediately so the background thumbnail worker exits and
	// any unexpected AddThumbTask call remains observable in resolver.Tasks.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	excludes := []string{"excluded", "./nested/private/"}
	resolver := NewStaticImageResolver(storage.NewFs(originDir), storage.NewFs(cacheDir), excludes, nil, ctx)
	queue := &mockPosterQueue{}
	resolver.PosterQueue = queue

	// Verify OriginAdapter, ThumbAdapter, and VideoAdapter directly.
	allowedImages := []string{
		"/public/ok.jpg",
		"/public//./ok.jpg",
		"/excluded_public/ok.jpg",
		"/nested/public.jpg",
	}
	for _, p := range allowedImages {
		f, err := resolver.OriginAdapter.Open(p)
		if err != nil {
			t.Fatalf("OriginAdapter.Open(%q) failed: %v", p, err)
		}
		_ = f.Close()

		tf, err := resolver.ThumbAdapter.Open(p)
		if err != nil {
			t.Fatalf("ThumbAdapter.Open(%q) failed: %v", p, err)
		}
		_ = tf.Close()
	}

	// Drain legitimate thumb tasks enqueued above before testing blocked paths.
	for len(resolver.Tasks) > 0 {
		<-resolver.Tasks
	}

	allowedVideos := []string{
		"/public/clip.mp4",
		"/excluded_public/clip.mp4",
	}
	for _, p := range allowedVideos {
		vf, err := resolver.VideoAdapter.Open(p)
		if err != nil {
			t.Fatalf("VideoAdapter.Open(%q) failed: %v", p, err)
		}
		_ = vf.Close()
	}

	blockedImagePaths := []string{
		"/excluded/marker.jpg",
		"/excluded/sub/marker.jpg",
		"/nested/private/marker.jpg",
		"/public/../excluded/marker.jpg",
		"//excluded//./marker.jpg",
		"/.hidden/marker.jpg",
		"/.cache/marker.jpg",
		"/public/.hidden/marker.jpg",
		"/public/@eaDir/marker.jpg",
		"/public/~temp/marker.jpg",
	}
	for _, p := range blockedImagePaths {
		if f, err := resolver.OriginAdapter.Open(p); !os.IsNotExist(err) {
			if f != nil {
				_ = f.Close()
			}
			t.Fatalf("OriginAdapter.Open(%q) = %v, want os.ErrNotExist", p, err)
		}
		if f, err := resolver.ThumbAdapter.Open(p); !os.IsNotExist(err) {
			if f != nil {
				_ = f.Close()
			}
			t.Fatalf("ThumbAdapter.Open(%q) = %v, want os.ErrNotExist", p, err)
		}
	}
	if got := len(resolver.Tasks); got != 0 {
		t.Fatalf("expected 0 thumb tasks enqueued for blocked paths, got %d", got)
	}

	blockedVideoPaths := []string{
		"/excluded/clip.mp4",
		"/excluded/sub/clip.mp4",
		"/nested/private/clip.mp4",
		"/public/../excluded/clip.mp4",
		"/.hidden/clip.mp4",
		"/.cache/clip.mp4",
		"/public/.hidden/clip.mp4",
		"/public/@eaDir/clip.mp4",
		"/public/~temp/clip.mp4",
	}
	for _, p := range blockedVideoPaths {
		if f, err := resolver.VideoAdapter.Open(p); !os.IsNotExist(err) {
			if f != nil {
				_ = f.Close()
			}
			t.Fatalf("VideoAdapter.Open(%q) = %v, want os.ErrNotExist", p, err)
		}
	}

	// Verify HTTP routing through Gin for /file/, /thumbnail/, /video/, and /poster/*name.
	r := gin.New()
	r.StaticFS("/file/", resolver.OriginAdapter)
	r.StaticFS("/thumbnail/", resolver.ThumbAdapter)
	r.StaticFS("/video/", resolver.VideoAdapter)
	r.GET("/poster/*name", resolver.HandlePoster)

	httpCases := []struct {
		url        string
		wantStatus int
	}{
		{url: "/file/public/ok.jpg", wantStatus: http.StatusOK},
		{url: "/file/excluded_public/ok.jpg", wantStatus: http.StatusOK},
		{url: "/thumbnail/public/ok.jpg", wantStatus: http.StatusOK},
		{url: "/video/public/clip.mp4", wantStatus: http.StatusOK},
		{url: "/poster/public/clip.mp4", wantStatus: http.StatusOK},
		{url: "/poster/excluded_public/clip.mp4", wantStatus: http.StatusOK},
		{url: "/file/excluded/marker.jpg", wantStatus: http.StatusNotFound},
		{url: "/file/excluded/sub/marker.jpg", wantStatus: http.StatusNotFound},
		{url: "/file/nested/private/marker.jpg", wantStatus: http.StatusNotFound},
		{url: "/file/.hidden/marker.jpg", wantStatus: http.StatusNotFound},
		{url: "/file/.cache/marker.jpg", wantStatus: http.StatusNotFound},
		{url: "/file/public/@eaDir/marker.jpg", wantStatus: http.StatusNotFound},
		{url: "/file/public/~temp/marker.jpg", wantStatus: http.StatusNotFound},
		{url: "/thumbnail/excluded/marker.jpg", wantStatus: http.StatusNotFound},
		{url: "/thumbnail/.hidden/marker.jpg", wantStatus: http.StatusNotFound},
		{url: "/video/excluded/clip.mp4", wantStatus: http.StatusNotFound},
		{url: "/video/.hidden/clip.mp4", wantStatus: http.StatusNotFound},
		{url: "/poster/excluded/clip.mp4", wantStatus: http.StatusNotFound},
		{url: "/poster/excluded/sub/clip.mp4", wantStatus: http.StatusNotFound},
		{url: "/poster/nested/private/clip.mp4", wantStatus: http.StatusNotFound},
		{url: "/poster/.hidden/clip.mp4", wantStatus: http.StatusNotFound},
		{url: "/poster/.cache/clip.mp4", wantStatus: http.StatusNotFound},
		{url: "/poster/public/@eaDir/clip.mp4", wantStatus: http.StatusNotFound},
		{url: "/poster/public/~temp/clip.mp4", wantStatus: http.StatusNotFound},
	}

	for _, tc := range httpCases {
		t.Run(tc.url, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, tc.url, nil)
			if err != nil {
				t.Fatalf("new request %s: %v", tc.url, err)
			}
			resp := httptest.NewRecorder()
			r.ServeHTTP(resp, req)
			if resp.Code != tc.wantStatus {
				t.Fatalf("GET %s status = %d, want %d", tc.url, resp.Code, tc.wantStatus)
			}
		})
	}

	if queue.Count() != 0 {
		t.Fatalf("expected 0 poster tasks enqueued for blocked paths, got %d (%v)", queue.Count(), queue.items)
	}
}

func TestInit_StaticMedia404NotSwallowedByNoRoute(t *testing.T) {
	gin.SetMode(gin.TestMode)
	originDir := t.TempDir()
	cacheDir := t.TempDir()

	writeTestMediaFile(t, originDir, "public/ok.jpg", "public-jpg")
	writeTestMediaFile(t, originDir, "excluded/marker.jpg", "secret-jpg")
	writeTestMediaFile(t, originDir, "excluded/clip.mp4", "secret-mp4")
	writeTestMediaFile(t, originDir, "excluded/cover.jpg", "secret-cover")
	writeTestMediaFile(t, originDir, ".hidden/marker.jpg", "hidden-jpg")

	conf := config.GalleryConfig{
		Cache: cacheDir,
		Resource: config.ResourceConfig{
			Base:    originDir,
			Exclude: []string{"excluded"},
		},
	}

	r := gin.New()
	Init(r, conf)

	cases := []struct {
		url        string
		wantStatus int
	}{
		{url: "/file/public/ok.jpg", wantStatus: http.StatusOK},
		{url: "/file/excluded/marker.jpg", wantStatus: http.StatusNotFound},
		{url: "/file/.hidden/marker.jpg", wantStatus: http.StatusNotFound},
		{url: "/thumbnail/excluded/marker.jpg", wantStatus: http.StatusNotFound},
		{url: "/video/excluded/clip.mp4", wantStatus: http.StatusNotFound},
		{url: "/poster/excluded/clip.mp4", wantStatus: http.StatusNotFound},
	}

	for _, tc := range cases {
		t.Run(tc.url, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, tc.url, nil)
			if err != nil {
				t.Fatalf("new request %s: %v", tc.url, err)
			}
			resp := httptest.NewRecorder()
			r.ServeHTTP(resp, req)
			if resp.Code != tc.wantStatus {
				t.Fatalf("GET %s status = %d, want %d", tc.url, resp.Code, tc.wantStatus)
			}
		})
	}
}

func TestThumbAdapter_FullQueueServesOriginal(t *testing.T) {
	originDir := t.TempDir()
	writeTestMediaFile(t, originDir, "a.jpg", "original")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	resolver := NewStaticImageResolver(storage.NewFs(originDir), storage.NewFs(t.TempDir()), nil, nil, ctx)
	// worker 随 ctx 退出，退出前可能取走几个，所以一直塞到满为止
	for len(resolver.Tasks) < cap(resolver.Tasks) {
		resolver.AddThumbTask("/missing.jpg")
	}

	done := make(chan error, 1)
	go func() {
		f, err := resolver.ThumbAdapter.Open("/a.jpg")
		if err == nil {
			_ = f.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ThumbAdapter.Open: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ThumbAdapter.Open blocked on a full thumbnail queue")
	}
}
