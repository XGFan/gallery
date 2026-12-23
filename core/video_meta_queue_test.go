package core

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestVideoMetaQueue_DedupWithinTTLAndAfterExpiry(t *testing.T) {
	var count int32
	prober := VideoMetaProberFunc(func(ctx context.Context, videoPath string) error {
		atomic.AddInt32(&count, 1)
		return nil
	})

	q := NewVideoMetaQueue(prober, VideoMetaQueueOptions{
		Concurrency:   2,
		DedupTTL:      150 * time.Millisecond,
		QueueCapacity: 4,
		ProbeTimeout:  time.Second,
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	q.Run(ctx)

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			q.Enqueue("clips/dup.mp4")
		}()
	}
	wg.Wait()

	waitForAtomicInt32(t, &count, 1, time.Second)
	time.Sleep(60 * time.Millisecond)
	if got := atomic.LoadInt32(&count); got != 1 {
		t.Fatalf("expected 1 probe within dedup TTL, got %d", got)
	}

	// After TTL expires, the same path can be probed again.
	time.Sleep(150 * time.Millisecond)
	q.Enqueue("clips/dup.mp4")
	waitForAtomicInt32(t, &count, 2, time.Second)
}

func TestVideoMetaQueue_BoundedConcurrency(t *testing.T) {
	var inFlight int32
	var maxInFlight int32
	var completed int32

	prober := VideoMetaProberFunc(func(ctx context.Context, videoPath string) error {
		cur := atomic.AddInt32(&inFlight, 1)
		for {
			prev := atomic.LoadInt32(&maxInFlight)
			if cur <= prev || atomic.CompareAndSwapInt32(&maxInFlight, prev, cur) {
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
		atomic.AddInt32(&inFlight, -1)
		atomic.AddInt32(&completed, 1)
		return nil
	})

	q := NewVideoMetaQueue(prober, VideoMetaQueueOptions{
		Concurrency:   2,
		DedupTTL:      time.Second,
		QueueCapacity: 8,
		ProbeTimeout:  time.Second,
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	q.Run(ctx)

	for i := 0; i < 8; i++ {
		q.Enqueue(fmt.Sprintf("clips/v%02d.mp4", i))
	}

	waitForAtomicInt32(t, &completed, 8, 3*time.Second)
	if got := atomic.LoadInt32(&maxInFlight); got > 2 {
		t.Fatalf("max concurrent probes = %d, want <= 2", got)
	}
}

func TestVideoMetaQueue_TimeoutCancelsStalledTaskAndContinues(t *testing.T) {
	var stalledErr atomic.Value
	var secondDone int32

	prober := VideoMetaProberFunc(func(ctx context.Context, videoPath string) error {
		if videoPath == "clips/stalled.mp4" {
			<-ctx.Done()
			stalledErr.Store(ctx.Err())
			return ctx.Err()
		}
		atomic.AddInt32(&secondDone, 1)
		return nil
	})

	q := NewVideoMetaQueue(prober, VideoMetaQueueOptions{
		Concurrency:   1,
		DedupTTL:      time.Second,
		QueueCapacity: 4,
		ProbeTimeout:  60 * time.Millisecond,
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	q.Run(ctx)

	q.Enqueue("clips/stalled.mp4")
	q.Enqueue("clips/next.mp4")

	waitForAtomicInt32(t, &secondDone, 1, 2*time.Second)
	gotErr, _ := stalledErr.Load().(error)
	if !errors.Is(gotErr, context.DeadlineExceeded) {
		t.Fatalf("stalled task error = %v, want context.DeadlineExceeded", gotErr)
	}
}

func TestTraverseNode_UpdateVideoMeta_RaceSafe(t *testing.T) {
	root := &TraverseNode{Directories: make(map[string]*TraverseNode)}
	clips := root.Locate("clips")
	for i := 0; i < 20; i++ {
		p := fmt.Sprintf("clips/v%02d.mp4", i)
		clips.Videos = append(clips.Videos, VideoNode{
			Node: Node{Name: fmt.Sprintf("v%02d.mp4", i), Path: p},
		})
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var readers sync.WaitGroup
	for r := 0; r < 4; r++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for {
				select {
				case <-ctx.Done():
					return
				default:
					for _, v := range root.Video() {
						_ = v.Width + v.Height + int(v.DurationSec)
					}
					for _, v := range clips.DirectVideos() {
						_ = v.Width + v.Height + int(v.DurationSec)
					}
					_ = root.Folders()
				}
			}
		}()
	}

	var writers sync.WaitGroup
	for i := 0; i < 20; i++ {
		i := i
		writers.Add(1)
		go func() {
			defer writers.Done()
			p := fmt.Sprintf("clips/v%02d.mp4", i)
			ok := root.UpdateVideoMeta(p, VideoMeta{
				Path:        p,
				Width:       1920,
				Height:      1080,
				DurationSec: float64(i + 1),
			})
			if !ok {
				t.Errorf("UpdateVideoMeta(%q) returned false", p)
			}
		}()
	}

	writers.Wait()
	cancel()
	readers.Wait()

	for i, v := range clips.DirectVideos() {
		if v.Width != 1920 || v.Height != 1080 || v.DurationSec != float64(i+1) {
			t.Fatalf("video %d = %+v, want 1920x1080 dur=%v", i, v, float64(i+1))
		}
	}
}

func waitForAtomicInt32(t *testing.T, v *int32, want int32, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if atomic.LoadInt32(v) >= want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for value %d, got %d", want, atomic.LoadInt32(v))
		}
		time.Sleep(5 * time.Millisecond)
	}
}
