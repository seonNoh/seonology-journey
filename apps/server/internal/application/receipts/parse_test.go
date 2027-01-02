package receipts

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"slices"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/notices"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/receipt"
)

func jpegFile(t *testing.T, seed int) upload { return upload{mimeJPEG, photo(t, 300, 500, seed)} }

func pdfFile() upload { return upload{mimePDF, []byte("%PDF-1.7\ntest")} }

// expectFailed는 실패 코드를 저장하고 작업은 정상으로 끝났는지 확인한다.
func (f fixture) expectFailed(t *testing.T, id domain.ID, code failure) {
	t.Helper()
	scan := f.db.scans[id]
	if scan.State != ScanFailed || trimmed(scan.FailureCode) != string(code) {
		t.Errorf("상태 %s, 코드 %q. 원하는 코드 %s", scan.State, trimmed(scan.FailureCode), code)
	}
	if got := f.of(t, id); len(got) != 0 {
		t.Errorf("실패한 스캔에 영수증 %d장", len(got))
	}
}

func (f fixture) expectUsage(t *testing.T, id domain.ID, calls int, cost string) {
	t.Helper()
	usage := f.db.scans[id].Usage
	if len(usage.Calls) != calls || usage.CostUSD != cost {
		t.Errorf("usage 호출 %d건, 비용 %s. 원하는 값 %d건, %s", len(usage.Calls), usage.CostUSD, calls, cost)
	}
}

func TestParseReceipt(t *testing.T) {
	f := newFixture(t, answer{raw: document(t, map[string]any{"unsure": []string{"receipts[0].branch"}})})
	id, job := f.submit(t, owner, ledger.VisibilityShared, nil, jpegFile(t, 1))
	if *job.DedupKey != "receipt.parse:"+id.String()+":2" {
		t.Errorf("작업 키 %s", *job.DedupKey)
	}
	f.run(t, job)

	scan := f.db.scans[id]
	if scan.State != ScanDone || scan.FailureCode != nil || *scan.DocType != receipt.DocReceipt || trimmed(scan.Model) != "gemini-flash" ||
		trimmed(scan.PromptVersion) != "receipt_v1" || scan.Attempts != 1 {
		t.Errorf("스캔 상태 %s, 시도 %d", scan.State, scan.Attempts)
	}
	if file := scan.Files[0]; file.DHash == nil || *file.WidthPX != 300 || *file.HeightPX != 500 {
		t.Error("사진의 크기와 해시를 저장하지 않았습니다")
	}
	f.expectUsage(t, id, 1, "0.001")

	saved := f.of(t, id)
	if len(saved) != 1 {
		t.Fatalf("영수증 %d장", len(saved))
	}
	got := saved[0]
	if *got.TotalMinor != 500 || *got.Currency != "JPY" || *got.IssuedOn != "2027-01-01" || !got.TimeKnown ||
		!got.IssuedAt.Equal(time.Date(2027, 1, 1, 2, 30, 0, 0, time.UTC)) || *got.Phone != "0300000000" || got.Unsure[0] != "branch" {
		t.Errorf("저장한 값이 다릅니다: 합계 %d, 날짜 %s, 전화 %s, unsure %v", *got.TotalMinor, *got.IssuedOn, *got.Phone, got.Unsure)
	}
	if milk := got.Items[0]; *milk.SizeValue != "1000" || *milk.SizeUnit != "ml" || *milk.CategoryID != categoryID("food.grocery") {
		t.Errorf("용량 또는 분류가 다릅니다: %+v", milk)
	}
	if *got.Items[1].CategoryID != categoryID("living") || *got.Payments[0].AccountID != f.db.accounts[0].ID {
		t.Error("품목 분류나 카드 계정을 찾지 못했습니다")
	}
	// 처음 100장은 사람이 확인한다.
	if got.ReviewState != ReviewNeeded || got.TransactionID != nil || len(f.db.transactions) != 0 {
		t.Errorf("확인하지 않은 영수증이 %s 상태입니다", got.ReviewState)
	}
	match := f.db.jobs[len(f.db.jobs)-1]
	if match.Type != MatchJob || match.DedupKey != MatchKey(got.ID, got.Version) || match.OwnerSub == nil || *match.OwnerSub != owner {
		t.Errorf("receipt.match 작업이 다릅니다: %s", match.DedupKey)
	}

	call := f.model.calls[0]
	if call.Model != ModelPrimary || call.Effort != EffortLow || call.Country != "JP" || call.Captured.Format("15:04") != "12:00" || call.Feedback != "" {
		t.Errorf("모델 요청이 다릅니다: %s %s %s", call.Model, call.Effort, call.Country)
	}

	// 같은 작업이 다시 와도 모델을 부르지 않는다.
	f.run(t, job)
	if len(f.model.calls) != 1 {
		t.Error("끝난 스캔을 다시 인식했습니다")
	}
	for _, private := range []string{"テスト", "牛乳", "500", "35", "139"} {
		if strings.Contains(f.logs.String(), private) {
			t.Errorf("로그에 영수증 내용 %q가 있습니다", private)
		}
	}
}

