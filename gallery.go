package gallery

import (
	"context"
	"embed"
	"log"
	"net/http"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	utils "github.com/XGFan/go-utils"
	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"

	"gallery/common/misc"
	"gallery/common/storage"
	"gallery/config"
	"gallery/core"
	_ "gallery/swagger"
	"gallery/thumbnail"
)

// @title Gallery API
// @version 1.0
// @description Image gallery service with folder browsing, album management and tagging support.
// @BasePath /

//go:embed web/dist
var webFs embed.FS

type Gallery struct {
	Root     *core.TraverseNode
	lastScan int64

	scanner        *core.Scanner
	rescanTrigger  chan struct{}
	videoMetaQueue core.VideoMetaEnqueuer
}

// NewGallery creates a new Gallery
func NewGallery(originFs storage.Storage, cacheFs storage.Storage,
	exclude []string, virtualPath map[string][]string, tagBlacklist []string, ctx context.Context) *Gallery {
	cache := core.NewCacheManager(cacheFs, tagBlacklist)
	g := &Gallery{
		Root:          &core.TraverseNode{Directories: make(map[string]*core.TraverseNode)},
		scanner:       core.NewScanner(originFs, exclude, cache, virtualPath, nil),
		rescanTrigger: make(chan struct{}),
	}
	go g.scanWorker(ctx)
	return g
}

// Trigger triggers a rescan if cache expired
func (g *Gallery) Trigger() {
	if (time.Now().Unix() - g.lastScan) > 300 {
		go func() {
			select {
			case g.rescanTrigger <- struct{}{}:
				log.Println("viewer cache expired")
			default:
			}
		}()
	}
}

func (g *Gallery) scanWorker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			log.Println("Scan exit")
			return
		case <-g.rescanTrigger:
			g.scanner.Scan(g.Root)
			g.lastScan = time.Now().Unix()
			g.pruneMediaCache()
		}
	}
}

// pruneMediaCache runs after every full scan; the restore in warmUp does not
// count, since its tree is only the last snapshot.
func (g *Gallery) pruneMediaCache() {
	removed, err := g.scanner.PruneMediaCache(g.Root)
	if err != nil {
		log.Printf("Prune media cache failed: %v", err)
	}
	if removed > 0 {
		log.Printf("Pruned %d stale media caches", removed)
	}
}

func (g *Gallery) warmUp() {
	if count, err := g.scanner.Restore(g.Root); err == nil && count > 0 {
		log.Printf("Warm up complete, service ready (restored %d items)", count)
	} else {
		log.Printf("Cache incomplete, waiting for scan")
	}
	g.rescanTrigger <- struct{}{}
}

// GetAllTags returns all tags with statistics
func (g *Gallery) GetAllTags() []core.TagStat {
	tagStats := make(map[string]*core.TagStat)

	allImages := g.Root.Image()
	for _, img := range allImages {
		for _, tag := range img.Tags {
			if tag.Value < core.TagMinValue {
				continue
			}
			if g.scanner.Cache.TagBlacklist.Contains(tag.Tag) {
				continue
			}
			if stat, exists := tagStats[tag.Tag]; exists {
				stat.Count++
				stat.TotalScore += tag.Value
			} else {
				tagStats[tag.Tag] = &core.TagStat{
					Tag:        tag.Tag,
					Count:      1,
					TotalScore: tag.Value,
				}
			}
		}
	}

	result := make([]core.TagStat, 0, len(tagStats))
	for _, stat := range tagStats {
		stat.AvgScore = float64(stat.TotalScore) / float64(stat.Count)
		stat.Weight = float64(stat.Count) * stat.AvgScore
		result = append(result, *stat)
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].Weight > result[j].Weight
	})

	return result
}

// HandleTree godoc
// @Summary Get folder tree
// @Description Returns the directory tree structure
// @Tags browse
// @Produce json
// @Param leaf query bool false "Include leaf nodes (default: true)"
// @Success 200 {object} map[string]interface{}
// @Router /api/tree [get]
func (g *Gallery) HandleTree(c *gin.Context) {
	tree := g.Root.ToTree()
	withLeaf := misc.BoolVar(c.Query("leaf"), true)
	if !withLeaf {
		filterEmpty(tree)
	}
	c.JSON(200, tree)
}

