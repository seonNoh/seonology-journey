package ledger

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/notices"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type captureRecord struct {
	StoredCapture
	keys     [][]byte
	sealed   *secret.Sealed
	until    *time.Time
	rawUntil *time.Time
}

// captureWorld는 결제의 저장소를 메모리로 대신한다. 후보의 조건은 SQL과 같은 뜻으로 간단히 쓴다.
type captureWorld struct {
	*txWorld
	app     *Captures
	records map[domain.ID]*captureRecord
	jobs    []kit.Job
	trips   []domain.ID
	notices []notices.Notice
	clock   time.Time
	links   map[domain.ID][]domain.ID // 거래에 붙은 영수증
	daily   domain.ID
	bills   []CardStatement
}

type captureAccounts struct {
	*memory
}

func (a captureAccounts) Accounts(ctx context.Context, userSub string, _ AccountQuery) (ports.Page[Account], error) {
	var ids []domain.ID
	for id := range a.accounts {
		ids = append(ids, id)
	}
	found, err := a.AccountsByID(ctx, userSub, ids)
	var page ports.Page[Account]
	for _, account := range found {
		page.Items = append(page.Items, account)
	}
	return page, err
}

// captureTransactions는 거래에 붙은 결제와 영수증을 함께 읽는다.
type captureTransactions struct {
	*memory
	world *captureWorld
}

func (t captureTransactions) fill(userSub string, tx Transaction) Transaction {
	tx.CaptureIDs, tx.ReceiptIDs = nil, t.world.links[tx.ID]
	for id, record := range t.world.records {
		if record.LinkedID != nil && *record.LinkedID == tx.ID && record.OwnerSub == userSub {
			tx.CaptureIDs = append(tx.CaptureIDs, id)
		}
	}
	return tx
}

func (t captureTransactions) Transaction(ctx context.Context, userSub string, id domain.ID) (Transaction, error) {
	tx, err := t.memory.Transaction(ctx, userSub, id)
	return t.fill(userSub, tx), err
}

func (t captureTransactions) LockTransactions(ctx context.Context, userSub string, ids []domain.ID) ([]Transaction, error) {
	found, err := t.memory.LockTransactions(ctx, userSub, ids)
	for i := range found {
		found[i] = t.fill(userSub, found[i])
	}
	return found, err
}

func newCaptureWorld(t *testing.T) *captureWorld {
	base := newWorld(t)
	w := &captureWorld{txWorld: base, records: map[domain.ID]*captureRecord{}, links: map[domain.ID][]domain.ID{}, clock: time.Date(2026, 5, 10, 3, 1, 0, 0, time.UTC)}
	w.daily = txID(t)
	base.categories[w.daily] = Category{ID: w.daily, Code: codeDailyTransport, Flow: FlowExpense}
	base.service.Accounts, base.service.Transactions = captureAccounts{base.memory}, captureTransactions{base.memory, w}
	box, err := secret.New(bytes.Repeat([]byte{1}, 32), nil)
	if err != nil {
		t.Fatal(err)
	}
	w.app = &Captures{Ledger: base.service, Repo: captureStore{w}, Savepoints: w, Jobs: w, Cipher: box, Hasher: box, Notifier: w, Now: func() time.Time { return w.clock }}
	base.service.TransactionSaved = w.app.TransactionSaved
	card := base.accounts[base.card]
	card.Mask = pointer("1234")
	base.accounts[base.card] = card
	return w
}

func (w *captureWorld) Notify(_ context.Context, notice notices.Notice) (bool, error) {
	w.notices = append(w.notices, notice)
	return true, nil
}

func (w *captureWorld) EnqueueJob(_ context.Context, job kit.Job) (bool, error) {
	if slices.ContainsFunc(w.jobs, func(other kit.Job) bool { return other.DedupKey == job.DedupKey }) {
		return false, nil
	}
	w.jobs = append(w.jobs, job)
	return true, nil
}