func TestParseRechecksWrongSum(t *testing.T) {
	wrong := map[string]any{"total": 600, "payments": []any{map[string]any{"method": "cash", "brand": nil, "last4": nil, "amount": 600, "foreign_amount": nil, "foreign_currency": nil}}}
	t.Run("다시 읽어 맞음", func(t *testing.T) {
		f := newFixture(t, answer{raw: document(t, wrong)}, answer{raw: document(t, map[string]any{})})
		id, job := f.submit(t, owner, ledger.VisibilityShared, nil, jpegFile(t, 1))
		f.run(t, job)
		if len(f.model.calls) != 2 {
			t.Fatalf("모델 호출 %d번", len(f.model.calls))
		}
		again := f.model.calls[1]
		if again.Effort != EffortMedium || !strings.Contains(again.Feedback, "receipts[0]") || !strings.Contains(again.Feedback, "100") {
			t.Errorf("다시 요청한 내용: %s %q", again.Effort, again.Feedback)
		}
		if got := f.of(t, id)[0]; *got.TotalMinor != 500 {
			t.Errorf("합계 %d", *got.TotalMinor)
		}
		f.expectUsage(t, id, 2, "0.002")
	})
	t.Run("한 번만 다시 읽음", func(t *testing.T) {
		f := newFixture(t, answer{raw: document(t, wrong)}, answer{raw: document(t, wrong)})
		id, job := f.submit(t, owner, ledger.VisibilityShared, nil, jpegFile(t, 1))
		f.run(t, job)
		if len(f.model.calls) != 2 {
			t.Fatalf("모델 호출 %d번", len(f.model.calls))
		}
		got := f.of(t, id)[0]
		if got.ReviewState != ReviewNeeded || !slices.ContainsFunc(got.Checks, func(check receipt.Check) bool { return !check.Passed }) {
			t.Error("틀린 계산을 남기지 않았습니다")
		}
	})
	t.Run("다시 읽기 실패", func(t *testing.T) {
		f := newFixture(t, answer{raw: document(t, wrong)}, answer{err: ErrFormat})
		id, job := f.submit(t, owner, ledger.VisibilityShared, nil, jpegFile(t, 1))
		f.run(t, job)
		if got := f.of(t, id); len(got) != 1 || *got[0].TotalMinor != 600 {
			t.Error("처음 읽은 답을 쓰지 않았습니다")
		}
		f.expectUsage(t, id, 2, "0.002")
	})
	t.Run("남은 시간 부족", func(t *testing.T) {
		f := newFixture(t, answer{raw: document(t, wrong), took: 191 * time.Second})
		_, job := f.submit(t, owner, ledger.VisibilityShared, nil, jpegFile(t, 1))
		f.run(t, job)
		if len(f.model.calls) != 1 {
			t.Errorf("90초가 남지 않았는데 다시 요청했습니다: %d번", len(f.model.calls))
		}
	})
}