// HandleFolders godoc
// @Summary List direct subfolders and subtree counts
// @Description Returns subtree counts for the specified directory and its immediate subdirectories that contain media, sorted by name
// @Tags browse
// @Produce json
// @Param name path string true "Directory path"
// @Success 200 {object} core.FoldersResponse
// @Failure 404 {object} map[string]string
// @Router /api/folders/{name} [get]
func (g *Gallery) HandleFolders(c *gin.Context) {
	g.Trigger()
	name := strings.TrimPrefix(c.Param("name"), "/")
	// Find, not Locate: Locate creates the nodes it cannot find, and a GET for
	// a path that does not exist must not insert empty folders into the tree.
	node, ok := g.Root.Find(name)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "folder not found"})
		return
	}
	result := node.Folders()
	for i := range result.Folders {
		folder := &result.Folders[i]
		if folder.Cover.IsEmpty() && folder.Counts != nil && folder.Counts.Videos > 0 {
			if subNode, exists := node.Find(folder.Name); exists {
				if vid, hasVideo := subNode.FirstVideo(); hasVideo {
					if meta, cached := g.cachedVideoMeta(vid.Path); cached {
						folder.Cover = core.ImageNode{
							Node: core.Node{Name: vid.Name, Path: vid.Path},
							Size: core.Size{Width: meta.Width, Height: meta.Height},
						}
					} else {
						g.enqueueVideoMeta(vid.Path)
					}
				}
			}
			continue
		}
		g.fillCoverVideoMeta(&folder.Cover)
	}
	if result.Folders == nil {
		result.Folders = make([]core.DirNode, 0)
	}
	c.JSON(http.StatusOK, result)
}

// HandleImage godoc
// @Summary List all images under a directory
// @Description Returns all images recursively under the specified directory
// @Tags images
// @Produce json
// @Param name path string true "Directory path"
// @Success 200 {array} core.ImageNode
// @Router /api/image/{name} [get]
func (g *Gallery) HandleImage(c *gin.Context) {
	g.Trigger()
	name := c.Param("name")[1:]
	node := g.Root.Locate(name)
	c.JSON(200, node.Image())
}

// HandleMedia godoc
// @Summary List all media under a directory
// @Description Returns all images and videos under the specified directory.
// @Description Pagination is opt-in: pass a positive `limit` to receive a MediaPage
// @Description ({items, total, offset, limit}) whose items are images and videos merged
// @Description into one path-sorted sequence. Without `limit` the legacy
// @Description {images, videos} shape is returned unchanged.
// @Tags media
// @Produce json
// @Param name path string true "Directory path"
// @Param flat query bool false "Flatten search into subdirectories (default: true)"
// @Param limit query int false "Page size. When present (and > 0), switches the response to MediaPage"
// @Param offset query int false "Page offset, only meaningful together with limit (default: 0)"
// @Success 200 {object} core.MediaResponse
// @Router /api/media/{name} [get]
func (g *Gallery) HandleMedia(c *gin.Context) {
	g.Trigger()
	name := strings.TrimPrefix(c.Param("name"), "/")
	node := g.Root.Locate(name)
	flat := utils.DefaultToTrue(c.Query("flat"))

	var images []core.ImageNode
	var videos []core.VideoNode

	if flat {
		images = node.Image()
		videos = node.Video()
	} else {
		images = node.DirectImages()
		videos = node.DirectVideos()
	}

	// Paged response is opt-in: only a client that passes ?limit= gets it, so
	// the web frontend keeps receiving the legacy images/videos shape.
	// Paginate before checking/enqueuing video metadata so only visible page
	// items are looked up and prioritized in the background queue.
	if offset, limit, requested := parsePageParams(c); requested {
		page := paginate(mergeMedia(images, videos), offset, limit)
		g.fillMediaPageVideoMetas(&page)
		c.JSON(200, page)
		return
	}

	videos = g.fillVideoMetas(videos)

	if images == nil {
		images = make([]core.ImageNode, 0)
	}
	if videos == nil {
		videos = make([]core.VideoNode, 0)
	}

	c.JSON(200, gin.H{
		"images": images,
		"videos": videos,
	})
}

// HandleAlbum godoc
// @Summary List all albums under a directory
// @Description Returns all album directories (directories containing images) recursively
// @Tags albums
// @Produce json
// @Param name path string true "Directory path"
// @Success 200 {array} core.DirNode
// @Router /api/album/{name} [get]
func (g *Gallery) HandleAlbum(c *gin.Context) {
	g.Trigger()
	name := c.Param("name")[1:]
	node := g.Root.Locate(name)
	c.JSON(200, node.Album())
}

// maxRandomCount caps one batch of samples. The endpoint is an unbounded
// sample stream (docs/adr/0008-random-is-an-unbounded-sample-stream.md): a
// client keeps asking for more instead of asking for everything at once.
const maxRandomCount = 100

// parseRandomCount clamps ?count= into [1, maxRandomCount]. A missing or
// unparseable value means a single sample, which is what the endpoint returned
// before the parameter existed.
func parseRandomCount(raw string) int {
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return 1
	}
	if n > maxRandomCount {
		return maxRandomCount
	}
	return n
}

