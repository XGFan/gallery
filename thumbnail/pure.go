//go:build !vips && !nothumb

package thumbnail

import (
	"log"
	"runtime"

	"gallery/common/storage"
)

func NewImageWorker(originFs storage.Storage, thumbFs storage.Storage) Worker {
	log.Println("Using ImagingWorker")
	return &ImagingWorker{originFs, thumbFs}
}

func defaultThumbnailConcurrency() int {
	n := runtime.NumCPU()
	if n < 1 {
		return 1
	}
	if n > 4 {
		return 4
	}
	return n
}