func (w *captureWorld) owned(userSub string) []Capture {
	var found []Capture
	for _, record := range w.records {
		if record.OwnerSub == userSub {
			found = append(found, record.Capture)
		}
	}
	return found
}

// captureStore는 CaptureRepo를 구현한다. Captures라는 이름이 겹치므로 따로 둔다.
type captureStore struct{ *captureWorld }

func (s captureStore) Captures(_ context.Context, userSub string, _ CaptureQuery) (ports.Page[Capture], error) {
	return ports.Page[Capture]{Items: s.owned(userSub)}, nil
}

func (w *captureWorld) StoredCapture(_ context.Context, userSub string, id domain.ID) (StoredCapture, error) {
	record := w.records[id]
	if record == nil || record.OwnerSub != userSub {
		return StoredCapture{}, domain.ErrNotFound
	}
	return record.StoredCapture, nil
}

func (w *captureWorld) LockCapture(ctx context.Context, userSub string, id domain.ID) (StoredCapture, error) {
	if w.depth == 0 {
		return StoredCapture{}, errors.New("트랜잭션 밖의 잠금")
	}
	return w.StoredCapture(ctx, userSub, id)
}

func (w *captureWorld) find(key []byte) *captureRecord {
	for _, record := range w.records {
		if bytes.Equal(record.keys[0], key) {
			return record
		}
	}
	return nil
}

func (w *captureWorld) KnownKeys(_ context.Context, _ string, keys [][]byte) (map[string]*domain.ID, error) {
	known := map[string]*domain.ID{}
	for _, key := range keys {
		if record := w.find(key); record != nil {
			known[string(key)] = record.LinkedID
		}
	}
	return known, nil
}

func (w *captureWorld) InsertCaptures(_ context.Context, userSub string, rows []CaptureRow) ([]domain.ID, error) {
	var ids []domain.ID
	for _, row := range rows {
		if w.records[row.ID] != nil || w.find(row.DedupKeys[0]) != nil {
			continue
		}
		w.records[row.ID] = &captureRecord{keys: row.DedupKeys[:1], sealed: row.Sealed, until: row.Until, StoredCapture: StoredCapture{Detail: row.Detail,
			Capture: Capture{ID: row.ID, Source: row.Source, Kind: row.Kind, State: CaptureNew, OwnerSub: userSub, AccountID: row.AccountID, Amount: row.Amount,
				MerchantText: row.MerchantText, OccurredAt: row.OccurredAt, OccurredOn: row.OccurredOn, OccurredTZ: row.OccurredTZ, CardLast4: row.CardLast4,
				CreatedAt: w.clock, Version: 1}}}
		ids = append(ids, row.ID)
	}
	return ids, nil
}

func (w *captureWorld) CapturesByKeys(_ context.Context, userSub string, keys [][]byte) ([]Capture, error) {
	var found []Capture
	for _, key := range keys {
		if record := w.find(key); record != nil && record.OwnerSub == userSub {
			found = append(found, record.Capture)
		}
	}
	return found, nil
}

func (w *captureWorld) SaveMatch(_ context.Context, _ string, v StoredCapture, until *time.Time) (StoredCapture, error) {
	record := w.records[v.ID]
	v.Version = record.Version + 1
	v.TransactionID = v.LinkedID
	record.StoredCapture = v
	if until != nil {
		record.rawUntil = until
	}
	return v, nil
}

// Savepoint는 오류가 나면 거래와 결제를 되돌린다.
func (w *captureWorld) Savepoint(ctx context.Context, run func(context.Context) error) error {
	if w.depth == 0 {
		return errors.New("트랜잭션 밖의 저장 지점")
	}
	transactions, records := maps.Clone(w.transactions), map[domain.ID]captureRecord{}
	for id, record := range w.records {
		records[id] = *record
	}
	jobs, sent := slices.Clone(w.jobs), slices.Clone(w.notices)
	err := run(ctx)
	if err != nil {
		w.transactions, w.jobs, w.notices = transactions, jobs, sent
		for id, record := range records {
			*w.records[id] = record
		}
	}
	return err
}

