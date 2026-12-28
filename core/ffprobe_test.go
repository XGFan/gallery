package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestProbeVideoMetaTimeout(t *testing.T) {
	stubDir := t.TempDir()
	stubPath := filepath.Join(stubDir, "ffprobe")
	script := "#!/bin/sh\nexec sleep 5\n"
	if err := os.WriteFile(stubPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write ffprobe stub: %v", err)
	}
	t.Setenv("PATH", stubDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	origTimeout := ffprobeTimeout
	ffprobeTimeout = 100 * time.Millisecond
	t.Cleanup(func() {
		ffprobeTimeout = origTimeout
	})

	start := time.Now()
	_, _, _, err := ProbeVideoMeta("/tmp/stalled.mp4")
	elapsed := time.Since(start)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("expected ProbeVideoMeta to time out quickly, took %v", elapsed)
	}
}
