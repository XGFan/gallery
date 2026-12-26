package core

import (
	"fmt"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"strings"

	"gallery/common/storage"
)

// PruneMediaCache deletes thumbnails and posters whose media has left the
// library: deleted, moved, renamed, or now under an excluded directory. Both
// live in the cache directory under the media's own path (a thumbnail at the
// image path, a poster at <video path>.poster.jpg), and nothing else removes
// them. It returns how many files it deleted.
//
// root must come from a full scan, not a restore from cache. Being absent from
// root is not enough to delete: a directory whose ReadDir failed drops out of
// the tree with everything under it, so the source must also be gone from disk
// or excluded. The JSON caches and any other hidden entries are never touched.
func (s *Scanner) PruneMediaCache(root *TraverseNode) (int, error) {
	images := root.Image()
	videos := root.Video()
	if len(images)+len(videos) == 0 {
		// An empty library is far more likely an unmounted base than a real one,
		// and every source would then look deleted.
		return 0, nil
	}
	live := make(map[string]struct{}, len(images)+len(videos))
	for _, img := range images {
		live[img.Path] = struct{}{}
	}
	for _, vid := range videos {
		live[posterCachePath(vid.Path)] = struct{}{}
	}

	base, err := filepath.EvalSymlinks(s.Cache.Fs.GetPath())
	if err != nil {
		return 0, err
	}
	library, err := filepath.EvalSymlinks(s.OriginFs.GetPath())
	if err != nil {
		return 0, err
	}
	if rel, err := filepath.Rel(base, library); err != nil || !(rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
		// The walk would reach the originals themselves.
		return 0, fmt.Errorf("library %s is inside cache %s", library, base)
	}

	removed := 0
	touched := make(map[string]struct{})
	err = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == base {
				return err
			}
			return nil
		}
		if p == base {
			return nil
		}
		if !storage.IsNormalFile(d.Name()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(base, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if _, ok := live[rel]; ok {
			return nil
		}
		source, ok := mediaCacheSource(rel)
		if !ok {
			return nil
		}
		if !s.isExcluded(source) && s.OriginFs.Exist(source) {
			return nil
		}
		if err := os.Remove(p); err != nil {
			log.Printf("Prune media cache failed: %s, err: %v", rel, err)
			return nil
		}
		removed++
		touched[filepath.Dir(p)] = struct{}{}
		return nil
	})

	// Climb from each directory a deletion emptied; os.Remove refuses a
	// non-empty one, which ends the climb. A generator that made the directory
	// just before it went fails that one write and retries on the next request
	// or scan.
	for dir := range touched {
		for dir != base && os.Remove(dir) == nil {
			dir = filepath.Dir(dir)
		}
	}
	return removed, err
}

// mediaCacheSource maps a file in the cache directory to the media it was made
// from. Files that are neither a thumbnail nor a poster report false.
func mediaCacheSource(rel string) (string, bool) {
	if video := strings.TrimSuffix(rel, posterCacheSuffix); video != rel && storage.IsValidVideo(video) {
		return video, true
	}
	if storage.IsValidPic(rel) {
		return rel, true
	}
	return "", false
}

// isExcluded reports whether p or any directory above it is excluded, the same
// paths Discovery skips.
func (s *Scanner) isExcluded(p string) bool {
	if s.PathPolicy != nil {
		return s.PathPolicy.IsExcluded(p)
	}
	for ; p != "." && p != "/" && p != ""; p = path.Dir(p) {
		if s.Exclude.Contains(p) {
			return true
		}
	}
	return false
}
