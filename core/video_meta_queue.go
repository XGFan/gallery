package core

import (
	"context"
	"log"
	"sync"
	"time"

	utils "github.com/XGFan/go-utils"

	"gallery/common/misc"
)

const (
	defaultVideoMetaDedupTTL      = 30 * time.Second
	defaultVideoMetaConcurrency   = 2
	defaultVideoMetaQueueCapacity = 64
	defaultVideoMetaProbeTimeout  = DefaultFFProbeTimeout
)

// VideoMetaEnqueuer enqueues video paths for background metadata probing.
type VideoMetaEnqueuer interface {
	Enqueue(videoPath string)
}

// VideoMetaProber probes and persists metadata for a single video path.
type VideoMetaProber interface {
	Probe(ctx context.Context, videoPath string) error
}

// VideoMetaProberFunc adapts a function to VideoMetaProber.
type VideoMetaProberFunc func(ctx context.Context, videoPath string) error

func (fn VideoMetaProberFunc) Probe(ctx context.Context, videoPath string) error {
	return fn(ctx, videoPath)
}

// VideoMetaTask represents a queued background video metadata probe request.
type VideoMetaTask struct {
	Path string
}

// VideoMetaQueueOptions configures VideoMetaQueue worker and deduplication settings.
type VideoMetaQueueOptions struct {
	Concurrency   int
	DedupTTL      time.Duration
	QueueCapacity int
	ProbeTimeout  time.Duration
}

type videoMetaDedupCache interface {
	Filter(string) bool
}

// VideoMetaQueue runs background video metadata probes with bounded worker
// concurrency, per-probe timeouts, and TTL-based path deduplication.
type VideoMetaQueue struct {
	prober       VideoMetaProber
	queue        misc.UnboundedChan[VideoMetaTask]
	concurrency  int
	probeTimeout time.Duration
	cache        videoMetaDedupCache
	cacheMu      sync.Mutex
}

// NewVideoMetaQueue creates a VideoMetaQueue with sensible defaults for zero options.
func NewVideoMetaQueue(prober VideoMetaProber, options VideoMetaQueueOptions) *VideoMetaQueue {
	ttl := options.DedupTTL
	if ttl <= 0 {
		ttl = defaultVideoMetaDedupTTL
	}

	concurrency := options.Concurrency
	if concurrency <= 0 {
		concurrency = defaultVideoMetaConcurrency
	}

	queueCapacity := options.QueueCapacity
	if queueCapacity <= 0 {
		queueCapacity = defaultVideoMetaQueueCapacity
	}

	probeTimeout := options.ProbeTimeout
	if probeTimeout <= 0 {
		probeTimeout = defaultVideoMetaProbeTimeout
	}

	return &VideoMetaQueue{
		prober:       prober,
		queue:        misc.NewUnboundedChan[VideoMetaTask](queueCapacity),
		concurrency:  concurrency,
		probeTimeout: probeTimeout,
		cache:        utils.NewTTlCache[string, string](ttl),
	}
}

// Enqueue schedules videoPath for background metadata probing unless it was
// already enqueued within the deduplication TTL. Enqueue never blocks callers.
func (q *VideoMetaQueue) Enqueue(videoPath string) {
	if q == nil || videoPath == "" {
		return
	}
	if !q.allow(videoPath) {
		return
	}

	task := VideoMetaTask{Path: videoPath}
	select {
	case q.queue.In <- task:
	default:
		go func() {
			q.queue.In <- task
		}()
	}
}

// Run starts the bounded worker pool. Workers stop when ctx is canceled.
func (q *VideoMetaQueue) Run(ctx context.Context) {
	if q == nil {
		return
	}
	for i := 0; i < q.concurrency; i++ {
		go q.runWorker(ctx)
	}
}

func (q *VideoMetaQueue) runWorker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case task, ok := <-q.queue.Out:
			if !ok {
				return
			}
			if q.prober == nil {
				continue
			}
			probeCtx, cancel := context.WithTimeout(ctx, q.probeTimeout)
			err := q.prober.Probe(probeCtx, task.Path)
			cancel()
			if err != nil {
				log.Printf("video meta probe failed: %s, err: %v", task.Path, err)
			}
		}
	}
}

func (q *VideoMetaQueue) allow(videoPath string) bool {
	q.cacheMu.Lock()
	defer q.cacheMu.Unlock()
	return q.cache.Filter(videoPath)
}
