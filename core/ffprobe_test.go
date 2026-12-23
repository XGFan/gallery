package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeFakeFFProbeScript(t *testing.T, body string) string {
	t.Helper()
	scriptPath := filepath.Join(t.TempDir(), "fake-ffprobe.sh")
	if err := os.WriteFile(scriptPath, []byte(body), 0o755); err != nil {
		t.Fatalf("write fake ffprobe script: %v", err)
	}
	return scriptPath
}

func TestProbeVideoMetaContext_TimeoutCancelsStalledProcess(t *testing.T) {
	orig := ffprobeBinary
	ffprobeBinary = writeFakeFFProbeScript(t, "#!/bin/sh\nexec sleep 5\n")
	t.Cleanup(func() { ffprobeBinary = orig })

	start := time.Now()
	_, _, _, err := ProbeVideoMetaContext(context.Background(), "/tmp/stalled.mp4", 80*time.Millisecond)
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("expected timeout error from stalled ffprobe process, got nil")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("stalled ffprobe took too long to cancel: %v", elapsed)
	}
}

func TestProbeVideoMetaContext_ParsesOutput(t *testing.T) {
	orig := ffprobeBinary
	ffprobeBinary = writeFakeFFProbeScript(
		t,
		"#!/bin/sh\necho '{\"streams\":[{\"width\":1920,\"height\":1080,\"duration\":\"12.5\"}],\"format\":{\"duration\":\"12.5\"}}'\n",
	)
	t.Cleanup(func() { ffprobeBinary = orig })

	w, h, dur, err := ProbeVideoMetaContext(context.Background(), "/tmp/ok.mp4", time.Second)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if w != 1920 || h != 1080 || dur != 12.5 {
		t.Fatalf("got (%d, %d, %v), want (1920, 1080, 12.5)", w, h, dur)
	}
}
