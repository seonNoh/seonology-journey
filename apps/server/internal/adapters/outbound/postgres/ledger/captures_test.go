package ledger_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

type captureFixture struct {
	txFixture
	captures *app.Captures
	card     app.Account
	now      time.Time
}

func openCaptures(t *testing.T) *captureFixture {
	f := &captureFixture{txFixture: openTx(t), now: time.Now()}
	f.exec("DELETE FROM ledger_captures")
	f.exec("DELETE FROM outbox_jobs WHERE job_type='capture.match'")
	f.exec("DELETE FROM transit_station_codes")
	box, err := secret.New(bytes.Repeat([]byte{1}, 32), nil)
	check(t, box, err)
	f.captures = &app.Captures{Ledger: f.service, Repo: f.repo, Savepoints: f.store, Jobs: pgkit.Jobs{Source: f.store}, Cipher: box, Hasher: box, Now: func() time.Time { return f.now }}
	f.service.TransactionSaved = f.captures.TransactionSaved
	f.card = f.account(subA, app.AccountInput{Name: "카드", Kind: app.AccountCreditCard, OwnerSub: of(subA), Mask: of("1234"), FXFeeBps: of(363)})
	return f
}

// run은 f.now까지 실행할 작업을 한 번씩 실행한다. 바로 실행할 작업의 시각은 DB의 시계이므로 그 시각도 함께 본다.
func (f *captureFixture) run() {
	f.Helper()
	rows, err := f.store.DB(f.ctx).Query(f.ctx, "UPDATE outbox_jobs SET status='done' WHERE job_type='capture.match' AND status='queued' AND next_run_at<=greatest($1,now()) RETURNING payload,owner_sub", f.now)
	check(f, rows, err)
	type job struct {
		payload json.RawMessage
		owner   string
	}
	var jobs []job
	for rows.Next() {
		var one job
		check(f, 0, rows.Scan(&one.payload, &one.owner))
		jobs = append(jobs, one)
	}
	check(f, 0, rows.Err())
	for _, one := range jobs {
		check(f, 0, f.captures.JobHandlers()[app.CaptureMatchJob](f.ctx, domain.OutboxJob{Payload: one.payload, OwnerSub: &one.owner}))
	}
}

func (f *captureFixture) notice(minor int64, currency string, at time.Time) app.CaptureInput {
	id := freshID(f)
	return app.CaptureInput{ID: id, Source: app.CaptureNotification, AccountID: &f.card.ID, Amount: &money.Money{Minor: minor, Currency: currency},
		MerchantText: of("시험 상점"), OccurredAt: &at, DedupKey: strings.Repeat(strings.ReplaceAll(id.String(), "-", ""), 2), MaskedText: of(secret.NewText("원문"))}
}

