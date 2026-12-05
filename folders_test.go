package gallery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"gallery/config"
	"gallery/core"
)

func foldersTestGallery() *Gallery {
	root := &core.TraverseNode{Directories: make(map[string]*core.TraverseNode)}

	photos := root.Locate("photos")
	photos.Images = []core.ImageNode{
		{Node: core.Node{Name: "a.jpg", Path: "photos/a.jpg"}, Size: core.Size{Width: 100, Height: 200}},
		{Node: core.Node{Name: "b.jpg", Path: "photos/b.jpg"}, Size: core.Size{Width: 300, Height: 200}},
	}

	album := root.Locate("alpha/sub")
	album.Images = []core.ImageNode{
		{Node: core.Node{Name: "c.jpg", Path: "alpha/sub/c.jpg"}, Size: core.Size{Width: 400, Height: 300}},
	}
	album.Videos = []core.VideoNode{
		{Node: core.Node{Name: "v.mp4", Path: "alpha/sub/v.mp4"}, Size: core.Size{Width: 1920, Height: 1080}, DurationSec: 12},
	}

	root.Locate("empty")
	return &Gallery{Root: root}
}

func TestHandleFolders_ResponseShapeAndEmptyArray(t *testing.T) {
	gin.SetMode(gin.TestMode)
	g := foldersTestGallery()
	r := gin.New()
	r.GET("/api/folders/*name", g.HandleFolders)

	// Root returns sorted media-bearing folders and total counts.
	resp := httptest.NewRecorder()
	r.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/api/folders/", nil))
	if resp.Code != http.StatusOK {
		t.Fatalf("GET /api/folders/: got status %d, want 200 (body %s)", resp.Code, resp.Body.String())
	}

	var got core.FoldersResponse
	if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal response: %v (body %s)", err, resp.Body.String())
	}
	wantRoot := core.Counts{Albums: 2, Images: 3, Videos: 1}
	if got.Counts != wantRoot {
		t.Fatalf("root counts = %+v, want %+v", got.Counts, wantRoot)
	}
	if len(got.Folders) != 2 || got.Folders[0].Name != "alpha" || got.Folders[1].Name != "photos" {
		t.Fatalf("unexpected folders: %+v", got.Folders)
	}
	if got.Folders[0].Counts == nil || *got.Folders[0].Counts != (core.Counts{Albums: 1, Images: 1, Videos: 1}) {
		t.Fatalf("alpha counts = %+v, want {1 1 1}", got.Folders[0].Counts)
	}

	// Leaf album returns an empty JSON array [] (never null) for folders.
	leafResp := httptest.NewRecorder()
	r.ServeHTTP(leafResp, httptest.NewRequest(http.MethodGet, "/api/folders/photos", nil))
	if leafResp.Code != http.StatusOK {
		t.Fatalf("GET /api/folders/photos: got status %d, want 200", leafResp.Code)
	}
	if !strings.Contains(leafResp.Body.String(), `"folders":[]`) {
		t.Fatalf("expected empty folders array [], got body %s", leafResp.Body.String())
	}
}

func TestHandleFolders_NotFoundAndReadOnly(t *testing.T) {
	gin.SetMode(gin.TestMode)
	g := foldersTestGallery()
	r := gin.New()
	r.GET("/api/folders/*name", g.HandleFolders)

	resp := httptest.NewRecorder()
	r.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/api/folders/does/not/exist", nil))
	if resp.Code != http.StatusNotFound {
		t.Fatalf("got status %d, want 404", resp.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal 404 body: %v", err)
	}
	if body["error"] != "folder not found" {
		t.Fatalf("got error %q, want %q", body["error"], "folder not found")
	}
	if _, exists := g.Root.Find("does"); exists {
		t.Fatal("404 lookup must not create nodes in the tree")
	}
}

func TestHandleAlbum_IncludesCounts(t *testing.T) {
	gin.SetMode(gin.TestMode)
	g := foldersTestGallery()
	r := gin.New()
	r.GET("/api/album/*name", g.HandleAlbum)

	resp := httptest.NewRecorder()
	r.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/api/album/", nil))
	if resp.Code != http.StatusOK {
		t.Fatalf("GET /api/album/: got status %d, want 200", resp.Code)
	}

	var albums []core.DirNode
	if err := json.Unmarshal(resp.Body.Bytes(), &albums); err != nil {
		t.Fatalf("unmarshal albums: %v", err)
	}
	if len(albums) != 2 {
		t.Fatalf("got %d albums, want 2", len(albums))
	}
	for _, a := range albums {
		if a.Counts == nil {
			t.Fatalf("album %q missing counts", a.Path)
		}
	}
}

func TestInit_RoutesRemoveExploreAndRegisterFolders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	// Init starts the scan worker in the background and offers no way to stop
	// it, so it can still be writing cache files after the test returns.
	// t.TempDir fails the test when its cleanup races that; these directories
	// are removed on a best-effort basis instead.
	base, err := os.MkdirTemp("", "gallery-routes-base-*")
	if err != nil {
		t.Fatal(err)
	}
	cache, err := os.MkdirTemp("", "gallery-routes-cache-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.RemoveAll(base)
		_ = os.RemoveAll(cache)
	})
	conf := config.GalleryConfig{
		Resource: config.ResourceConfig{Base: base},
		Cache:    cache,
	}
	Init(engine, conf)

	hasFolders := false
	for _, route := range engine.Routes() {
		if strings.HasPrefix(route.Path, "/api/explore") {
			t.Fatalf("unexpected legacy explore route registered: %s %s", route.Method, route.Path)
		}
		if route.Method == http.MethodGet && route.Path == "/api/folders/*name" {
			hasFolders = true
		}
	}
	if !hasFolders {
		t.Fatal("expected GET /api/folders/*name route to be registered")
	}
}
