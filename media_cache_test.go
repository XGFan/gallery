package gallery

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"

	"gallery/common/storage"
	"gallery/core"
)

func mediaTestGallery() *Gallery {
	root := &core.TraverseNode{Directories: make(map[string]*core.TraverseNode)}

	root.Images = []core.ImageNode{
		img("root_b.jpg"),
		img("root_a.jpg"),
	}
	root.Videos = []core.VideoNode{
		vid("root_v.mp4", 9.5),
	}

	subA := root.Locate("a")
	subA.Images = []core.ImageNode{
		img("a/2.jpg"),
		img("a/1.jpg"),
	}
	subA.Videos = []core.VideoNode{
		vid("a/3.mp4", 12),
	}

	subB := root.Locate("a/nested")
	subB.Images = []core.ImageNode{
		img("a/nested/x.jpg"),
	}
	subB.Videos = []core.VideoNode{
		vid("a/nested/y.mp4", 4.5),
	}

	return &Gallery{Root: root}
}

func doMediaRequest(t *testing.T, r *gin.Engine, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: status %d, body %s", target, rec.Code, rec.Body.String())
	}
	return rec
}

func TestHandleMedia_PaginatedParityAndCacheHit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	g := mediaTestGallery()
	r := gin.New()
	r.GET("/api/media/*name", g.HandleMedia)

	for _, tc := range []struct {
		name   string
		path   string
		flat   bool
		offset int
		limit  int
	}{
		{"root flat page 1", "/", true, 0, 3},
		{"root flat page 2 (cache hit)", "/", true, 3, 3},
		{"root flat page 3 (cache hit)", "/", true, 6, 3},
		{"root non-flat page 1", "/", false, 0, 2},
		{"root non-flat page 2 (cache hit)", "/", false, 2, 2},
		{"subdir flat page 1", "/a", true, 0, 2},
		{"subdir flat page 2 (cache hit)", "/a", true, 2, 3},
		{"subdir non-flat page 1", "/a", false, 0, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			url := fmt.Sprintf("/api/media%s?flat=%v&offset=%d&limit=%d", tc.path, tc.flat, tc.offset, tc.limit)
			rec := doMediaRequest(t, r, url)

			var got MediaPage
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("unmarshal MediaPage: %v", err)
			}

			node := g.Root.Locate(tc.path)
			var images []core.ImageNode
			var videos []core.VideoNode
			if tc.flat {
				images = node.Image()
				videos = node.Video()
			} else {
				images = node.DirectImages()
				videos = node.DirectVideos()
			}
			want := paginate(mergeMedia(images, videos), tc.offset, tc.limit)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		})
	}

	stats := g.getMediaCache().stats()
	// 4 distinct (path, flat) misses, 4 subsequent offset hits.
	if stats.misses != 4 || stats.hits != 4 {
		t.Fatalf("cache stats = %+v, want misses=4 hits=4", stats)
	}
}

func TestHandleMedia_UnpagedLegacyResponseUnchanged(t *testing.T) {
	gin.SetMode(gin.TestMode)
	g := mediaTestGallery()
	r := gin.New()
	r.GET("/api/media/*name", g.HandleMedia)

	rec := doMediaRequest(t, r, "/api/media/a?flat=true")
	var got core.MediaResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal legacy MediaResponse: %v", err)
	}
	if len(got.Images) != 3 || len(got.Videos) != 2 {
		t.Fatalf("got %d images and %d videos, want 3 and 2", len(got.Images), len(got.Videos))
	}

	// Unpaged non-flat returns only direct children.
	recNonFlat := doMediaRequest(t, r, "/api/media/a?flat=false")
	var gotDirect core.MediaResponse
	if err := json.Unmarshal(recNonFlat.Body.Bytes(), &gotDirect); err != nil {
		t.Fatalf("unmarshal legacy non-flat MediaResponse: %v", err)
	}
	if len(gotDirect.Images) != 2 || len(gotDirect.Videos) != 1 {
		t.Fatalf("got %d direct images and %d direct videos, want 2 and 1", len(gotDirect.Images), len(gotDirect.Videos))
	}

	// Unpaged requests should not populate the paginated media cache.
	if stats := g.getMediaCache().stats(); stats.entries != 0 {
		t.Fatalf("expected 0 cache entries for unpaged requests, got %d", stats.entries)
	}
}