func TestParseSplitsTruncatedAnswer(t *testing.T) {
	t.Run("쪽을 나눔", func(t *testing.T) {
		top := document(t, map[string]any{"total": nil, "payments": []any{}, "items": []any{item("牛乳 1000ml", 200, nil)}, "cut_off": true})
		bottom := document(t, map[string]any{"merchant": nil, "items": []any{item("洗剤", 300, nil)}, "unsure": []string{"items[0].amount"}})
		f := newFixture(t, answer{err: ErrTruncated}, answer{raw: top}, answer{raw: bottom})
		id, job := f.submit(t, owner, ledger.VisibilityShared, nil, jpegFile(t, 1), jpegFile(t, 2))
		f.run(t, job)
		if len(f.model.calls) != 3 || len(f.model.calls[0].Pages) != 2 || len(f.model.calls[1].Pages) != 1 || len(f.model.calls[2].Pages) != 1 {
			t.Fatalf("모델 호출 %d번", len(f.model.calls))
		}
		saved := f.of(t, id)
		if len(saved) != 1 {
			t.Fatalf("나눠 읽은 한 장이 %d장이 되었습니다", len(saved))
		}
		got := saved[0]
		if !slices.Equal(got.Pages, []int{1, 2}) || len(got.Items) != 2 || *got.TotalMinor != 500 || got.CutOff || !slices.Contains(got.Unsure, "items[1].amount") {
			t.Errorf("쪽 %v, 품목 %d개, unsure %v", got.Pages, len(got.Items), got.Unsure)
		}
		f.expectUsage(t, id, 3, "0.003")
	})
	t.Run("한 쪽을 위아래로 나눔", func(t *testing.T) {
		top := document(t, map[string]any{"total": nil, "payments": []any{}, "items": []any{item("牛乳", 200, nil), item("洗剤", 300, nil)}})
		bottom := document(t, map[string]any{"merchant": nil, "items": []any{item("洗剤", 300, nil), item("米", 500, nil)}, "total": 1000, "payments": []any{}})
		f := newFixture(t, answer{err: ErrTruncated}, answer{raw: top}, answer{raw: bottom})
		id, job := f.submit(t, owner, ledger.VisibilityShared, nil, jpegFile(t, 1))
		f.run(t, job)
		if got := f.of(t, id); len(got) != 1 || len(got[0].Items) != 3 || !slices.Equal(got[0].Pages, []int{1}) {
			t.Errorf("겹친 품목을 두 번 셌습니다: %d장", len(got))
		}
	})
	t.Run("PDF는 나눌 수 없음", func(t *testing.T) {
		f := newFixture(t, answer{err: ErrTruncated})
		id, job := f.submit(t, owner, ledger.VisibilityShared, nil, pdfFile())
		f.run(t, job)
		f.expectFailed(t, id, failTruncated)
		f.expectUsage(t, id, 1, "0.001")
	})
}

func TestParseManyReceipts(t *testing.T) {
	f := newFixture(t, answer{raw: document(t, map[string]any{"pages": []int{1}}, map[string]any{"pages": []int{2}, "merchant": "別の店", "receipt_no": "0002"},
		map[string]any{"pages": []int{9}, "merchant": "三番目", "receipt_no": "0003"})})
	id, job := f.submit(t, owner, ledger.VisibilityShared, nil, jpegFile(t, 1), jpegFile(t, 2))
	f.run(t, job)
	got := f.of(t, id)
	if len(got) != 3 || got[0].Seq != 1 || !slices.Equal(got[1].Pages, []int{2}) || !slices.Equal(got[2].Pages, []int{1, 2}) {
		t.Fatalf("영수증 %d장", len(got))
	}
	matches := 0
	for _, job := range f.db.jobs {
		if job.Type == MatchJob {
			matches++
		}
	}
	if matches != 3 {
		t.Errorf("receipt.match 작업 %d건", matches)
	}
}

