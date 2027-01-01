package receipts

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func scanInput(t *testing.T) ScanInput {
	return ScanInput{ID: newTestID(t), Source: SourceCamera, Files: []ScanFileInput{
		{Page: 2, MIMEType: mimePDF, ByteSize: 10, SHA256Hex: strings.Repeat("b", 64)},
		{Page: 1, MIMEType: mimeJPEG, ByteSize: 10, SHA256Hex: strings.Repeat("a", 64)},
	}}
}

func TestCreateScan(t *testing.T) {
	f := newFixture(t)
	in := scanInput(t)
	first, err := f.CreateScan(t.Context(), owner, in)
	must(t, err)
	if first.Scan.State != ScanUploading || first.Scan.Visibility != ledger.VisibilityShared || len(first.Uploads) != 2 ||
		first.Scan.Files[0].R2Key != "receipts/"+in.ID.String()+"/1.jpg" || first.Scan.Files[1].R2Key != "receipts/"+in.ID.String()+"/2.pdf" {
		t.Errorf("등록한 스캔: %+v", first.Scan.Files)
	}
	// 다시 부르면 스캔은 그대로이고 주소만 새로 발급한다.
	again, err := f.CreateScan(t.Context(), owner, in)
	must(t, err)
	if len(f.db.scans) != 1 || again.Uploads[0].Target.URL == first.Uploads[0].Target.URL || again.Scan.Files[0].ID != first.Scan.Files[0].ID {
		t.Error("업로드 주소를 새로 발급하지 않았습니다")
	}
	changed := in
	changed.Files = slices.Clone(in.Files)
	changed.Files[0].SHA256Hex = strings.Repeat("c", 64)
	if _, err := f.CreateScan(t.Context(), owner, changed); !errors.Is(err, domain.ErrAlreadyExists) {
		t.Errorf("같은 ID의 다른 파일: %v", err)
	}
	if _, err := f.CreateScan(t.Context(), partner, in); !errors.Is(err, domain.ErrAlreadyExists) {
		t.Errorf("다른 사람의 ID: %v", err)
	}
	_, err = f.SubmitScan(t.Context(), owner, in.ID)
	must(t, err)
	if after, err := f.CreateScan(t.Context(), owner, in); err != nil || len(after.Uploads) != 0 || after.Scan.State != ScanQueued {
		t.Errorf("제출한 뒤의 업로드 주소 %d개, 오류 %v", len(after.Uploads), err)
	}
}

func TestCreateScanRejects(t *testing.T) {
	for name, change := range map[string]func(*ScanInput){
		"파일 없음":   func(in *ScanInput) { in.Files = nil },
		"11쪽":     func(in *ScanInput) { in.Files = make([]ScanFileInput, 11) },
		"합계 20MB": func(in *ScanInput) { in.Files[0].ByteSize, in.Files[1].ByteSize = 20<<20, 1 },
		"같은 쪽":    func(in *ScanInput) { in.Files[0].Page = 1 },
		"파일 형식":   func(in *ScanInput) { in.Files[0].MIMEType = "image/gif" },
		"해시":      func(in *ScanInput) { in.Files[0].SHA256Hex = "zz" },
		"시간대":     func(in *ScanInput) { in.CapturedTZ = pointer("Nowhere") },
		"출처":      func(in *ScanInput) { in.Source = "fax" },
		"공개 범위":   func(in *ScanInput) { in.Visibility = pointer(ledger.Visibility("total_only")) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			in := scanInput(t)
			change(&in)
			if _, err := f.CreateScan(t.Context(), owner, in); !errors.Is(err, domain.ErrValidation) || len(f.db.scans) != 0 {
				t.Errorf("오류 %v", err)
			}
		})
	}
}