func TestHandleMedia_InvalidatesOnPipelineRestoreAndVirtualPaths(t *testing.T) {
	gin.SetMode(gin.TestMode)
	originDir := t.TempDir()
	cacheDir := t.TempDir()
	originFs := storage.NewFs(originDir)
	cacheFs := storage.NewFs(cacheDir)
	cacheMgr := core.NewCacheManager(cacheFs, nil)

	g := &Gallery{
		Root:    &core.TraverseNode{Directories: make(map[string]*core.TraverseNode)},
		scanner: core.NewScanner(originFs, nil, cacheMgr, nil, nil),
	}
	r := gin.New()
	r.GET("/api/media/*name", g.HandleMedia)

	runItems := func(items []core.ScanItem) {
		ch := make(chan core.ScanItem, len(items))
		for _, it := range items {
			ch <- it
		}
		close(ch)
		g.scanner.RunPipeline(g.Root, ch)
	}

	// 1. Initial RunPipeline populates 2 images.
	runItems([]core.ScanItem{
		{Type: core.ItemDir, Path: "", Name: ""},
		{Type: core.ItemDir, Path: "p", Name: "p"},
		{Type: core.ItemImage, Path: "p/1.jpg", Name: "1.jpg", Width: 100, Height: 100},
		{Type: core.ItemImage, Path: "p/2.jpg", Name: "2.jpg", Width: 100, Height: 100},
	})

	var page1 MediaPage
	if err := json.Unmarshal(doMediaRequest(t, r, "/api/media/?limit=10").Body.Bytes(), &page1); err != nil {
		t.Fatal(err)
	}
	if page1.Total != 2 {
		t.Fatalf("initial total = %d, want 2", page1.Total)
	}

	// 2. Second RunPipeline adds 3.jpg and removes 1.jpg -> cache must invalidate.
	runItems([]core.ScanItem{
		{Type: core.ItemDir, Path: "", Name: ""},
		{Type: core.ItemDir, Path: "p", Name: "p"},
		{Type: core.ItemImage, Path: "p/2.jpg", Name: "2.jpg", Width: 100, Height: 100},
		{Type: core.ItemImage, Path: "p/3.jpg", Name: "3.jpg", Width: 100, Height: 100},
	})

	var page2 MediaPage
	if err := json.Unmarshal(doMediaRequest(t, r, "/api/media/?limit=10").Body.Bytes(), &page2); err != nil {
		t.Fatal(err)
	}
	if page2.Total != 2 || page2.Items[0].Path != "p/2.jpg" || page2.Items[1].Path != "p/3.jpg" {
		t.Fatalf("after RunPipeline got %+v, want [p/2.jpg p/3.jpg]", page2.Items)
	}

	// 3. Persist the 2-item tree before adding virtual paths, then test Restore
	// invalidation on a fresh gallery whose empty root was previously cached.
	if err := g.scanner.Persist(g.Root); err != nil {
		t.Fatalf("Persist: %v", err)
	}

	// 4. ApplyVirtualPaths adds virtual folder -> cache must invalidate.
	g.scanner.VirtualPaths = map[string][]string{"favs": {"p"}}
	g.scanner.ApplyVirtualPaths(g.Root)

	var page3 MediaPage
	if err := json.Unmarshal(doMediaRequest(t, r, "/api/media/favs?limit=10").Body.Bytes(), &page3); err != nil {
		t.Fatal(err)
	}
	if page3.Total != 2 {
		t.Fatalf("after ApplyVirtualPaths favs total = %d, want 2", page3.Total)
	}

	// 5. Restore on a fresh tree invalidates any cached entries on that root.
	g2 := &Gallery{
		Root:    &core.TraverseNode{Directories: make(map[string]*core.TraverseNode)},
		scanner: core.NewScanner(originFs, nil, cacheMgr, nil, nil),
	}
	r2 := gin.New()
	r2.GET("/api/media/*name", g2.HandleMedia)

	// Prime cache on empty root before Restore.
	var emptyPage MediaPage
	if err := json.Unmarshal(doMediaRequest(t, r2, "/api/media/?limit=10").Body.Bytes(), &emptyPage); err != nil {
		t.Fatal(err)
	}
	if emptyPage.Total != 0 {
		t.Fatalf("before Restore total = %d, want 0", emptyPage.Total)
	}

	if count, err := g2.scanner.Restore(g2.Root); err != nil || count == 0 {
		t.Fatalf("Restore = (%d, %v), want count > 0, nil", count, err)
	}
	var restoredPage MediaPage
	if err := json.Unmarshal(doMediaRequest(t, r2, "/api/media/?limit=10").Body.Bytes(), &restoredPage); err != nil {
		t.Fatal(err)
	}
	if restoredPage.Total != 2 {
		t.Fatalf("after Restore root total = %d, want 2", restoredPage.Total)
	}
}