func (w *captureWorld) CardBills(_ context.Context, _ string, _ domain.ID, amount money.Money, from, to domain.Date) ([]domain.ID, error) {
	var cards []domain.ID
	for _, bill := range w.bills {
		if bill.DueOn >= from && bill.DueOn <= to && *bill.BilledMinor == amount.Minor {
			cards = append(cards, bill.AccountID)
		}
	}
	return cards, nil
}

func (w *captureWorld) PaymentTargets(_ context.Context, userSub string, queries []TargetQuery) ([][]PaymentTarget, error) {
	result := make([][]PaymentTarget, len(queries))
	for i, query := range queries {
		for id, tx := range w.transactions {
			exact := query.Amount == nil || tx.Total == *query.Amount
			near := exact || query.Local != nil && tx.Total == *query.Local || tx.Status == StatusPending && tx.RecurringID != nil && // 규칙의 허용 오차는 10%이다
				tx.Total.Currency == query.Amount.Currency && max(tx.Total.Minor-query.Amount.Minor, query.Amount.Minor-tx.Total.Minor)*10 <= tx.Total.Minor
			target := PaymentTarget{TransactionID: id, OccurredAt: tx.OccurredAt, Timed: true, BookedOn: tx.BookedOn, Total: tx.Total,
				MerchantName: tx.MerchantName, Estimated: !exact}
			for _, entry := range tx.Entries {
				account := w.accounts[entry.AccountID]
				near = near || query.Estimates && query.Local == nil && entry.AmountState == AmountEstimated && money.NearEstimate(query.Amount.Minor, entry.AmountMinor)
				if account.Visibility == VisibilityPrivate && tx.Visibility == VisibilityShared {
					continue
				}
				target.Last4 = account.Mask
				if query.AccountID != nil && entry.AccountID == *query.AccountID && (query.Sign == 0 || entry.AmountMinor == int64(query.Sign)*query.Amount.Minor ||
					tx.Status == StatusPending && (entry.AmountMinor < 0) == (query.Sign < 0)) {
					target.Account = true
				}
			}
			used := false
			for _, record := range w.records {
				if record.LinkedID != nil && *record.LinkedID == id {
					used = used || record.Source == query.Source
					target.Timed = target.Timed && record.OccurredAt != nil
				}
			}
			if near && !used && tx.DeletedAt == nil && tx.Status != StatusVoided && tx.Type == query.Type && tx.BookedOn >= query.From && tx.BookedOn <= query.To &&
				(tx.Visibility == VisibilityShared && !query.Hidden || tx.Visibility == VisibilityPrivate && tx.CreatedBy == userSub) && (query.Exclude == nil || *query.Exclude != id) {
				result[i] = append(result[i], target)
			}
		}
	}
	return result, nil
}

func (w *captureWorld) RepeatTimes(_ context.Context, userSub string, v StoredCapture) ([]time.Time, error) {
	var times []time.Time
	for id, record := range w.records {
		if id != v.ID && record.OwnerSub == userSub && record.Source == v.Source && record.Amount != nil && *record.Amount == *v.Amount && record.OccurredAt != nil {
			times = append(times, *record.OccurredAt)
		}
	}
	return times, nil
}

func (w *captureWorld) LinkedSources(_ context.Context, id domain.ID) ([]CaptureSource, bool, error) {
	var sources []CaptureSource
	timed := false
	for _, record := range w.records {
		if record.LinkedID != nil && *record.LinkedID == id {
			sources = append(sources, record.Source)
			timed = timed || record.OccurredAt != nil
		}
	}
	return sources, timed, nil
}

func (w *captureWorld) WaitingFor(_ context.Context, tx Transaction) ([]CaptureOwner, error) {
	var found []CaptureOwner
	for id, record := range w.records {
		if record.open() && (record.LinkedID != nil && *record.LinkedID == tx.ID || record.LinkedID == nil && record.Amount != nil && *record.Amount == tx.Total) {
			found = append(found, CaptureOwner{id, record.OwnerSub})
		}
	}
	return found, nil
}

