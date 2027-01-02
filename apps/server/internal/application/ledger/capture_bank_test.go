package ledger

import (
	"context"
	"errors"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

func (w *captureWorld) bank() domain.ID {
	id := txID(w)
	w.accounts[id] = Account{ID: id, Name: "은행", Kind: AccountBank, Currency: "JPY", Visibility: VisibilityShared}
	return id
}

func (w *captureWorld) transfer(from, to domain.ID, minor int64, edit func(*TransactionInput)) Transaction {
	w.Helper()
	in := w.input(TypeTransfer, minor)
	in.OccurredAt, in.AccountID, in.CategoryID = noonJST, nil, nil
	in.Entries = []EntryInput{{AccountID: from, AmountMinor: -minor}, {AccountID: to, AmountMinor: minor}}
	if edit != nil {
		edit(&in)
	}
	return w.create(userA, in)
}

func (w *captureWorld) resolve(id domain.ID, in CaptureResolution) (Capture, error) {
	in.Version = w.records[id].Version
	return w.app.ResolveCapture(w.Context(), userA, id, in)
}

// candidate는 확인함에 보이는 후보가 want 하나인지 확인한다.
func (w *captureWorld) candidate(id, want domain.ID) {
	w.Helper()
	got, err := w.app.GetCapture(w.Context(), userA, id)
	if err != nil || len(got.Candidates) != 1 || got.Candidates[0].TransactionID != want {
		w.Fatalf("%v 후보 %+v", err, got.Candidates)
	}
}

// 은행의 입금은 급여나 이체일 수 있으므로 환불로 저장하지 않고 사람에게 묻는다.
func TestBankDeposit(t *testing.T) {
	deposit := func(w *captureWorld, bank domain.ID, minor int64, merchant string) domain.ID {
		row := w.statement(minor, func(in *NewCapture) { in.Kind, in.AccountID, in.MerchantText = CaptureRefund, &bank, &merchant })
		w.importRows(userA, row)
		return row.ID
	}
	t.Run("급여", func(t *testing.T) {
		w := newCaptureWorld(t)
		bank := w.bank()
		id := deposit(w, bank, 250000, "급여")
		w.want(id, CaptureWaiting, true, false)
		if len(w.live()) != 0 {
			t.Fatal("입금으로 거래를 만듦")
		}
		if got, err := w.resolve(id, CaptureResolution{Action: CaptureAccept}); err != nil || got.State != CaptureAccepted {
			t.Fatal(err)
		}
		if tx := w.only(); tx.Type != TypeIncome || tx.Splits[0].CategoryID != w.salary || tx.Entries[0].AmountMinor != 250000 {
			t.Fatalf("거래 %s %+v", tx.Type, tx.Entries)
		}
	})
	t.Run("입력한 수입", func(t *testing.T) {
		w := newCaptureWorld(t)
		bank := w.bank()
		in := w.input(TypeIncome, 250000)
		in.OccurredAt, in.AccountID, in.CategoryID = noonJST, &bank, &w.salary
		tx := w.create(userA, in)
		id := deposit(w, bank, 250000, "급여")
		w.want(id, CaptureWaiting, true, false)
		w.only()
		w.candidate(id, tx.ID)
	})
	t.Run("계정 사이의 이체", func(t *testing.T) {
		w := newCaptureWorld(t)
		bank := w.bank()
		tx := w.transfer(w.joint, bank, 30000, nil)
		w.transfer(bank, w.joint, 30000, nil) // 방향이 반대이므로 후보가 아니다
		id := deposit(w, bank, 30000, "이체")
		w.want(id, CaptureWaiting, true, false)
		w.candidate(id, tx.ID)
	})
	t.Run("같은 금액의 환불", func(t *testing.T) {
		w := newCaptureWorld(t)
		bank := w.bank()
		in := w.input(TypeExpense, 5000)
		in.OccurredAt, in.AccountID, in.MerchantName = noonJST, &bank, pointer("프레시마트")
		bought := w.create(userA, in)
		id := deposit(w, bank, 5000, "프레시마트")
		w.want(id, CaptureWaiting, true, false)
		got, err := w.resolve(id, CaptureResolution{Action: CaptureAccept})
		if err != nil {
			t.Fatal(err)
		}
		if tx := w.transactions[*got.TransactionID]; tx.Type != TypeRefund || tx.RefundOf == nil || *tx.RefundOf != bought.ID {
			t.Fatalf("환불 %s %v", tx.Type, tx.RefundOf)
		}
	})
	t.Run("고른 분류", func(t *testing.T) {
		for flow, want := range map[TransactionType]TransactionType{TypeIncome: TypeIncome, TypeExpense: TypeRefund} {
			w := newCaptureWorld(t)
			category := w.food
			if flow == TypeIncome {
				category = w.salary
			}
			id := deposit(w, w.bank(), 5000, "입금")
			if _, err := w.resolve(id, CaptureResolution{Action: CaptureAccept, CategoryID: &category}); err != nil {
				t.Fatal(err)
			}
			if tx := w.only(); tx.Type != want || tx.Splits[0].CategoryID != category {
				t.Errorf("%s 분류를 골랐을 때 %s", flow, tx.Type)
			}
		}
	})
	t.Run("카드의 입금", func(t *testing.T) { // 카드의 입금은 환불이므로 그대로 초안을 만든다
		w := newCaptureWorld(t)
		id := deposit(w, w.card, 5000, "프레시마트")
		w.want(id, CaptureWaiting, true, true)
		if tx := w.only(); tx.Type != TypeRefund {
			t.Fatalf("거래 %s", tx.Type)
		}
	})
}

// 카드 대금의 출금은 카드로 산 지출을 이미 세었으므로 지출로 저장하지 않는다.
func TestBankCardBill(t *testing.T) {
	withdraw := func(w *captureWorld, bank domain.ID, minor int64, merchant string) domain.ID {
		row := w.statement(minor, func(in *NewCapture) { in.AccountID, in.MerchantText = &bank, &merchant })
		w.importRows(userA, row)
		return row.ID
	}
	t.Run("입력한 이체", func(t *testing.T) {
		w := newCaptureWorld(t)
		bank := w.bank()
		tx := w.transfer(bank, w.card, 50000, nil)
		id := withdraw(w, bank, 50000, "출금")
		w.want(id, CaptureWaiting, true, false)
		w.only()
		w.candidate(id, tx.ID)
		got, err := w.resolve(id, CaptureResolution{Action: CaptureLink, TransactionID: &tx.ID})
		if err != nil || got.State != CaptureMatched || w.only().Type != TypeTransfer {
			t.Fatalf("연결 %v", err)
		}
	})
	for name, test := range map[string]struct {
		merchant string
		setup    func(*captureWorld)
		bill     bool
	}{
		"반각 이름":  {"ﾐﾂｲｽﾐﾄﾓｶ-ﾄﾞ (ｶ", nil, true},
		"전각 이름":  {"ラクテンカ－ドサ－ビス", nil, true},
		"한국 카드":  {"현대카드", nil, true},
		"영문 이름":  {"SMBC CARD", nil, true},
		"발급사 이름": {"エポス 7ガツ", func(w *captureWorld) { w.issue("エポス") }, true},
		"카드 대금":  {"コウザフリカエ", func(w *captureWorld) { w.bill("2026-05-08", 50000) }, true},
		"다른 금액":  {"コウザフリカエ", func(w *captureWorld) { w.bill("2026-05-08", 50001) }, false},
		"지난 대금":  {"コウザフリカエ", func(w *captureWorld) { w.bill("2026-04-10", 50000) }, false},
		"공과금":    {"トウキヨウデンリヨク", nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			w := newCaptureWorld(t)
			if test.setup != nil {
				test.setup(w)
			}
			id := withdraw(w, w.bank(), 50000, test.merchant)
			w.want(id, CaptureWaiting, true, !test.bill)
			if test.bill == (len(w.live()) != 0) {
				t.Fatalf("거래 %d건", len(w.live()))
			}
		})
	}
	t.Run("받기", func(t *testing.T) {
		for name, test := range map[string]struct {
			in   func(*captureWorld) CaptureResolution
			want TransactionType
		}{
			"대금의 카드": {func(w *captureWorld) CaptureResolution { return CaptureResolution{} }, TypeTransfer},
			"고른 카드":  {func(w *captureWorld) CaptureResolution { return CaptureResolution{AccountID: &w.card} }, TypeTransfer},
			"고른 분류":  {func(w *captureWorld) CaptureResolution { return CaptureResolution{CategoryID: &w.food} }, TypeExpense},
		} {
			w := newCaptureWorld(t)
			bank := w.bank()
			w.bill("2026-05-08", 50000)
			id := withdraw(w, bank, 50000, "コウザフリカエ")
			in := test.in(w)
			in.Action = CaptureAccept
			if _, err := w.resolve(id, in); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			tx := w.only()
			if tx.Type != test.want || tx.Entries[0].AccountID != bank || tx.Entries[0].AmountMinor != -50000 ||
				tx.Type == TypeTransfer && (tx.Entries[1].AccountID != w.card || tx.Entries[1].AmountMinor != 50000) {
				t.Errorf("%s: %s %+v", name, tx.Type, tx.Entries)
			}
		}
	})
}

