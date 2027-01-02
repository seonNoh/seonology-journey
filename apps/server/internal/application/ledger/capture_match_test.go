package ledger

import (
	"context"
	"errors"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

// 알림 뒤에 영수증이 오면 24시간을 기다리지 않고 그 거래와 연결한다.
func TestNoticeThenReceipt(t *testing.T) {
	w := newCaptureWorld(t)
	in := w.notice(1200, nil)
	w.send(userA, in)
	w.run()
	w.want(in.ID, CaptureWaiting, false, false)
	if len(w.live()) != 0 {
		t.Fatal("기다리지 않고 거래를 만듦")
	}
	made := w.input(TypeExpense, 1200)
	made.OccurredAt, made.MerchantName = noonJST, pointer("프레시마트")
	tx := w.create(userA, made)
	w.run()
	if got := w.want(in.ID, CaptureMatched, false, true); *got.LinkedID != tx.ID || *got.MatchScore != 100 || got.rawUntil == nil {
		t.Fatalf("연결 %+v", got.StoredCapture)
	}
	if now := w.only(); now.Version != tx.Version+1 || now.ReviewState != ReviewConfirmed || *now.MerchantName != "프레시마트" {
		t.Fatalf("거래 %+v", now)
	}
	w.later()
	w.run()
	w.only()
}

// 영수증이 없으면 24시간 뒤에 초안을 만들고, 그 뒤에 온 명세서는 같은 거래에 연결한다.
func TestNoticeThenStatement(t *testing.T) {
	w := newCaptureWorld(t)
	in := w.notice(1200, nil)
	w.send(userA, in)
	w.run()
	w.clock = w.clock.Add(receiptWait - time.Minute)
	w.run()
	w.want(in.ID, CaptureWaiting, false, false)
	w.later()
	w.run()
	w.want(in.ID, CaptureWaiting, true, true)
	draft := w.only()
	if draft.ReviewState != ReviewNeeded || draft.Entries[0].AccountID != w.card || !madeFrom(draft.ID, in.ID) {
		t.Fatalf("초안 %+v", draft)
	}
	row := w.statement(1200, nil)
	w.importRows(userA, row)
	if got := w.want(row.ID, CaptureMatched, false, true); *got.LinkedID != draft.ID || *got.MatchScore != 80 {
		t.Fatalf("명세서 %+v", got.StoredCapture)
	}
	// 사람이 거래를 확인하면 알림도 확인함에서 내려간다.
	if _, err := w.patch(userA, w.only(), TransactionPatch{ReviewState: pointer(ReviewConfirmed)}); err != nil {
		t.Fatal(err)
	}
	w.run()
	w.want(in.ID, CaptureAccepted, false, true)
	w.only()
}

func TestStatementCreatesAtOnce(t *testing.T) {
	w := newCaptureWorld(t)
	first, second := w.statement(500, nil), w.statement(500, nil)
	w.importRows(userA, first, second)
	w.want(first.ID, CaptureWaiting, true, true)
	w.want(second.ID, CaptureWaiting, true, true)
	if len(w.live()) != 2 {
		t.Fatalf("같은 날 같은 금액의 두 줄이 거래 %d건이 됨", len(w.live()))
	}
}

func TestForeignStatement(t *testing.T) {
	foreign := func(w *captureWorld, confirmed bool) Transaction {
		in := w.input(TypeExpense, 48000)
		in.Total.Currency, in.OccurredAt, in.MerchantName = "KRW", noonJST, pointer("프레시마트")
		if !confirmed {
			in.ReviewState = pointer(ReviewNeeded)
		}
		return w.create(userA, in)
	}
	t.Run("확정", func(t *testing.T) {
		for _, confirmed := range []bool{true, false} {
			w := newCaptureWorld(t)
			tx := foreign(w, confirmed)
			if tx.Entries[0].AmountMinor != -6038 {
				t.Fatalf("추정 %+v", tx.Entries)
			}
			row := w.statement(6100, nil)
			w.importRows(userA, row)
			w.want(row.ID, CaptureMatched, false, true)
			got := w.only()
			entry := got.Entries[0]
			if entry.AmountMinor != -6100 || entry.AmountState != AmountFinal || *entry.Original != (money.Money{Minor: -48000, Currency: "KRW"}) ||
				got.Splits[0].BaseJPY != 6100 || got.ReviewState != tx.ReviewState {
				t.Fatalf("확정 %+v", got)
			}
		}
	})
	t.Run("5% 밖", func(t *testing.T) {
		w := newCaptureWorld(t)
		foreign(w, true)
		row := w.statement(6400, nil)
		w.importRows(userA, row)
		if len(w.live()) != 2 {
			t.Fatal("차이가 큰 거래에 연결함")
		}
	})
	t.Run("가게와 카드가 다름", func(t *testing.T) {
		w := newCaptureWorld(t)
		tx := foreign(w, true)
		row := w.statement(6100, func(in *NewCapture) {
			in.MerchantText, in.AccountID, in.OccurredOn, in.OccurredAt = nil, &w.joint, nil, &noonJST
		})
		w.importRows(userA, row)
		w.want(row.ID, CaptureWaiting, true, false)
		got, err := w.app.GetCapture(t.Context(), userA, row.ID)
		if err != nil || len(got.Candidates) != 1 || got.Candidates[0].TransactionID != tx.ID || w.only().Entries[0].AmountMinor != -6038 {
			t.Fatalf("%v 후보 %+v", err, got.Candidates)
		}
	})
	t.Run("현지 금액이 있는 새 거래", func(t *testing.T) {
		w := newCaptureWorld(t)
		w.importRows(userA, w.statement(6100, func(in *NewCapture) { in.Detail = CaptureDetail{LocalMinor: pointer(int64(48000)), LocalCode: "KRW"} }))
		if tx := w.only(); tx.Total != (money.Money{Minor: 48000, Currency: "KRW"}) || tx.Entries[0].AmountMinor != -6100 || tx.Entries[0].AmountState != AmountFinal {
			t.Fatalf("거래 %+v", tx)
		}
	})
}

// 같은 카드에서 10분 안에 같은 금액이 두 번 나오면 사람이 고른다.
func TestRepeatedNotice(t *testing.T) {
	w := newCaptureWorld(t)
	made := w.input(TypeExpense, 150)
	made.OccurredAt, made.MerchantName = noonJST, pointer("프레시마트")
	w.create(userA, made)
	second := noonJST.Add(5 * time.Minute)
	a, b := w.notice(150, nil), w.notice(150, func(in *CaptureInput) { in.OccurredAt = &second })
	w.send(userA, a, b)
	w.later()
	w.run()
	w.want(a.ID, CaptureWaiting, true, false)
	w.want(b.ID, CaptureWaiting, true, false)
	w.only()
}

// 한 거래에는 알림이 하나만 붙는다. 시간이 떨어진 두 번째 결제는 따로 저장한다.
func TestSecondNoticeIsAnotherPayment(t *testing.T) {
	w := newCaptureWorld(t)
	later := noonJST.Add(4 * time.Hour)
	a, b := w.notice(150, nil), w.notice(150, func(in *CaptureInput) { in.OccurredAt = &later })
	w.send(userA, a, b)
	w.later()
	w.run()
	if len(w.live()) != 2 {
		t.Fatalf("거래 %d건", len(w.live()))
	}
}

func TestCancelNotice(t *testing.T) {
	cancel := func(w *captureWorld, kind CaptureKind, minor int64) CaptureInput {
		at := noonJST.Add(time.Hour)
		return w.notice(minor, func(in *CaptureInput) { in.Kind, in.OccurredAt = &kind, &at })
	}
	for name, test := range map[string]struct {
		edit   func(*captureWorld, *Transaction)
		voided bool
	}{
		"자동":     {func(*captureWorld, *Transaction) {}, true},
		"사람이 확인": {func(_ *captureWorld, tx *Transaction) { tx.ReviewState = ReviewConfirmed }, false},
		"영수증":    {func(w *captureWorld, tx *Transaction) { w.links[tx.ID] = []domain.ID{txID(w)} }, false},
		"정산":     {func(_ *captureWorld, tx *Transaction) { tx.Shares[0].SettledJPY = 10 }, false},
	} {
		t.Run(name, func(t *testing.T) {
			w := newCaptureWorld(t)
			made := w.input(TypeExpense, 1200)
			made.OccurredAt, made.MerchantName, made.ReviewState = noonJST, pointer("프레시마트"), pointer(ReviewNeeded)
			tx := w.create(userA, made)
			test.edit(w, &tx)
			w.transactions[tx.ID] = tx
			in := cancel(w, CaptureCancel, 1200)
			w.send(userA, in)
			w.later()
			w.run()
			if test.voided {
				w.want(in.ID, CaptureMatched, false, true)
				if len(w.live()) != 0 {
					t.Fatal("취소하지 않음")
				}
				return
			}
			w.want(in.ID, CaptureWaiting, true, false)
			w.only()
			got, err := w.app.ResolveCapture(t.Context(), userA, in.ID, CaptureResolution{Version: w.records[in.ID].Version, Action: CaptureLink, TransactionID: &tx.ID})
			if err != nil || got.State != CaptureMatched || len(w.live()) != 0 {
				t.Fatalf("직접 취소 %v", err)
			}
		})
	}
	t.Run("기다리는 결제", func(t *testing.T) {
		// 거래가 아직 없는 결제의 취소는 거래가 만들어진 뒤에 처리한다.
		w := newCaptureWorld(t)
		first, in := w.notice(1200, nil), cancel(w, CaptureCancel, 1200)
		w.send(userA, first, in)
		w.run()
		w.clock = w.clock.Add(receiptWait + 2*retryMargin)
		w.run()
		w.later()
		w.run()
		w.want(in.ID, CaptureMatched, false, true)
		w.want(first.ID, CaptureMatched, false, true)
		if len(w.live()) != 0 {
			t.Fatal("취소한 결제가 남음")
		}
	})
	t.Run("정정", func(t *testing.T) {
		w := newCaptureWorld(t)
		made := w.input(TypeExpense, 1200)
		made.OccurredAt, made.MerchantName, made.ReviewState = noonJST, pointer("프레시마트"), pointer(ReviewNeeded)
		w.create(userA, made)
		in := cancel(w, CaptureCorrection, 900)
		w.send(userA, in)
		w.run()
		w.want(in.ID, CaptureWaiting, true, true)
		if tx := w.only(); tx.Total.Minor != 900 || tx.Splits[0].CategoryID != w.food {
			t.Fatalf("정정한 거래 %+v", tx)
		}
		got, err := w.app.ResolveCapture(t.Context(), userA, in.ID, CaptureResolution{Version: w.records[in.ID].Version, Action: CaptureAccept})
		if err != nil || got.State != CaptureAccepted || w.only().ReviewState != ReviewConfirmed {
			t.Fatalf("정정 확인 %v", err)
		}
	})
}

// 정정으로 다시 만든 거래는 원래 거래의 공개 범위를 이어받는다. 공동 계정으로 결제했어도 비공개 거래를 상대에게 보이지 않는다.
func TestCorrectionKeepsAudience(t *testing.T) {
	personal, shared := ScopePersonal, ScopeShared
	for name, test := range map[string]struct {
		original   Visibility
		person     bool // 사람이 확인함에서 정정을 원래 거래에 연결한다
		scope      *Scope
		visibility Visibility
	}{
		"비공개 자동":         {original: VisibilityPrivate, visibility: VisibilityPrivate},
		"비공개 직접":         {original: VisibilityPrivate, person: true, visibility: VisibilityPrivate},
		"비공개 직접 개인":      {original: VisibilityPrivate, person: true, scope: &personal, visibility: VisibilityPrivate},
		"비공개 직접 공동으로 바꿈": {original: VisibilityPrivate, person: true, scope: &shared, visibility: VisibilityShared},
		"공유 자동":          {original: VisibilityShared, visibility: VisibilityShared},
	} {
		t.Run(name, func(t *testing.T) {
			w := newCaptureWorld(t)
			made := w.input(TypeExpense, 1200)
			made.OccurredAt, made.MerchantName, made.ReviewState, made.Visibility = noonJST, pointer("프레시마트"), pointer(ReviewNeeded), &test.original
			if test.person {
				made.ReviewState = pointer(ReviewConfirmed)
			}
			tx := w.create(userA, made)
			if tx.Visibility != test.original {
				t.Fatalf("원래 거래 %s", tx.Visibility)
			}
			at := noonJST.Add(time.Hour)
			in := w.notice(900, func(in *CaptureInput) { in.Kind, in.OccurredAt = pointer(CaptureCorrection), &at })
			w.send(userA, in)
			w.run()
			if test.person {
				_, err := w.app.ResolveCapture(t.Context(), userA, in.ID, CaptureResolution{Version: w.records[in.ID].Version, Action: CaptureLink, TransactionID: &tx.ID, Scope: test.scope})
				if err != nil {
					t.Fatal(err)
				}
			}
			if got := w.only(); got.Total.Minor != 900 || got.Visibility != test.visibility {
				t.Fatalf("정정한 거래 %d, %s", got.Total.Minor, got.Visibility)
			}
		})
	}
}

// 상대에게 준 선물을 정정해도 받은 사람을 유지한다.
func TestCorrectionKeepsBeneficiary(t *testing.T) {
	w := newCaptureWorld(t)
	made := w.input(TypeExpense, 1200)
	made.OccurredAt, made.MerchantName, made.ReviewState, made.BeneficiarySub = noonJST, pointer("프레시마트"), pointer(ReviewNeeded), pointer(userB)
	w.create(userA, made)
	at := noonJST.Add(time.Hour)
	w.send(userA, w.notice(900, func(in *CaptureInput) { in.Kind, in.OccurredAt = pointer(CaptureCorrection), &at }))
	w.run()
	if got := w.only(); got.Total.Minor != 900 || got.BeneficiarySub == nil || *got.BeneficiarySub != userB || got.Scope != ScopePersonal {
		t.Fatalf("정정한 거래 %d, %v, %s", got.Total.Minor, got.BeneficiarySub, got.Scope)
	}
}

// 사람이 확인한 거래의 값은 결제가 바꾸지 않는다. 직접 입력한 가게도 바꾸지 않는다.
func TestPersonKeepsValues(t *testing.T) {
	for _, review := range []ReviewState{ReviewConfirmed, ReviewNeeded} {
		w := newCaptureWorld(t)
		made := w.input(TypeExpense, 1200)
		made.OccurredAt, made.MerchantName, made.ReviewState = noonJST, pointer("내가 쓴 가게"), &review
		tx := w.create(userA, made)
		in := w.notice(1200, func(in *CaptureInput) { in.MerchantText = pointer("다른 표기") })
		w.send(userA, in)
		w.run()
		w.want(in.ID, CaptureMatched, false, true)
		if got := w.only(); *got.MerchantName != "내가 쓴 가게" || got.ReviewState != review || got.OccurredAt != tx.OccurredAt || got.Splits[0].CategoryID != w.food {
			t.Fatalf("%s: %+v", review, got)
		}
	}
}

// 결제로 만든 초안의 가게는 더 정확한 경로의 값으로 바꾼다.
func TestStatementNameReplacesNotice(t *testing.T) {
	w := newCaptureWorld(t)
	in := w.notice(1200, func(in *CaptureInput) { in.MerchantText = pointer("프레시마트신주") })
	w.send(userA, in)
	w.later()
	w.run()
	row := w.statement(1200, func(in *NewCapture) {
		in.OccurredOn, in.OccurredAt, in.MerchantText = nil, &noonJST, pointer("프레시마트신주쿠")
	})
	w.importRows(userA, row)
	w.want(row.ID, CaptureMatched, false, true)
	if got := w.only(); *got.MerchantName != "프레시마트신주쿠" {
		t.Fatalf("가게 %q", *got.MerchantName)
	}
}

func TestPendingBecomesPosted(t *testing.T) {
	w := newCaptureWorld(t)
	made := w.input(TypeExpense, 1200)
	made.OccurredAt, made.MerchantName, made.Status = noonJST, pointer("프레시마트"), pointer(StatusPending)
	tx := w.create(userA, made)
	in := w.notice(1200, nil)
	w.send(userA, in)
	w.run()
	if got := w.only(); got.Status != StatusPosted || len(w.notices) != 1 || w.notices[0].DedupKey != "auto_confirmed:"+tx.ID.String() {
		t.Fatalf("예정 거래 %s, 알림 %d건", got.Status, len(w.notices))
	}
}

func TestPrivateCardInSharedTransaction(t *testing.T) {
	w := newCaptureWorld(t)
	secretCard := w.accounts[w.secret]
	secretCard.Mask = pointer("9999")
	w.accounts[w.secret] = secretCard
	made := w.input(TypeExpense, 1200)
	made.OccurredAt, made.AccountID, made.Visibility, made.MerchantName = noonJST.Add(time.Hour), &w.secret, pointer(VisibilityShared), pointer("프레시마트")
	w.create(userA, made)
	in := w.notice(1200, func(in *CaptureInput) { in.AccountID, in.CardLast4 = nil, pointer("9999") })
	w.send(userA, in)
	w.run()
	w.want(in.ID, CaptureWaiting, false, false)
	got, err := w.app.GetCapture(t.Context(), userA, in.ID)
	// 50 + 같은 날 5 + 가게 10. 카드 끝자리의 15점은 없다.
	if err != nil || len(got.Candidates) != 1 || got.Candidates[0].Score != 65 {
		t.Fatalf("%v 후보 %+v", err, got.Candidates)
	}
}

func TestCaptureTrip(t *testing.T) {
	trip, other := domain.ID{15: 1}, domain.ID{15: 2}
	for name, test := range map[string]struct {
		trips []domain.ID
		code  string
		want  bool
	}{"하나": {[]domain.ID{trip}, "misc", true}, "겹침": {[]domain.ID{trip, other}, "misc", false}, "없음": {nil, "misc", false}, "통신": {[]domain.ID{trip}, "telecom", false}} {
		w := newCaptureWorld(t)
		w.trips = test.trips
		category := w.categories[w.misc]
		id := txID(t)
		category.ID, category.Code = id, test.code
		w.categories[id] = category
		w.rules = []CategoryRule{{Field: RuleMerchant, Value: money.NormalizeMerchant("프레시마트"), CategoryID: id}}
		w.importRows(userA, w.statement(100, nil))
		if got := w.only(); (got.TripID != nil) != test.want {
			t.Errorf("%s: 여행 %v", name, got.TripID)
		}
	}
}

func TestUnreadableNotice(t *testing.T) {
	w := newCaptureWorld(t)
	in := w.notice(0, func(in *CaptureInput) { in.Amount = nil })
	w.send(userA, in)
	w.run()
	w.want(in.ID, CaptureWaiting, true, false)
	_, err := w.app.ResolveCapture(t.Context(), userA, in.ID, CaptureResolution{Version: w.records[in.ID].Version, Action: CaptureAccept})
	if !errors.Is(err, domain.ErrValidation) {
		t.Fatal(err)
	}
}

func TestResolveCapture(t *testing.T) {
	prepare := func(t *testing.T) (*captureWorld, domain.ID) {
		w := newCaptureWorld(t)
		in := w.notice(1200, func(in *CaptureInput) { in.AccountID, in.CardLast4 = nil, pointer("1234") })
		w.send(userA, in)
		w.later()
		w.run()
		if got := w.want(in.ID, CaptureWaiting, true, true); *got.AccountID != w.card {
			t.Fatal("카드 끝자리로 계정을 찾지 못함")
		}
		return w, in.ID
	}
	resolve := func(w *captureWorld, user string, id domain.ID, in CaptureResolution) (Capture, error) {
		if in.Version == 0 {
			in.Version = w.records[id].Version
		}
		return w.app.ResolveCapture(context.Background(), user, id, in)
	}
	t.Run("받기", func(t *testing.T) {
		w, id := prepare(t)
		got, err := resolve(w, userA, id, CaptureResolution{Action: CaptureAccept, AccountID: &w.joint, CategoryID: &w.food, Scope: pointer(ScopePersonal)})
		tx := w.only()
		if err != nil || got.State != CaptureAccepted || tx.ReviewState != ReviewConfirmed || tx.Entries[0].AccountID != w.joint || tx.Splits[0].CategoryID != w.food || tx.Scope != ScopePersonal {
			t.Fatalf("%v %+v", err, tx)
		}
	})
	t.Run("연결", func(t *testing.T) {
		w, id := prepare(t)
		other := w.create(userA, w.input(TypeExpense, 1300))
		got, err := resolve(w, userA, id, CaptureResolution{Action: CaptureLink, TransactionID: &other.ID})
		if tx := w.only(); err != nil || got.State != CaptureMatched || *got.TransactionID != other.ID || tx.ID != other.ID || tx.Total.Minor != 1300 {
			t.Fatalf("%v %+v", err, tx)
		}
		// 잘못 연결했으면 다시 받을 수 있고, 연결했던 거래는 남는다.
		if got, err = resolve(w, userA, id, CaptureResolution{Action: CaptureAccept}); err != nil || got.State != CaptureAccepted || len(w.live()) != 2 {
			t.Fatalf("다시 받기 %v, 거래 %d건", err, len(w.live()))
		}
	})
	t.Run("무시", func(t *testing.T) {
		w, id := prepare(t)
		got, err := resolve(w, userA, id, CaptureResolution{Action: CaptureDismiss})
		if err != nil || got.State != CaptureDismissed || len(w.live()) != 0 {
			t.Fatalf("%v, 거래 %d건", err, len(w.live()))
		}
	})
	t.Run("거절", func(t *testing.T) {
		w, id := prepare(t)
		hidden := w.input(TypeExpense, 1200)
		hidden.Visibility, hidden.AccountID = pointer(VisibilityPrivate), &w.joint
		theirs := w.create(userB, hidden)
		for name, test := range map[string]struct {
			user string
			in   CaptureResolution
			want error
		}{
			"상대의 결제":   {userB, CaptureResolution{Action: CaptureDismiss}, domain.ErrNotFound},
			"상대의 거래":   {userA, CaptureResolution{Action: CaptureLink, TransactionID: &theirs.ID}, domain.ErrNotFound},
			"거래 없는 연결": {userA, CaptureResolution{Action: CaptureLink}, domain.ErrValidation},
			"모르는 처리":   {userA, CaptureResolution{Action: "x"}, domain.ErrValidation},
			"지난 버전":    {userA, CaptureResolution{Action: CaptureDismiss, Version: 99}, domain.ErrVersionConflict},
		} {
			if _, err := resolve(w, test.user, id, test.in); !errors.Is(err, test.want) {
				t.Errorf("%s: %v", name, err)
			}
		}
	})
}

func TestPreviewCaptures(t *testing.T) {
	w := newCaptureWorld(t)
	made := w.input(TypeExpense, 1200)
	made.OccurredAt, made.MerchantName = noonJST, pointer("프레시마트")
	tx := w.create(userA, made)
	saved := w.statement(700, nil)
	w.importRows(userA, saved)
	before := len(w.records)
	same := w.statement(300, nil)
	rows := []NewCapture{w.statement(1200, nil), w.statement(1200, nil), saved, same, same, w.statement(0, func(in *NewCapture) { in.Amount = nil })}
	got, err := w.app.PreviewCaptures(t.Context(), userA, rows)
	if err != nil || len(got) != len(rows) {
		t.Fatal(err)
	}
	for i, want := range []PreviewStatus{PreviewMatched, PreviewNew, PreviewDuplicate, PreviewNew, PreviewDuplicate, PreviewNew} {
		if got[i].Status != want {
			t.Errorf("%d번째 줄 %s", i, got[i].Status)
		}
	}
	if *got[0].TransactionID != tx.ID || len(w.records) != before {
		t.Fatal("미리 보기에서 저장함")
	}
}
