package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeFfprobe puts a shell script named ffprobe first on PATH.
func fakeFfprobe(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ffprobe"), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestProbeVideoMetaIgnoresWarningsOnStderr(t *testing.T) {
	fakeFfprobe(t, `echo '[h264 @ 0x1] error while decoding MB' >&2
echo '{"streams":[{"width":1920,"height":1080}],"format":{"duration":"300.6"}}'
echo '[aac @ 0x2] Reserved bit set' >&2
`)

	width, height, duration, err := ProbeVideoMeta("a.mp4")
	if err != nil {
		t.Fatalf("ProbeVideoMeta: %v", err)
	}
	if width != 1920 || height != 1080 || duration != 300.6 {
		t.Fatalf("got %dx%d %v, want 1920x1080 300.6", width, height, duration)
	}
}

func TestProbeVideoMetaReportsStderrOnFailure(t *testing.T) {
	fakeFfprobe(t, `echo 'moov atom not found' >&2
exit 1
`)

	_, _, _, err := ProbeVideoMeta("a.mp4")
	if err == nil || !strings.Contains(err.Error(), "moov atom not found") {
		t.Fatalf("err = %v, want ffprobe's stderr", err)
	}
}
