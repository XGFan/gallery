package core

import (
	"path"

	"gallery/common/storage"
)

var posterCoverCandidates = []string{"cover.jpg", "cover.jpeg", "cover.png", "cover.webp"}

type PosterEnqueuer interface {
	Enqueue(source string)
}

const posterCacheSuffix = ".poster.jpg"

func posterCachePath(videoPath string) string {
	return videoPath + posterCacheSuffix
}

func isPosterCoverFile(name string) bool {
	if !storage.IsValidPic(name) {
		return false
	}
	for _, candidate := range posterCoverCandidates {
		if name == candidate {
			return true
		}
	}
	return false
}

func (s *Scanner) enqueuePosterIfNeeded(videoPath string, needsRefresh bool, coverChecked bool, hasCover bool) {
	if s == nil || s.PosterQueue == nil || videoPath == "" {
		return
	}
	if needsRefresh || !s.posterExists(videoPath, coverChecked, hasCover) {
		s.PosterQueue.Enqueue(videoPath)
	}
}

func (s *Scanner) posterExists(videoPath string, coverChecked bool, hasCover bool) bool {
	if s == nil || videoPath == "" {
		return false
	}

	if coverChecked {
		if hasCover {
			return true
		}
	} else {
		parentDir := path.Dir(videoPath)
		for _, candidate := range posterCoverCandidates {
			coverPath := path.Join(parentDir, candidate)
			if !storage.IsValidPic(coverPath) {
				continue
			}
			if s.OriginFs != nil && s.OriginFs.Exist(coverPath) {
				return true
			}
		}
	}

	if s.Cache == nil || s.Cache.Fs == nil {
		return false
	}
	return s.Cache.Fs.Exist(posterCachePath(videoPath))
}
