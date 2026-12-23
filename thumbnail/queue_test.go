package thumbnail

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gallery/common/storage"
)

type workerFunc func(src string)

func (fn workerFunc) Thumbnail(src string) {
	fn(src)
}

func TestThumbnailQueueNonBlockingAndOverflowDrop(t *testing.T) {
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	var processed sync.Map
	var processedCount int32

	worker := workerFunc(func(src string) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-release
		processed.Store(src, true)
		atomic.AddInt32(&processedCount, 1)
	})

	queue := NewThumbnailQueue(worker, ThumbnailQueueOptions{
		Concurrency:   2,
		DedupTTL:      time.Second,
		QueueCapacity: 4,
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer func() {
		cancel()
		queue.Wait()
	}()
	queue.Run(ctx)

	// Fill both workers so they are stalled.
	if !queue.Enqueue("album/stall-1.jpg") || !queue.Enqueue("album/stall-2.jpg") {
		t.Fatal("expected initial tasks to enqueue")
	}
	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for workers to start")
		}
	}

	// Enqueue 150 distinct images while workers are stalled; must never block.
	done := make(chan struct{})
	var accepted, dropped int32
	go func() {
		for i := 0; i < 150; i++ {
			if queue.Enqueue(fmt.Sprintf("album/img-%03d.jpg", i)) {
				atomic.AddInt32(&accepted, 1)
			} else {
				atomic.AddInt32(&dropped, 1)
			}
		}
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("enqueue blocked when queue was full and workers were stalled")
	}

	if got := atomic.LoadInt32(&accepted); got != 4 {
		t.Fatalf("expected exactly queue capacity (4) accepted while workers stalled, got %d", got)
	}
	if got := atomic.LoadInt32(&dropped); got != 146 {
		t.Fatalf("expected 146 overflow tasks dropped, got %d", got)
	}

	close(release)
	waitForInt32(t, &processedCount, 6, 2*time.Second)

	// A previously dropped item must be re-enqueueable immediately (not poisoned by dedup).
	if !queue.Enqueue("album/img-149.jpg") {
		t.Fatal("expected previously dropped task to enqueue once queue drained")
	}
	waitForInt32(t, &processedCount, 7, 2*time.Second)
	if _, ok := processed.Load("album/img-149.jpg"); !ok {
		t.Fatal("expected re-enqueued task album/img-149.jpg to be processed")
	}
}