// 이 시험은 JOURNEY_LEDGER_TEST_DSN이 있을 때만 실행한다. 후보, 잠금, 중복 처리의 실제 SQL을 확인한다.
func TestCaptureFlow(t *testing.T) {
	f := openCaptures(t)
	at := time.Date(2026, 5, 10, 3, 0, 0, 0, time.UTC)
	f.exec("INSERT INTO fx_rates (rate_date,base,quote,source,rate) VALUES ('2026-05-08','JPY','KRW','ecb',8.2386993)")
	in := f.notice(48000, "KRW", at)
	batch, err := f.captures.CreateCaptures(f.ctx, subA, []app.CaptureInput{in})
	check(t, batch, err)
	if batch, err = f.captures.CreateCaptures(f.ctx, subA, []app.CaptureInput{in}); err != nil || batch.Duplicates != 1 || len(batch.Captures) != 1 {
		t.Fatalf("중복 %v %+v", err, batch)
	}
	f.run()
	if got := one(f, in.ID); got.State != app.CaptureWaiting || got.TransactionID != nil {
		t.Fatalf("기다리는 결제 %s", got.State)
	}
	f.now = f.now.Add(25 * time.Hour)
	f.run()
	got := one(f, in.ID)
	if got.TransactionID == nil || got.State != app.CaptureWaiting {
		t.Fatalf("초안 %s", got.State)
	}
	// 현지 금액이 없는 명세서는 추정 금액의 5% 안에서 찾아 금액을 확정한다.
	row := app.NewCapture{ID: freshID(t), Source: app.CaptureCSV, Kind: app.CapturePayment, AccountID: &f.card.ID, Amount: &money.Money{Minor: 6100, Currency: "JPY"},
		MerchantText: of("시험 상점"), OccurredOn: of(domain.Date("2026-05-10")), DedupKeys: [][]byte{secret.Digest("row")}}
	preview, err := f.captures.PreviewCaptures(f.ctx, subA, []app.NewCapture{row, {ID: freshID(t), Source: app.CaptureCSV, Kind: app.CapturePayment, AccountID: &f.card.ID,
		Amount: &money.Money{Minor: 9999, Currency: "JPY"}, OccurredOn: of(domain.Date("2026-05-10")), DedupKeys: [][]byte{secret.Digest("other")}}})
	check(t, preview, err)
	if preview[0].Status != app.PreviewMatched || *preview[0].TransactionID != *got.TransactionID || preview[1].Status != app.PreviewNew {
		t.Fatalf("미리 보기 %+v", preview)
	}
	batch, err = f.captures.SaveCaptures(f.ctx, subA, []app.NewCapture{row})
	check(t, batch, err)
	f.run()
	tx, err := f.service.GetTransaction(f.ctx, subA, *got.TransactionID)
	check(t, tx, err)
	if tx.Entries[0].AmountMinor != -6100 || tx.Entries[0].AmountState != app.AmountFinal || len(tx.CaptureIDs) != 2 {
		t.Fatalf("확정한 거래 %+v", tx.Entries)
	}
	if n := f.number("SELECT count(*) FROM ledger_transactions WHERE deleted_at IS NULL AND type='expense'"); n != 1 {
		t.Fatalf("거래 %d건", n)
	}
	f.patch(subA, tx, app.TransactionPatch{ReviewState: of(app.ReviewConfirmed)})
	f.run()
	if got := one(f, in.ID); got.State != app.CaptureAccepted {
		t.Fatalf("확인한 뒤의 결제 %s", got.State)
	}
	if n := f.number("SELECT count(*) FROM ledger_captures WHERE raw_enc IS NOT NULL AND raw_expires_at<now()+interval '40 days'"); n != 1 {
		t.Fatalf("보관 기간을 줄인 원문 %d건", n)
	}
	f.balanced()
	page, err := f.captures.ListCaptures(f.ctx, subB, app.CaptureQuery{})
	if check(t, page, err); len(page.Items) != 0 {
		t.Fatal("상대의 결제가 보임")
	}
	page, err = f.captures.ListCaptures(f.ctx, subA, app.CaptureQuery{State: of(app.CaptureMatched)})
	if check(t, page, err); len(page.Items) != 1 {
		t.Fatalf("상태로 거른 결제 %d건", len(page.Items))
	}
}

func one(f *captureFixture, id domain.ID) app.Capture {
	f.Helper()
	value, err := f.captures.GetCapture(f.ctx, subA, id)
	return check(f, value, err)
}

func TestTransitCaptures(t *testing.T) {
	f := openCaptures(t)
	suica := f.account(subA, app.AccountInput{Name: "교통카드", Kind: app.AccountTransitCard, OwnerSub: of(subA)})
	ride := func(serial int) app.CaptureInput {
		in := f.notice(210, "JPY", time.Time{})
		in.Source, in.OccurredAt, in.MaskedText, in.MerchantText, in.AccountID, in.OccurredOn = app.CaptureNFC, nil, nil, nil, &suica.ID, of(domain.Date("2026-05-10"))
		in.Transit = &app.TransitUse{CardID: secret.NewText("0123456789abcdef"), Serial: serial, BalanceMinor: 1000, Process: 0x16,
			From: &app.TransitCode{Line: 3, Station: 5}, To: &app.TransitCode{Line: 3, Station: 6}}
		return in
	}
	first := ride(1)
	batch, err := f.captures.CreateCaptures(f.ctx, subA, []app.CaptureInput{first, ride(1), ride(2)})
	if check(t, batch, err); batch.Duplicates != 1 || len(batch.Captures) != 2 {
		t.Fatalf("저장 %+v", batch)
	}
	f.run()
	if n := f.number("SELECT count(*) FROM ledger_transactions WHERE review_state='auto' AND total_minor=210"); n != 2 {
		t.Fatalf("전철 거래 %d건", n)
	}
	stations, err := f.captures.ListStations(f.ctx, subA)
	if check(t, stations, err); len(stations) != 2 || stations[0].Name != nil {
		t.Fatalf("이름 없는 역 %+v", stations)
	}
	before := one(f, first.ID).Version
	_, err = f.captures.PutStation(f.ctx, subB, app.TransitCode{Line: 3, Station: 5}, "시험역")
	check(t, 0, err)
	if got := one(f, first.ID); got.Version != before+1 || got.FromStation.Name == nil || *got.FromStation.Name != "시험역" {
		t.Fatalf("이름을 적은 뒤 %+v", got.FromStation)
	}
	if stations, err = f.captures.ListStations(f.ctx, subB); err != nil || len(stations) != 1 {
		t.Fatalf("상대의 역 목록 %v %d개", err, len(stations))
	}
}