func (w *captureWorld) TripsOn(context.Context, string, domain.Date) ([]domain.ID, error) {
	return w.trips, nil
}
func (w *captureWorld) CaptureRules(context.Context, string) ([]CaptureRule, error) { return nil, nil }
func (w *captureWorld) TransitStations(context.Context, string) ([]TransitStation, error) {
	return nil, nil
}
func (w *captureWorld) SaveTransitStation(context.Context, string, TransitStation) error { return nil }

// run은 기한이 된 작업을 남지 않을 때까지 실행한다.
func (w *captureWorld) run() {
	w.Helper()
	for range 50 {
		at := slices.IndexFunc(w.jobs, func(job kit.Job) bool { return job.Payload != nil && !job.RunAt.After(w.clock) })
		if at < 0 {
			return
		}
		job := w.jobs[at]
		w.jobs[at].Payload = nil
		raw, err := json.Marshal(job.Payload)
		if err != nil {
			w.Fatal(err)
		}
		if err := w.app.JobHandlers()[CaptureMatchJob](w.Context(), domain.OutboxJob{Payload: raw, OwnerSub: job.OwnerSub}); err != nil {
			w.Fatal(err)
		}
	}
	w.Fatal("작업이 끝나지 않음")
}

var noonJST = time.Date(2026, 5, 10, 3, 0, 0, 0, time.UTC)

func (w *captureWorld) notice(minor int64, edit func(*CaptureInput)) CaptureInput {
	id := txID(w)
	in := CaptureInput{ID: id, Source: CaptureNotification, AccountID: &w.card, Amount: &money.Money{Minor: minor, Currency: "JPY"},
		MerchantText: pointer("프레시마트"), OccurredAt: &noonJST, DedupKey: strings.Repeat(strings.ReplaceAll(id.String(), "-", ""), 2)}
	if edit != nil {
		edit(&in)
	}
	return in
}

func (w *captureWorld) send(user string, in ...CaptureInput) CaptureBatch {
	w.Helper()
	batch, err := w.app.CreateCaptures(w.Context(), user, in)
	if err != nil {
		w.Fatal(err)
	}
	return batch
}

// statement는 명세서의 한 줄이다.
func (w *captureWorld) statement(minor int64, edit func(*NewCapture)) NewCapture {
	id := txID(w)
	in := NewCapture{ID: id, Source: CaptureCSV, Kind: CapturePayment, AccountID: &w.card, Amount: &money.Money{Minor: minor, Currency: "JPY"},
		MerchantText: pointer("프레시마트"), OccurredOn: pointer(domain.Date("2026-05-10")), DedupKeys: [][]byte{secret.Digest(id.String())}}
	if edit != nil {
		edit(&in)
	}
	return in
}

func (w *captureWorld) importRows(user string, in ...NewCapture) CaptureBatch {
	w.Helper()
	batch, err := w.app.SaveCaptures(w.Context(), user, in)
	if err != nil {
		w.Fatal(err)
	}
	w.run()
	return batch
}

func (w *captureWorld) live() []Transaction {
	var found []Transaction
	for _, tx := range w.transactions {
		if tx.DeletedAt == nil && tx.Status != StatusVoided {
			found = append(found, tx)
		}
	}
	return found
}

func (w *captureWorld) only() Transaction {
	w.Helper()
	found := w.live()
	if len(found) != 1 {
		w.Fatalf("거래 %d건", len(found))
	}
	return found[0]
}

func (w *captureWorld) want(id domain.ID, state CaptureState, review, linked bool) *captureRecord {
	w.Helper()
	got := w.records[id]
	if got.State != state || (got.ReviewAt != nil) != review || (got.LinkedID != nil) != linked {
		w.Fatalf("상태 %s, 확인함 %v, 거래 %v", got.State, got.ReviewAt != nil, got.LinkedID != nil)
	}
	return got
}

func (w *captureWorld) later() { w.clock = w.clock.Add(receiptWait + cancelWait + 2*retryMargin) }

