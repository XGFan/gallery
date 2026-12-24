package core

import (
	"errors"
	"math/rand"
	"sort"
	"sync"
	"sync/atomic"
)

// Pipeline Data Structures
type SizeInfo struct {
	Path   string
	Width  int
	Height int
}

// ScanItemType Defines the type of items in the pipeline
type ScanItemType int

const (
	ItemDir  ScanItemType = iota
	ItemFile              // Non-image file
	ItemImage
	ItemVideo
)

// ScanItem carries data through the pipeline
type ScanItem struct {
	Type ScanItemType `json:"type"`
	Path string       `json:"path"`
	Name string       `json:"name"`

	// Payload (populated by stages)
	Width       int       `json:"width,omitempty"`
	Height      int       `json:"height,omitempty"`
	DurationSec float64   `json:"duration_sec,omitempty"`
	Tags        []TagInfo `json:"tags,omitempty"`
	Caption     string    `json:"caption,omitempty"`
}

// EmptySize represents an uninitialized size
var EmptySize = Size{}

// Node represents a basic file/directory node
type Node struct {
	Name       string `json:"name,omitempty"`
	Path       string `json:"path,omitempty"`
	LastScanID int64  `json:"-"`
}

// Size represents image dimensions
type Size struct {
	Width  int `json:"width,omitempty"`
	Height int `json:"height,omitempty"`
}

// TagInfo represents a tag with its confidence value
type TagInfo struct {
	Tag   string `json:"tag"`
	Value int    `json:"value"`
}

// TagStat represents tag statistics
type TagStat struct {
	Tag        string  `json:"tag"`
	Count      int     `json:"count"`
	TotalScore int     `json:"-"`
	AvgScore   float64 `json:"avgScore"`
	Weight     float64 `json:"weight"`
}

// ImageNode represents an image file
type ImageNode struct {
	Node
	Size
	Tags    []TagInfo `json:"tags,omitempty"`
	Caption string    `json:"caption,omitempty"`
}

// VideoNode represents a video file
type VideoNode struct {
	Node
	Size
	DurationSec float64   `json:"duration_sec,omitempty"`
	Tags        []TagInfo `json:"tags,omitempty"`
	Caption     string    `json:"caption,omitempty"`
}

// Counts holds media and album totals for a directory subtree.
// Images and Videos include the directory itself; Albums counts descendant
// directories (excluding self) that directly hold media, matching ScanAlbum.
type Counts struct {
	Albums int `json:"albums"`
	Images int `json:"images"`
	Videos int `json:"videos"`
}

// DirNode represents a directory for API response
type DirNode struct {
	Node
	Directories []Node    `json:"directories,omitempty"`
	Cover       ImageNode `json:"cover,omitempty"`
	Counts      *Counts   `json:"counts,omitempty"`
}

// NodeWithParent holds a node with its parent path.
//
// A random sample may be either an image or a video, so Type is always emitted
// (never omitempty): the client decodes it as a required field to decide which
// renderer and which static route to use. DurationSec only carries a value for
// videos.
type NodeWithParent struct {
	ImageNode
	Parent      string  `json:"parent"`
	Type        string  `json:"type"`
	DurationSec float64 `json:"duration_sec,omitempty"`
}

// MediaKind selects which media types a random sample may draw from.
type MediaKind int

const (
	MediaKindImage MediaKind = iota
	MediaKindVideo
	MediaKindAll
)

// ParseMediaKind maps a ?type= query value onto a MediaKind. Anything the
// client did not spell exactly falls back to images, which is the semantic the
// endpoint had before the parameter existed.
func ParseMediaKind(raw string) MediaKind {
	switch raw {
	case "video":
		return MediaKindVideo
	case "all":
		return MediaKindAll
	default:
		return MediaKindImage
	}
}

// TraverseNode represents a directory with all its contents
type TraverseNode struct {
	Node
	Images      []ImageNode
	Videos      []VideoNode
	Others      []Node
	Directories map[string]*TraverseNode
	CoverIndex  int
	mu          sync.RWMutex // Protects concurrent access
	generation  atomic.Uint64
	mutating    atomic.Int32
}