func (w *captureWorld) issue(name string) {
	card := w.accounts[w.card]
	card.Issuer = &name
	w.accounts[w.card] = card
}

func (w *captureWorld) bill(due domain.Date, minor int64) {
	w.bills = append(w.bills, CardStatement{ID: txID(w), AccountID: w.card, DueOn: due, BilledMinor: &minor})
}

func TestPreviewBankRows(t *testing.T) {
	w := newCaptureWorld(t)
	bank := w.bank()
	in := w.input(TypeIncome, 250000)
	in.OccurredAt, in.AccountID, in.CategoryID, in.MerchantName = noonJST, &bank, &w.salary, pointer("급여")
	tx := w.create(userA, in)
	rows := []NewCapture{
		w.statement(700, nil),
		w.statement(250000, func(in *NewCapture) {
			in.Kind, in.AccountID, in.MerchantText = CaptureRefund, &bank, pointer("급여")
		}),
		w.statement(900, func(in *NewCapture) { in.AccountID = &bank }),
	}
	got, err := w.app.PreviewCaptures(t.Context(), userA, rows)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Status != PreviewNew || got[1].Status != PreviewMatched || *got[1].TransactionID != tx.ID || got[2].Status != PreviewNew {
		t.Fatalf("미리 보기 %+v", got)
	}
}

