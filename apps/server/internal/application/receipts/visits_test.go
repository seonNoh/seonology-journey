package receipts

import (
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
)

// visitJobs는 등록한 방문 작업의 키이다.
func visitJobs(jobs []kit.Job) []string {
	var keys []string
	for _, job := range jobs {
		if job.Type == places.VisitReceiptJob {
			keys = append(keys, job.DedupKey)
		}
	}
	return keys
}

func expectVisitJob(t *testing.T, jobs []kit.Job, current Receipt) {
	t.Helper()
	want := places.NewVisitReceiptJob(current.OwnerSub, current.ID, current.Version)
	for _, job := range jobs {
		if job.DedupKey == want.DedupKey {
			if *job.OwnerSub != owner && *job.OwnerSub != matchOwner {
				t.Errorf("작업의 소유자가 영수증을 올린 사람이 아닙니다")
			}
			return
		}
	}
	t.Errorf("등록한 작업 %v, 원하는 작업 %s", visitJobs(jobs), want.DedupKey)
}

// 영수증의 상태나 공개 범위가 바뀔 때마다 바뀐 버전으로 방문 작업을 등록한다.
func TestVisitJobs(t *testing.T) {
	f, current := parsed(t, ledger.VisibilityShared, nil)
	if keys := visitJobs(f.db.jobs); len(keys) != 0 {
		t.Fatalf("확정하지 않은 영수증으로 작업을 등록했습니다: %v", keys)
	}
	confirmed := f.confirmed(t, current, ConfirmInput{}).Receipt
	expectVisitJob(t, f.db.jobs, confirmed)

	private, err := f.PatchReceipt(t.Context(), owner, current.ID, ReceiptPatch{Version: confirmed.Version, Visibility: pointer(ledger.VisibilityPrivate)})
	must(t, err)
	expectVisitJob(t, f.db.jobs, private)

	rejected, err := f.RejectReceipt(t.Context(), owner, current.ID, private.Version)
	must(t, err)
	expectVisitJob(t, f.db.jobs, rejected)

	must(t, f.DeleteScan(t.Context(), owner, current.ScanID))
	deleted := f.db.receipts[current.ID]
	if deleted.DeletedAt == nil {
		t.Fatal("영수증이 남았습니다")
	}
	expectVisitJob(t, f.db.jobs, deleted)
	if keys := visitJobs(f.db.jobs); len(keys) != 4 {
		t.Errorf("작업 %v, 변경 4번", keys)
	}
}

// 자동 확정을 취소하면 확정할 때 만든 방문도 다시 본다. 확정한 적이 없는 영수증은 등록하지 않는다.
func TestVisitJobsAfterMatch(t *testing.T) {
	w := newMatchWorld()
	w.transaction(60, 0, func(value *ledger.Transaction) { value.ReviewState = ledger.ReviewAuto })
	value := w.receipt(1, func(value *Receipt) { value.ReviewState, value.TransactionID = ReviewAutoConfirmed, ptr(matchID(60)) })
	w.transaction(50, 8, nil)
	got := w.run(t, value)
	if got.ReviewState != ReviewNeeded {
		t.Fatalf("상태 %s", got.ReviewState)
	}
	expectVisitJob(t, w.jobs, got)

	w = newMatchWorld()
	w.transaction(50, 5, nil)
	if got := w.run(t, w.receipt(1, nil)); got.ReviewState != ReviewTotalOnly || len(w.jobs) != 0 {
		t.Errorf("상태 %s, 작업 %v", got.ReviewState, visitJobs(w.jobs))
	}
}
