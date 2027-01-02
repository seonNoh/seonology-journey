package receipts

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	maxScanFiles   = 10       // 스캔 하나의 파일 수. 모델 요청 한 번의 상한과 같다
	maxScanBytes   = 20 << 20 // 스캔 하나의 파일 크기 합. 모델 요청 한 번의 상한과 같다
	maxDeviceDraft = 16 << 10

	// stuckAfter가 지나도록 끝나지 않은 스캔은 /review에 실패로 나온다. 그때부터 다시 인식할 수 있다.
	stuckAfter = 10 * time.Minute
)

// fileExtensions는 등록할 수 있는 영수증 파일이다. HEIC와 AVIF는 서버가 디코딩하지 못해 인식 단계에서 실패로 남는다.
var fileExtensions = map[string]string{
	"image/jpeg": "jpg", "image/png": "png", "image/webp": "webp", "image/heic": "heic", "image/avif": "avif", mimePDF: "pdf",
}

const mimePDF = "application/pdf"

// CreateScan은 같은 ID로 다시 부르면 새로 만들지 않고 업로드 주소만 다시 발급한다.
// 업로드가 끊긴 기기와 응답을 받지 못한 요청이 이어서 올릴 수 있다. 제출한 뒤에는 파일을 바꿀 수 없으므로 주소를 주지 않는다.
func (s *Service) CreateScan(ctx context.Context, userSub string, in ScanInput) (ScanCreated, error) {
	scan, err := newScan(userSub, in)
	if err != nil {
		return ScanCreated{}, err
	}
	if in.TripID != nil {
		if _, err := s.Trips.TripPeriod(ctx, *in.TripID); err != nil {
			return ScanCreated{}, err
		}
	}
	err = s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		existing, err := s.Repo.Scan(ctx, userSub, in.ID)
		if errors.Is(err, domain.ErrNotFound) {
			scan, err = s.Repo.CreateScan(ctx, userSub, scan)
			return err
		}
		if err == nil && (existing.OwnerSub != userSub || !sameFiles(existing.Files, scan.Files)) {
			return domain.ErrAlreadyExists
		}
		scan = existing
		return err
	})
	if err != nil {
		return ScanCreated{}, err
	}
	created := ScanCreated{Scan: scan}
	sums := make([]string, 0, len(scan.Files))
	for _, file := range scan.Files {
		sums = append(sums, file.SHA256Hex)
		if scan.State != ScanUploading {
			continue
		}
		target, err := s.Storage.PresignUpload(ctx, ports.ObjectUpload{Key: file.R2Key, MIMEType: file.MIMEType, ByteSize: file.ByteSize,
			SHA256Hex: file.SHA256Hex, TTL: signedURLTTL})
		if err != nil {
			return ScanCreated{}, storageError(err)
		}
		created.Uploads = append(created.Uploads, PageUpload{Page: file.Page, Target: target})
	}
	duplicates, err := s.Repo.ReceiptsByFile(ctx, userSub, sums)
	if err != nil {
		return ScanCreated{}, err
	}
	created.DuplicateReceiptIDs = slices.DeleteFunc(duplicates, func(id domain.ID) bool { return slices.Contains(scan.ReceiptIDs, id) })
	return created, nil
}

func newScan(userSub string, in ScanInput) (Scan, error) {
	visibility := ledger.VisibilityShared
	if in.Visibility != nil {
		visibility = *in.Visibility
	}
	switch {
	case !in.ID.Valid():
		return Scan{}, invalid("스캔 식별자")
	case !slices.Contains([]Source{SourceCamera, SourceGallery, SourceShare, SourceEmail, SourceWeb}, in.Source):
		return Scan{}, invalid("등록 경로")
	case visibility != ledger.VisibilityShared && visibility != ledger.VisibilityPrivate:
		return Scan{}, invalid("공개 범위")
	case in.Location != nil && !in.Location.Valid():
		return Scan{}, invalid("위치")
	case len(in.DeviceDraft) > maxDeviceDraft || strings.Contains(string(in.DeviceDraft), `\u0000`):
		return Scan{}, invalid("기기에서 읽은 값")
	case len(in.Files) == 0 || len(in.Files) > maxScanFiles:
		return Scan{}, invalid("파일 수")
	}
	if in.CapturedTZ != nil {
		if _, err := loadZone(*in.CapturedTZ); err != nil {
			return Scan{}, err
		}
	}
	scan := Scan{ID: in.ID, Source: in.Source, OwnerSub: userSub, Visibility: visibility, TripID: in.TripID, CapturedAt: in.CapturedAt,
		CapturedTZ: in.CapturedTZ, Location: in.Location, State: ScanUploading, DeviceDraft: in.DeviceDraft, MailID: in.MailID}
	pages := make(map[int]bool, len(in.Files))
	var total int64
	for _, file := range in.Files {
		extension, ok := fileExtensions[file.MIMEType]
		sum, err := hex.DecodeString(file.SHA256Hex)
		if !ok || err != nil || len(sum) != 32 || strings.ToLower(file.SHA256Hex) != file.SHA256Hex || file.Page < 1 || file.Page > 20 || pages[file.Page] ||
			file.ByteSize < 1 || file.ByteSize > maxScanBytes || !validSize(file.WidthPX) || !validSize(file.HeightPX) {
			return Scan{}, invalid("파일")
		}
		pages[file.Page] = true
		if total += file.ByteSize; total > maxScanBytes {
			return Scan{}, invalid("파일 크기의 합")
		}
		id, err := newID()
		if err != nil {
			return Scan{}, err
		}
		scan.Files = append(scan.Files, ScanFile{ID: id, Page: file.Page, R2Key: fmt.Sprintf("receipts/%s/%d.%s", in.ID, file.Page, extension),
			MIMEType: file.MIMEType, ByteSize: file.ByteSize, SHA256Hex: file.SHA256Hex, WidthPX: file.WidthPX, HeightPX: file.HeightPX})
	}
	slices.SortFunc(scan.Files, func(a, b ScanFile) int { return a.Page - b.Page })
	return scan, nil
}