// 금액이 다른 부분 환불은 원래 거래를 찾지 못하지만, 같은 카드와 가게의 비공개 지출이 있으면 상대에게 보이지 않아야 한다.
func TestPartialRefundKeepsAudience(t *testing.T) {
	for name, test := range map[string]struct {
		edit func(*captureWorld, *TransactionInput)
		want Visibility
	}{
		"비공개":    {func(*captureWorld, *TransactionInput) {}, VisibilityPrivate},
		"공유":     {func(_ *captureWorld, in *TransactionInput) { in.Visibility = pointer(VisibilityShared) }, VisibilityShared},
		"다른 가게":  {func(_ *captureWorld, in *TransactionInput) { in.MerchantName = pointer("보석 가게") }, VisibilityShared},
		"다른 카드":  {func(w *captureWorld, in *TransactionInput) { in.AccountID = &w.joint }, VisibilityShared},
		"오래된 지출": {func(_ *captureWorld, in *TransactionInput) { in.OccurredAt = noonJST.AddDate(0, 0, -61) }, VisibilityShared},
	} {
		t.Run(name, func(t *testing.T) {
			w := newCaptureWorld(t)
			in := w.input(TypeExpense, 5000)
			in.OccurredAt, in.MerchantName, in.Visibility = noonJST.AddDate(0, 0, -3), pointer("프레시마트"), pointer(VisibilityPrivate)
			test.edit(w, &in)
			bought := w.create(userA, in)
			row := w.statement(1200, func(in *NewCapture) { in.Kind = CaptureRefund })
			w.importRows(userA, row)
			got := w.transactions[*w.want(row.ID, CaptureWaiting, true, true).LinkedID]
			if got.Type != TypeRefund || got.Visibility != test.want || got.RefundOf != nil || got.ID == bought.ID {
				t.Fatalf("환불 %s %s", got.Type, got.Visibility)
			}
		})
	}
	// 사람이 공유를 고르면 그대로 따른다.
	for scope, want := range map[Scope]Visibility{"": VisibilityPrivate, ScopePersonal: VisibilityPrivate, ScopeShared: VisibilityShared} {
		w := newCaptureWorld(t)
		bank := w.bank()
		in := w.input(TypeExpense, 5000)
		in.OccurredAt, in.MerchantName, in.Visibility, in.AccountID = noonJST, pointer("프레시마트"), pointer(VisibilityPrivate), &bank
		w.create(userA, in)
		row := w.statement(1200, func(in *NewCapture) { in.Kind, in.AccountID = CaptureRefund, &bank })
		w.importRows(userA, row)
		resolution := CaptureResolution{Action: CaptureAccept}
		if scope != "" {
			resolution.Scope = &scope
		}
		got, err := w.resolve(row.ID, resolution)
		if err != nil {
			t.Fatal(err)
		}
		if tx := w.transactions[*got.TransactionID]; tx.Type != TypeRefund || tx.Visibility != want {
			t.Errorf("%q: %s %s", scope, tx.Type, tx.Visibility)
		}
	}
}

