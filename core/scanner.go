package core

import (
	"errors"
	"log"
	"path"
	"sync"
	"time"

	"github.com/XGFan/fastimage"

	"gallery/common/misc"
	"gallery/common/storage"
)

// Scanner handles filesystem scanning and pipeline
type Scanner struct {
	OriginFs       storage.Storage
	PathPolicy     *storage.PathPolicy
	Cache          *CacheManager // Dependency Injection
	VirtualPaths   map[string][]string
	PosterQueue    PosterEnqueuer
	probeVideoMeta func(absPath string) (int, int, float64, error)
}

// VideoMetaOptions controls caller-specific behavior of ResolveVideoMeta.
type VideoMetaOptions struct {
	RequireDuration bool
	EnqueuePoster   bool
}

type videoProbeError struct{ err error }

func (e videoProbeError) Error() string { return e.err.Error() }
func (e videoProbeError) Unwrap() error { return e.err }

// NewScanner creates a new Scanner
func NewScanner(originFs storage.Storage, exclude []string, cache *CacheManager, virtualPaths map[string][]string, posterQueue PosterEnqueuer) *Scanner {
	return &Scanner{
		OriginFs:     originFs,
		PathPolicy:   storage.NewPathPolicy(exclude),
		Cache:        cache,
		VirtualPaths: virtualPaths,
		PosterQueue:  posterQueue,
	}
}

// Scan orchestrates the full scanning process: FS Discovery -> Pipeline -> Virtual Paths -> Persist
func (s *Scanner) Scan(data *TraverseNode) {
	start := time.Now()
	log.Println("Scan started")

	source := s.StartDiscovery(8)
	s.RunPipeline(data, source)
	s.ApplyVirtualPaths(data)
	s.Persist(data)

	log.Printf("Scan finished: %s", time.Now().Sub(start).Truncate(time.Millisecond))
}

// Restore loads state from cache and reconstructs the tree via pipeline
// Returns number of items restored or error
func (s *Scanner) Restore(data *TraverseNode) (int, error) {
	items, err := s.Cache.LoadScanItems()
	if err != nil {
		return 0, err
	}
	if len(items) == 0 {
		return 0, nil
	}

	source := s.StartCacheStream(items)
	s.RunPipeline(data, source)
	s.ApplyVirtualPaths(data)

	return len(items), nil
}

// Persist saves the current tree state to cache
func (s *Scanner) Persist(data *TraverseNode) error {
	return s.Cache.Save(data)
}

// ApplyVirtualPaths merges virtual folders into the root
func (s *Scanner) ApplyVirtualPaths(root *TraverseNode) {
	if s.VirtualPaths == nil {
		return
	}
	for name, paths := range s.VirtualPaths {
		nodes := make([]*TraverseNode, 0, len(paths))
		for _, p := range paths {
			nodes = append(nodes, root.Locate(p))
		}
		virtualPath := s.mergeVirtualPath(name, nodes)
		// Under the root's lock: handlers walk the root while scans run, and an
		// unlocked map write beside that iteration is a fatal error (ADR-0009).
		root.mu.Lock()
		root.Directories[name] = virtualPath
		root.mu.Unlock()
	}
}

func (s *Scanner) mergeVirtualPath(name string, nodes []*TraverseNode) *TraverseNode {
	result := &TraverseNode{
		Node:        Node{Name: name, Path: name, LastScanID: 1<<63 - 1}, // MaxInt64: never cleanup
		Directories: make(map[string]*TraverseNode),
	}

	for _, node := range nodes {
		// The sources are live nodes the scanner may be writing to.
		node.mu.RLock()
		for k, v := range node.Directories {
			result.Directories[k] = v // Shallow copy
		}
		result.Images = append(result.Images, node.Images...)
		result.Others = append(result.Others, node.Others...)
		node.mu.RUnlock()
	}
	return result
}

// RunPipeline executes the full scan pipeline in a functional style
// It accepts a source channel which can come from Discovery (FS) or Cache (WarmUp)
func (s *Scanner) RunPipeline(data *TraverseNode, source <-chan ScanItem) {
	currentScanID := time.Now().UnixNano()

	// Pipeline Construction

	// 1. Source (Context-Injected)
	// source -> sizeProbe -> metaEnricher -> mutator

	// 2. Size Probe (Filter & Enrich)
	sizeOut := s.runSizeProbe(source, 4)

	// 3. Meta Enricher (Enrich)
	metaOut := s.runMetaEnricher(sizeOut, 4)

	// 4. Mutator (Sink & Cleanup)
	// Block until pipeline is completely finished
	<-s.runMutator(metaOut, 4, data, currentScanID)
}

