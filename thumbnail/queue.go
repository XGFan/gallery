package thumbnail

import (
	"context"
	"sync"
	"time"
)

const (
	defaultThumbnailDedupTTL      = 10 * time.Second
	defaultThumbnailQueueCapacity = 256
)

type ThumbnailQueueOptions struct {
	Concurrency   int
	DedupTTL      time.Duration
	QueueCapacity int
}

type ThumbnailQueue struct {
	worker      Worker
	tasks       chan Task
	concurrency int
	dedupTTL    time.Duration

	mu          sync.Mutex
	inFlight    map[string]struct{}
	recent      map[string]time.Time
	nextCleanup time.Time
	now         func() time.Time

	startOnce sync.Once
	wg        sync.WaitGroup
}

func NewThumbnailQueue(worker Worker, options ThumbnailQueueOptions) *ThumbnailQueue {
	ttl := options.DedupTTL
	if ttl <= 0 {
		ttl = defaultThumbnailDedupTTL
	}

	concurrency := options.Concurrency
	if concurrency <= 0 {
		concurrency = defaultThumbnailConcurrency()
	}

	queueCapacity := options.QueueCapacity
	if queueCapacity <= 0 {
		queueCapacity = defaultThumbnailQueueCapacity
	}

	nowFn := time.Now
	return &ThumbnailQueue{
		worker:      worker,
		tasks:       make(chan Task, queueCapacity),
		concurrency: concurrency,
		dedupTTL:    ttl,
		inFlight:    make(map[string]struct{}),
		recent:      make(map[string]time.Time),
		nextCleanup: nowFn().Add(ttl),
		now:         nowFn,
	}
}

// Enqueue adds a thumbnail task without blocking. It returns true if the task
// was accepted into the queue, or false if the source is empty, already in
// flight, within the deduplication TTL, or dropped because the queue is full.
func (q *ThumbnailQueue) Enqueue(source string) bool {
	if q == nil || source == "" {
		return false
	}

	q.mu.Lock()
	if _, active := q.inFlight[source]; active {
		q.mu.Unlock()
		return false
	}

	now := q.now()
	q.pruneRecentLocked(now)
	if exp, ok := q.recent[source]; ok {
		if now.Before(exp) {
			q.mu.Unlock()
			return false
		}
		delete(q.recent, source)
	}

	select {
	case q.tasks <- Task{Source: source}:
		q.inFlight[source] = struct{}{}
		q.mu.Unlock()
		return true
	default:
		q.mu.Unlock()
		return false
	}
}

func (q *ThumbnailQueue) Run(ctx context.Context) {
	if q == nil {
		return
	}
	q.startOnce.Do(func() {
		for i := 0; i < q.concurrency; i++ {
			q.wg.Add(1)
			go func() {
				defer q.wg.Done()
				q.runWorker(ctx)
			}()
		}
	})
}

func (q *ThumbnailQueue) Wait() {
	if q == nil {
		return
	}
	q.wg.Wait()
}

func (q *ThumbnailQueue) Concurrency() int {
	if q == nil {
		return 0
	}
	return q.concurrency
}

func (q *ThumbnailQueue) Capacity() int {
	if q == nil {
		return 0
	}
	return cap(q.tasks)
}

func (q *ThumbnailQueue) runWorker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case task := <-q.tasks:
			if ctx.Err() != nil {
				q.releaseInFlight(task.Source)
				return
			}
			q.process(task)
		}
	}
}

func (q *ThumbnailQueue) process(task Task) {
	defer q.complete(task.Source)
	if q.worker == nil {
		return
	}
	q.worker.Thumbnail(task.Source)
}

func (q *ThumbnailQueue) releaseInFlight(source string) {
	q.mu.Lock()
	delete(q.inFlight, source)
	q.mu.Unlock()
}

func (q *ThumbnailQueue) complete(source string) {
	q.mu.Lock()
	delete(q.inFlight, source)
	now := q.now()
	q.pruneRecentLocked(now)
	if q.dedupTTL > 0 {
		q.recent[source] = now.Add(q.dedupTTL)
	}
	q.mu.Unlock()
}

func (q *ThumbnailQueue) pruneRecentLocked(now time.Time) {
	if len(q.recent) == 0 || now.Before(q.nextCleanup) {
		return
	}
	for k, exp := range q.recent {
		if !now.Before(exp) {
			delete(q.recent, k)
		}
	}
	q.nextCleanup = now.Add(q.dedupTTL)
}
