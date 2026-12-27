package gallery

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/gin-gonic/gin"

	"gallery/core"
)

func paramsFor(t *testing.T, query string) (int, int, string, bool) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("GET", "/api/media/x"+query, nil)
	return parsePageParams(c)
}

// Without ?limit= a client keeps receiving the unpaged images/videos response.
// This is the switch that guarantees it.
func TestParsePageParams_NoLimitMeansNoPaging(t *testing.T) {
	for _, query := range []string{"", "?flat=true", "?limit=", "?limit=abc", "?limit=0", "?limit=-5", "?offset=10", "?target=a/b.jpg", "?limit=0&target=a/b.jpg"} {
		if _, _, _, requested := paramsFor(t, query); requested {
			t.Errorf("query %q should not request paging", query)
		}
	}
}

func TestParsePageParams_Window(t *testing.T) {
	offset, limit, target, requested := paramsFor(t, "?flat=true&offset=60&limit=30")
	if !requested {
		t.Fatal("expected paging to be requested")
	}
	if offset != 60 || limit != 30 || target != "" {
		t.Errorf("got offset=%d limit=%d target=%q, want 60/30/\"\"", offset, limit, target)
	}
}

func TestParsePageParams_Target(t *testing.T) {
	offset, limit, target, requested := paramsFor(t, "?flat=true&limit=150&target="+url.QueryEscape("dir/[2025] photo 01.jpg"))
	if !requested {
		t.Fatal("expected paging to be requested")
	}
	if offset != 0 || limit != 150 || target != "dir/[2025] photo 01.jpg" {
		t.Errorf("got offset=%d limit=%d target=%q", offset, limit, target)
	}
}

func TestParsePageParams_BadOffsetFallsBackToZero(t *testing.T) {
	for _, query := range []string{"?limit=10&offset=-1", "?limit=10&offset=xyz"} {
		offset, _, _, requested := paramsFor(t, query)
		if !requested {
			t.Fatalf("query %q should still request paging", query)
		}
		if offset != 0 {
			t.Errorf("query %q: got offset=%d, want 0", query, offset)
		}
	}
}

func img(path string) core.ImageNode {
	return core.ImageNode{Node: core.Node{Name: path, Path: path}, Size: core.Size{Width: 100, Height: 200}}
}

func vid(path string, duration float64) core.VideoNode {
	return core.VideoNode{
		Node:        core.Node{Name: path, Path: path},
		Size:        core.Size{Width: 1920, Height: 1080},
		DurationSec: duration,
	}
}

// The scanner is concurrent, so tree order is not stable across scans. Paging
// over an unstable order would duplicate and drop items at page boundaries.
func TestMergeMedia_SortsByPathAndInterleavesTypes(t *testing.T) {
	items := mergeMedia(
		[]core.ImageNode{img("a/c.jpg"), img("a/a.jpg")},
		[]core.VideoNode{vid("a/d.mp4", 12.5), vid("a/b.mp4", 3)},
	)

	gotPaths := make([]string, len(items))
	for i, it := range items {
		gotPaths[i] = it.Path
	}
	wantPaths := []string{"a/a.jpg", "a/b.mp4", "a/c.jpg", "a/d.mp4"}
	if len(gotPaths) != len(wantPaths) {
		t.Fatalf("got %d items %v, want %d %v", len(gotPaths), gotPaths, len(wantPaths), wantPaths)
	}
	for i := range wantPaths {
		if gotPaths[i] != wantPaths[i] {
			t.Fatalf("got order %v, want %v", gotPaths, wantPaths)
		}
	}

	if items[0].Type != "image" || items[1].Type != "video" {
		t.Errorf("types not tagged correctly: %q, %q", items[0].Type, items[1].Type)
	}
	if items[1].DurationSec != 3 {
		t.Errorf("video duration lost: got %v", items[1].DurationSec)
	}
}