func TestCreateScanHidesPrivateDuplicate(t *testing.T) {
	f := newFixture(t, answer{raw: document(t, nil)}, answer{raw: document(t, nil)})
	file := jpegFile(t, 1)
	private, job := f.submit(t, partner, ledger.VisibilityPrivate, nil, file)
	f.run(t, job)
	create := func(userSub string) []domain.ID {
		in := scanInput(t)
		in.Files = []ScanFileInput{{Page: 1, MIMEType: mimeJPEG, ByteSize: int64(len(file.data)), SHA256Hex: f.db.scans[private].Files[0].SHA256Hex}}
		created, err := f.CreateScan(t.Context(), userSub, in)
		must(t, err)
		return created.DuplicateReceiptIDs
	}
	if ids := create(owner); len(ids) != 0 {
		t.Errorf("상대의 개인 영수증 ID %d개를 보냈습니다", len(ids))
	}
	if ids := create(partner); len(ids) != 1 || ids[0] != f.of(t, private)[0].ID {
		t.Errorf("내 영수증 ID %d개", len(ids))
	}
	if _, err := f.GetScan(t.Context(), owner, private); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("상대의 개인 스캔: %v", err)
	}
	if _, err := f.GetReceipt(t.Context(), owner, f.of(t, private)[0].ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("상대의 개인 영수증: %v", err)
	}
	for _, run := range []func() error{
		func() error { _, err := f.SubmitScan(t.Context(), owner, private); return err },
		func() error { _, err := f.RetryScan(t.Context(), owner, private); return err },
		func() error { return f.DeleteScan(t.Context(), owner, private) },
	} {
		if err := run(); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("상대의 개인 스캔을 바꿨습니다: %v", err)
		}
	}
}

func TestSubmitScanOnce(t *testing.T) {
	f := newFixture(t, answer{raw: document(t, nil)})
	id, job := f.submit(t, owner, ledger.VisibilityShared, nil, jpegFile(t, 1))
	for _, state := range []ScanState{ScanQueued, ScanReading, ScanDone, ScanFailed} {
		scan := f.db.scans[id]
		scan.State = state
		f.db.scans[id] = scan
		got, err := f.SubmitScan(t.Context(), owner, id)
		must(t, err)
		if got.State != state || got.Version != 2 || len(f.db.jobs) != 1 {
			t.Errorf("%s: 상태 %s, 작업 %d건", state, got.State, len(f.db.jobs))
		}
	}
	_ = job
}

func TestRetryScan(t *testing.T) {
	f := newFixture(t, answer{err: ErrRefused}, answer{raw: document(t, nil)})
	in := scanInput(t)
	_, err := f.CreateScan(t.Context(), owner, in)
	must(t, err)
	if _, err := f.RetryScan(t.Context(), owner, in.ID); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("제출하지 않은 스캔: %v", err)
	}
	id, job := f.submit(t, owner, ledger.VisibilityShared, nil, jpegFile(t, 1))
	f.run(t, job)
	f.expectFailed(t, id, failRefused)
	failed := f.db.scans[id]

	queued, err := f.RetryScan(t.Context(), owner, id)
	must(t, err)
	if queued.State != ScanQueued || queued.FailureCode != nil || queued.Version != failed.Version+1 {
		t.Errorf("상태 %s, 버전 %d", queued.State, queued.Version)
	}
	retry := f.db.jobs[len(f.db.jobs)-1]
	if retry.DedupKey != ParseKey(id, queued.Version) || len(f.db.jobs) != 2 {
		t.Errorf("작업 키 %s", retry.DedupKey)
	}
	// 기다리는 스캔은 10분이 지난 뒤에만 다시 등록한다.
	scan := f.db.scans[id]
	scan.UpdatedAt = *f.clock
	f.db.scans[id] = scan
	_, err = f.RetryScan(t.Context(), owner, id)
	must(t, err)
	if len(f.db.jobs) != 2 {
		t.Error("인식하는 중인 스캔을 다시 등록했습니다")
	}
	f.run(t, asOutbox(t, retry))
	if f.db.scans[id].State != ScanDone {
		t.Errorf("상태 %s", f.db.scans[id].State)
	}
	f.expectUsage(t, id, 2, "0.002") // 앞의 실패도 더한다

	*f.clock = f.clock.Add(time.Hour)
	must(t, f.DeleteScan(t.Context(), owner, id))
	if f.of(t, id)[0].DeletedAt == nil {
		t.Error("스캔을 지웠는데 영수증이 남았습니다")
	}
}

func TestReceiptImagesAreSigned(t *testing.T) {
	f := newFixture(t, answer{raw: document(t, nil)})
	id, job := f.submit(t, owner, ledger.VisibilityShared, nil, jpegFile(t, 1))
	f.run(t, job)
	got, err := f.GetReceipt(t.Context(), partner, f.of(t, id)[0].ID)
	must(t, err)
	page, err := f.ListReceipts(t.Context(), partner, ReceiptQuery{})
	must(t, err)
	for _, images := range [][]PageImage{got.Images, page.Items[0].Images} {
		if len(images) != 1 || !strings.Contains(images[0].URL, "X-Amz-Signature") {
			t.Error("서명 주소가 없습니다")
		}
	}
}