func TestCapturesNeedKeyOnlyForRaw(t *testing.T) {
	for name, box := range map[string]struct {
		cipher secret.Cipher
		hasher secret.Hasher
	}{"없음": {nil, nil}, "빈 키": {new(secret.Box), new(secret.Box)}} {
		w := newCaptureWorld(t)
		w.app.Cipher, w.app.Hasher = box.cipher, box.hasher
		raw := w.notice(100, func(in *CaptureInput) { in.MaskedText = pointer(secret.NewText("원문")) })
		transit := w.transit("0123456789abcdef", 10, 210, 0x16)
		for _, batch := range [][]CaptureInput{{w.notice(100, nil), raw}, {w.notice(100, nil), transit}} {
			if _, err := w.app.CreateCaptures(t.Context(), userA, batch); !errors.Is(err, domain.ErrProviderUnavailable) || len(w.records) != 0 || len(w.jobs) != 0 {
				t.Fatalf("%s: %v, 저장 %d건", name, err, len(w.records))
			}
		}
		if batch := w.send(userA, w.notice(100, nil)); len(batch.Captures) != 1 || batch.Duplicates != 0 {
			t.Fatalf("%s: 원문 없는 결제 %+v", name, batch)
		}
	}
}

func TestCaptureStoresNoSecrets(t *testing.T) {
	w := newCaptureWorld(t)
	const card, number, phone = "0123456789ABCDEF", "4980-1234-5678-9012", "08012345678"
	in := w.notice(1200, func(in *CaptureInput) {
		in.MaskedText = pointer(secret.NewText("카드 " + number + " 2026/05/10 12:00 1,200엔 " + phone))
		in.MerchantText = pointer("가게 " + phone)
		in.Parsed = json.RawMessage(`{"card":"` + number + `","external_id":"` + number + `","local_minor":48000,"local_currency":"KRW"}`)
	})
	ride := w.transit(card, 7, 210, 0x16)
	w.send(userA, in, ride)
	record := w.records[in.ID]
	plain, err := w.app.Cipher.Open("ledger_captures", in.ID, *record.sealed)
	if err != nil || string(plain) != "카드 ****-****-****-**** ****/05/10 12:00 1,200엔 ***********" {
		t.Fatalf("원문 %q, %v", plain, err)
	}
	if got := record.until.Sub(w.clock); got != captureRawDays*24*time.Hour {
		t.Fatalf("보관 기간 %v", got)
	}
	if *record.MerchantText != "가게 ***********" || *record.Detail.LocalMinor != 48000 || record.Detail.LocalCode != "KRW" || record.Detail.ExternalID != "" {
		t.Fatalf("저장한 값 %q %+v", *record.MerchantText, record.Detail)
	}
	stored := w.records[ride.ID]
	detail, err := json.Marshal(stored.Detail)
	if err != nil {
		t.Fatal(err)
	}
	dump := string(detail) + fmt.Sprintf("%+v %+v %x", stored.StoredCapture, ride, stored.keys)
	for _, job := range w.jobs {
		dump += fmt.Sprintf("%+v", job)
	}
	if strings.Contains(strings.ToUpper(dump), card) {
		t.Fatal("카드 번호가 남음")
	}
	if stored.OccurredAt != nil || *stored.OccurredOn != "2026-05-10" || stored.Detail.From == nil || *stored.Detail.BalanceMinor != 1000 {
		t.Fatalf("교통카드 기록 %+v", stored.Detail)
	}
}