func TestPaginate_Window(t *testing.T) {
	items := mergeMedia([]core.ImageNode{img("1"), img("2"), img("3"), img("4"), img("5")}, nil)

	page := paginate(items, 1, 2)
	if page.Total != 5 || page.Offset != 1 || page.Limit != 2 {
		t.Errorf("got total=%d offset=%d limit=%d, want 5/1/2", page.Total, page.Offset, page.Limit)
	}
	if len(page.Items) != 2 || page.Items[0].Path != "2" || page.Items[1].Path != "3" {
		t.Errorf("unexpected window: %+v", page.Items)
	}
}

// A client that keeps scrolling past the end should just stop receiving items.
func TestPaginate_BeyondEndIsEmptyNotPanic(t *testing.T) {
	items := mergeMedia([]core.ImageNode{img("1"), img("2")}, nil)

	for _, tc := range []struct{ offset, limit int }{{2, 10}, {99, 10}} {
		page := paginate(items, tc.offset, tc.limit)
		if len(page.Items) != 0 {
			t.Errorf("offset=%d: got %d items, want 0", tc.offset, len(page.Items))
		}
		if page.Total != 2 {
			t.Errorf("offset=%d: got total=%d, want 2", tc.offset, page.Total)
		}
	}

	// Partial last page.
	page := paginate(items, 1, 10)
	if len(page.Items) != 1 || page.Items[0].Path != "2" {
		t.Errorf("unexpected last page: %+v", page.Items)
	}
}

// A large limit used to overflow offset+limit into a negative number, which
// slipped past the "> total" clamp and panicked the slice expression. Reachable
// from any client that sends ?limit=<huge>.
func TestPaginate_HugeLimitDoesNotPanic(t *testing.T) {
	items := mergeMedia([]core.ImageNode{img("1"), img("2"), img("3")}, nil)

	for _, tc := range []struct {
		name   string
		offset int
		limit  int
	}{
		{"max int", 1, math.MaxInt},
		{"max int at zero offset", 0, math.MaxInt},
		{"huge but not max", 2, 1 << 60},
	} {
		t.Run(tc.name, func(t *testing.T) {
			page := paginate(items, tc.offset, tc.limit)
			want := len(items) - tc.offset
			if len(page.Items) != want {
				t.Errorf("got %d items, want %d", len(page.Items), want)
			}
			if page.Total != 3 {
				t.Errorf("got total=%d, want 3", page.Total)
			}
		})
	}
}

func TestParsePageParams_ClampsHugeLimit(t *testing.T) {
	_, limit, _, requested := paramsFor(t, "?limit=9223372036854775807")
	if !requested {
		t.Fatal("a huge limit is still a paging request")
	}
	if limit != maxPageSize {
		t.Errorf("got limit=%d, want it clamped to %d", limit, maxPageSize)
	}
}

func TestPaginateTarget_StartMiddleEndAndMissing(t *testing.T) {
	images := make([]core.ImageNode, 20)
	for i := range images {
		images[i] = img(fmt.Sprintf("dir/%02d.jpg", i))
	}
	items := mergeMedia(images, nil)

	cases := []struct {
		name          string
		target        string
		limit         int
		wantOffset    int
		wantLen       int
		wantTargetIdx int // -1 when missing
	}{
		{"start", "dir/00.jpg", 6, 0, 6, 0},
		{"near start", "dir/02.jpg", 6, 0, 6, 2},
		{"middle", "dir/10.jpg", 6, 7, 6, 3},
		{"near end", "dir/18.jpg", 6, 14, 6, 4},
		{"end", "dir/19.jpg", 6, 14, 6, 5},
		{"limit exceeds total", "dir/10.jpg", 50, 0, 20, 10},
		{"limit of one", "dir/10.jpg", 1, 10, 1, 0},
		{"missing", "dir/99.jpg", 6, 20, 0, -1},
		{"missing before first", "dir/00.aaa", 6, 20, 0, -1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			page := paginateTarget(items, tc.target, tc.limit)
			if page.Total != 20 {
				t.Errorf("got total=%d, want 20", page.Total)
			}
			if page.Offset != tc.wantOffset {
				t.Errorf("got offset=%d, want %d", page.Offset, tc.wantOffset)
			}
			if page.Limit != tc.limit {
				t.Errorf("got limit=%d, want %d", page.Limit, tc.limit)
			}
			if len(page.Items) != tc.wantLen {
				t.Fatalf("got %d items, want %d", len(page.Items), tc.wantLen)
			}
			if tc.wantTargetIdx == -1 {
				if page.Items == nil {
					t.Errorf("missing target must return non-nil empty slice so JSON encodes []")
				}
			} else if page.Items[tc.wantTargetIdx].Path != tc.target {
				t.Errorf("items[%d].Path = %q, want %q", tc.wantTargetIdx, page.Items[tc.wantTargetIdx].Path, tc.target)
			}
		})
	}
}