// BeginMutation marks the tree as actively being mutated and advances its
// generation counter so concurrent or prior readers cannot cache partial state.
func (dn *TraverseNode) BeginMutation() {
	if dn == nil {
		return
	}
	dn.mutating.Add(1)
	dn.generation.Add(1)
}

// EndMutation marks a mutation complete and advances the generation counter
// again so snapshots captured during the mutation cannot match the settled tree.
func (dn *TraverseNode) EndMutation() {
	if dn == nil {
		return
	}
	dn.generation.Add(1)
	dn.mutating.Add(-1)
}

// Generation returns the current atomic tree generation counter.
func (dn *TraverseNode) Generation() uint64 {
	if dn == nil {
		return 0
	}
	return dn.generation.Load()
}

// IsMutating reports whether a scan or tree mutation is currently in progress.
func (dn *TraverseNode) IsMutating() bool {
	if dn == nil {
		return false
	}
	return dn.mutating.Load() > 0
}

// --- Concurrent access to a live tree ---
//
// The tree is mutated in place while it is being served: Locate inserts
// subdirectories under the write lock, and the scanner replaces Images/Videos
// under it too — all of that runs concurrently with HTTP handlers walking the
// same nodes, because the server starts listening before the first scan
// finishes. Every cold start is that window.
//
// Reading these fields directly is therefore a data race, and for the map it is
// not a subtle one: Go turns a concurrent map iteration and write into
// `fatal error: concurrent map iteration and map write`, which no recover can
// catch — the whole process dies. Reproduced under `go test -race`, and it
// fataled on 3 of 6 plain runs.
//
// So every read path goes through these. They are cheap: the map accessor
// copies pointers, and the slice accessors copy only the 3-word header. Reading
// elements from a snapshot header stays valid because the scanner only ever
// appends past the length a reader captured.

// subdirs is the child nodes, snapshotted under the read lock.
func (dn *TraverseNode) subdirs() []*TraverseNode {
	dn.mu.RLock()
	defer dn.mu.RUnlock()
	if len(dn.Directories) == 0 {
		return nil
	}
	out := make([]*TraverseNode, 0, len(dn.Directories))
	for _, sub := range dn.Directories {
		out = append(out, sub)
	}
	return out
}

// NamedNode pairs a child with the key it is filed under, for the callers that
// need both.
type NamedNode struct {
	Name string
	Node *TraverseNode
}

func (dn *TraverseNode) namedSubdirs() []NamedNode {
	dn.mu.RLock()
	defer dn.mu.RUnlock()
	out := make([]NamedNode, 0, len(dn.Directories))
	for name, sub := range dn.Directories {
		out = append(out, NamedNode{Name: name, Node: sub})
	}
	return out
}

func (dn *TraverseNode) imageSlice() []ImageNode {
	dn.mu.RLock()
	defer dn.mu.RUnlock()
	return dn.Images
}

func (dn *TraverseNode) videoSlice() []VideoNode {
	dn.mu.RLock()
	defer dn.mu.RUnlock()
	return dn.Videos
}

func (dn *TraverseNode) coverIndex() int {
	dn.mu.RLock()
	defer dn.mu.RUnlock()
	return dn.CoverIndex
}

// Find locates a node at the given path without creating missing nodes.
// Read-only endpoints use Find rather than Locate so unknown request paths
// cannot insert empty nodes into the live tree.
func (dn *TraverseNode) Find(path string) (*TraverseNode, bool) {
	if path == "" || path == "/" {
		return dn, true
	}

	parts := splitPath(path)
	current := dn

	for _, part := range parts {
		current.mu.RLock()
		next, ok := current.Directories[part]
		current.mu.RUnlock()
		if !ok {
			return nil, false
		}
		current = next
	}
	return current, true
}

// Locate finds or creates a node at the given path
func (dn *TraverseNode) Locate(path string) *TraverseNode {
	if path == "" || path == "/" {
		return dn
	}

	parts := splitPath(path)
	current := dn

	for _, part := range parts {
		current.mu.Lock()
		if current.Directories == nil {
			current.Directories = make(map[string]*TraverseNode)
		}
		if next, ok := current.Directories[part]; ok {
			current.mu.Unlock()
			current = next
		} else {
			newNode := &TraverseNode{
				Node: Node{
					Name: part,
					Path: joinPath(current.Path, part),
				},
				Directories: make(map[string]*TraverseNode),
			}
			current.Directories[part] = newNode
			current.mu.Unlock()
			current = newNode
		}
	}
	return current
}

