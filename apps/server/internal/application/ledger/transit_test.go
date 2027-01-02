package ledger

import (
	"bytes"
	"errors"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

func (w *captureWorld) transit(card string, serial int, minor int64, process int) CaptureInput {
	in := w.notice(minor, nil)
	in.Source, in.OccurredAt, in.MerchantText, in.OccurredOn, in.AccountID = CaptureNFC, nil, nil, pointer(domain.Date("2026-05-10")), &w.joint
	in.Transit = &TransitUse{CardID: secret.NewText(card), Serial: serial, BalanceMinor: 1000, Process: process,
		From: &TransitCode{Region: 0, Line: 3, Station: 5}, To: &TransitCode{Region: 0, Line: 3, Station: 6}}
	return in
}

const idm = "0123456789abcdef"

func TestTransitDuplicates(t *testing.T) {
	w := newCaptureWorld(t)
	w.send(userA, w.transit(idm, 1, 210, 0x16))
	// 상대가 같은 카드를 읽으면 건수만 알려 준다.
	if batch := w.send(userB, w.transit("0123456789ABCDEF", 1, 210, 0x16)); batch.Duplicates != 1 || len(batch.Captures) != 0 {
		t.Fatalf("상대가 읽은 기록 %+v", batch)
	}
	if batch := w.send(userA, w.transit(idm, 1, 210, 0x16), w.transit(idm, 2, 210, 0x16), w.transit("1123456789abcdef", 1, 210, 0x16)); batch.Duplicates != 1 || len(w.records) != 3 {
		t.Fatalf("다시 읽은 기록 %+v, 저장 %d건", batch, len(w.records))
	}
	// 키를 바꾼 뒤에도 이전 키로 저장한 기록을 찾는다.
	rotated, err := secret.New(bytes.Repeat([]byte{2}, 32), bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	w.app.Hasher = rotated
	if batch := w.send(userA, w.transit(idm, 2, 210, 0x16)); batch.Duplicates != 1 || len(w.records) != 3 {
		t.Fatalf("키를 바꾼 뒤 %+v", batch)
	}
}

func TestTransitRide(t *testing.T) {
	w := newCaptureWorld(t)
	in := w.transit(idm, 1, 210, 0x16)
	w.send(userA, in)
	w.run()
	w.want(in.ID, CaptureAccepted, false, true)
	if tx := w.only(); tx.ReviewState != ReviewAuto || tx.Splits[0].CategoryID != w.daily || tx.Total.Minor != 210 || tx.BookedOn != "2026-05-10" || tx.Entries[0].AccountID != w.joint {
		t.Fatalf("전철 거래 %+v", tx)
	}
}

func TestTransitPurchaseNeedsReview(t *testing.T) {
	w := newCaptureWorld(t)
	in := w.transit(idm, 1, 150, 0x46)
	w.send(userA, in)
	w.run()
	w.want(in.ID, CaptureWaiting, true, true)
	if tx := w.only(); tx.ReviewState != ReviewNeeded || tx.Splits[0].CategoryID != w.misc {
		t.Fatalf("물건 구매 %+v", tx)
	}
}

func TestTransitCharge(t *testing.T) {
	charge := func(w *captureWorld) CaptureInput {
		in := w.transit(idm, 1, 3000, 0x02)
		in.Kind = pointer(CaptureCharge)
		return in
	}
	t.Run("후보 없음", func(t *testing.T) {
		w := newCaptureWorld(t)
		in := charge(w)
		w.send(userA, in)
		w.run()
		w.want(in.ID, CaptureWaiting, true, false)
		if len(w.live()) != 0 {
			t.Fatal("계정을 모르는 충전을 저장함")
		}
		got, err := w.app.ResolveCapture(t.Context(), userA, in.ID, CaptureResolution{Version: w.records[in.ID].Version, Action: CaptureAccept, AccountID: &w.card})
		tx := w.only()
		if err != nil || got.State != CaptureAccepted || tx.Type != TypeTransfer || tx.ReviewState != ReviewConfirmed {
			t.Fatalf("%v %+v", err, tx)
		}
		for _, entry := range tx.Entries {
			if want := map[domain.ID]int64{w.card: -3000, w.joint: 3000}[entry.AccountID]; entry.AmountMinor != want {
				t.Fatalf("계정 금액 %+v", tx.Entries)
			}
		}
	})
	t.Run("이체 있음", func(t *testing.T) {
		w := newCaptureWorld(t)
		tx := w.create(userA, TransactionInput{ID: txID(t), Type: TypeTransfer, OccurredAt: noonJST, OccurredTZ: homeZone, Total: money.Money{Minor: 3000, Currency: "JPY"},
			Entries: []EntryInput{{AccountID: w.card, AmountMinor: -3000}, {AccountID: w.joint, AmountMinor: 3000}}})
		in := charge(w)
		w.send(userA, in)
		w.run()
		if got := w.want(in.ID, CaptureMatched, false, true); *got.LinkedID != tx.ID {
			t.Fatal("다른 이체에 연결함")
		}
		w.only()
	})
}

func TestPutStation(t *testing.T) {
	w := newCaptureWorld(t)
	got, err := w.app.PutStation(t.Context(), userA, TransitCode{Region: 1, Line: 2, Station: 3}, " 시험역 ")
	if err != nil || *got.Name != "시험역" {
		t.Fatalf("%v %+v", err, got)
	}
	for name, code := range map[string]TransitCode{"": {}, "역": {Region: 4}} {
		if _, err := w.app.PutStation(t.Context(), userA, code, name); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%q: %v", name, err)
		}
	}
}