func mediaTestGallery(count int) *Gallery {
	root := &core.TraverseNode{Directories: make(map[string]*core.TraverseNode)}
	album := root.Locate("big")
	album.Images = make([]core.ImageNode, 0, count)
	for i := 0; i < count; i++ {
		path := fmt.Sprintf("big/%06d.jpg", i)
		album.Images = append(album.Images, img(path))
	}
	return &Gallery{Root: root}
}

func TestHandleMedia_BackwardCompatibilityAndTargetLookup(t *testing.T) {
	gin.SetMode(gin.TestMode)
	g := mediaTestGallery(20)
	r := gin.New()
	r.GET("/api/media/*name", g.HandleMedia)

	// 1. Omitting limit (even with target) returns legacy {images, videos}.
	for _, rawURL := range []string{"/api/media/big", "/api/media/big?target=big/000010.jpg"} {
		resp := httptest.NewRecorder()
		r.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, rawURL, nil))
		if resp.Code != http.StatusOK {
			t.Fatalf("%s: status %d", rawURL, resp.Code)
		}
		var legacy struct {
			Images []core.ImageNode `json:"images"`
			Videos []core.VideoNode `json:"videos"`
		}
		if err := json.Unmarshal(resp.Body.Bytes(), &legacy); err != nil {
			t.Fatalf("%s: unmarshal legacy: %v", rawURL, err)
		}
		if len(legacy.Images) != 20 {
			t.Errorf("%s: got %d images, want 20", rawURL, len(legacy.Images))
		}
	}

	// 2. Passing limit + offset without target preserves existing pagination.
	{
		resp := httptest.NewRecorder()
		r.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/api/media/big?offset=5&limit=4", nil))
		var page MediaPage
		if err := json.Unmarshal(resp.Body.Bytes(), &page); err != nil {
			t.Fatalf("unmarshal page: %v", err)
		}
		if page.Offset != 5 || page.Limit != 4 || page.Total != 20 || len(page.Items) != 4 || page.Items[0].Path != "big/000005.jpg" {
			t.Errorf("unexpected paged response: %+v", page)
		}
	}

	// 3. Passing limit + target returns centered window around target.
	{
		resp := httptest.NewRecorder()
		r.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/api/media/big?limit=6&target=big/000015.jpg", nil))
		var page MediaPage
		if err := json.Unmarshal(resp.Body.Bytes(), &page); err != nil {
			t.Fatalf("unmarshal target page: %v", err)
		}
		if page.Offset != 12 || page.Limit != 6 || page.Total != 20 || len(page.Items) != 6 {
			t.Fatalf("unexpected target page: %+v", page)
		}
		if page.Items[3].Path != "big/000015.jpg" {
			t.Errorf("expected target at index 3, got %q", page.Items[3].Path)
		}
	}

	// 4. Passing limit + missing target returns [] with offset == total.
	{
		resp := httptest.NewRecorder()
		r.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/api/media/big?limit=6&target=big/missing.jpg", nil))
		var page MediaPage
		if err := json.Unmarshal(resp.Body.Bytes(), &page); err != nil {
			t.Fatalf("unmarshal missing target page: %v", err)
		}
		if page.Offset != 20 || page.Total != 20 || len(page.Items) != 0 {
			t.Errorf("unexpected missing target page: %+v", page)
		}
		if page.Items == nil {
			t.Errorf("JSON items must decode as empty slice, not nil (body: %s)", resp.Body.String())
		}
	}
}

