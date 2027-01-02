package share

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	mediafile "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/media"
)

const (
	archivePath = "/api/v1/public/downloads/"
	// maxDownloadItems는 골라서 받을 수 있는 사진 수이다.
	maxDownloadItems = 10_000
)

var tokyo = time.FixedZone("Asia/Tokyo", 9*60*60)

func (s *Service) CreateDownload(ctx context.Context, userSub string, in DownloadInput) (DownloadResult, error) {
	wanted, ok := uniqueIDs(in.MediaIDs)
	targets := 0
	for _, given := range []bool{in.TripID != nil, in.AlbumID != nil, in.MediaIDs != nil} {
		if given {
			targets++
		}
	}
	if targets != 1 || !ok || in.TripID != nil && !in.TripID.Valid() || in.AlbumID != nil && !in.AlbumID.Valid() ||
		in.MediaIDs != nil && (len(wanted) == 0 || len(wanted) > maxDownloadItems) {
		return DownloadResult{}, fmt.Errorf("%w: 내려받을 대상", domain.ErrValidation)
	}
	in.MediaIDs = wanted
	originals, err := s.Repo.ListOriginals(ctx, in)
	if err != nil {
		return DownloadResult{}, err
	}
	now := s.now()
	archives, skipped := splitArchives(originals, now, MaxArchiveBytes)
	if in.TripID == nil && in.AlbumID == nil {
		if len(originals.Items) == 0 {
			return DownloadResult{}, domain.ErrNotFound
		}
		skipped += len(wanted) - len(originals.Items) // 고른 뒤에 지워진 사진
	}
	result := DownloadResult{Files: []DownloadFile{}, Skipped: skipped}
	err = s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		for _, archive := range archives {
			token, hash := NewToken()
			file := DownloadFile{URL: strings.TrimRight(s.APIBaseURL, "/") + archivePath + token, FileName: archive.FileName,
				ItemCount: len(archive.Entries), ByteSize: archive.byteSize(), ExpiresAt: now.Add(ArchiveTTL)}
			if err := s.Repo.CreateArchive(ctx, userSub, hash, archive, now, file.ExpiresAt); err != nil {
				return err
			}
			result.Files = append(result.Files, file)
		}
		return nil
	})
	if err != nil {
		return DownloadResult{}, err
	}
	return result, nil
}

func uniqueIDs(ids []domain.ID) ([]domain.ID, bool) {
	seen := make(map[domain.ID]bool, len(ids))
	unique := make([]domain.ID, 0, len(ids))
	for _, id := range ids {
		if !id.Valid() {
			return nil, false
		}
		if !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	return unique, true
}

func (a Archive) byteSize() (total int64) {
	for _, entry := range a.Entries {
		total += entry.ByteSize
	}
	return total
}

// splitArchives는 순서를 유지하며 limit마다 나눈다. limit보다 큰 파일은 혼자 들어간다.
// 나눈 zip을 한 폴더에 풀어도 덮어쓰지 않도록 이름은 전체에서 겹치지 않게 한다.
func splitArchives(originals Originals, now time.Time, limit int64) (archives []Archive, skipped int) {
	names := make(mediafile.Names, len(originals.Items))
	var size int64
	for _, item := range originals.Items {
		if item.OriginalState == domain.OriginalPending || item.OriginalState == domain.OriginalSkipped {
			skipped++
			continue
		}
		if len(archives) == 0 || size+item.ByteSize > limit {
			archives, size = append(archives, Archive{}), 0
		}
		takenAt := item.CreatedAt
		if item.TakenAt != nil {
			takenAt = *item.TakenAt
		}
		current := &archives[len(archives)-1]
		current.Entries = append(current.Entries, ArchiveEntry{Key: item.R2OriginalKey, Name: names.Unique(media.FileName(item)),
			TakenAt: takenAt, ByteSize: item.ByteSize})
		size += item.ByteSize
	}
	for i := range archives {
		title := originals.Title
		if title == "" {
			title = "Journey"
		}
		if len(archives) > 1 {
			title += "_" + strconv.Itoa(i+1)
		}
		// 시각과 제목의 정리는 원본 이름과 같은 규칙을 쓴다.
		archives[i].FileName = mediafile.DownloadName(title+".zip", now, tokyo, "")
	}
	return archives, skipped
}

func (s *Service) OpenArchive(ctx context.Context, token string) (Archive, error) {
	hash, ok := HashToken(token)
	if !ok {
		return Archive{}, domain.ErrNotFound
	}
	return s.Repo.FindArchive(ctx, hash, s.now())
}

// WriteArchive는 첫 파일을 연 뒤에 쓰기 시작한다. 첫 파일부터 열 수 없으면 w에 아무것도 쓰지 않는다.
func (s *Service) WriteArchive(ctx context.Context, w io.Writer, archive Archive) error {
	output := zip.NewWriter(w)
	for _, entry := range archive.Entries {
		if err := s.writeEntry(ctx, output, entry); err != nil {
			return err
		}
	}
	return output.Close()
}

func (s *Service) writeEntry(ctx context.Context, output *zip.Writer, entry ArchiveEntry) error {
	object, err := s.Storage.OpenObject(ctx, entry.Key, nil)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) { // 토큰이 없을 때의 404와 구분한다.
			err = fmt.Errorf("%w: 원본 없음", domain.ErrProviderUnavailable)
		}
		return err
	}
	defer func() { _ = object.Close() }()
	target, err := output.CreateHeader(&zip.FileHeader{Name: entry.Name, Method: zip.Store, Modified: entry.TakenAt})
	if err != nil {
		return err
	}
	n, err := io.Copy(target, object)
	if err == nil && n != entry.ByteSize {
		err = fmt.Errorf("%w: 원본 크기", domain.ErrProviderUnavailable)
	}
	return err
}