func TestMaskDigits(t *testing.T) {
	for value, want := range map[string]string{
		"4980123456789012":            "****************",
		"4980 1234 5678 9012":         "**** **** **** ****",
		"3782-822463-10005":           "****-******-*****",
		"2026-05-10 1234 5678 9012":   "****-**-** **** **** ****",
		"4980１２３４５６７８９０１２":            "****************",
		"2026-05-10 12:34":            "2026-05-10 12:34",
		"2026-05-10 12 34 56":         "2026-05-10 12 34 56",
		"12,345,678円 2026年5月10日":      "12,345,678円 2026年5月10日",
		"세븐일레븐 1234":                  "세븐일레븐 1234",
		"090-1234-5678":               "***-****-****",
		"利用日：2026/05/10 12:34 末尾1234": "利用日：2026/05/10 12:34 末尾1234",
	} {
		if got := maskDigits(value); got != want {
			t.Errorf("%q: %q", value, got)
		}
	}
}

func TestCaptureDuplicates(t *testing.T) {
	w := newCaptureWorld(t)
	in := w.notice(1200, nil)
	w.send(userA, in)
	again := in
	again.ID = txID(t)
	batch := w.send(userA, again, in)
	if batch.Duplicates != 2 || len(w.records) != 1 || batch.Captures[0].ID != in.ID {
		t.Fatalf("다시 보낸 결제 %+v, 저장 %d건", batch, len(w.records))
	}
	// 알림의 키는 소유자마다 다르다.
	if batch := w.send(userB, CaptureInput{ID: txID(t), Source: CaptureNotification, DedupKey: in.DedupKey}); batch.Duplicates != 0 {
		t.Fatal("다른 사람의 알림을 중복으로 봄")
	}
	// 다른 결제와 ID만 같으면 조용히 버리지 않는다.
	clash := w.notice(500, func(other *CaptureInput) { other.ID = in.ID })
	if _, err := w.app.CreateCaptures(t.Context(), userA, []CaptureInput{clash}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("같은 ID %v", err)
	}
}

func TestCreateCapturesRejects(t *testing.T) {
	for name, edit := range map[string]func(*captureWorld, *CaptureInput){
		"중복 키":     func(_ *captureWorld, in *CaptureInput) { in.DedupKey = "ABC" },
		"수집 경로":    func(_ *captureWorld, in *CaptureInput) { in.Source = CaptureCSV },
		"기록 없는 카드": func(_ *captureWorld, in *CaptureInput) { in.Source = CaptureNFC },
		"종류":       func(_ *captureWorld, in *CaptureInput) { in.Kind = pointer(CaptureKind("x")) },
		"없는 계정":    func(w *captureWorld, in *CaptureInput) { in.AccountID = pointer(txID(w)) },
		"음수 금액":    func(_ *captureWorld, in *CaptureInput) { in.Amount.Minor = -1 },
		"통화":       func(_ *captureWorld, in *CaptureInput) { in.Amount.Currency = "XXX" },
		"시간대":      func(_ *captureWorld, in *CaptureInput) { in.OccurredTZ = pointer("Local") },
		"끝자리":      func(_ *captureWorld, in *CaptureInput) { in.CardLast4 = pointer("12345") },
		"카드 번호 형식": func(w *captureWorld, in *CaptureInput) { *in = w.transit("123", 1, 210, 0x16) },
		"역 번호": func(w *captureWorld, in *CaptureInput) {
			*in = w.transit("0123456789abcdef", 1, 210, 0x16)
			in.Transit.From.Line = 256
		},
		"날짜 없는 기록": func(w *captureWorld, in *CaptureInput) {
			*in = w.transit("0123456789abcdef", 1, 210, 0x16)
			in.OccurredOn = nil
		},
	} {
		w := newCaptureWorld(t)
		in := w.notice(100, nil)
		edit(w, &in)
		if _, err := w.app.CreateCaptures(t.Context(), userA, []CaptureInput{in}); !errors.Is(err, domain.ErrValidation) || len(w.records) != 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
	w := newCaptureWorld(t)
	if _, err := w.app.CreateCaptures(t.Context(), userB, []CaptureInput{w.notice(1, func(in *CaptureInput) { in.AccountID = &w.partial })}); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("잔액만 공개한 상대의 계정: %v", err)
	}
	if _, err := w.app.CreateCaptures(t.Context(), userA, make([]CaptureInput, maxCaptures+1)); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("너무 많은 결제: %v", err)
	}
}
