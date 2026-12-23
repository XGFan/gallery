//go:build vips && !nothumb

package thumbnail

import (
	"io"
	"log"
	"path"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/davidbyttow/govips/v2/vips"

	"gallery/common/storage"
)

type VipsWorker struct {
	OriginPrefix string
	ThumbPrefix  string
}

var vipsStartupOnce sync.Once

func NewImageWorker(originFs storage.Storage, thumbFs storage.Storage) Worker {
	log.Println("Using VipsWorker")
	vipsStartupOnce.Do(func() {
		vips.LoggingSettings(func(messageDomain string, messageLevel vips.LogLevel, message string) {

		}, vips.LogLevelInfo)
		vips.Startup(&vips.Config{})
	})
	//TODO vips.Shutdown()
	return &VipsWorker{OriginPrefix: originFs.GetPath(), ThumbPrefix: thumbFs.GetPath()}
}

func defaultThumbnailConcurrency() int {
	n := runtime.NumCPU() / 2
	if n < 1 {
		return 1
	}
	if n > 2 {
		return 2
	}
	return n
}

func (v *VipsWorker) Thumbnail(src string) {
	start := time.Now()
	file, err := vips.NewThumbnailWithSizeFromFile(path.Join(v.OriginPrefix, src),
		1920, 0, vips.InterestingNone, vips.SizeDown)
	if err != nil {
		log.Printf("Vips Thumbnail fail: %s, %s", path.Join(v.OriginPrefix, src), err)
		return
	}
	native, _, err := file.ExportNative()
	if err != nil {
		log.Printf("Vips Thumbnail fail: %s, %s", src, err)
		return
	}
	targetPath := filepath.Join(v.ThumbPrefix, filepath.FromSlash(src))
	err = writeFileAtomic(targetPath, func(w io.Writer) error {
		_, writeErr := w.Write(native)
		return writeErr
	})
	if err != nil {
		log.Printf("Vips Thumbnail fail: %s, %s", src, err)
		return
	}
	log.Printf("Vips Thumbnail %s success in %d", src, time.Now().Sub(start).Milliseconds())
}