func TestHandleMedia_BypassesCacheWriteWhileMutating(t *testing.T) {
	gin.SetMode(gin.TestMode)
	g := mediaTestGallery()
	r := gin.New()
	r.GET("/api/media/*name", g.HandleMedia)

	// Simulate an active scan mutation.
	g.Root.BeginMutation()

	// Request during active mutation must succeed without pinning partial state.
	rec := doMediaRequest(t, r, "/api/media/?limit=2")
	var duringPage MediaPage
	if err := json.Unmarshal(rec.Body.Bytes(), &duringPage); err != nil {
		t.Fatal(err)
	}
	if duringPage.Total != 8 {
		t.Fatalf("during mutation total = %d, want 8", duringPage.Total)
	}
	if stats := g.getMediaCache().stats(); stats.entries != 0 {
		t.Fatalf("cache must not store entries while mutating, got %d entries", stats.entries)
	}

	// Mutate tree before ending mutation.
	sub := g.Root.Locate("z")
	sub.Images = []core.ImageNode{img("z/new.jpg")}
	g.Root.EndMutation()

	// Next request sees the settled state and caches it.
	recAfter := doMediaRequest(t, r, "/api/media/?limit=2")
	var afterPage MediaPage
	if err := json.Unmarshal(recAfter.Body.Bytes(), &afterPage); err != nil {
		t.Fatal(err)
	}
	if afterPage.Total != 9 {
		t.Fatalf("after mutation total = %d, want 9", afterPage.Total)
	}
	if stats := g.getMediaCache().stats(); stats.entries != 1 {
		t.Fatalf("expected 1 cached entry after settled read, got %d", stats.entries)
	}
}

func TestMediaCache_LRUEvictionByEntriesAndItems(t *testing.T) {
	// Test maxEntries LRU eviction.
	c := newMediaCache(2, 100)
	k1 := mediaCacheKey{path: "d1", flat: true, generation: 1}
	k2 := mediaCacheKey{path: "d2", flat: true, generation: 1}
	k3 := mediaCacheKey{path: "d3", flat: true, generation: 1}

	c.put(k1, []MediaItem{{Path: "d1/1.jpg"}})
	c.put(k2, []MediaItem{{Path: "d2/1.jpg"}})
	// Touch k1 so k2 becomes least recently used.
	if _, ok := c.get(k1); !ok {
		t.Fatal("expected k1 hit")
	}
	c.put(k3, []MediaItem{{Path: "d3/1.jpg"}})

	if _, ok := c.get(k2); ok {
		t.Fatal("expected k2 to be evicted by maxEntries")
	}
	if _, ok := c.get(k1); !ok {
		t.Fatal("expected k1 to remain cached")
	}
	if _, ok := c.get(k3); !ok {
		t.Fatal("expected k3 to remain cached")
	}

	// Test maxItems budget eviction and oversized entry rejection.
	c2 := newMediaCache(10, 5)
	a := mediaCacheKey{path: "a", flat: true, generation: 1}
	b := mediaCacheKey{path: "b", flat: true, generation: 1}
	d := mediaCacheKey{path: "d", flat: true, generation: 1}
	huge := mediaCacheKey{path: "huge", flat: true, generation: 1}

	c2.put(a, make([]MediaItem, 3))
	c2.put(b, make([]MediaItem, 2)) // totalItems = 5
	c2.put(d, make([]MediaItem, 3)) // must evict a (leaving b+d = 5)

	if _, ok := c2.get(a); ok {
		t.Fatal("expected a to be evicted by maxItems")
	}
	if _, ok := c2.get(b); !ok {
		t.Fatal("expected b to remain cached")
	}
	if _, ok := c2.get(d); !ok {
		t.Fatal("expected d to remain cached")
	}
	if stats := c2.stats(); stats.totalItems != 5 {
		t.Fatalf("totalItems = %d, want 5", stats.totalItems)
	}

	// Oversized entry (> maxItems) is rejected without evicting existing entries.
	c2.put(huge, make([]MediaItem, 6))
	if _, ok := c2.get(huge); ok {
		t.Fatal("oversized entry must not be cached")
	}
	if stats := c2.stats(); stats.entries != 2 || stats.totalItems != 5 {
		t.Fatalf("oversized put altered cache: %+v", stats)
	}
}