// StartDiscovery scans the filesystem and emits initial items
func (s *Scanner) StartDiscovery(workerSize int) <-chan ScanItem {
	out := make(chan ScanItem, 2000)

	task := misc.NewUnboundedChan[Node](1)
	task.In <- Node{} // Start from root

	wg := &sync.WaitGroup{}
	wg.Add(1)

	// Monitor to close channels
	go func() {
		wg.Wait()
		close(task.In)
		close(out)
	}()

	// Discovery workers
	for i := 0; i < workerSize; i++ {
		go func() {
			for node := range task.Out {
				s.scanDir(node, out, wg, task)
			}
		}()
	}
	return out
}

// StartCacheStream emits items from a cached list
func (s *Scanner) StartCacheStream(items []ScanItem) <-chan ScanItem {
	out := make(chan ScanItem, 2000)
	go func() {
		for _, item := range items {
			out <- item
		}
		close(out)
	}()
	return out
}

func (s *Scanner) scanDir(node Node, out chan<- ScanItem, wg *sync.WaitGroup, task misc.UnboundedChan[Node]) {
	defer wg.Done()

	readDir, _ := s.OriginFs.ReadDir(node.Path)

	// Emit Dir Item
	out <- ScanItem{Type: ItemDir, Path: node.Path, Name: node.Name}

	for _, info := range readDir {
		targetPath := s.OriginFs.Join(node.Path, info.Name())
		if !storage.IsNormalFile(info.Name()) || s.isExcluded(targetPath) {
			continue
		}

		target := Node{Name: info.Name(), Path: targetPath}

		if info.IsDir() {
			wg.Add(1)
			task.In <- target
		} else {
			if storage.IsValidPic(info.Name()) {
				out <- ScanItem{Type: ItemImage, Path: targetPath, Name: info.Name()}
			} else if storage.IsValidVideo(info.Name()) {
				out <- ScanItem{Type: ItemVideo, Path: targetPath, Name: info.Name()}
			} else {
				out <- ScanItem{Type: ItemFile, Path: targetPath, Name: info.Name()}
			}
		}
	}
}

// runSizeProbe: Pass-through non-images, Validate/Size images.
func (s *Scanner) runSizeProbe(in <-chan ScanItem, workerSize int) (out chan ScanItem) {
	out = make(chan ScanItem, 100)
	var wg sync.WaitGroup

	for i := 0; i < workerSize; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for item := range in {
				if item.Type == ItemImage {
					if item.Width > 0 && item.Height > 0 {
						out <- item
						continue
					}

					// Process Image
					width, height := 0, 0
					if size, ok := s.Cache.GetSize(item.Path); ok {
						width, height = size.Width, size.Height
					} else {
						if f, err := s.OriginFs.Open(item.Path); err == nil {
							w, h := fastimage.GetInfoReader(f).DisplaySize()
							width, height = int(w), int(h)
							f.Close()
						}
					}

					// Filter
					if width > 0 && height > 0 {
						item.Width = width
						item.Height = height
						out <- item
					}
					// Else: Drop
					continue
				}

				if item.Type != ItemVideo {
					out <- item
					continue
				}

				meta, err := s.ResolveVideoMeta(item.Path, VideoMetaOptions{EnqueuePoster: true})
				if err != nil {
					var probeErr videoProbeError
					if errors.As(err, &probeErr) {
						log.Printf("ffprobe failed for %s: %s", item.Path, err.Error())
					}
					continue
				}

				item.Width = meta.Width
				item.Height = meta.Height
				item.DurationSec = meta.DurationSec
				out <- item
			}
		}()
	}

	go func() {
		wg.Wait()
		close(out)
	}()

	return out
}

// ResolveVideoMeta loads cached video metadata or probes and caches fresh metadata.
func (s *Scanner) ResolveVideoMeta(videoPath string, opts VideoMetaOptions) (VideoMeta, error) {
	f, err := s.OriginFs.Open(videoPath)
	if err != nil {
		return VideoMeta{}, err
	}
	info, err := f.Stat()
	f.Close()
	if err != nil {
		return VideoMeta{}, err
	}

	needsRefresh := s.Cache.NeedsVideoMetaRefresh(videoPath, info.ModTime(), info.Size())
	if opts.EnqueuePoster {
		s.enqueuePosterIfNeeded(videoPath, needsRefresh)
	}

	meta, ok := s.Cache.GetVideoMeta(videoPath)
	if ok && !needsRefresh && meta.Width > 0 && meta.Height > 0 && (!opts.RequireDuration || meta.DurationSec > 0) {
		return meta, nil
	}

	probe := s.probeVideoMeta
	if probe == nil {
		probe = ProbeVideoMeta
	}
	absPath := s.OriginFs.Join(s.OriginFs.GetPath(), videoPath)
	width, height, durationSec, err := probe(absPath)
	if err != nil {
		return VideoMeta{}, videoProbeError{err: err}
	}

	meta = VideoMeta{
		Path:            videoPath,
		DurationSec:     durationSec,
		Width:           width,
		Height:          height,
		SizeBytes:       info.Size(),
		ModTimeUnixNano: info.ModTime().UnixNano(),
	}
	s.Cache.UpsertVideoMeta(videoPath, meta)
	return meta, nil
}