// HandleRandom godoc
// @Summary Sample random media
// @Description Draws a batch of random media from the specified directory. Always returns a JSON array, even for count=1, and an empty array when nothing matches. Sampling is with replacement, so the same item may appear more than once.
// @Tags images
// @Produce json
// @Param name path string true "Directory path"
// @Param flat query bool false "Flatten search into subdirectories (default: true)"
// @Param type query string false "Media type to sample: image, video or all (default: image)" Enums(image, video, all)
// @Param count query int false "How many items to sample, 1-100 (default: 1)"
// @Success 200 {array} core.NodeWithParent
// @Router /api/random/{name} [get]
func (g *Gallery) HandleRandom(c *gin.Context) {
	g.Trigger()
	name := c.Param("name")[1:]
	flatten := utils.DefaultToTrue(c.Query("flat"))
	kind := core.ParseMediaKind(c.Query("type"))
	count := parseRandomCount(c.Query("count"))

	node := g.Root.Locate(name)
	samples := make([]core.NodeWithParent, 0, count)
	for i := 0; i < count; i++ {
		// A descent can land in a subdirectory holding nothing of the requested
		// kind, so each draw gets a few attempts. A draw that still comes up
		// empty is skipped rather than failing the request: an empty array is a
		// valid answer for a directory with no matching media.
		sample, err := utils.Retry(5, func() (core.NodeWithParent, error) {
			return node.Random(flatten, kind)
		})
		if err != nil {
			continue
		}
		samples = append(samples, sample)
	}
	c.JSON(200, samples)
}

// HandleTag godoc
// @Summary Get all tags
// @Description Returns tag statistics across all images
// @Tags tags
// @Produce json
// @Success 200 {array} core.TagStat
// @Router /api/tag [get]
func (g *Gallery) HandleTag(c *gin.Context) {
	c.JSON(200, g.GetAllTags())
}

// Init initializes the gallery routes
func Init(s *gin.Engine, conf config.GalleryConfig) {
	ctx, _ := context.WithCancel(context.Background())
	originFs := storage.NewFs(conf.Resource.Base)
	cacheFs := storage.NewFs(conf.Cache)
	gallery := NewGallery(originFs, cacheFs, conf.Resource.Exclude, conf.Resource.VirtualPath, conf.Resource.TagBlacklist, ctx)
	imageResolver := NewStaticImageResolver(originFs, cacheFs, conf.Resource.ForceThumbnail, ctx)
	posterQueue := thumbnail.NewPosterQueue(newPosterGenerator(originFs, cacheFs, gallery.scanner.Cache.GetVideoMeta), thumbnail.PosterQueueOptions{})
	posterQueue.Run(ctx)
	imageResolver.PosterQueue = posterQueue
	gallery.scanner.PosterQueue = posterQueue

	videoMetaQueue := core.NewVideoMetaQueue(
		newVideoMetaProber(originFs, gallery.scanner.Cache, gallery.Root),
		core.VideoMetaQueueOptions{},
	)
	videoMetaQueue.Run(ctx)
	gallery.videoMetaQueue = videoMetaQueue

	// warmup
	go gallery.warmUp()

	// image OriginFs
	s.StaticFS("/file/", imageResolver.OriginAdapter)
	s.StaticFS("/thumbnail/", imageResolver.ThumbAdapter)
	s.StaticFS("/video/", imageResolver.VideoAdapter)
	s.GET("/poster/*name", imageResolver.HandlePoster)

	// Swagger UI
	s.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))

	// API routes
	s.GET("/api/tree", gallery.HandleTree)
	s.GET("/api/folders/*name", gallery.HandleFolders)
	s.GET("/api/image/*name", gallery.HandleImage)
	s.GET("/api/media/*name", gallery.HandleMedia)
	s.GET("/api/album/*name", gallery.HandleAlbum)
	s.GET("/api/random/*name", gallery.HandleRandom)
	s.GET("/api/tag", gallery.HandleTag)

	s.NoRoute(func(c *gin.Context) {
		if c.Request.URL.Path == "/" || c.Request.URL.Path == "/index.html" {
			defer func() {
				c.Request.URL.Path = "/"
			}()
			c.FileFromFS("web/dist/", http.FS(webFs))
		} else {
			target := path.Join("web/dist", c.Request.URL.Path)
			f, err := webFs.Open(target)
			if err != nil {
				if os.IsNotExist(err) {
					c.FileFromFS("web/dist/", http.FS(webFs))
				}
			} else {
				f.Close()
				c.FileFromFS(target, http.FS(webFs))
			}
		}
	})
}

