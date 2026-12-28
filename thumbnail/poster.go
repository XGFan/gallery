package thumbnail

import (
	"context"
	"log"
	"sync"
	"time"
)

const (
	defaultPosterDedupTTL     = 10 * time.Second
	defaultPosterConcurrency  = 1
	defaultPosterQueueCapcity = 64
	maxPosterCooldownEntries  = 1024
)

type PosterGenerator interface {
	Generate(ctx context.Context, source string) error
}

type PosterTask struct {
	Source string
}

type PosterQueueOptions struct {
	Concurrency   int
	DedupTTL      time.Duration
	QueueCapacity int
}

type PosterQueue struct {
	generator   PosterGenerator
	queue       chan PosterTask
	concurrency int
	dedupTTL    time.Duration
	mu          sync.Mutex
	inFlight    map[string]struct{}
	cooldown    map[string]time.Time
}

func NewPosterQueue(generator PosterGenerator, options PosterQueueOptions) *PosterQueue {
	ttl := options.DedupTTL
	if ttl <= 0 {
		ttl = defaultPosterDedupTTL
	}

	concurrency := options.Concurrency
	if concurrency <= 0 {
		concurrency = defaultPosterConcurrency
	}

	queueCapacity := options.QueueCapacity
	if queueCapacity <= 0 {
		queueCapacity = defaultPosterQueueCapcity
	}

	return &PosterQueue{
		generator:   generator,
		queue:       make(chan PosterTask, queueCapacity),
		concurrency: concurrency,
		dedupTTL:    ttl,
		inFlight:    make(map[string]struct{}),
		cooldown:    make(map[string]time.Time),
	}
}

func (pq *PosterQueue) Enqueue(source string) {
	if source == "" {
		return
	}

	now := time.Now()
	pq.mu.Lock()
	defer pq.mu.Unlock()

	if _, exists := pq.inFlight[source]; exists {
		return
	}
	if until, ok := pq.cooldown[source]; ok {
		if now.Before(until) {
			return
		}
		delete(pq.cooldown, source)
	}

	select {
	case pq.queue <- PosterTask{Source: source}:
		pq.inFlight[source] = struct{}{}
	default:
	}
}

func (pq *PosterQueue) Run(ctx context.Context) {
	for i := 0; i < pq.concurrency; i++ {
		go pq.runWorker(ctx)
	}
}

func (pq *PosterQueue) runWorker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case task, ok := <-pq.queue:
			if !ok {
				return
			}
			pq.processTask(ctx, task)
		}
	}
}

func (pq *PosterQueue) processTask(ctx context.Context, task PosterTask) {
	defer func() {
		pq.mu.Lock()
		delete(pq.inFlight, task.Source)
		pq.recordCooldownLocked(task.Source, time.Now())
		pq.mu.Unlock()
	}()

	if pq.generator == nil {
		return
	}
	if err := pq.generator.Generate(ctx, task.Source); err != nil {
		log.Printf("poster generate failed: %s, err: %v", task.Source, err)
	}
}

func (pq *PosterQueue) recordCooldownLocked(source string, now time.Time) {
	if len(pq.cooldown) >= maxPosterCooldownEntries {
		for k, until := range pq.cooldown {
			if !now.Before(until) {
				delete(pq.cooldown, k)
			}
		}
	}
	pq.cooldown[source] = now.Add(pq.dedupTTL)
}