func TestParseRefundAutoConfirm(t *testing.T) {
	f := newFixture(t, answer{raw: document(t, map[string]any{"kind": "refund", "total": -500,
		"items":    []any{item("牛乳", -500, nil)},
		"payments": []any{map[string]any{"method": "credit", "brand": nil, "last4": "1234", "amount": -500, "foreign_amount": nil, "foreign_currency": nil}}})})
	f.db.stats = ReviewStats{Reviewed: 100}
	name := "テスト商店"
	original := newTestID(t)
	f.db.transactions[original] = ledger.Transaction{ID: original, Type: ledger.TypeExpense, Visibility: ledger.VisibilityShared, MerchantName: &name,
		Total: money.Money{Minor: 500, Currency: "JPY"}, BookedOn: "2026-12-20", Version: 1}
	id, job := f.submit(t, owner, ledger.VisibilityShared, nil, jpegFile(t, 1))
	f.run(t, job)
	got := f.of(t, id)[0]
	if got.Kind != receipt.KindRefund {
		t.Fatalf("종류 %s", got.Kind)
	}
	// 환불은 자동 확정 대상이 아닐 수 있으므로 사람의 확정까지 확인한다.
	if got.ReviewState == ReviewNeeded {
		result, err := f.ConfirmReceipt(t.Context(), owner, got.ID, ConfirmInput{Version: got.Version, SplitByItem: true})
		must(t, err)
		got = result.Receipt
	}
	in := f.db.inputs[0]
	if in.Type != ledger.TypeRefund || in.Total.Minor != 500 || in.Splits[0].AmountMinor != -500 || in.RefundOf == nil || *in.RefundOf != original {
		t.Errorf("환불 거래: %s %d, 분류 %d", in.Type, in.Total.Minor, in.Splits[0].AmountMinor)
	}
	if got.TransactionID == nil {
		t.Error("환불 거래를 연결하지 않았습니다")
	}
}

type noticeLog struct{ notices []notices.Notice }

func (l *noticeLog) Notify(_ context.Context, notice notices.Notice) (bool, error) {
	l.notices = append(l.notices, notice)
	return true, nil
}

func TestParseAutoConfirm(t *testing.T) {
	run := func(t *testing.T, stats ReviewStats, changes map[string]any, prepare func(fixture)) (fixture, Receipt) {
		t.Helper()
		f := newFixture(t, answer{raw: document(t, changes)}, answer{raw: document(t, changes)})
		f.db.stats = stats
		if prepare != nil {
			prepare(f)
		}
		id, job := f.submit(t, owner, ledger.VisibilityPrivate, nil, jpegFile(t, 1))
		f.run(t, job)
		if f.db.scans[id].State != ScanDone {
			t.Fatalf("스캔 상태 %s", f.db.scans[id].State)
		}
		return f, f.of(t, id)[0]
	}
	ready := ReviewStats{Reviewed: 100}
	t.Run("거래 생성", func(t *testing.T) {
		f, got := run(t, ready, nil, nil)
		if got.ReviewState != ReviewAutoConfirmed || got.TransactionID == nil || got.ConfirmedBy != nil || got.ConfirmedAt == nil {
			t.Fatalf("상태 %s", got.ReviewState)
		}
		in := f.db.inputs[0]
		if *in.ReviewState != ledger.ReviewAuto || *in.Visibility != ledger.VisibilityPrivate || in.Total != (money.Money{Minor: 500, Currency: "JPY"}) ||
			len(in.Splits) != 2 || *in.AccountID != f.db.accounts[0].ID {
			t.Errorf("자동 확정 거래: %s %s %d", *in.ReviewState, *in.Visibility, in.Total.Minor)
		}
		if match := f.db.jobs[len(f.db.jobs)-1]; match.DedupKey != MatchKey(got.ID, got.Version) {
			t.Error("확정한 버전으로 receipt.match를 등록하지 않았습니다")
		}
	})
	t.Run("자동 확정 알림", func(t *testing.T) {
		sent := new(noticeLog)
		_, got := run(t, ready, nil, func(f fixture) { f.Notifier = sent })
		if len(sent.notices) != 1 {
			t.Fatalf("알림 %d건", len(sent.notices))
		}
		if notice := sent.notices[0]; notice.UserSub != owner || notice.Kind != notices.KindAutoConfirmed || notice.DedupKey != "auto_confirmed:"+got.TransactionID.String() ||
			notice.Link != "/ledger/"+got.TransactionID.String() || notice.Params["amount_minor"] != "500" {
			t.Error("알림의 내용이 다릅니다")
		}
		sent = new(noticeLog)
		run(t, ReviewStats{Reviewed: 99}, nil, func(f fixture) { f.Notifier = sent })
		run(t, ready, nil, func(f fixture) { f.Notifier, f.db.createError = sent, domain.ErrValidation })
		if len(sent.notices) != 0 {
			t.Errorf("사람이 확인할 영수증의 알림 %d건", len(sent.notices))
		}
	})
	for name, test := range map[string]struct {
		stats   ReviewStats
		changes map[string]any
	}{
		"처음 100장":   {ReviewStats{Reviewed: 99}, nil},
		"시험 기간의 오류": {ReviewStats{Reviewed: 100, TrialWrong: 3}, nil},
		"최근 오류":     {ReviewStats{Reviewed: 200, RecentWrong: 3}, nil},
		"불확실한 합계":   {ready, map[string]any{"unsure": []string{"total"}}},
		"계산 오류":     {ready, map[string]any{"total": 700}},
		"먼 날짜":      {ready, map[string]any{"issued_date": "2024-01-01"}},
	} {
		t.Run(name, func(t *testing.T) {
			f, got := run(t, test.stats, test.changes, nil)
			if got.ReviewState != ReviewNeeded || len(f.db.transactions) != 0 {
				t.Errorf("상태 %s, 거래 %d건", got.ReviewState, len(f.db.transactions))
			}
		})
	}
	t.Run("거래 저장 실패", func(t *testing.T) {
		f, got := run(t, ready, nil, func(f fixture) { f.db.createError = domain.ErrValidation })
		if got.ReviewState != ReviewNeeded || got.TransactionID != nil || len(f.db.jobs) != 2 {
			t.Errorf("상태 %s, 작업 %d건", got.ReviewState, len(f.db.jobs))
		}
	})
}

