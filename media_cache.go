package gallery

import (
	"container/list"
	"sync"
)

const (
	defaultMediaCacheMaxEntries = 64
	defaultMediaCacheMaxItems   = 500_000
)

type mediaCacheKey struct {
	path       string
	flat       bool
	generation uint64
}

type mediaCacheEntry struct {
	key   mediaCacheKey
	items []MediaItem
}

type mediaCacheStats struct {
	hits       uint64
	misses     uint64
	entries    int
	totalItems int
}

// mediaCache is a bounded, thread-safe LRU cache of path-sorted MediaItem
// slices keyed by directory path, flat mode, and tree generation.
// Cached slices are treated as immutable once stored.
type mediaCache struct {
	mu         sync.Mutex
	maxEntries int
	maxItems   int
	generation uint64
	totalItems int
	entries    map[mediaCacheKey]*list.Element
	lru        *list.List
	hits       uint64
	misses     uint64
}

func newMediaCache(maxEntries, maxItems int) *mediaCache {
	return &mediaCache{
		maxEntries: maxEntries,
		maxItems:   maxItems,
		entries:    make(map[mediaCacheKey]*list.Element),
		lru:        list.New(),
	}
}

func (c *mediaCache) get(key mediaCacheKey) ([]MediaItem, bool) {
	if c == nil || c.maxEntries <= 0 || c.maxItems <= 0 {
		return nil, false
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if key.generation < c.generation {
		c.misses++
		return nil, false
	}
	if key.generation > c.generation {
		c.clearLocked()
		c.generation = key.generation
		c.misses++
		return nil, false
	}

	if elem, ok := c.entries[key]; ok {
		c.lru.MoveToFront(elem)
		c.hits++
		return elem.Value.(*mediaCacheEntry).items, true
	}

	c.misses++
	return nil, false
}

func (c *mediaCache) put(key mediaCacheKey, items []MediaItem) {
	if c == nil || c.maxEntries <= 0 || c.maxItems <= 0 {
		return
	}
	if len(items) > c.maxItems {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if key.generation < c.generation {
		return
	}
	if key.generation > c.generation {
		c.clearLocked()
		c.generation = key.generation
	}

	if elem, ok := c.entries[key]; ok {
		entry := elem.Value.(*mediaCacheEntry)
		c.totalItems += len(items) - len(entry.items)
		entry.items = items
		c.lru.MoveToFront(elem)
	} else {
		entry := &mediaCacheEntry{key: key, items: items}
		elem := c.lru.PushFront(entry)
		c.entries[key] = elem
		c.totalItems += len(items)
	}

	for (len(c.entries) > c.maxEntries || c.totalItems > c.maxItems) && c.lru.Len() > 0 {
		oldest := c.lru.Back()
		c.lru.Remove(oldest)
		evicted := oldest.Value.(*mediaCacheEntry)
		delete(c.entries, evicted.key)
		c.totalItems -= len(evicted.items)
	}
}

func (c *mediaCache) clearLocked() {
	clear(c.entries)
	c.lru.Init()
	c.totalItems = 0
}

func (c *mediaCache) stats() mediaCacheStats {
	if c == nil {
		return mediaCacheStats{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return mediaCacheStats{
		hits:       c.hits,
		misses:     c.misses,
		entries:    len(c.entries),
		totalItems: c.totalItems,
	}
}
