//go:build vips && !nothumb

package thumbnail

import (
	"crypto/sha1"
	"fmt"
	"gallery/common/storage"
	"github.com/davidbyttow/govips/v2/vips"
	"log"
	"os"
	"path"
	"time"
)

type VipsWorker struct {
	OriginPrefix string
	ThumbPrefix  string
}

func NewImageWorker(originFs storage.Storage, thumbFs storage.Storage) Worker {
	log.Println("Using VipsWorker")
	vips.LoggingSettings(func(messageDomain string, messageLevel vips.LogLevel, message string) {

	}, vips.LogLevelInfo)
	vips.Startup(&vips.Config{})
	//TODO vips.Shutdown()
	return &VipsWorker{OriginPrefix: originFs.GetPath(), ThumbPrefix: thumbFs.GetPath()}
}

func (v *VipsWorker) Thumbnail(src string) {
	start := time.Now()
	file, err := vips.NewThumbnailWithSizeFromFile(path.Join(v.OriginPrefix, src),
		1920, 0, vips.InterestingNone, vips.SizeDown)
	if err != nil {
		log.Printf("Vips Thumbnail fail: %s, %s", path.Join(v.OriginPrefix, src), err)
		return
	}
	defer file.Close()
	native, _, err := file.ExportNative()
	if err != nil {
		log.Printf("Vips Thumbnail fail: %s, %s", src, err)
		return
	}
	_ = storage.SafetyCreateDirectoryByFileName(path.Join(v.ThumbPrefix, src))
	// 写完再改名：写到一半或磁盘写满时，不留下残缺的缩略图
	// 临时名用原名的哈希：直接加后缀的话，原名接近 255 字节时会超长
	target := path.Join(v.ThumbPrefix, src)
	tmp := path.Join(path.Dir(target), fmt.Sprintf(".%x.tmp", sha1.Sum([]byte(path.Base(target)))))
	err = os.WriteFile(tmp, native, 0644)
	if err == nil {
		err = os.Rename(tmp, target)
	}
	if err != nil {
		_ = os.Remove(tmp)
		log.Printf("Vips Thumbnail fail: %s, %s", src, err)
		return
	}
	log.Printf("Vips Thumbnail %s success in %d", src, time.Now().Sub(start).Milliseconds())
}
