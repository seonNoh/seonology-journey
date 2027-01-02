package main

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
)

// media.process와 share.copy가 원본을 받는 임시 파일의 이름이다.
var tempFilePatterns = []string{"journey-media-*", "journey-share-*"}

// cleanTempFiles는 OOM으로 끝난 앞의 서버가 남긴 임시 파일을 지운다. 작업 처리기를 시작하기 전에만 부른다.
// 지우지 못해도 서버는 시작한다.
func cleanTempFiles(log *slog.Logger, dir string) {
	removed, err := removeTempFiles(dir)
	if err != nil {
		log.Warn("temporary file cleanup incomplete", "error", err)
	}
	log.Info("temporary files removed", "count", removed)
}

// removeTempFiles는 dir 바로 아래의 정규 파일만 지운다. 하위 디렉터리와 심볼릭 링크는 건드리지 않는다.
func removeTempFiles(dir string) (removed int, err error) {
	entries, err := os.ReadDir(dir) // 오류가 나도 그때까지 읽은 항목을 반환한다.
	for _, entry := range entries {
		name := filepath.Base(entry.Name())
		if !entry.Type().IsRegular() || !slices.ContainsFunc(tempFilePatterns, func(pattern string) bool {
			matched, _ := filepath.Match(pattern, name)
			return matched
		}) {
			continue
		}
		switch failed := os.Remove(filepath.Join(dir, name)); {
		case failed == nil:
			removed++
		case !errors.Is(failed, os.ErrNotExist):
			err = errors.Join(err, failed)
		}
	}
	return removed, err
}
