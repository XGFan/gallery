package thumbnail

import (
	"context"
	"image"
	"image/jpeg"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/XGFan/go-utils"
	"github.com/disintegration/imaging"

	"gallery/common/storage"
)

type ComposeWorker struct {
	Worker
}

func (cw *ComposeWorker) Run(ctx context.Context, tasks chan Task) {
	cache := utils.NewTTlCache[string, string](10 * time.Second)

	for {
		select {
		case <-ctx.Done():
			log.Println("Worker exit")
			return
		case task := <-tasks:
			if !cache.Filter(task.Source) {
				continue
			}
			cw.Thumbnail(task.Source)
		}
	}
}

func NewWorker(originFs storage.Storage, thumbFs storage.Storage) ComposeWorker {
	return ComposeWorker{
		NewImageWorker(originFs, thumbFs),
	}
}

type Worker interface {
	Thumbnail(src string)
}

type Task struct {
	Source string
}

type ImagingWorker struct {
	OriginFs storage.Storage
	ThumbFs  storage.Storage
}

func (img *ImagingWorker) Thumbnail(src string) {
	start := time.Now()
	imageContent, err := img.OriginFs.Open(src)
	if err != nil {
		log.Println(err)
		return
	}
	defer imageContent.Close()
	srcImage, _, err := image.Decode(imageContent)
	if err != nil {
		log.Println(err)
		return
	}
	dst := imaging.Resize(srcImage, 0, 1080, imaging.Lanczos)
	targetPath := filepath.Join(img.ThumbFs.GetPath(), filepath.FromSlash(src))
	err = writeFileAtomic(targetPath, func(w io.Writer) error {
		return jpeg.Encode(w, dst, &jpeg.Options{Quality: jpeg.DefaultQuality})
	})
	if err != nil {
		log.Printf("jpeg output fail: %s", err)
		return
	}
	log.Printf("Imaging Thumbnail %s success in %d", src, time.Now().Sub(start).Milliseconds())
}

func writeFileAtomic(targetPath string, writeFn func(w io.Writer) error) error {
	targetDir := filepath.Dir(targetPath)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp(targetDir, ".thumb-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := writeFn(tmpFile); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Chmod(0o644); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}