func TestParseDuplicate(t *testing.T) {
	answers := []answer{{raw: document(t, nil)}, {raw: document(t, nil)}}
	t.Run("같은 파일", func(t *testing.T) {
		f := newFixture(t, answers...)
		first, job := f.submit(t, owner, ledger.VisibilityShared, nil, jpegFile(t, 1))
		f.run(t, job)
		original := f.of(t, first)[0]
		confirmed, err := f.ConfirmReceipt(t.Context(), owner, original.ID, ConfirmInput{Version: original.Version, SplitByItem: true})
		must(t, err)
		jobs := len(f.db.jobs)
		second, job := f.submit(t, partner, ledger.VisibilityShared, nil, jpegFile(t, 1))
		f.run(t, job)
		got := f.of(t, second)[0]
		if got.ReviewState != ReviewDuplicate || got.DuplicateOf == nil || *got.DuplicateOf != original.ID || *got.TransactionID != confirmed.Transaction.ID {
			t.Errorf("상태 %s", got.ReviewState)
		}
		if len(f.db.transactions) != 1 || len(f.db.jobs) != jobs+1 {
			t.Errorf("거래 %d건, 늘어난 작업 %d건", len(f.db.transactions), len(f.db.jobs)-jobs)
		}
	})
	t.Run("상대의 개인 영수증", func(t *testing.T) {
		f := newFixture(t, answers...)
		_, job := f.submit(t, partner, ledger.VisibilityPrivate, nil, jpegFile(t, 1))
		f.run(t, job)
		second, job := f.submit(t, owner, ledger.VisibilityShared, nil, jpegFile(t, 1))
		f.run(t, job)
		if got := f.of(t, second)[0]; got.ReviewState != ReviewNeeded || got.DuplicateOf != nil {
			t.Errorf("상대의 개인 영수증을 알 수 있습니다: %s", got.ReviewState)
		}
	})
	t.Run("공개 범위가 다름", func(t *testing.T) {
		f := newFixture(t, answers...)
		_, job := f.submit(t, owner, ledger.VisibilityPrivate, nil, jpegFile(t, 1))
		f.run(t, job)
		second, job := f.submit(t, owner, ledger.VisibilityShared, nil, jpegFile(t, 1))
		f.run(t, job)
		if got := f.of(t, second)[0]; got.ReviewState != ReviewNeeded || got.DuplicateOf == nil || got.TransactionID != nil {
			t.Errorf("상태 %s", got.ReviewState)
		}
	})
}

