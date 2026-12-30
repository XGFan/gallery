package gallery

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"gallery/core"
)

func TestReadOnlyHandlers_MissingPathReturnsEmptyAndDoesNotMutateTree(t *testing.T) {
	gin.SetMode(gin.TestMode)
	g := foldersTestGallery()
	r := gin.New()
	r.GET("/api/folders/*name", g.HandleFolders)
	r.GET("/api/image/*name", g.HandleImage)
	r.GET("/api/media/*name", g.HandleMedia)
	r.GET("/api/album/*name", g.HandleAlbum)
	r.GET("/api/random/*name", g.HandleRandom)

	cases := []struct {
		target   string
		wantBody string
	}{
		{"/api/image/does/not/exist", "[]"},
		{"/api/media/does/not/exist", `{"images":[],"videos":[]}`},
		{"/api/media/does/not/exist?flat=false", `{"images":[],"videos":[]}`},
		{"/api/media/does/not/exist?limit=10&offset=5", `{"items":[],"total":0,"offset":0,"limit":10}`},
		{"/api/album/does/not/exist", "[]"},
		{"/api/random/does/not/exist?count=5&type=all", "[]"},
	}

	for _, tc := range cases {
		resp := httptest.NewRecorder()
		r.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, tc.target, nil))
		if resp.Code != http.StatusOK {
			t.Fatalf("GET %s: got status %d, want 200 (body %s)", tc.target, resp.Code, resp.Body.String())
		}
		if got := resp.Body.String(); got != tc.wantBody {
			t.Fatalf("GET %s: got body %s, want %s", tc.target, got, tc.wantBody)
		}
		if _, exists := g.Root.Find("does"); exists {
			t.Fatalf("GET %s: created phantom node 'does' in tree", tc.target)
		}
	}

	// Verify /api/folders/* still returns 404 for every probed nonexistent path.
	for _, ep := range []string{"image", "media", "album", "random"} {
		probeResp := httptest.NewRecorder()
		r.ServeHTTP(probeResp, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/%s/phantom_%s/sub1", ep, ep), nil))
		if probeResp.Code != http.StatusOK {
			t.Fatalf("GET /api/%s/phantom_%s/sub1: got status %d, want 200", ep, ep, probeResp.Code)
		}

		folderResp := httptest.NewRecorder()
		r.ServeHTTP(folderResp, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/folders/phantom_%s/sub1", ep), nil))
		if folderResp.Code != http.StatusNotFound {
			t.Fatalf("GET /api/folders/phantom_%s/sub1 after /api/%s: got status %d, want 404", ep, ep, folderResp.Code)
		}
	}
}

func TestHandleRandom_NotPoisonedByMissingPathRequests(t *testing.T) {
	gin.SetMode(gin.TestMode)
	g := foldersTestGallery()
	r := gin.New()
	r.GET("/api/image/*name", g.HandleImage)
	r.GET("/api/random/*name", g.HandleRandom)

	for i := 0; i < 100; i++ {
		resp := httptest.NewRecorder()
		r.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/image/nonexistent_%d/sub", i), nil))
		if resp.Code != http.StatusOK {
			t.Fatalf("request %d: got status %d, want 200", i, resp.Code)
		}
	}

	resp := httptest.NewRecorder()
	r.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/api/random/?count=20", nil))
	if resp.Code != http.StatusOK {
		t.Fatalf("GET /api/random/?count=20: got status %d, want 200", resp.Code)
	}
	var samples []core.NodeWithParent
	if err := json.Unmarshal(resp.Body.Bytes(), &samples); err != nil {
		t.Fatalf("unmarshal random response: %v", err)
	}
	if len(samples) != 20 {
		t.Fatalf("got %d/20 random samples after nonexistent requests, want 20", len(samples))
	}
}