// Dump exports all image sizes to a map
func (dn *TraverseNode) Dump() map[string]Size {
	result := make(map[string]Size)
	dn.dumpRecursive(result)
	return result
}

func (dn *TraverseNode) dumpRecursive(result map[string]Size) {
	for _, img := range dn.imageSlice() {
		if img.Size != EmptySize {
			result[img.Path] = img.Size
		}
	}
	for _, vid := range dn.videoSlice() {
		if vid.Size != EmptySize {
			result[vid.Path] = vid.Size
		}
	}
	for _, sub := range dn.subdirs() {
		sub.dumpRecursive(result)
	}
}

// DumpMeta exports tags and captions
func (dn *TraverseNode) DumpMeta() (map[string][]TagInfo, map[string]string) {
	tags := make(map[string][]TagInfo)
	captions := make(map[string]string)
	dn.dumpMetaRecursive(tags, captions)
	return tags, captions
}

func (dn *TraverseNode) dumpMetaRecursive(tags map[string][]TagInfo, captions map[string]string) {
	for _, img := range dn.imageSlice() {
		if len(img.Tags) > 0 {
			tags[img.Path] = img.Tags
		}
		if img.Caption != "" {
			captions[img.Path] = img.Caption
		}
	}
	for _, vid := range dn.videoSlice() {
		if len(vid.Tags) > 0 {
			tags[vid.Path] = vid.Tags
		}
		if vid.Caption != "" {
			captions[vid.Path] = vid.Caption
		}
	}
	for _, sub := range dn.subdirs() {
		sub.dumpMetaRecursive(tags, captions)
	}
}

// CleanupRecursively removes nodes that weren't updated in current scan and images with no size
func (dn *TraverseNode) CleanupRecursively(currentScanID int64) int {
	deletedCount := 0

	// Cleanup directories
	for _, entry := range dn.namedSubdirs() {
		name, sub := entry.Name, entry.Node
		deletedCount += sub.CleanupRecursively(currentScanID)
		if sub.LastScanID != currentScanID {
			// Deleting from the map is a write, so it needs the write lock even
			// though the walk above took a snapshot.
			dn.mu.Lock()
			delete(dn.Directories, name)
			dn.mu.Unlock()
			deletedCount++
		}
	}

	// Filtering republishes both slices, which readers may be holding. Under the
	// write lock so a reader sees either the old header or the new one, never a
	// half-written one.
	dn.mu.Lock()
	defer dn.mu.Unlock()

	// Cleanup images (filter out those without size or not scanned)
	validImages := make([]ImageNode, 0, len(dn.Images))
	for _, img := range dn.Images {
		if img.LastScanID == currentScanID && img.Size != EmptySize {
			validImages = append(validImages, img)
		} else {
			deletedCount++
		}
	}
	dn.Images = validImages

	// Cleanup videos (filter out those not scanned)
	validVideos := make([]VideoNode, 0, len(dn.Videos))
	for _, vid := range dn.Videos {
		if vid.LastScanID == currentScanID {
			validVideos = append(validVideos, vid)
		} else {
			deletedCount++
		}
	}
	dn.Videos = validVideos

	return deletedCount
}

// Flatten converts the tree into a flat list of ScanItems
func (n *TraverseNode) Flatten() []ScanItem {
	items := make([]ScanItem, 0)
	n.flattenRecursive(&items)
	return items
}

func (n *TraverseNode) flattenRecursive(items *[]ScanItem) {
	// Add self as Dir
	if n.Path != "" {
		*items = append(*items, ScanItem{Type: ItemDir, Path: n.Path, Name: n.Name})
	}

	// Add Files
	for _, o := range n.Others {
		*items = append(*items, ScanItem{Type: ItemFile, Path: o.Path, Name: o.Name})
	}

	// Add Images
	for _, img := range n.Images {
		*items = append(*items, ScanItem{Type: ItemImage, Path: img.Path, Name: img.Name, Width: img.Size.Width, Height: img.Size.Height, Tags: img.Tags, Caption: img.Caption})
	}

	// Add Videos
	for _, vid := range n.Videos {
		*items = append(*items, ScanItem{Type: ItemVideo, Path: vid.Path, Name: vid.Name, Width: vid.Size.Width, Height: vid.Size.Height, DurationSec: vid.DurationSec, Tags: vid.Tags, Caption: vid.Caption})
	}

	// Recurse
	for _, child := range n.Directories {
		child.flattenRecursive(items)
	}
}