// 예정 거래를 실제 금액으로 바꿀 수 있을 때만 자동으로 연결한다.
func TestPendingActualAmount(t *testing.T) {
	rule := func(in *TransactionInput, w *captureWorld) {
		in.Status, in.RecurringID, in.RecurringOn = pointer(StatusPending), pointer(txID(w)), pointer(domain.Date("2026-05-10"))
		in.ReviewState = pointer(ReviewAuto)
	}
	t.Run("이체", func(t *testing.T) {
		w := newCaptureWorld(t)
		bank := w.bank()
		tx := w.transfer(bank, w.joint, 1000, func(in *TransactionInput) { rule(in, w) })
		row := w.statement(1080, func(in *NewCapture) { in.Kind, in.AccountID = CaptureTransfer, &bank })
		w.importRows(userA, row)
		w.want(row.ID, CaptureMatched, false, true)
		got := w.only()
		if got.ID != tx.ID || got.Status != StatusPosted || got.Total.Minor != 1080 || got.Entries[0].AmountMinor != -1080 || got.Entries[1].AmountMinor != 1080 {
			t.Fatalf("이체 %s %d %+v", got.Status, got.Total.Minor, got.Entries)
		}
	})
	t.Run("분류가 여럿", func(t *testing.T) {
		w := newCaptureWorld(t)
		in := w.input(TypeExpense, 1000)
		rule(&in, w)
		in.OccurredAt, in.MerchantName, in.CategoryID = noonJST, pointer("프레시마트"), nil
		in.Splits = []SplitInput{{CategoryID: w.food, AmountMinor: 600}, {CategoryID: w.misc, AmountMinor: 400}}
		tx := w.create(userA, in)
		row := w.statement(1080, func(in *NewCapture) { in.OccurredOn, in.OccurredAt = nil, &noonJST })
		w.importRows(userA, row)
		w.want(row.ID, CaptureWaiting, true, false)
		if got := w.only(); got.Status != StatusPending || got.Total.Minor != 1000 {
			t.Fatalf("예정 거래 %s %d", got.Status, got.Total.Minor)
		}
		w.candidate(row.ID, tx.ID)
		// 사람이 고르면 연결한다.
		if got, err := w.resolve(row.ID, CaptureResolution{Action: CaptureLink, TransactionID: &tx.ID}); err != nil || got.State != CaptureMatched {
			t.Fatal(err)
		}
	})
}

// 확인함의 처리와 직접 입력도 자동 연결과 같은 금액을 잠근다.
func TestSameAmountLocks(t *testing.T) {
	yen, won := money.Money{Minor: 6100, Currency: "JPY"}, money.Money{Minor: 48000, Currency: "KRW"}
	locked := func(w *captureWorld, want ...money.Money) {
		w.Helper()
		if len(w.locked) == 0 || len(w.locked[0]) != len(want) {
			w.Fatalf("잠근 금액 %v", w.locked)
		}
		for i := range want {
			if w.locked[0][i] != want[i] {
				w.Fatalf("잠근 금액 %v", w.locked)
			}
		}
	}
	local := func(in *NewCapture) { in.Detail = CaptureDetail{LocalMinor: &won.Minor, LocalCode: won.Currency} }
	w := newCaptureWorld(t)
	row := w.statement(6100, local)
	w.importRows(userA, row)
	locked(w, yen, won)
	for action, count := range map[CaptureAction]int{CaptureAccept: 1, CaptureDismiss: 0} {
		w.locked = nil
		if _, err := w.resolve(row.ID, CaptureResolution{Action: action}); err != nil {
			t.Fatal(err)
		}
		if count == 0 && len(w.locked) != 0 {
			t.Errorf("무시할 때 잠근 금액 %v", w.locked)
		} else if count > 0 {
			locked(w, yen, won)
		}
	}
	w.locked = nil
	in := w.input(TypeExpense, won.Minor)
	in.Total, in.AccountID = won, nil
	in.Entries = []EntryInput{{AccountID: w.card, AmountMinor: -6100, Original: &money.Money{Minor: -won.Minor, Currency: won.Currency}}}
	if _, err := w.service.CreateTransaction(t.Context(), userA, in); err != nil {
		t.Fatal(err)
	}
	locked(w, won, yen)
}

