package thumbnail

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type posterGeneratorFunc func(ctx context.Context, source string) error

func (fn posterGeneratorFunc) Generate(ctx context.Context, source string) error {
	return fn(ctx, source)
}

func TestPosterQueueDedup(t *testing.T) {
	var count int32
	generator := posterGeneratorFunc(func(ctx context.Context, source string) error {
		atomic.AddInt32(&count, 1)
		return nil
	})

	queue := NewPosterQueue(generator, PosterQueueOptions{
		Concurrency:   1,
		DedupTTL:      200 * time.Millisecond,
		QueueCapacity: 1,
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	queue.Run(ctx)

	for i := 0; i < 5; i++ {
		queue.Enqueue("videos/clip.mp4")
	}

	waitForPosterCount(t, &count, 1, time.Second)
	time.Sleep(100 * time.Millisecond)

	if got := atomic.LoadInt32(&count); got != 1 {
		t.Fatalf("expected dedup to run once, got %d", got)
	}
}

func TestPosterQueueNonBlocking(t *testing.T) {
	block := make(chan struct{})
	generator := posterGeneratorFunc(func(ctx context.Context, source string) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-block:
			return nil
		}
	})

	queue := NewPosterQueue(generator, PosterQueueOptions{
		Concurrency:   1,
		DedupTTL:      time.Second,
		QueueCapacity: 1,
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	queue.Run(ctx)

	done := make(chan struct{})
	go func() {
		for i := 0; i < 1000; i++ {
			queue.Enqueue("videos/clip.mp4")
		}
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("enqueue should be non-blocking")
	}

	close(block)
}

func TestPosterQueueDedupInFlightBeyondTTL(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var count int32

	generator := posterGeneratorFunc(func(ctx context.Context, source string) error {
		if atomic.AddInt32(&count, 1) == 1 {
			close(started)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-release:
			return nil
		}
	})

	queue := NewPosterQueue(generator, PosterQueueOptions{
		Concurrency:   1,
		DedupTTL:      30 * time.Millisecond,
		QueueCapacity: 4,
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	queue.Run(ctx)

	queue.Enqueue("videos/slow.mp4")
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for worker to start")
	}

	// Enqueue duplicates while the job is still in-flight, even past DedupTTL.
	for i := 0; i < 50; i++ {
		queue.Enqueue("videos/slow.mp4")
	}
	time.Sleep(60 * time.Millisecond)
	for i := 0; i < 50; i++ {
		queue.Enqueue("videos/slow.mp4")
	}

	close(release)
	time.Sleep(80 * time.Millisecond)

	if got := atomic.LoadInt32(&count); got != 1 {
		t.Fatalf("expected in-flight source to execute once, got %d", got)
	}
}

func TestPosterQueueOverflowDropsWithoutGoroutines(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})

	var mu sync.Mutex
	seen := make(map[string]int)
	var total int32

	generator := posterGeneratorFunc(func(ctx context.Context, source string) error {
		if source == "videos/blocker.mp4" {
			close(started)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-release:
			}
		}
		mu.Lock()
		seen[source]++
		mu.Unlock()
		atomic.AddInt32(&total, 1)
		return nil
	})

	const capacity = 4
	queue := NewPosterQueue(generator, PosterQueueOptions{
		Concurrency:   1,
		DedupTTL:      50 * time.Millisecond,
		QueueCapacity: capacity,
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	queue.Run(ctx)

	queue.Enqueue("videos/blocker.mp4")
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for blocker task")
	}

	beforeGoroutines := runtime.NumGoroutine()
	done := make(chan struct{})
	go func() {
		for i := 0; i < 200; i++ {
			queue.Enqueue(fmt.Sprintf("videos/v%03d.mp4", i))
		}
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("enqueue should drop overflow without blocking")
	}

	afterGoroutines := runtime.NumGoroutine()
	if delta := afterGoroutines - beforeGoroutines; delta > 5 {
		t.Fatalf("expected no fallback goroutines spawned on overflow, goroutine delta=%d", delta)
	}

	close(release)
	waitForPosterCount(t, &total, 1+capacity, time.Second)
	time.Sleep(50 * time.Millisecond)

	if got := atomic.LoadInt32(&total); got != 1+capacity {
		t.Fatalf("expected exactly %d tasks (1 active + %d buffered), got %d", 1+capacity, capacity, got)
	}

	// A dropped source should be accepted later once queue capacity frees up.
	queue.Enqueue("videos/v199.mp4")
	waitForPosterCount(t, &total, 2+capacity, time.Second)
}

func TestPosterQueueFailureCooldownAndPanicCleanup(t *testing.T) {
	var attempts int32
	generator := posterGeneratorFunc(func(ctx context.Context, source string) error {
		n := atomic.AddInt32(&attempts, 1)
		if source == "videos/broken.mp4" {
			return errors.New("corrupt video")
		}
		if source == "videos/panic.mp4" && n == 1 {
			panic("simulated generator panic")
		}
		return nil
	})

	queue := NewPosterQueue(generator, PosterQueueOptions{
		Concurrency:   1,
		DedupTTL:      120 * time.Millisecond,
		QueueCapacity: 4,
	})

	// Test defer cleanup on panic directly via processTask.
	queue.mu.Lock()
	queue.inFlight["videos/panic.mp4"] = struct{}{}
	queue.mu.Unlock()

	func() {
		defer func() { _ = recover() }()
		queue.processTask(context.Background(), PosterTask{Source: "videos/panic.mp4"})
	}()

	queue.mu.Lock()
	_, stillInFlight := queue.inFlight["videos/panic.mp4"]
	queue.mu.Unlock()
	if stillInFlight {
		t.Fatal("expected inFlight entry to be cleared after panic")
	}

	// Test failure cooldown prevents immediate retry loop.
	atomic.StoreInt32(&attempts, 0)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	queue.Run(ctx)

	queue.Enqueue("videos/broken.mp4")
	waitForPosterCount(t, &attempts, 1, time.Second)
	time.Sleep(20 * time.Millisecond)

	queue.Enqueue("videos/broken.mp4")
	time.Sleep(40 * time.Millisecond)
	if got := atomic.LoadInt32(&attempts); got != 1 {
		t.Fatalf("expected broken source to stay in cooldown, got %d attempts", got)
	}

	// After cooldown expires, a new attempt is allowed.
	time.Sleep(110 * time.Millisecond)
	queue.Enqueue("videos/broken.mp4")
	waitForPosterCount(t, &attempts, 2, time.Second)
}

func TestPosterQueueStalledGeneratorCancelsOnTimeout(t *testing.T) {
	started := make(chan struct{})
	canceled := make(chan error, 1)

	generator := posterGeneratorFunc(func(ctx context.Context, source string) error {
		close(started)
		<-ctx.Done()
		canceled <- ctx.Err()
		return ctx.Err()
	})

	queue := NewPosterQueue(generator, PosterQueueOptions{
		Concurrency:   1,
		DedupTTL:      time.Second,
		QueueCapacity: 2,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	queue.Run(ctx)

	queue.Enqueue("videos/stalled.mp4")
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for stalled generator to start")
	}

	select {
	case err := <-canceled:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected context.DeadlineExceeded, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for stalled generator to cancel")
	}
}

func waitForPosterCount(t *testing.T, count *int32, want int32, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if atomic.LoadInt32(count) >= want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for poster generation, want %d", want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