type countingStorage struct {
	storage.Storage
	opens map[string]*atomic.Int64
	mu    sync.Mutex
}

func newCountingStorage(base storage.Storage) *countingStorage {
	return &countingStorage{
		Storage: base,
		opens:   make(map[string]*atomic.Int64),
	}
}

func (cs *countingStorage) Open(name string) (http.File, error) {
	cs.mu.Lock()
	ctr, ok := cs.opens[name]
	if !ok {
		ctr = &atomic.Int64{}
		cs.opens[name] = ctr
	}
	cs.mu.Unlock()
	ctr.Add(1)
	return cs.Storage.Open(name)
}

func (cs *countingStorage) openCount(name string) int64 {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if ctr, ok := cs.opens[name]; ok {
		return ctr.Load()
	}
	return 0
}

func TestHandleMedia_FillVideoMetasOnlyForRequestedPage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	originDir := t.TempDir()
	cacheDir := t.TempDir()

	// Create two dummy video files on disk so Stat succeeds, and populate
	// CacheManager video metadata for both so getVideoMeta resolves without
	// invoking external ffprobe.
	for _, rel := range []string{"v1.mp4", "v2.mp4"} {
		full := filepath.Join(originDir, rel)
		if err := os.WriteFile(full, []byte("video-bytes"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	originFs := newCountingStorage(storage.NewFs(originDir))
	cacheFs := storage.NewFs(cacheDir)
	cacheMgr := core.NewCacheManager(cacheFs, nil)

	for _, rel := range []string{"v1.mp4", "v2.mp4"} {
		info, err := os.Stat(filepath.Join(originDir, rel))
		if err != nil {
			t.Fatal(err)
		}
		cacheMgr.UpsertVideoMeta(rel, core.VideoMeta{
			Path:            rel,
			Width:           1280,
			Height:          720,
			DurationSec:     15.5,
			SizeBytes:       info.Size(),
			ModTimeUnixNano: info.ModTime().UnixNano(),
		})
	}

	root := &core.TraverseNode{
		Directories: make(map[string]*core.TraverseNode),
		Images:      []core.ImageNode{img("a.jpg")},
		// Both videos are missing metadata in the tree node.
		Videos: []core.VideoNode{
			{Node: core.Node{Name: "v1.mp4", Path: "v1.mp4"}},
			{Node: core.Node{Name: "v2.mp4", Path: "v2.mp4"}},
		},
	}
	g := &Gallery{
		Root:    root,
		scanner: core.NewScanner(originFs, nil, cacheMgr, nil, nil),
	}
	r := gin.New()
	r.GET("/api/media/*name", g.HandleMedia)

	// Request page 1 (offset=0, limit=1): only "a.jpg" is on this page.
	// Neither v1.mp4 nor v2.mp4 should be opened/probed.
	rec1 := doMediaRequest(t, r, "/api/media/?offset=0&limit=1")
	var page1 MediaPage
	if err := json.Unmarshal(rec1.Body.Bytes(), &page1); err != nil {
		t.Fatal(err)
	}
	if len(page1.Items) != 1 || page1.Items[0].Path != "a.jpg" {
		t.Fatalf("page 1 = %+v, want [a.jpg]", page1.Items)
	}
	if originFs.openCount("v1.mp4") != 0 || originFs.openCount("v2.mp4") != 0 {
		t.Fatalf("out-of-page videos were probed: v1=%d v2=%d", originFs.openCount("v1.mp4"), originFs.openCount("v2.mp4"))
	}

	// Request page 2 (offset=1, limit=1): only "v1.mp4" is on this page.
	rec2 := doMediaRequest(t, r, "/api/media/?offset=1&limit=1")
	var page2 MediaPage
	if err := json.Unmarshal(rec2.Body.Bytes(), &page2); err != nil {
		t.Fatal(err)
	}
	if len(page2.Items) != 1 || page2.Items[0].Path != "v1.mp4" {
		t.Fatalf("page 2 = %+v, want [v1.mp4]", page2.Items)
	}
	if page2.Items[0].Width != 1280 || page2.Items[0].Height != 720 || page2.Items[0].DurationSec != 15.5 {
		t.Fatalf("v1.mp4 metadata not filled: %+v", page2.Items[0])
	}
	if originFs.openCount("v1.mp4") == 0 {
		t.Fatal("expected v1.mp4 to be probed on page 2")
	}
	if originFs.openCount("v2.mp4") != 0 {
		t.Fatalf("out-of-page v2.mp4 should not be probed on page 2, got %d opens", originFs.openCount("v2.mp4"))
	}
}

func TestHandleMedia_ConcurrentScanAndPaginatedReads(t *testing.T) {
	gin.SetMode(gin.TestMode)
	originDir := t.TempDir()
	cacheDir := t.TempDir()
	cacheMgr := core.NewCacheManager(storage.NewFs(cacheDir), nil)
	scanner := core.NewScanner(storage.NewFs(originDir), nil, cacheMgr, map[string][]string{"v": {"a", "b"}}, nil)

	g := &Gallery{
		Root:       &core.TraverseNode{Directories: make(map[string]*core.TraverseNode)},
		scanner:    scanner,
		mediaCache: newMediaCache(8, 1000),
	}
	r := gin.New()
	r.GET("/api/media/*name", g.HandleMedia)

	const rounds = 60
	var wg sync.WaitGroup

	// Writer 1: repeated RunPipeline mutations.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < rounds; i++ {
			ch := make(chan core.ScanItem, 6)
			ch <- core.ScanItem{Type: core.ItemDir, Path: "", Name: ""}
			ch <- core.ScanItem{Type: core.ItemDir, Path: "a", Name: "a"}
			ch <- core.ScanItem{Type: core.ItemDir, Path: "b", Name: "b"}
			ch <- core.ScanItem{Type: core.ItemImage, Path: fmt.Sprintf("a/%03d.jpg", i), Name: fmt.Sprintf("%03d.jpg", i), Width: 100, Height: 100}
			ch <- core.ScanItem{Type: core.ItemImage, Path: fmt.Sprintf("b/%03d.jpg", i), Name: fmt.Sprintf("%03d.jpg", i), Width: 100, Height: 100}
			close(ch)
			scanner.RunPipeline(g.Root, ch)
		}
	}()

	// Writer 2: repeated ApplyVirtualPaths mutations.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < rounds; i++ {
			scanner.ApplyVirtualPaths(g.Root)
		}
	}()

	// Concurrent paginated readers across root and subfolders.
	for _, path := range []string{"/", "/a", "/b", "/v"} {
		wg.Add(1)
		go func(p string) {
			defer wg.Done()
			for i := 0; i < rounds; i++ {
				rec := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/media%s?flat=true&offset=%d&limit=2", p, i%3), nil)
				r.ServeHTTP(rec, req)
				if rec.Code != http.StatusOK {
					t.Errorf("GET %s failed: %d", p, rec.Code)
					return
				}
			}
		}(path)
	}

	wg.Wait()
}