func TestParseFallback(t *testing.T) {
	down := answer{err: transientError{}, took: 30 * time.Second}
	t.Run("사진은 예비 모델", func(t *testing.T) {
		f := newFixture(t, down, down, answer{raw: document(t, nil)})
		id, job := f.submit(t, owner, ledger.VisibilityShared, nil, jpegFile(t, 1))
		f.run(t, job)
		if len(f.model.calls) != 3 || f.model.calls[2].Model != ModelFallback {
			t.Fatalf("모델 호출 %d번", len(f.model.calls))
		}
		if scan := f.db.scans[id]; scan.State != ScanDone || trimmed(scan.Model) != "openai-lite" {
			t.Errorf("상태 %s, 모델 %s", scan.State, trimmed(scan.Model))
		}
		f.expectUsage(t, id, 3, "0.003")
	})
	t.Run("예비 모델도 실패", func(t *testing.T) {
		f := newFixture(t, down, down, answer{err: transientError{}})
		id, job := f.submit(t, owner, ledger.VisibilityShared, nil, jpegFile(t, 1))
		f.run(t, job)
		f.expectFailed(t, id, failModel)
		f.expectUsage(t, id, 3, "0.003")
	})
	t.Run("PDF는 10분 뒤 다시", func(t *testing.T) {
		f := newFixture(t, down, down, down, down)
		id, job := f.submit(t, owner, ledger.VisibilityShared, nil, pdfFile())
		f.run(t, job)
		if len(f.model.calls) != 2 || slices.ContainsFunc(f.model.calls, func(call RecognizeInput) bool { return call.Model == ModelFallback }) {
			t.Fatal("PDF를 예비 모델에 보냈습니다")
		}
		retry := f.db.jobs[len(f.db.jobs)-1]
		if f.db.scans[id].State != ScanQueued || !retry.RunAt.Equal(f.clock.Add(10*time.Minute)) || retry.DedupKey != *job.DedupKey+":pdfretry" {
			t.Errorf("상태 %s, 실행 시각 %s, 키 %s", f.db.scans[id].State, retry.RunAt, retry.DedupKey)
		}
		f.expectUsage(t, id, 2, "0.002")

		*f.clock = retry.RunAt
		jobs := len(f.db.jobs)
		f.run(t, asOutbox(t, retry))
		f.expectFailed(t, id, failModel)
		f.expectUsage(t, id, 4, "0.004")
		if len(f.db.jobs) != jobs || len(f.model.calls) != 4 {
			t.Error("PDF를 두 번 넘게 미뤘습니다")
		}
	})
	t.Run("PDF 다시 시도해 성공", func(t *testing.T) {
		f := newFixture(t, down, down, answer{raw: document(t, nil)})
		id, job := f.submit(t, owner, ledger.VisibilityShared, nil, pdfFile())
		f.run(t, job)
		*f.clock = f.clock.Add(10 * time.Minute)
		f.run(t, asOutbox(t, f.db.jobs[len(f.db.jobs)-1]))
		if f.db.scans[id].State != ScanDone || len(f.of(t, id)) != 1 {
			t.Errorf("상태 %s", f.db.scans[id].State)
		}
	})
}

func TestParseFailures(t *testing.T) {
	for _, test := range []struct {
		name   string
		answer answer
		code   failure
	}{
		{"거절", answer{err: ErrRefused}, failRefused},
		{"형식 오류", answer{err: ErrFormat}, failFormat},
		{"JSON이 아님", answer{raw: `{"doc_type":`}, failFormat},
		{"영수증이 아님", answer{raw: `{"doc_type":"not_receipt","receipts":[]}`}, failNotReceipt},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFixture(t, test.answer)
			id, job := f.submit(t, owner, ledger.VisibilityShared, nil, jpegFile(t, 1))
			f.run(t, job)
			f.expectFailed(t, id, test.code)
			f.expectUsage(t, id, 1, "0.001")
		})
	}
	t.Run("원본 없음", func(t *testing.T) {
		f := newFixture(t)
		id, job := f.submit(t, owner, ledger.VisibilityShared, nil, jpegFile(t, 1))
		clear(f.db.objects)
		f.run(t, job)
		f.expectFailed(t, id, failFileMissing)
	})
	t.Run("등록한 파일과 다름", func(t *testing.T) {
		f := newFixture(t)
		id, job := f.submit(t, owner, ledger.VisibilityShared, nil, jpegFile(t, 1))
		for key, data := range f.db.objects {
			changed := slices.Clone(data)
			changed[len(changed)/2]++
			f.db.objects[key] = changed
		}
		f.run(t, job)
		f.expectFailed(t, id, failImage)
	})
	t.Run("연결 오류는 작업이 다시 실행", func(t *testing.T) {
		down := errors.New("connection reset")
		f := newFixture(t, answer{err: down}, answer{err: down})
		id, job := f.submit(t, owner, ledger.VisibilityShared, nil, jpegFile(t, 1))
		if err := f.parse(t.Context(), job); !errors.Is(err, down) {
			t.Fatalf("오류 %v", err)
		}
		if f.db.scans[id].State != ScanReading {
			t.Errorf("상태 %s", f.db.scans[id].State)
		}
		job.Attempts = job.MaxAttempts
		f.run(t, job)
		f.expectFailed(t, id, failModel)
		f.expectUsage(t, id, 2, "0.002")
	})
}

