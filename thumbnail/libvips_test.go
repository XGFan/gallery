//go:build vips && !nothumb

package thumbnail

import (
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davidbyttow/govips/v2/vips"
)

func TestMain(m *testing.M) {
	vips.LoggingSettings(func(string, vips.LogLevel, string) {}, vips.LogLevelInfo)
	vips.Startup(&vips.Config{})
	code := m.Run()
	vips.Shutdown()
	os.Exit(code)
}

func writeTestJPEG(t *testing.T, dst string, width, height int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(dst), err)
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x * 255) / max(width, 1)),
				G: uint8((y * 255) / max(height, 1)),
				B: 128,
				A: 255,
			})
		}
	}
	f, err := os.Create(dst)
	if err != nil {
		t.Fatalf("create %s: %v", dst, err)
	}
	defer f.Close()
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode jpeg %s: %v", dst, err)
	}
}

func writeTestPNG(t *testing.T, dst string, width, height int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(dst), err)
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 40, G: 180, B: 220, A: 255})
		}
	}
	f, err := os.Create(dst)
	if err != nil {
		t.Fatalf("create %s: %v", dst, err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode png %s: %v", dst, err)
	}
}

func TestVipsWorkerThumbnailClosesImageRef(t *testing.T) {
	originDir := t.TempDir()
	thumbDir := t.TempDir()

	worker := &VipsWorker{
		OriginPrefix: originDir,
		ThumbPrefix:  thumbDir,
	}

	t.Run("valid images", func(t *testing.T) {
		jpegRel := "album/sample.jpg"
		pngRel := "album/sample.png"
		writeTestJPEG(t, filepath.Join(originDir, jpegRel), 2400, 1200)
		writeTestPNG(t, filepath.Join(originDir, pngRel), 640, 480)

		worker.Thumbnail(jpegRel)
		vips.AssertNoLeaks(t)

		worker.Thumbnail(pngRel)
		vips.AssertNoLeaks(t)

		for _, rel := range []string{jpegRel, pngRel} {
			info, err := os.Stat(filepath.Join(thumbDir, rel))
			if err != nil {
				t.Fatalf("expected thumbnail %s to exist: %v", rel, err)
			}
			if info.Size() == 0 {
				t.Fatalf("expected thumbnail %s to be non-empty", rel)
			}
		}
	})

	t.Run("write failure path", func(t *testing.T) {
		rel := "fail-write/image.jpg"
		writeTestJPEG(t, filepath.Join(originDir, rel), 800, 600)

		// Create a directory at the exact thumbnail output path so os.WriteFile fails with EISDIR.
		if err := os.MkdirAll(filepath.Join(thumbDir, rel), 0o755); err != nil {
			t.Fatalf("mkdir blocking path: %v", err)
		}

		worker.Thumbnail(rel)
		vips.AssertNoLeaks(t)

		if left, _ := filepath.Glob(filepath.Join(thumbDir, "fail-write", ".*.tmp")); len(left) > 0 {
			t.Fatalf("partial thumbnail left behind: %v", left)
		}
	})

	t.Run("name near the 255-byte limit", func(t *testing.T) {
		rel := "long/" + strings.Repeat("长", 83) + ".jpg" // 253 字节
		writeTestJPEG(t, filepath.Join(originDir, rel), 800, 600)

		worker.Thumbnail(rel)
		vips.AssertNoLeaks(t)

		if _, err := os.Stat(filepath.Join(thumbDir, rel)); err != nil {
			t.Fatalf("expected thumbnail to exist: %v", err)
		}
	})

	t.Run("missing source path", func(t *testing.T) {
		worker.Thumbnail("missing/does-not-exist.jpg")
		vips.AssertNoLeaks(t)
	})

	t.Run("batch uncached thumbnails", func(t *testing.T) {
		const batchSize = 10
		rels := make([]string, batchSize)
		for i := 0; i < batchSize; i++ {
			rels[i] = fmt.Sprintf("batch/img-%02d.jpg", i)
			writeTestJPEG(t, filepath.Join(originDir, rels[i]), 2000, 1000)
		}

		for _, rel := range rels {
			worker.Thumbnail(rel)
		}

		var stats vips.MemoryStats
		vips.ReadVipsMemStats(&stats)
		t.Logf("after %d thumbnails: openImageRefs=%d mem=%d memHigh=%d allocs=%d files=%d",
			batchSize, vips.OpenImageRefs(), stats.Mem, stats.MemHigh, stats.Allocs, stats.Files)

		vips.AssertNoLeaks(t)
	})
}