// buildSyntheticMediaTree creates the 140,000-item synthetic tree modeled on
// core/folders_test.go:L212-L282 (~4,430 directories, 140,000 media items).
func buildSyntheticMediaTree() *core.TraverseNode {
	root := &core.TraverseNode{Directories: make(map[string]*core.TraverseNode, 11)}

	for c := 0; c < 10; c++ {
		catName := fmt.Sprintf("cat-%02d", c)
		cat := &core.TraverseNode{
			Node:        core.Node{Name: catName, Path: catName},
			Directories: make(map[string]*core.TraverseNode, 20),
		}
		root.Directories[catName] = cat

		for g := 0; g < 20; g++ {
			grpName := fmt.Sprintf("grp-%02d", g)
			grpPath := catName + "/" + grpName
			grp := &core.TraverseNode{
				Node:        core.Node{Name: grpName, Path: grpPath},
				Directories: make(map[string]*core.TraverseNode, 21),
			}
			cat.Directories[grpName] = grp

			for a := 0; a < 21; a++ {
				albName := fmt.Sprintf("alb-%02d", a)
				albPath := grpPath + "/" + albName
				imgs := make([]core.ImageNode, 32)
				for k := range imgs {
					name := fmt.Sprintf("p-%02d.jpg", k)
					imgs[k] = core.ImageNode{
						Node: core.Node{Name: name, Path: albPath + "/" + name},
						Size: core.Size{Width: 1200, Height: 800},
					}
				}
				vids := []core.VideoNode{{
					Node:        core.Node{Name: "v.mp4", Path: albPath + "/v.mp4"},
					Size:        core.Size{Width: 1920, Height: 1080},
					DurationSec: 10,
				}}
				grp.Directories[albName] = &core.TraverseNode{
					Node:   core.Node{Name: albName, Path: albPath},
					Images: imgs,
					Videos: vids,
				}
			}
		}
	}

	cur := root
	curPath := ""
	for d := 0; d < 20; d++ {
		name := fmt.Sprintf("deep-%02d", d)
		nextPath := name
		if curPath != "" {
			nextPath = curPath + "/" + name
		}
		next := &core.TraverseNode{
			Node:        core.Node{Name: name, Path: nextPath},
			Directories: make(map[string]*core.TraverseNode, 1),
		}
		cur.Directories[name] = next
		cur = next
		curPath = nextPath
	}
	cur.Images = make([]core.ImageNode, 1400)
	for k := range cur.Images {
		name := fmt.Sprintf("d-%04d.jpg", k)
		cur.Images[k] = core.ImageNode{
			Node: core.Node{Name: name, Path: curPath + "/" + name},
			Size: core.Size{Width: 800, Height: 1200},
		}
	}

	return root
}

