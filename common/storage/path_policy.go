package storage

import (
	"path"
	"strings"
)

// NormalizeRelPath normalizes a slash-delimited relative path by cleaning
// redundant slashes, "." and ".." segments, and stripping leading slashes.
// Empty or root paths normalize to "".
func NormalizeRelPath(raw string) string {
	cleaned := path.Clean("/" + raw)
	return strings.TrimPrefix(cleaned, "/")
}

// PathPolicy enforces shared hidden-segment and directory-exclusion rules
// across indexing and static media serving.
type PathPolicy struct {
	excludes []string
}

// NewPathPolicy constructs a PathPolicy from configured relative exclude paths.
func NewPathPolicy(excludes []string) *PathPolicy {
	normalized := make([]string, 0, len(excludes))
	seen := make(map[string]struct{}, len(excludes))
	for _, entry := range excludes {
		clean := NormalizeRelPath(entry)
		if clean == "" {
			continue
		}
		if _, ok := seen[clean]; ok {
			continue
		}
		seen[clean] = struct{}{}
		normalized = append(normalized, clean)
	}
	return &PathPolicy{excludes: normalized}
}

// IsExcluded reports whether raw is equal to or nested under any configured
// exclude path, matching on full path segment boundaries.
func (p *PathPolicy) IsExcluded(raw string) bool {
	if p == nil || len(p.excludes) == 0 {
		return false
	}
	norm := NormalizeRelPath(raw)
	if norm == "" {
		return false
	}
	for _, ex := range p.excludes {
		if norm == ex || strings.HasPrefix(norm, ex+"/") {
			return true
		}
	}
	return false
}

// IsAllowed reports whether raw normalizes to a non-empty relative path whose
// segments all satisfy IsNormalFile and that is not excluded.
func (p *PathPolicy) IsAllowed(raw string) bool {
	norm := NormalizeRelPath(raw)
	if norm == "" {
		return false
	}
	for _, seg := range strings.Split(norm, "/") {
		if !IsNormalFile(seg) {
			return false
		}
	}
	return !p.IsExcluded(norm)
}
