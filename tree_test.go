package gallery

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"gallery/core"
)

func treeTestGallery() *Gallery {
	root := &core.TraverseNode{Directories: make(map[string]*core.TraverseNode)}

	album := root.Locate("album1")
	album.Images = []core.ImageNode{
		{Node: core.Node{Name: "a.jpg", Path: "album1/a.jpg"}, Size: core.Size{Width: 100, Height: 200}},
	}

	return &Gallery{Root: root}
}

func TestHandleTree_LeafQueryParamDoesNotReadEnv(t *testing.T) {
	gin.SetMode(gin.TestMode)

	const canaryValue = "inert-env-canary-value"
	t.Setenv("CANARY_TEXT_VAR", canaryValue)
	t.Setenv("CANARY_BOOL_VAR", "false")

	var logBuf bytes.Buffer
	origOutput := log.Writer()
	log.SetOutput(&logBuf)
	t.Cleanup(func() {
		log.SetOutput(origOutput)
	})

	g := treeTestGallery()
	r := gin.New()
	r.GET("/api/tree", g.HandleTree)

	tests := []struct {
		name     string
		target   string
		wantKeys []string
	}{
		{
			name:     "default omits leaf param and preserves leaves",
			target:   "/api/tree",
			wantKeys: []string{"album1"},
		},
		{
			name:     "empty leaf param preserves leaves",
			target:   "/api/tree?leaf=",
			wantKeys: []string{"album1"},
		},
		{
			name:     "canary text env var name is ignored and not logged",
			target:   "/api/tree?leaf=CANARY_TEXT_VAR",
			wantKeys: []string{"album1"},
		},
		{
			name:     "canary bool env var name does not flip leaf to false",
			target:   "/api/tree?leaf=CANARY_BOOL_VAR",
			wantKeys: []string{"album1"},
		},
		{
			name:     "explicit true preserves leaves",
			target:   "/api/tree?leaf=true",
			wantKeys: []string{"album1"},
		},
		{
			name:     "unrecognized value defaults to true",
			target:   "/api/tree?leaf=not-a-bool",
			wantKeys: []string{"album1"},
		},
		{
			name:     "false strips leaf folders",
			target:   "/api/tree?leaf=false",
			wantKeys: nil,
		},
		{
			name:     "uppercase FALSE strips leaf folders",
			target:   "/api/tree?leaf=FALSE",
			wantKeys: nil,
		},
		{
			name:     "zero strips leaf folders",
			target:   "/api/tree?leaf=0",
			wantKeys: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp := httptest.NewRecorder()
			r.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, tc.target, nil))
			if resp.Code != http.StatusOK {
				t.Fatalf("GET %s: got status %d, want 200 (body %s)", tc.target, resp.Code, resp.Body.String())
			}

			var got map[string]interface{}
			if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
				t.Fatalf("GET %s: unmarshal response: %v (body %s)", tc.target, err, resp.Body.String())
			}

			if len(got) != len(tc.wantKeys) {
				t.Fatalf("GET %s: got %v, want keys %v", tc.target, got, tc.wantKeys)
			}
			for _, key := range tc.wantKeys {
				if _, ok := got[key]; !ok {
					t.Fatalf("GET %s: missing key %q in %v", tc.target, key, got)
				}
			}
		})
	}

	if strings.Contains(logBuf.String(), canaryValue) {
		t.Fatalf("logs unexpectedly leaked canary environment variable value: %q", logBuf.String())
	}
}