// BenchmarkMediaPage_Baseline_Uncached measures the pre-change path:
// separate Image() + Video() traversals, fillVideoMetas, mergeMedia, paginate.
func BenchmarkMediaPage_Baseline_Uncached(b *testing.B) {
	root := buildSyntheticMediaTree()
	g := &Gallery{Root: root}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		offset := (i * 150) % 140000
		images := g.Root.Image()
		videos := g.fillVideoMetas(g.Root.Video())
		page := paginate(mergeMedia(images, videos), offset, 150)
		if page.Total != 140000 || len(page.Items) == 0 {
			b.Fatalf("unexpected page: total=%d len=%d", page.Total, len(page.Items))
		}
	}
}

// BenchmarkMediaPage_Cold measures a cold cache miss using the new single-pass
// collector and sort.
func BenchmarkMediaPage_Cold(b *testing.B) {
	root := buildSyntheticMediaTree()
	g := &Gallery{Root: root}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		offset := (i * 150) % 140000
		items := collectSortedMedia(g.Root, true)
		page := paginate(items, offset, 150)
		page.Items = g.fillPageVideoMetas(page.Items)
		if page.Total != 140000 || len(page.Items) == 0 {
			b.Fatalf("unexpected page: total=%d len=%d", page.Total, len(page.Items))
		}
	}
}

// BenchmarkMediaPage_WarmCached measures repeat 150-item scroll pages served
// from the bounded LRU media cache.
func BenchmarkMediaPage_WarmCached(b *testing.B) {
	root := buildSyntheticMediaTree()
	g := &Gallery{Root: root}
	// Warm the cache once.
	if items := g.getSortedMedia(g.Root, true); len(items) != 140000 {
		b.Fatalf("unexpected item count: %d", len(items))
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		offset := (i * 150) % 140000
		items := g.getSortedMedia(g.Root, true)
		page := paginate(items, offset, 150)
		page.Items = g.fillPageVideoMetas(page.Items)
		if page.Total != 140000 || len(page.Items) == 0 {
			b.Fatalf("unexpected page: total=%d len=%d", page.Total, len(page.Items))
		}
	}
}

// BenchmarkHandleMedia_WarmCachedHTTP measures the full Gin HTTP handler +
// JSON serialization for cached 150-item scroll pages on the 140,000-item tree.
func BenchmarkHandleMedia_WarmCachedHTTP(b *testing.B) {
	gin.SetMode(gin.ReleaseMode)
	root := buildSyntheticMediaTree()
	g := &Gallery{Root: root}
	r := gin.New()
	r.GET("/api/media/*name", g.HandleMedia)

	// Warm the cache with page 0.
	warmRec := httptest.NewRecorder()
	r.ServeHTTP(warmRec, httptest.NewRequest(http.MethodGet, "/api/media/?flat=true&offset=0&limit=150", nil))
	if warmRec.Code != http.StatusOK {
		b.Fatalf("warm request failed: %d", warmRec.Code)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		offset := (i * 150) % 140000
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/media/?flat=true&offset=%d&limit=150", offset), nil)
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("request failed: %d", rec.Code)
		}
	}
}