// Helper functions
func splitPath(path string) []string {
	var parts []string
	for _, p := range splitBySlash(path) {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return parts
}

func splitBySlash(s string) []string {
	result := make([]string, 0)
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '/' {
			if i > start {
				result = append(result, s[start:i])
			}
			start = i + 1
		}
	}
	if start < len(s) {
		result = append(result, s[start:])
	}
	return result
}

func joinPath(base, name string) string {
	if base == "" {
		return name
	}
	return base + "/" + name
}

// FoldersResponse represents API response for folders endpoint
type FoldersResponse struct {
	Counts  Counts    `json:"counts"`
	Folders []DirNode `json:"folders"`
}

// MediaResponse represents API response for media endpoint
type MediaResponse struct {
	Images []ImageNode `json:"images"`
	Videos []VideoNode `json:"videos"`
}

// EmptyNode represents an empty image node
var EmptyNode = ImageNode{}

// IsEmpty checks if the image node is empty
func (n ImageNode) IsEmpty() bool {
	return n.Path == ""
}

// DirectImages returns a locked snapshot of this directory's own images.
func (dn *TraverseNode) DirectImages() []ImageNode {
	if dn == nil {
		return nil
	}
	return dn.imageSlice()
}

// DirectVideos returns a locked snapshot of this directory's own videos.
func (dn *TraverseNode) DirectVideos() []VideoNode {
	if dn == nil {
		return nil
	}
	return dn.videoSlice()
}

// WalkMedia visits this node (and all descendants when flat is true) in a
// single pass, invoking fn with each node's locked image and video slices.
// Locking follows ADR-0009: each node snapshots its slices and children under
// RLock, while callbacks and recursion run outside the lock.
func (dn *TraverseNode) WalkMedia(flat bool, fn func(images []ImageNode, videos []VideoNode)) {
	if dn == nil {
		return
	}
	images := dn.imageSlice()
	videos := dn.videoSlice()
	if len(images) > 0 || len(videos) > 0 {
		fn(images, videos)
	}
	if !flat {
		return
	}
	for _, sub := range dn.subdirs() {
		sub.WalkMedia(true, fn)
	}
}

// Image returns all images recursively
func (dn *TraverseNode) Image() []ImageNode {
	var images = make([]ImageNode, 0, 16)
	dn.ScanImages(&images)
	return images
}

// Video returns all videos recursively
func (dn *TraverseNode) Video() []VideoNode {
	var videos = make([]VideoNode, 0, 16)
	dn.ScanVideos(&videos)
	return videos
}

// ScanImages collects all images recursively
func (dn *TraverseNode) ScanImages(result *[]ImageNode) {
	*result = append(*result, dn.imageSlice()...)
	for _, sub := range dn.subdirs() {
		sub.ScanImages(result)
	}
}

// ScanVideos collects all videos recursively
func (dn *TraverseNode) ScanVideos(result *[]VideoNode) {
	*result = append(*result, dn.videoSlice()...)
	for _, sub := range dn.subdirs() {
		sub.ScanVideos(result)
	}
}

type nodeSummary struct {
	counts Counts
	cover  ImageNode
	hasOwn bool
}

func (dn *TraverseNode) localCover(images []ImageNode, videos []VideoNode) ImageNode {
	if len(images) > 0 {
		index := dn.coverIndex()
		if index < 0 || index >= len(images) {
			index = 0
		}
		return images[index]
	}
	if len(videos) > 0 {
		vid := videos[0]
		if vid.Size.Width > 0 && vid.Size.Height > 0 {
			return ImageNode{
				Node: Node{
					Name: vid.Name,
					Path: vid.Path,
				},
				Size: vid.Size,
			}
		}
	}
	return EmptyNode
}