func TestThumbnailQueueDedupInFlightAndTTL(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var calls int32

	worker := workerFunc(func(src string) {
		atomic.AddInt32(&calls, 1)
		select {
		case started <- struct{}{}:
		default:
		}
		<-release
	})

	ttl := 120 * time.Millisecond
	queue := NewThumbnailQueue(worker, ThumbnailQueueOptions{
		Concurrency:   2,
		DedupTTL:      ttl,
		QueueCapacity: 16,
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer func() {
		cancel()
		queue.Wait()
	}()
	queue.Run(ctx)

	if !queue.Enqueue("album/dup.jpg") {
		t.Fatal("expected first enqueue to succeed")
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for worker to start")
	}

	// Sleep longer than TTL while task is still in flight; duplicates must still be deduplicated.
	time.Sleep(ttl + 30*time.Millisecond)
	for i := 0; i < 10; i++ {
		if queue.Enqueue("album/dup.jpg") {
			t.Fatalf("expected duplicate enqueue %d while in flight to be rejected", i)
		}
	}

	// Complete the in-flight task.
	close(release)
	waitForCondition(t, time.Second, func() bool {
		queue.mu.Lock()
		defer queue.mu.Unlock()
		_, active := queue.inFlight["album/dup.jpg"]
		return !active
	})

	// Immediately after completion (within TTL), duplicates must still be rejected.
	for i := 0; i < 5; i++ {
		if queue.Enqueue("album/dup.jpg") {
			t.Fatalf("expected duplicate enqueue %d within TTL to be rejected", i)
		}
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("expected Worker.Thumbnail to run once, got %d", got)
	}

	// After TTL expires, the path should be accepted again.
	time.Sleep(ttl + 40*time.Millisecond)
	if !queue.Enqueue("album/dup.jpg") {
		t.Fatal("expected enqueue after TTL expiration to succeed")
	}
	waitForInt32(t, &calls, 2, time.Second)
}

func TestThumbnailQueueParallelWorkers(t *testing.T) {
	const workers = 4
	allRunning := make(chan struct{})
	var active int32
	var maxActive int32
	var doneCount int32

	worker := workerFunc(func(src string) {
		cur := atomic.AddInt32(&active, 1)
		for {
			prev := atomic.LoadInt32(&maxActive)
			if cur <= prev || atomic.CompareAndSwapInt32(&maxActive, prev, cur) {
				break
			}
		}
		if cur == workers {
			select {
			case <-allRunning:
			default:
				close(allRunning)
			}
		}
		select {
		case <-allRunning:
		case <-time.After(2 * time.Second):
		}
		atomic.AddInt32(&active, -1)
		atomic.AddInt32(&doneCount, 1)
	})

	queue := NewThumbnailQueue(worker, ThumbnailQueueOptions{
		Concurrency:   workers,
		DedupTTL:      time.Second,
		QueueCapacity: 16,
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer func() {
		cancel()
		queue.Wait()
	}()
	queue.Run(ctx)

	for i := 0; i < workers; i++ {
		if !queue.Enqueue(fmt.Sprintf("album/parallel-%d.jpg", i)) {
			t.Fatalf("expected task %d to enqueue", i)
		}
	}

	select {
	case <-allRunning:
	case <-time.After(2 * time.Second):
		t.Fatalf("expected %d workers to run concurrently, max observed=%d", workers, atomic.LoadInt32(&maxActive))
	}

	waitForInt32(t, &doneCount, workers, 2*time.Second)
	if got := atomic.LoadInt32(&maxActive); got < workers {
		t.Fatalf("expected max concurrency %d, got %d", workers, got)
	}
}

func TestThumbnailQueueShutdownOnContextCancel(t *testing.T) {
	queue := NewThumbnailQueue(workerFunc(func(src string) {}), ThumbnailQueueOptions{
		Concurrency:   4,
		DedupTTL:      time.Second,
		QueueCapacity: 16,
	})

	ctx, cancel := context.WithCancel(context.Background())
	queue.Run(ctx)

	cancel()
	waitDone := make(chan struct{})
	go func() {
		queue.Wait()
		close(waitDone)
	}()

	select {
	case <-waitDone:
	case <-time.After(time.Second):
		t.Fatal("workers did not shut down cleanly on context cancel")
	}
}

func TestImagingWorkerAtomicWrite(t *testing.T) {
	originDir := t.TempDir()
	cacheDir := t.TempDir()

	srcRel := "nested/album/photo.png"
	srcAbs := filepath.Join(originDir, filepath.FromSlash(srcRel))
	if err := os.MkdirAll(filepath.Dir(srcAbs), 0o755); err != nil {
		t.Fatalf("mkdir origin: %v", err)
	}
	writeTestPNG(t, srcAbs, 320, 240)

	worker := &ImagingWorker{
		OriginFs: storage.NewFs(originDir),
		ThumbFs:  storage.NewFs(cacheDir),
	}

	targetAbs := filepath.Join(cacheDir, filepath.FromSlash(srcRel))
	stopReader := make(chan struct{})
	readerErr := make(chan error, 1)
	var validReads int32

	go func() {
		for {
			select {
			case <-stopReader:
				readerErr <- nil
				return
			default:
				f, err := os.Open(targetAbs)
				if err != nil {
					if os.IsNotExist(err) {
						continue
					}
					readerErr <- fmt.Errorf("unexpected open error: %w", err)
					return
				}
				_, decErr := jpeg.Decode(f)
				_ = f.Close()
				if decErr != nil {
					readerErr <- fmt.Errorf("observed partial or corrupt JPEG during write: %w", decErr)
					return
				}
				atomic.AddInt32(&validReads, 1)
			}
		}
	}()

	// Run multiple overwrites while the reader continuously reads targetAbs.
	for i := 0; i < 5; i++ {
		worker.Thumbnail(srcRel)
	}
	close(stopReader)

	if err := <-readerErr; err != nil {
		t.Fatal(err)
	}

	// Verify final cached thumbnail is a valid JPEG.
	f, err := os.Open(targetAbs)
	if err != nil {
		t.Fatalf("open generated thumbnail: %v", err)
	}
	defer f.Close()
	if _, err := jpeg.Decode(f); err != nil {
		t.Fatalf("decode generated thumbnail: %v", err)
	}

	// Verify no temporary files were left behind.
	entries, err := os.ReadDir(filepath.Dir(targetAbs))
	if err != nil {
		t.Fatalf("read cache dir: %v", err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".thumb-") {
			t.Fatalf("stray temp file left in cache directory: %s", entry.Name())
		}
	}
}

func TestNewImageWorkerWithThumbnailQueue(t *testing.T) {
	originDir := t.TempDir()
	cacheDir := t.TempDir()
	queue := NewThumbnailQueue(NewImageWorker(storage.NewFs(originDir), storage.NewFs(cacheDir)), ThumbnailQueueOptions{})
	if queue.Concurrency() < 1 {
		t.Fatalf("expected concurrency >= 1, got %d", queue.Concurrency())
	}
	if queue.Capacity() != defaultThumbnailQueueCapacity {
		t.Fatalf("expected default capacity %d, got %d", defaultThumbnailQueueCapacity, queue.Capacity())
	}

	ctx, cancel := context.WithCancel(context.Background())
	queue.Run(ctx)
	cancel()
	queue.Wait()
}

// BenchmarkThumbnailQueueVsBaseline compares the legacy 30-slot blocking channel
// drained by 1 ComposeWorker goroutine against ThumbnailQueue with a bounded
// worker pool under 60 and 120 concurrent uncached requests.
func BenchmarkThumbnailQueueVsBaseline(b *testing.B) {
	const simulatedEncodeTime = 2 * time.Millisecond

	for _, reqCount := range []int{60, 120} {
		b.Run(fmt.Sprintf("Baseline_30slot_1worker_%dreqs", reqCount), func(b *testing.B) {
			var p95Sum time.Duration
			var warmSum time.Duration

			for i := 0; i < b.N; i++ {
				var doneCount int32
				allWarmed := make(chan struct{})
				worker := ComposeWorker{
					Worker: workerFunc(func(src string) {
						time.Sleep(simulatedEncodeTime)
						if atomic.AddInt32(&doneCount, 1) == int32(reqCount) {
							close(allWarmed)
						}
					}),
				}

				tasks := make(chan Task, 30)
				ctx, cancel := context.WithCancel(context.Background())
				go worker.Run(ctx, tasks)

				start := time.Now()
				latencies := make([]time.Duration, reqCount)
				var wg sync.WaitGroup
				wg.Add(reqCount)
				for j := 0; j < reqCount; j++ {
					idx := j
					go func() {
						defer wg.Done()
						reqStart := time.Now()
						tasks <- Task{Source: fmt.Sprintf("album/img-%d-%d.jpg", i, idx)}
						latencies[idx] = time.Since(reqStart)
					}()
				}
				wg.Wait()
				<-allWarmed
				warmSum += time.Since(start)
				p95Sum += percentile95(latencies)
				cancel()
			}

			b.ReportMetric(float64(p95Sum.Microseconds())/float64(b.N)/1000.0, "p95-fallback-ms/op")
			b.ReportMetric(float64(warmSum.Microseconds())/float64(b.N)/1000.0, "warm-ms/op")
		})

		b.Run(fmt.Sprintf("ThumbnailQueue_4workers_%dreqs", reqCount), func(b *testing.B) {
			var p95Sum time.Duration
			var warmSum time.Duration

			for i := 0; i < b.N; i++ {
				var doneCount int32
				allWarmed := make(chan struct{})
				queue := NewThumbnailQueue(workerFunc(func(src string) {
					time.Sleep(simulatedEncodeTime)
					if atomic.AddInt32(&doneCount, 1) == int32(reqCount) {
						close(allWarmed)
					}
				}), ThumbnailQueueOptions{
					Concurrency:   4,
					DedupTTL:      10 * time.Second,
					QueueCapacity: 256,
				})

				ctx, cancel := context.WithCancel(context.Background())
				queue.Run(ctx)

				start := time.Now()
				latencies := make([]time.Duration, reqCount)
				var wg sync.WaitGroup
				wg.Add(reqCount)
				for j := 0; j < reqCount; j++ {
					idx := j
					go func() {
						defer wg.Done()
						reqStart := time.Now()
						queue.Enqueue(fmt.Sprintf("album/img-%d-%d.jpg", i, idx))
						latencies[idx] = time.Since(reqStart)
					}()
				}
				wg.Wait()
				<-allWarmed
				warmSum += time.Since(start)
				p95Sum += percentile95(latencies)
				cancel()
				queue.Wait()
			}

			b.ReportMetric(float64(p95Sum.Microseconds())/float64(b.N)/1000.0, "p95-fallback-ms/op")
			b.ReportMetric(float64(warmSum.Microseconds())/float64(b.N)/1000.0, "warm-ms/op")
		})
	}
}

func percentile95(durations []time.Duration) time.Duration {
	if len(durations) == 0 {
		return 0
	}
	sorted := make([]time.Duration, len(durations))
	copy(sorted, durations)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	idx := int(float64(len(sorted)-1) * 0.95)
	return sorted[idx]
}

func writeTestPNG(t *testing.T, target string, width, height int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x * 255) / width),
				G: uint8((y * 255) / height),
				B: 128,
				A: 255,
			})
		}
	}
	f, err := os.Create(target)
	if err != nil {
		t.Fatalf("create test png: %v", err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode test png: %v", err)
	}
}

func waitForInt32(t *testing.T, count *int32, want int32, timeout time.Duration) {
	t.Helper()
	waitForCondition(t, timeout, func() bool {
		return atomic.LoadInt32(count) >= want
	})
}

func waitForCondition(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("timeout waiting for condition")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
