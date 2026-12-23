package core

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// DefaultFFProbeTimeout caps how long a single ffprobe subprocess may run
// before being canceled.
const DefaultFFProbeTimeout = 10 * time.Second

// ffprobeBinary is overridden in tests to exercise real subprocess timeout
// cancellation without requiring a hung ffprobe binary.
var ffprobeBinary = "ffprobe"

type ffprobeOutput struct {
	Streams []struct {
		Width    int    `json:"width"`
		Height   int    `json:"height"`
		Duration string `json:"duration"`
	} `json:"streams"`
	Format struct {
		Duration string `json:"duration"`
	} `json:"format"`
}

// ProbeVideoMeta runs ffprobe and extracts width/height/duration using the
// default timeout.
func ProbeVideoMeta(absPath string) (int, int, float64, error) {
	return ProbeVideoMetaContext(context.Background(), absPath, DefaultFFProbeTimeout)
}

// ProbeVideoMetaContext runs ffprobe with context cancellation and a per-probe
// timeout, extracting width, height, and duration in seconds.
func ProbeVideoMetaContext(ctx context.Context, absPath string, timeout time.Duration) (int, int, float64, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		if timeout <= 0 {
			timeout = DefaultFFProbeTimeout
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	} else if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	cmd := exec.CommandContext(
		ctx,
		ffprobeBinary,
		"-v",
		"error",
		"-select_streams",
		"v:0",
		"-show_entries",
		"stream=width,height,duration",
		"-show_entries",
		"format=duration,format_name",
		"-of",
		"json",
		absPath,
	)
	output, err := cmd.CombinedOutput()
	trimmedOutput := strings.TrimSpace(string(output))
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return 0, 0, 0, fmt.Errorf("ffprobe canceled for %s: %w", absPath, ctxErr)
		}
		if trimmedOutput == "" {
			return 0, 0, 0, err
		}
		return 0, 0, 0, fmt.Errorf("%s", trimmedOutput)
	}

	var probe ffprobeOutput
	if err := json.Unmarshal(output, &probe); err != nil {
		if trimmedOutput == "" {
			return 0, 0, 0, err
		}
		return 0, 0, 0, fmt.Errorf("%s", trimmedOutput)
	}

	if len(probe.Streams) == 0 {
		return 0, 0, 0, fmt.Errorf("%s", trimmedOutput)
	}

	width := probe.Streams[0].Width
	height := probe.Streams[0].Height
	if width <= 0 || height <= 0 {
		return 0, 0, 0, fmt.Errorf("%s", trimmedOutput)
	}

	durationText := strings.TrimSpace(probe.Format.Duration)
	if durationText == "" || durationText == "N/A" {
		durationText = strings.TrimSpace(probe.Streams[0].Duration)
	}
	if durationText == "" || durationText == "N/A" {
		return 0, 0, 0, fmt.Errorf("%s", trimmedOutput)
	}

	durationSec, err := strconv.ParseFloat(durationText, 64)
	if err != nil {
		if trimmedOutput == "" {
			return 0, 0, 0, err
		}
		return 0, 0, 0, fmt.Errorf("%s", trimmedOutput)
	}

	return width, height, durationSec, nil
}