// summarize aggregates subtree counts and cover bottom-up in a single pass.
// Each node snapshots its slices/children via the locked accessors and merges
// outside the lock (ADR-0009), avoiding per-item re-traversal.
// When albums is non-nil, every descendant that directly holds media is
// appended with its already-computed cover and counts.
func (dn *TraverseNode) summarize(albums *[]DirNode) nodeSummary {
	images := dn.imageSlice()
	videos := dn.videoSlice()
	subs := dn.subdirs()

	counts := Counts{
		Images: len(images),
		Videos: len(videos),
	}
	cover := dn.localCover(images, videos)

	for _, sub := range subs {
		subSummary := sub.summarize(albums)
		counts.Images += subSummary.counts.Images
		counts.Videos += subSummary.counts.Videos
		counts.Albums += subSummary.counts.Albums
		if subSummary.hasOwn {
			counts.Albums++
			if albums != nil {
				c := subSummary.counts
				*albums = append(*albums, DirNode{
					Node: Node{
						Name: sub.Name,
						Path: sub.Path,
					},
					Cover:  subSummary.cover,
					Counts: &c,
				})
			}
		}
		if cover.IsEmpty() && !subSummary.cover.IsEmpty() {
			cover = subSummary.cover
		}
	}

	return nodeSummary{
		counts: counts,
		cover:  cover,
		hasOwn: len(images) > 0 || len(videos) > 0,
	}
}

// Counts returns media and album totals for this directory's subtree.
func (dn *TraverseNode) Counts() Counts {
	return dn.summarize(nil).counts
}

// Folders returns this directory's own counts and its immediate subdirectories
// whose subtrees contain media, sorted by name.
func (dn *TraverseNode) Folders() FoldersResponse {
	images := dn.imageSlice()
	videos := dn.videoSlice()
	subs := dn.subdirs()

	ownCounts := Counts{
		Images: len(images),
		Videos: len(videos),
	}
	folders := make([]DirNode, 0, len(subs))

	for _, sub := range subs {
		subSummary := sub.summarize(nil)
		ownCounts.Images += subSummary.counts.Images
		ownCounts.Videos += subSummary.counts.Videos
		ownCounts.Albums += subSummary.counts.Albums
		if subSummary.hasOwn {
			ownCounts.Albums++
		}
		if subSummary.counts.Images+subSummary.counts.Videos > 0 {
			c := subSummary.counts
			folders = append(folders, DirNode{
				Node: Node{
					Name: sub.Name,
					Path: sub.Path,
				},
				Cover:  subSummary.cover,
				Counts: &c,
			})
		}
	}

	sort.Slice(folders, func(i, j int) bool {
		return folders[i].Name < folders[j].Name
	})

	return FoldersResponse{
		Counts:  ownCounts,
		Folders: folders,
	}
}

// Album returns all album directories recursively, each with its subtree counts.
func (dn *TraverseNode) Album() []DirNode {
	var albums = make([]DirNode, 0, 16)
	dn.ScanAlbum(&albums)
	return albums
}

// ScanAlbum collects all album directories recursively in a single bottom-up pass.
func (dn *TraverseNode) ScanAlbum(result *[]DirNode) {
	dn.summarize(result)
}

// HasMedia reports whether this subtree holds any image or video at all.
//
// Deliberately not expressed as "Cover() is non-empty". Cover falls back to a
// video only when that video has a probed size, so a directory full of clips
// whose ffprobe failed reports no cover while being full of media. Using cover
// as the media test made those directories vanish from the tree entirely.
func (dn *TraverseNode) HasMedia() bool {
	if dn.HasImages() || dn.HasVideos() {
		return true
	}
	for _, sub := range dn.subdirs() {
		if sub.HasMedia() {
			return true
		}
	}
	return false
}

// ToTree returns a tree representation for API
//
// A directory is in the tree exactly when its subtree holds media. That makes
// the tree and Album agree: a node has children here if and only if Album would
// list something under it — which is what the native client's view switcher
// uses to decide whether to offer the recursive views at all. See
// docs/adr/0007.
func (dn *TraverseNode) ToTree() map[string]interface{} {
	m := make(map[string]interface{})
	for _, node := range dn.subdirs() {
		if node.HasMedia() {
			m[node.Name] = node.ToTree()
		}
	}
	return m
}