// runMetaEnricher: Enrich images with tags/captions. Pass-through others.
func (s *Scanner) runMetaEnricher(in <-chan ScanItem, workerSize int) (out chan ScanItem) {
	out = make(chan ScanItem, 100)
	var wg sync.WaitGroup

	for i := 0; i < workerSize; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for item := range in {
				if item.Type == ItemImage {
					if len(item.Tags) == 0 {
						item.Tags = s.Cache.GetTags(item.Path)
					}
					if item.Caption == "" {
						item.Caption = s.Cache.GetCaption(item.Path)
					}
				}
				out <- item
			}
		}()
	}

	go func() {
		wg.Wait()
		close(out)
	}()

	return out
}

// runMutator: Sink. Apply changes to Root and perform cleanup.
func (s *Scanner) runMutator(in <-chan ScanItem, workerSize int, data *TraverseNode, currentScanID int64) <-chan struct{} {
	done := make(chan struct{})
	var wg sync.WaitGroup

	for i := 0; i < workerSize; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for item := range in {
				switch item.Type {
				case ItemDir:
					if item.Path == "." {
						item.Path = ""
					}
					node := data.Locate(item.Path)
					node.mu.Lock()
					if node.LastScanID < currentScanID {
						node.Others = make([]Node, 0)
						node.Images = make([]ImageNode, 0)
						node.Videos = make([]VideoNode, 0)
					}
					node.LastScanID = currentScanID
					node.mu.Unlock()

				case ItemFile:
					dirPath := path.Dir(item.Path)
					if dirPath == "." {
						dirPath = ""
					}
					node := data.Locate(dirPath)
					node.mu.Lock()
					if node.LastScanID < currentScanID {
						node.LastScanID = currentScanID
						node.Others = make([]Node, 0)
						node.Images = make([]ImageNode, 0)
						node.Videos = make([]VideoNode, 0)
					}
					node.Others = append(node.Others, Node{Name: item.Name, Path: item.Path})
					node.mu.Unlock()

				case ItemImage:
					dirPath := path.Dir(item.Path)
					if dirPath == "." {
						dirPath = ""
					}
					node := data.Locate(dirPath)

					imgNode := ImageNode{
						Node:    Node{Name: item.Name, Path: item.Path, LastScanID: currentScanID},
						Size:    Size{Width: item.Width, Height: item.Height},
						Tags:    item.Tags,
						Caption: item.Caption,
					}

					node.mu.Lock()
					if node.LastScanID < currentScanID {
						node.LastScanID = currentScanID
						node.Images = make([]ImageNode, 0)
						node.Videos = make([]VideoNode, 0)
						node.Others = make([]Node, 0)
					}

					node.Images = append(node.Images, imgNode)
					node.mu.Unlock()

				case ItemVideo:
					dirPath := path.Dir(item.Path)
					if dirPath == "." {
						dirPath = ""
					}
					node := data.Locate(dirPath)

					vidNode := VideoNode{
						Node:        Node{Name: item.Name, Path: item.Path, LastScanID: currentScanID},
						Size:        Size{Width: item.Width, Height: item.Height},
						DurationSec: item.DurationSec,
						Tags:        item.Tags,
						Caption:     item.Caption,
					}

					node.mu.Lock()
					if node.LastScanID < currentScanID {
						node.LastScanID = currentScanID
						node.Images = make([]ImageNode, 0)
						node.Videos = make([]VideoNode, 0)
						node.Others = make([]Node, 0)
					}

					node.Videos = append(node.Videos, vidNode)
					node.mu.Unlock()
				}
			}
		}()
	}

	go func() {
		wg.Wait()
		// Perform Cleanup after all mutations are done
		s.cleanupDeletedFiles(data, currentScanID)
		close(done)
	}()

	return done
}

func (s *Scanner) cleanupDeletedFiles(data *TraverseNode, currentScanID int64) {
	if data == nil {
		return
	}
	deletedCount := data.CleanupRecursively(currentScanID)
	if deletedCount > 0 {
		log.Printf("Cleaned up %d deleted files/images", deletedCount)
	}
}