func validSize(pixels *int) bool { return pixels == nil || *pixels > 0 && *pixels <= 1<<20 }

func sameFiles(a, b []ScanFile) bool {
	return slices.EqualFunc(a, b, func(a, b ScanFile) bool {
		return a.Page == b.Page && a.SHA256Hex == b.SHA256Hex && a.ByteSize == b.ByteSize && a.MIMEType == b.MIMEType
	})
}

func loadZone(name string) (*time.Location, error) {
	zone, err := time.LoadLocation(name)
	if err != nil || name == "" || name == "Local" {
		return nil, invalid("시간대")
	}
	return zone, nil
}

func (s *Service) GetScan(ctx context.Context, userSub string, id domain.ID) (Scan, error) {
	return s.Repo.Scan(ctx, userSub, id)
}

// SubmitScan은 업로드를 마친 스캔의 인식을 시작한다. 이미 제출한 스캔이면 지금 상태를 그대로 반환한다.
func (s *Service) SubmitScan(ctx context.Context, userSub string, id domain.ID) (Scan, error) {
	return s.queue(ctx, userSub, id, func(scan Scan) (bool, error) { return scan.State == ScanUploading, nil })
}

// RetryScan은 끝났거나 실패한 스캔을 다시 인식한다. 인식하는 중이면 지금 상태를 그대로 반환한다.
func (s *Service) RetryScan(ctx context.Context, userSub string, id domain.ID) (Scan, error) {
	return s.queue(ctx, userSub, id, func(scan Scan) (bool, error) {
		if len(scan.Files) == 0 { // 메일 본문에서 읽은 예약
			return false, invalid("다시 인식할 파일")
		}
		switch scan.State {
		case ScanUploading:
			return false, invalid("제출하지 않은 스캔")
		case ScanQueued, ScanReading:
			return s.now().Sub(scan.UpdatedAt) >= stuckAfter, nil
		}
		return true, nil
	})
}

func (s *Service) queue(ctx context.Context, userSub string, id domain.ID, allowed func(Scan) (bool, error)) (Scan, error) {
	var scan Scan
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		if scan, err = s.Repo.LockScan(ctx, userSub, id); err != nil {
			return err
		}
		if ok, err := allowed(scan); err != nil || !ok {
			return err
		}
		scan.State, scan.FailureCode = ScanQueued, nil
		if scan, err = s.Repo.SaveScan(ctx, userSub, scan, scan.Version); err != nil {
			return err
		}
		return s.enqueueParse(ctx, scan, ParsePayload{ScanID: scan.ID, Version: scan.Version}, "", time.Time{})
	})
	return scan, err
}

// enqueueParse의 suffix는 같은 버전을 한 번 더 실행하는 작업의 키를 구분한다.
func (s *Service) enqueueParse(ctx context.Context, scan Scan, payload ParsePayload, suffix string, runAt time.Time) error {
	added, err := s.Jobs.EnqueueJob(ctx, kit.Job{Type: ParseJob, DedupKey: ParseKey(payload.ScanID, payload.Version) + suffix, Payload: payload,
		OwnerSub: &scan.OwnerSub, RunAt: runAt})
	if err == nil && !added {
		return errors.New("receipt.parse job already registered")
	}
	return err
}

func (s *Service) DeleteScan(ctx context.Context, userSub string, id domain.ID) error {
	return s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		scan, err := s.Repo.LockScan(ctx, userSub, id)
		if err != nil {
			return err
		}
		removed := make([]Receipt, 0, len(scan.ReceiptIDs))
		for _, receiptID := range scan.ReceiptIDs {
			current, err := s.Repo.LockReceipt(ctx, userSub, receiptID)
			if err != nil {
				return err
			}
			current.Version++ // DeleteScan이 영수증의 버전을 하나씩 올린다
			removed = append(removed, current)
		}
		if err := s.Repo.DeleteScan(ctx, userSub, id); err != nil {
			return err
		}
		for _, current := range removed {
			if err := queueVisit(ctx, s.Jobs, current); err != nil {
				return err
			}
		}
		return nil
	})
}