// Measures before (sequential offset=0 pagination) vs after (single target
// lookup) on a 15,000-item folder and a 150,000-item missing-item lookup.
func TestTargetLookup_BeforeAndAfterMeasurement(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const pageSize = 150

	// 20,000 items so index 15,000 sits in a full 150-item page (page 101).
	g := mediaTestGallery(20000)
	r := gin.New()
	r.GET("/api/media/*name", g.HandleMedia)
	targetPath := fmt.Sprintf("big/%06d.jpg", 15000)

	// Before: sequential pagination from offset 0 scanning accumulated entries each page.
	beforeRequests := 0
	beforeScanned := 0
	loaded := 0
	for {
		beforeRequests++
		resp := httptest.NewRecorder()
		r.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/media/big?offset=%d&limit=%d", loaded, pageSize), nil))
		var page MediaPage
		if err := json.Unmarshal(resp.Body.Bytes(), &page); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		loaded += len(page.Items)
		// FolderStore.mediaEntries copies and scans all loaded entries after each page.
		beforeScanned += loaded
		if loaded > 15000 || len(page.Items) == 0 {
			break
		}
	}

	// After: single targeted request.
	afterRequests := 1
	resp := httptest.NewRecorder()
	r.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/media/big?limit=%d&target=%s", pageSize, url.QueryEscape(targetPath)), nil))
	var afterPage MediaPage
	if err := json.Unmarshal(resp.Body.Bytes(), &afterPage); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	afterScanned := len(afterPage.Items)

	if beforeRequests != 101 {
		t.Errorf("beforeRequests=%d, want 101", beforeRequests)
	}
	if beforeScanned != 772650 {
		t.Errorf("beforeScanned=%d, want 772650", beforeScanned)
	}
	if afterRequests != 1 || afterScanned > pageSize {
		t.Errorf("afterRequests=%d afterScanned=%d, want 1 and <=%d", afterRequests, afterScanned, pageSize)
	}
	if afterPage.Offset != 14925 || afterPage.Total != 20000 || afterPage.Items[75].Path != targetPath {
		t.Errorf("target not centered in window: offset=%d total=%d len=%d", afterPage.Offset, afterPage.Total, len(afterPage.Items))
	}

	// Missing item on 150,000 items: before = 1000 requests, after = 1 request.
	large := mediaTestGallery(150000)
	rLarge := gin.New()
	rLarge.GET("/api/media/*name", large.HandleMedia)
	respMissing := httptest.NewRecorder()
	rLarge.ServeHTTP(respMissing, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/media/big?limit=%d&target=big/deleted.jpg", pageSize), nil))
	var missingPage MediaPage
	if err := json.Unmarshal(respMissing.Body.Bytes(), &missingPage); err != nil {
		t.Fatalf("unmarshal missing: %v", err)
	}
	if len(missingPage.Items) != 0 || missingPage.Offset != 150000 || missingPage.Total != 150000 {
		t.Errorf("unexpected missing page: %+v", missingPage)
	}
}

func BenchmarkTargetLookup(b *testing.B) {
	gin.SetMode(gin.TestMode)
	g := mediaTestGallery(15001)
	r := gin.New()
	r.GET("/api/media/*name", g.HandleMedia)

	for _, idx := range []int{0, 15000} {
		target := fmt.Sprintf("big/%06d.jpg", idx)
		reqURL := fmt.Sprintf("/api/media/big?limit=150&target=%s", url.QueryEscape(target))
		b.Run(fmt.Sprintf("offset_%d", idx), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				resp := httptest.NewRecorder()
				r.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, reqURL, nil))
				if resp.Code != http.StatusOK {
					b.Fatalf("status %d", resp.Code)
				}
			}
		})
	}
}