// Random draws one media item of the requested kind from the tree.
//
// The probability is split evenly across this level's candidates, where a whole
// subdirectory counts as a single candidate no matter how much it holds. That
// makes the distribution uneven — a directory holding one image next to a
// 5000-item subtree gives that one image half the probability — and that is
// deliberate: see docs/adr/0008-random-is-an-unbounded-sample-stream.md. Do not
// "fix" it into a uniform draw.
func (dn *TraverseNode) Random(flatten bool, kind MediaKind) (NodeWithParent, error) {
	images, videos := dn.sampleCandidates(kind)
	localChoice := len(images) + len(videos)
	if !flatten {
		if localChoice == 0 {
			return NodeWithParent{}, errors.New("cannot find media")
		}
		return dn.sampleAt(images, videos, rand.Intn(localChoice)), nil
	}

	subs := dn.subdirs()
	totalChoice := localChoice + len(subs)
	if totalChoice == 0 {
		return NodeWithParent{}, errors.New("cannot find media")
	}
	index := rand.Intn(totalChoice)
	if index < localChoice {
		return dn.sampleAt(images, videos, index), nil
	}

	restIndex := index - localChoice
	nextDn := dn
	// subdirs() builds its slice by ranging the map, and Go randomizes map
	// iteration order, so the same restIndex reaches a different subdirectory on
	// every call. The sampler relies on that for its randomness at this level.
	// The snapshot is taken once above and used for both the count and the walk:
	// two snapshots could disagree if the scanner inserted between them.
	//
	// The break is load-bearing: without it, every directory after restIndex
	// hits zero would overwrite nextDn again, and the descent would always end
	// up in whichever subdirectory the map happened to yield last.
	for _, node := range subs {
		if restIndex != 0 {
			restIndex--
		} else {
			nextDn = node
			break
		}
	}
	if nextDn == dn {
		return NodeWithParent{}, errors.New("cannot find media")
	}
	return nextDn.Random(flatten, kind)
}

// sampleCandidates narrows this level's media down to what the requested kind
// allows.
func (dn *TraverseNode) sampleCandidates(kind MediaKind) ([]ImageNode, []VideoNode) {
	switch kind {
	case MediaKindVideo:
		return nil, dn.videoSlice()
	case MediaKindAll:
		return dn.imageSlice(), dn.videoSlice()
	default:
		return dn.imageSlice(), nil
	}
}

// sampleAt resolves an index over the concatenated images+videos candidates
// into the response node, tagging which of the two it came from.
func (dn *TraverseNode) sampleAt(images []ImageNode, videos []VideoNode, index int) NodeWithParent {
	if index < len(images) {
		return NodeWithParent{
			ImageNode: images[index],
			Parent:    dn.Path,
			Type:      "image",
		}
	}
	video := videos[index-len(images)]
	return NodeWithParent{
		ImageNode: ImageNode{
			Node:    video.Node,
			Size:    video.Size,
			Tags:    video.Tags,
			Caption: video.Caption,
		},
		Parent:      dn.Path,
		Type:        "video",
		DurationSec: video.DurationSec,
	}
}

// Cover returns the cover image for this directory
func (dn *TraverseNode) Cover() ImageNode {
	// One snapshot, then index into it. Re-reading the field between the length
	// check and the subscript is what turns a concurrent republish into an
	// out-of-range panic.
	if images := dn.imageSlice(); len(images) > 0 {
		index := dn.coverIndex()
		if index < 0 || index >= len(images) {
			index = 0
		}
		return images[index]
	}
	if videos := dn.videoSlice(); len(videos) > 0 {
		vid := videos[0]
		if vid.Size.Width > 0 && vid.Size.Height > 0 {
			return ImageNode{
				Node: Node{
					Name: vid.Name,
					Path: vid.Path,
				},
				Size: vid.Size,
			}
		}
	}
	for _, sub := range dn.subdirs() {
		if subCover := sub.Cover(); !subCover.IsEmpty() {
			return subCover
		}
	}
	return EmptyNode
}

// HasImages checks if directory has images
func (dn *TraverseNode) HasImages() bool {
	return len(dn.imageSlice()) > 0
}

// HasVideos checks if directory has videos
func (dn *TraverseNode) HasVideos() bool {
	return len(dn.videoSlice()) > 0
}