func TestTransitRejectsText(t *testing.T) {
	for name, edit := range map[string]func(*CaptureInput){
		"원문": func(in *CaptureInput) { in.MaskedText = pointer(secret.NewText("0123456789ABCDEF")) },
		"가게": func(in *CaptureInput) { in.MerchantText = pointer("0123456789ABCDEF") },
	} {
		w := newCaptureWorld(t)
		in := w.transit("0123456789abcdef", 1, 210, 0x16)
		edit(&in)
		if _, err := w.app.CreateCaptures(t.Context(), userA, []CaptureInput{in}); !errors.Is(err, domain.ErrValidation) || len(w.records) != 0 {
			t.Errorf("%s: %v, 저장 %d건", name, err, len(w.records))
		}
	}
}

// 자동으로 고칠 수 없는 거래를 만나면 도중에 바꾼 것을 되돌리고 확인함에 올린다. 오류로 끝나면 작업이 계속 다시 실행된다.
func TestRejectedLinkAsksPerson(t *testing.T) {
	for _, reason := range []error{domain.ErrValidation, domain.ErrForbidden} {
		w := newCaptureWorld(t)
		made := w.input(TypeExpense, 1200)
		made.OccurredAt, made.MerchantName = noonJST, pointer("프레시마트")
		tx := w.create(userA, made)
		saved := w.service.TransactionSaved
		w.service.TransactionSaved = func(context.Context, string, Transaction) error { return reason }
		in := w.notice(1200, nil)
		w.send(userA, in)
		w.run()
		w.want(in.ID, CaptureWaiting, true, false)
		if got := w.only(); got.Version != tx.Version {
			t.Errorf("%v: 거래의 version %d", reason, got.Version)
		}
		w.service.TransactionSaved = saved
		w.candidate(in.ID, tx.ID)
	}
	// 그 밖의 오류는 작업이 다시 실행되도록 그대로 반환한다.
	w := newCaptureWorld(t)
	made := w.input(TypeExpense, 1200)
	made.OccurredAt, made.MerchantName = noonJST, pointer("프레시마트")
	w.create(userA, made)
	w.service.TransactionSaved = func(context.Context, string, Transaction) error { return domain.ErrConflict }
	in := w.notice(1200, nil)
	w.send(userA, in)
	if err := w.app.MatchCapture(t.Context(), userA, in.ID); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("오류 %v", err)
	}
}

// 메일은 누구나 보낼 수 있으므로 취소와 정정은 사람이 확인해야 처리한다.
func TestMailCancelAsksPerson(t *testing.T) {
	for _, kind := range []CaptureKind{CaptureCancel, CaptureCorrection} {
		w := newCaptureWorld(t)
		made := w.input(TypeExpense, 1200)
		made.OccurredAt, made.MerchantName, made.ReviewState = noonJST, pointer("프레시마트"), pointer(ReviewNeeded)
		tx := w.create(userA, made)
		at := noonJST.Add(time.Hour)
		row := w.statement(1200, func(in *NewCapture) { in.Source, in.Kind, in.OccurredOn, in.OccurredAt = CaptureEmail, kind, nil, &at })
		w.importRows(userA, row)
		w.later()
		w.run()
		w.want(row.ID, CaptureWaiting, true, false)
		if got := w.only(); got.ID != tx.ID || got.Version != tx.Version {
			t.Fatalf("%s: 거래 %+v", kind, got)
		}
		w.candidate(row.ID, tx.ID)
		if kind == CaptureCorrection {
			continue
		}
		if got, err := w.resolve(row.ID, CaptureResolution{Action: CaptureLink, TransactionID: &tx.ID}); err != nil || got.State != CaptureMatched || len(w.live()) != 0 {
			t.Fatalf("직접 취소 %v", err)
		}
	}
}

func TestPatchAccountTellsAudience(t *testing.T) {
	w := newWorld(t)
	card := w.accounts[w.card]
	card.Name, card.Version = "카드", 1
	w.accounts[w.card] = card
	for _, step := range []struct {
		visibility Visibility
		told       int
	}{{VisibilityPrivate, 1}, {VisibilityPrivate, 1}, {VisibilityBalanceOnly, 2}, {VisibilityShared, 3}} {
		account, err := w.service.PatchAccount(t.Context(), userA, w.card, AccountPatch{Version: w.accounts[w.card].Version, Visibility: &step.visibility})
		if err != nil {
			t.Fatal(err)
		}
		if len(w.audiences) != step.told || w.audiences[step.told-1].Visibility != step.visibility || account.Visibility != step.visibility {
			t.Errorf("%s: 알린 횟수 %d", step.visibility, len(w.audiences))
		}
	}
}