// 인식하는 동안 지우거나 다시 시작한 스캔에는 결과를 쓰지 않는다.
func TestParseDropsStaleResult(t *testing.T) {
	f := newFixture(t, answer{raw: document(t, nil)})
	id, job := f.submit(t, owner, ledger.VisibilityShared, nil, jpegFile(t, 1))
	f.Recognizer = interrupting{f.model, func() { must(t, f.DeleteScan(t.Context(), owner, id)) }}
	f.run(t, job)
	if len(f.of(t, id)) != 0 {
		t.Error("지운 스캔에 영수증을 저장했습니다")
	}
}

func TestParseUnreadableAmount(t *testing.T) {
	f := newFixture(t, answer{raw: document(t, map[string]any{"items": []any{item("牛乳", nil, nil), item("洗剤", 300, nil)}})},
		answer{raw: document(t, map[string]any{"items": []any{item("牛乳", nil, nil), item("洗剤", 300, nil)}})})
	id, job := f.submit(t, owner, ledger.VisibilityShared, nil, jpegFile(t, 1))
	f.run(t, job)
	if got := f.of(t, id)[0]; got.Items[0].AmountMinor != 0 || !slices.Contains(got.Unsure, "items[0].amount") {
		t.Errorf("unsure %v", got.Unsure)
	}
}

func TestParseBooking(t *testing.T) {
	raw := `{"doc_type":"booking","receipts":[]}`
	trip := newTestID(t)
	f := newFixture(t, answer{raw: raw}, answer{raw: raw}, answer{raw: raw})
	bookings := &fakeBookings{}
	f.Bookings = bookings
	id, job := f.submit(t, owner, ledger.VisibilityShared, &trip, upload{mimeJPEG, withEXIF(t, photo(t, 300, 500, 1), 1)})
	f.run(t, job)
	if scan := f.db.scans[id]; scan.State != ScanDone || scan.Booking == nil || *scan.DocType != receipt.DocBooking {
		t.Fatalf("상태 %s", scan.State)
	}
	if len(bookings.document) == 0 || bytes.Contains(bookings.document, []byte("Exif")) {
		t.Error("예약표에 EXIF가 남아 있습니다")
	}
	bookings.document = nil
	id, job = f.submit(t, owner, ledger.VisibilityShared, nil, jpegFile(t, 2))
	f.run(t, job)
	if scan := f.db.scans[id]; scan.State != ScanDone || scan.Booking == nil || *scan.BookingState != BookingOpen || *scan.BookingAction != BookingCreate || bookings.trip.Valid() {
		t.Error("여행이 없는 예약표로 카드 초안을 만들지 않았습니다")
	}
	bookings.document = nil
	id, job = f.submit(t, owner, ledger.VisibilityPrivate, &trip, jpegFile(t, 3))
	f.run(t, job)
	if scan := f.db.scans[id]; scan.State != ScanDone || scan.Booking == nil || *scan.BookingState != BookingOpen || bookings.trip.Valid() {
		t.Error("개인 예약표의 초안을 만들지 않았거나 원본을 함께 보는 여행 사진으로 넘겼습니다")
	}
}