// filterEmpty removes empty directories from tree
func filterEmpty(m map[string]interface{}) {
	for k, v := range m {
		if mm, ok := v.(map[string]interface{}); ok {
			if len(mm) == 0 {
				delete(m, k)
			} else {
				filterEmpty(mm)
				if mm != nil && len(mm) == 0 {
					delete(m, k)
				}
			}
		}
	}
}

func (g *Gallery) fillVideoMetas(videos []core.VideoNode) []core.VideoNode {
	if len(videos) == 0 {
		return videos
	}
	filled := make([]core.VideoNode, 0, len(videos))
	for i := range videos {
		video := videos[i]
		if video.Width > 0 && video.Height > 0 && video.DurationSec > 0 {
			filled = append(filled, video)
			continue
		}
		if meta, ok := g.cachedVideoMeta(video.Path); ok {
			video.Width = meta.Width
			video.Height = meta.Height
			video.DurationSec = meta.DurationSec
		} else {
			g.enqueueVideoMeta(video.Path)
		}
		filled = append(filled, video)
	}
	return filled
}

func (g *Gallery) fillMediaPageVideoMetas(page *MediaPage) {
	if page == nil {
		return
	}
	for i := range page.Items {
		item := &page.Items[i]
		if item.Type != "video" {
			continue
		}
		if item.Width > 0 && item.Height > 0 && item.DurationSec > 0 {
			continue
		}
		if meta, ok := g.cachedVideoMeta(item.Path); ok {
			item.Width = meta.Width
			item.Height = meta.Height
			item.DurationSec = meta.DurationSec
		} else {
			g.enqueueVideoMeta(item.Path)
		}
	}
}

func (g *Gallery) fillCoverVideoMeta(cover *core.ImageNode) {
	if cover == nil || cover.Path == "" {
		return
	}
	if cover.Width > 0 && cover.Height > 0 {
		return
	}
	if !storage.IsValidVideo(cover.Path) {
		return
	}
	if meta, ok := g.cachedVideoMeta(cover.Path); ok {
		cover.Width = meta.Width
		cover.Height = meta.Height
		return
	}
	g.enqueueVideoMeta(cover.Path)
}

func (g *Gallery) cachedVideoMeta(videoPath string) (core.VideoMeta, bool) {
	if g == nil || g.scanner == nil || g.scanner.Cache == nil || videoPath == "" {
		return core.VideoMeta{}, false
	}
	meta, ok := g.scanner.Cache.GetVideoMeta(videoPath)
	if !ok || meta.Width <= 0 || meta.Height <= 0 || meta.DurationSec <= 0 {
		return core.VideoMeta{}, false
	}
	return meta, true
}

func (g *Gallery) enqueueVideoMeta(videoPath string) {
	if g == nil || g.videoMetaQueue == nil || videoPath == "" {
		return
	}
	g.videoMetaQueue.Enqueue(videoPath)
}

type videoMetaProber struct {
	originFs       storage.Storage
	cache          *core.CacheManager
	root           *core.TraverseNode
	probeVideoMeta func(ctx context.Context, absPath string, timeout time.Duration) (int, int, float64, error)
}

func newVideoMetaProber(originFs storage.Storage, cache *core.CacheManager, root *core.TraverseNode) *videoMetaProber {
	return &videoMetaProber{
		originFs:       originFs,
		cache:          cache,
		root:           root,
		probeVideoMeta: core.ProbeVideoMetaContext,
	}
}

func (p *videoMetaProber) Probe(ctx context.Context, videoPath string) error {
	if p == nil || p.originFs == nil || p.cache == nil || videoPath == "" {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	f, err := p.originFs.Open(videoPath)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	f.Close()
	if err != nil {
		return err
	}

	if meta, ok := p.cache.GetVideoMeta(videoPath); ok {
		if !p.cache.NeedsVideoMetaRefresh(videoPath, info.ModTime(), info.Size()) && meta.Width > 0 && meta.Height > 0 && meta.DurationSec > 0 {
			if p.root != nil {
				p.root.UpdateVideoMeta(videoPath, meta)
			}
			return nil
		}
	}

	probeFn := p.probeVideoMeta
	if probeFn == nil {
		probeFn = core.ProbeVideoMetaContext
	}
	absPath := p.originFs.Join(p.originFs.GetPath(), videoPath)
	width, height, durationSec, err := probeFn(ctx, absPath, 0)
	if err != nil {
		return err
	}

	meta := core.VideoMeta{
		Path:            videoPath,
		DurationSec:     durationSec,
		Width:           width,
		Height:          height,
		SizeBytes:       info.Size(),
		ModTimeUnixNano: info.ModTime().UnixNano(),
	}
	p.cache.UpsertVideoMeta(videoPath, meta)
	if p.root != nil {
		p.root.UpdateVideoMeta(videoPath, meta)
	}
	return nil
}