// 메일의 영수증은 본인이 공개 여부를 정할 때까지 자동으로 확정하지 않는다.
func TestParseMailReceiptWaitsForOwner(t *testing.T) {
	for source, want := range map[Source]ReviewState{SourceEmail: ReviewNeeded, SourceShare: ReviewAutoConfirmed} {
		f := newFixture(t, answer{raw: document(t, nil)})
		f.db.stats = ReviewStats{Reviewed: 100}
		id, job := f.submit(t, owner, ledger.VisibilityPrivate, nil, jpegFile(t, 1))
		scan := f.db.scans[id]
		scan.Source = source
		f.db.scans[id] = scan
		f.run(t, job)
		if got := f.of(t, id)[0]; got.ReviewState != want || got.Visibility != ledger.VisibilityPrivate {
			t.Errorf("%s: %s %s", source, got.ReviewState, got.Visibility)
		}
	}
}

func TestParseBookingTurnedPrivate(t *testing.T) {
	trip := newTestID(t)
	var id domain.ID
	var f fixture
	f = newFixture(t, answer{raw: `{"doc_type":"booking","receipts":[]}`, then: func() {
		scan := f.db.scans[id]
		scan.Visibility = ledger.VisibilityPrivate
		scan.Version++
		f.db.scans[id] = scan
	}})
	bookings := &fakeBookings{}
	f.Bookings = bookings
	var job domain.OutboxJob
	id, job = f.submit(t, owner, ledger.VisibilityShared, &trip, jpegFile(t, 1))
	f.run(t, job)
	if scan := f.db.scans[id]; scan.State != ScanDone || scan.Booking == nil || bookings.trip.Valid() {
		t.Error("인식하는 동안 개인으로 바꾼 예약표를 함께 보는 여행 사진으로 넘겼습니다")
	}
}

// withEXIF는 방향과 GPS가 있는 EXIF를 JPEG에 넣는다. 좌표는 0도이다.
func withEXIF(t *testing.T, data []byte, orientation uint16) []byte {
	t.Helper()
	var tiff bytes.Buffer
	write := func(values ...any) {
		for _, value := range values {
			must(t, binary.Write(&tiff, binary.BigEndian, value))
		}
	}
	tiff.WriteString("MM\x00*")
	write(uint32(8), uint16(2))
	write(uint16(0x0112), uint16(3), uint32(1), orientation, uint16(0))
	write(uint16(0x8825), uint16(4), uint32(1), uint32(38)) // GPS IFD
	write(uint32(0))
	write(uint16(1), uint16(1), uint16(2), uint32(2))
	tiff.WriteString("N\x00\x00\x00")
	write(uint32(0))
	tiff.WriteString("GPSMARK")
	segment := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	head := []byte{0xff, 0xd8, 0xff, 0xe1, byte((len(segment) + 2) >> 8), byte(len(segment) + 2)}
	return slices.Concat(head, segment, data[2:])
}

func TestParseRemovesGPS(t *testing.T) {
	original := withEXIF(t, photo(t, 300, 500, 1), 6)
	if !bytes.Contains(original, []byte("GPSMARK")) {
		t.Fatal("시험 사진에 GPS가 없습니다")
	}
	f := newFixture(t, answer{raw: document(t, nil)})
	id, job := f.submit(t, owner, ledger.VisibilityShared, nil, upload{mimeJPEG, original})
	f.run(t, job)
	sent := f.model.calls[0].Pages[0]
	for _, mark := range []string{"Exif", "GPSMARK"} {
		if bytes.Contains(sent.Data, []byte(mark)) {
			t.Errorf("모델에 보낸 사진에 %s가 있습니다", mark)
		}
	}
	// 방향 태그를 지우는 대신 픽셀을 세운다.
	config, err := jpeg.DecodeConfig(bytes.NewReader(sent.Data))
	must(t, err)
	if got := image.Pt(config.Width, config.Height); got != image.Pt(500, 300) || sent.MIMEType != mimeJPEG {
		t.Errorf("보낸 사진 크기 %v", got)
	}
	if file := f.db.scans[id].Files[0]; *file.WidthPX != 500 {
		t.Errorf("저장한 너비 %d", *file.WidthPX)
	}
}
