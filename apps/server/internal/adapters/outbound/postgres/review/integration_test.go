package review_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/go-connections/nat"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres"
	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	pgledger "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/ledger"
	pgreceipts "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/receipts"
	pgreview "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/review"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/receipt"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
	"git.seonology.com/seonology/seonology-journey/apps/server/migrations"
)

const (
	alice = "sub-a"
	bob   = "sub-b"

	postgisImage = "ghcr.io/cloudnative-pg/postgis:17.11-3.7.0-202611091010-standard-trixie"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func ptr[T any](value T) *T { return &value }

func newID(t *testing.T) domain.ID {
	t.Helper()
	id, err := uuid.NewV7()
	must(t, err)
	return domain.ID(id)
}

// fixture는 저장소와, 자료를 직접 넣는 연결이다.
type fixture struct {
	store *postgres.Store
	conn  *pgx.Conn
}

func (f fixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	_, err := f.conn.Exec(t.Context(), sql, args...)
	must(t, err)
}

func open(t *testing.T) fixture {
	t.Helper()
	if os.Getenv("JOURNEY_INTEGRATION") != "1" {
		t.Skip("set JOURNEY_INTEGRATION=1 to start local containers")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	t.Cleanup(cancel)
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image: postgisImage, ExposedPorts: []string{"5432/tcp"}, Entrypoint: []string{"sh", "-ec"},
			Cmd: []string{`bin="$(pg_config --bindir)"
			"$bin/initdb" -D /tmp/journey-pgdata -A trust -U postgres --encoding=UTF8
			printf 'host all all all trust\n' >> /tmp/journey-pgdata/pg_hba.conf
			exec "$bin/postgres" -D /tmp/journey-pgdata -h 0.0.0.0 -c fsync=off`},
			HostConfigModifier: func(config *container.HostConfig) {
				config.PortBindings = nat.PortMap{"5432/tcp": {{HostIP: "127.0.0.1"}}}
				config.Tmpfs = map[string]string{"/tmp": "rw,mode=1777,size=512m"}
			},
			WaitingFor: wait.ForSQL("5432/tcp", "pgx", func(host string, port nat.Port) string {
				return "postgres://postgres@" + net.JoinHostPort(host, port.Port()) + "/postgres?sslmode=disable"
			}).WithStartupTimeout(3 * time.Minute),
		}, Started: true,
	})
	testcontainers.CleanupContainer(t, c)
	must(t, err)
	endpoint, err := c.PortEndpoint(ctx, "5432/tcp", "")
	must(t, err)
	dsn := "postgres://postgres@" + endpoint + "/postgres?sslmode=disable"
	f := fixture{}
	f.conn, err = pgx.Connect(ctx, dsn)
	must(t, err)
	t.Cleanup(func() { _ = f.conn.Close(context.Background()) })
	f.exec(t, "CREATE EXTENSION postgis; CREATE EXTENSION vector; CREATE EXTENSION pgcrypto")
	f.store, err = postgres.Open(ctx, dsn, migrations.Files)
	must(t, err)
	t.Cleanup(f.store.Close)
	users := postgres.Users{Store: f.store}
	for sub, name := range map[string]domain.Username{alice: domain.UserSeon, bob: domain.UserKkogu} {
		must(t, users.Upsert(ctx, domain.User{Sub: sub, Username: name, DisplayName: string(name), Role: domain.RoleJourneyAdmin, HomeTZ: "Asia/Tokyo", CreatedAt: time.Now()}))
	}
	return f
}

// scan은 사진 한 장이 있는 스캔이다. minutes는 마지막으로 바뀐 뒤 지난 시간이다.
func (f fixture) scan(t *testing.T, owner, visibility, state string, minutes int) domain.ID {
	t.Helper()
	id := newID(t)
	f.exec(t, `INSERT INTO receipt_scans (id,source,owner_sub,visibility,state,updated_at)
		VALUES ($1,'web',$2,$3,$4,now()-make_interval(mins=>$5))`, id, owner, visibility, state, minutes)
	f.exec(t, `INSERT INTO receipt_files (id,scan_id,page,r2_key,mime_type,byte_size,sha256_hex,dhash)
		VALUES ($1,$2,1,$3,'image/jpeg',1,$4,$5::bigint::bit(64))`, newID(t), id, "receipts/"+id.String(), sha("a"), int64(-1))
	return id
}

func sha(char string) string {
	var sum []byte
	for range 64 {
		sum = append(sum, char...)
	}
	return string(sum)
}

// receipt는 12월 20일 12시에 1,200엔을 낸 영수증이다.
func (f fixture) receipt(t *testing.T, owner, visibility, state string, transaction *domain.ID) domain.ID {
	t.Helper()
	id := newID(t)
	f.exec(t, `INSERT INTO receipts (id,scan_id,seq,owner_sub,visibility,review_state,transaction_id,merchant_name,merchant_ko,issued_at,issued_tz,issued_on,
			time_known,currency,total_minor,approval_no)
		VALUES ($1,$2,1,$3,$4,$5,$6,'フレッシュマート','프레시마트','2026-12-20T12:00:00+09','Asia/Tokyo','2026-12-20',true,'JPY',1200,'A-1')`,
		id, f.scan(t, owner, visibility, "done", 0), owner, visibility, state, transaction)
	return id
}

func (f fixture) transaction(t *testing.T, owner, visibility, state string) domain.ID {
	t.Helper()
	id := newID(t)
	f.exec(t, `INSERT INTO ledger_transactions (id,type,review_state,occurred_at,occurred_tz,booked_on,total_minor,currency,base_minor_jpy,
			merchant_text,visibility,created_by)
		VALUES ($1,'expense',$2,'2026-12-20T12:01:00+09','Asia/Tokyo','2026-12-20',1200,'JPY',1200,'프레시마트',$3,$4)`, id, state, visibility, owner)
	return id
}

func (f fixture) deadJob(t *testing.T, kind string, owner *string, trip *domain.ID, payload any) domain.ID {
	t.Helper()
	id := newID(t)
	raw, err := json.Marshal(payload)
	must(t, err)
	f.exec(t, `INSERT INTO outbox_jobs (id,job_type,payload,status,attempts,last_error,owner_sub,trip_id)
		VALUES ($1,$2,$3,'dead',6,'PROVIDER_UNAVAILABLE',$4,$5)`, id, kind, raw, owner, trip)
	return id
}

func TestReviewIntegration(t *testing.T) {
	f := open(t)
	t.Run("review", func(t *testing.T) { checkReview(t, f) })
	f.exec(t, "TRUNCATE receipt_scans, ledger_transactions, outbox_jobs CASCADE")
	t.Run("match", func(t *testing.T) { checkMatch(t, f) })
	f.exec(t, "TRUNCATE receipt_scans, ledger_transactions, ledger_accounts, outbox_jobs CASCADE")
	t.Run("split", func(t *testing.T) { checkSplit(t, f) })
}

// checkSplit은 실제 가계부와 영수증 서비스로 거래와 영수증을 합쳤다가 나눈다. 저장할 때마다 DB가 거래의 합 0을 검사한다.
func checkSplit(t *testing.T, f fixture) {
	ctx := t.Context()
	books := pgledger.Repository{Source: f.store}
	writer := &ledger.Service{Tx: f.store, Settings: books, Accounts: books, Categories: books, Merchants: books, Rules: books, Transactions: books}
	store := pgreceipts.Store{Source: f.store}
	targets := pgreceipts.MatchStore{Source: f.store}
	service := &receipts.Service{Tx: f.store, Jobs: pgkit.Jobs{Source: f.store}, Repo: store, Matches: targets, Ledger: writer, Merchants: books, Storage: signer{}}
	matcher := &receipts.Matcher{Tx: f.store, Jobs: pgkit.Jobs{Source: f.store}, Receipts: store, Targets: targets, Transactions: books, Ledger: writer}

	account := newID(t)
	f.exec(t, `INSERT INTO ledger_accounts (id,name,kind,currency,owner_sub) VALUES ($1,'지갑','cash','JPY',$2)`, account, alice)
	var category domain.ID
	must(t, f.conn.QueryRow(ctx, `SELECT id FROM ledger_categories WHERE flow='expense' AND parent_id IS NOT NULL ORDER BY sort_order LIMIT 1`).Scan(&category))
	at := time.Date(2026, 12, 20, 3, 1, 0, 0, time.UTC)
	manual, err := writer.Create(ctx, bob, ledger.TransactionInput{ID: newID(t), Type: ledger.TypeExpense, OccurredAt: at, OccurredTZ: "Asia/Tokyo",
		Total: money.Money{Minor: 1200, Currency: "JPY"}, MerchantName: ptr("프레시마트"), AccountID: &account, CategoryID: &category})
	must(t, err)
	id := f.receipt(t, alice, "shared", "needs_review", nil)
	run := func(version int) {
		t.Helper()
		payload, err := json.Marshal(receipts.MatchPayload{ReceiptID: id, Version: version})
		must(t, err)
		must(t, matcher.JobHandlers()[receipts.MatchJob](ctx, domain.OutboxJob{Payload: payload, OwnerSub: ptr(alice)}))
	}
	totals := func(want int64) {
		t.Helper()
		var count, total int64
		must(t, f.conn.QueryRow(ctx, `SELECT count(*), coalesce(sum(base_minor_jpy),0) FROM ledger_transactions WHERE deleted_at IS NULL`).Scan(&count, &total))
		if count != want || total != want*1200 {
			t.Fatalf("%d transactions, %d yen, want %d transactions", count, total, want)
		}
	}

	// 상대가 적은 공동 지출에 내 영수증이 붙는다.
	run(1)
	merged, err := store.Receipt(ctx, bob, id)
	must(t, err)
	if merged.ReviewState != receipts.ReviewTotalOnly || merged.TransactionID == nil || *merged.TransactionID != manual.ID {
		t.Fatalf("receipt was not linked: %s", merged.ReviewState)
	}
	totals(1)
	linked, err := writer.GetTransaction(ctx, bob, manual.ID)
	must(t, err)
	if linked.Version != manual.Version+1 || !slices.Equal(linked.ReceiptIDs, []domain.ID{id}) {
		t.Fatalf("transaction version %d with %d receipts", linked.Version, len(linked.ReceiptIDs))
	}

	result, err := service.ConfirmReceipt(ctx, alice, id, receipts.ConfirmInput{Version: merged.Version, AccountID: &account, CategoryID: &category})
	must(t, err)
	totals(2)
	left, err := writer.GetTransaction(ctx, bob, manual.ID)
	must(t, err)
	if result.Transaction.ID == manual.ID || !slices.Equal(result.Transaction.ReceiptIDs, []domain.ID{id}) || len(left.ReceiptIDs) != 0 {
		t.Fatal("receipt was not split into its own transaction")
	}
	run(result.Receipt.Version)
	totals(2)
}

type signer struct{ receipts.Storage }

func (signer) PresignDownload(_ context.Context, key string, _ time.Duration) (ports.SignedURL, error) {
	return ports.SignedURL{URL: "https://storage.example/" + key}, nil
}

func checkReview(t *testing.T, f fixture) {
	repo := pgreview.Repository{Source: f.store}
	list := func(sub string, query receipts.ReviewQuery) receipts.ReviewPage {
		t.Helper()
		page, err := repo.ReviewItems(t.Context(), sub, query)
		must(t, err)
		return page
	}
	ids := func(page receipts.ReviewPage) map[domain.ID]receipts.ReviewItem {
		found := map[domain.ID]receipts.ReviewItem{}
		for _, item := range page.Items {
			found[item.ID] = item
		}
		return found
	}
	check := func(page receipts.ReviewPage, receiptCount, failed, transactions int, want ...domain.ID) {
		t.Helper()
		counts := map[receipts.ReviewKind]int{receipts.ReviewReceipt: receiptCount, receipts.ReviewReceiptFailed: failed, receipts.ReviewTransaction: transactions,
			receipts.ReviewBooking: 0, receipts.ReviewCapture: 0, receipts.ReviewVisit: 0, receipts.ReviewCardPlace: 0}
		if !maps.Equal(page.Counts, counts) {
			t.Errorf("counts = %v, want %v", page.Counts, counts)
		}
		found := ids(page)
		for _, id := range want {
			if _, ok := found[id]; !ok {
				t.Errorf("%s is missing", id)
			}
		}
		if len(page.Items) != len(want) {
			t.Errorf("%d items, want %d", len(page.Items), len(want))
		}
	}

	empty := list(alice, receipts.ReviewQuery{})
	check(empty, 0, 0, 0)

	// 두 사람이 함께 보는 항목
	open := f.receipt(t, alice, "shared", "needs_review", nil)
	linked := f.transaction(t, alice, "shared", "needs_review")
	total := f.receipt(t, bob, "shared", "total_only", &linked) // 거래 대신 영수증으로 한 번만 보인다
	failed := f.scan(t, alice, "shared", "failed", 0)
	queued := f.scan(t, alice, "shared", "queued", 11)
	reading := f.scan(t, bob, "shared", "reading", 11)
	transaction := f.transaction(t, bob, "shared", "needs_review")
	f.exec(t, "UPDATE ledger_transactions SET reviewer_sub=$2 WHERE id=$1", transaction, alice)
	system := f.deadJob(t, "fx.fetch", nil, nil, map[string]string{})
	shared := []domain.ID{open, total, failed, queued, reading, transaction, system}

	// 확인할 것이 없는 항목
	f.receipt(t, alice, "shared", "confirmed", nil)
	f.receipt(t, alice, "shared", "duplicate", nil)
	f.receipt(t, alice, "shared", "rejected", nil)
	f.scan(t, alice, "shared", "reading", 9)
	f.scan(t, alice, "shared", "uploading", 60)
	f.transaction(t, alice, "shared", "confirmed")
	f.deadJob(t, "receipt.parse", ptr(alice), nil, map[string]string{"scan_id": reading.String()})
	f.deadJob(t, "calendar.sync_card", ptr(alice), ptr(newID(t)), map[string]string{})
	for table, id := range map[string]domain.ID{"receipts": f.receipt(t, alice, "shared", "needs_review", nil),
		"receipt_scans": f.scan(t, alice, "shared", "failed", 0), "ledger_transactions": f.transaction(t, alice, "shared", "needs_review")} {
		f.exec(t, "UPDATE "+table+" SET deleted_at=now() WHERE id=$1", id)
	}

	// 한 사람만 보는 항목
	secrets := map[string][]domain.ID{}
	for _, sub := range []string{alice, bob} {
		secrets[sub] = []domain.ID{
			f.receipt(t, sub, "private", "needs_review", nil), f.scan(t, sub, "private", "failed", 0), f.scan(t, sub, "private", "queued", 11),
			f.transaction(t, sub, "private", "needs_review"), f.deadJob(t, "push.notify", ptr(sub), nil, map[string]string{}),
		}
	}
	for _, sub := range []string{alice, bob} {
		page := list(sub, receipts.ReviewQuery{})
		check(page, 3, 7, 2, slices.Concat(shared, secrets[sub])...)
		other := secrets[alice]
		if sub == alice {
			other = secrets[bob]
		}
		for _, id := range other {
			if _, ok := ids(page)[id]; ok {
				t.Errorf("%s sees a private item", sub)
			}
		}
	}

	found := ids(list(alice, receipts.ReviewQuery{}))
	if item := found[open]; item.Title != "フレッシュマート" || item.Subtitle == nil || *item.Subtitle != "프레시마트" || item.OccurredAt == nil ||
		item.Amount == nil || *item.Amount != (money.Money{Minor: 1200, Currency: "JPY"}) || item.ImageKey == nil || item.Version != 1 {
		t.Error("receipt item is incomplete")
	}
	if item := found[system]; item.Title != "fx.fetch" || item.Subtitle == nil || *item.Subtitle != "PROVIDER_UNAVAILABLE" || item.ImageKey != nil {
		t.Error("failed job item is incomplete")
	}
	if item := found[transaction]; item.Title != "프레시마트" || item.ReviewerSub == nil || *item.ReviewerSub != alice || item.Amount == nil {
		t.Error("transaction item is incomplete")
	}

	// 한 스캔의 영수증 가운데 하나만 개인이면, 공동 영수증의 사진으로 개인 영수증의 쪽을 주지 않는다.
	mixed := f.receipt(t, alice, "shared", "needs_review", nil)
	f.exec(t, "UPDATE receipt_scans SET visibility='private' WHERE id=(SELECT scan_id FROM receipts WHERE id=$1)", mixed)
	f.exec(t, `INSERT INTO receipt_files (id,scan_id,page,r2_key,mime_type,byte_size,sha256_hex)
		SELECT $2,scan_id,2,'receipts/mixed-2','application/pdf',1,$3 FROM receipts WHERE id=$1`, mixed, newID(t), sha("c"))
	f.exec(t, "UPDATE receipts SET pages='{2}' WHERE id=$1", mixed)
	if item, ok := ids(list(bob, receipts.ReviewQuery{}))[mixed]; !ok || item.ImageKey != nil {
		t.Error("shared receipt exposes another page of the scan")
	}
	// 사진 한 장에 두 영수증이 함께 찍혔으면 상대에게는 사진을 주지 않는다.
	f.exec(t, "UPDATE receipts SET pages='{1}' WHERE id=$1", mixed)
	hidden := newID(t)
	f.exec(t, `INSERT INTO receipts (id,scan_id,seq,owner_sub,visibility,review_state,currency,total_minor)
		SELECT $2,scan_id,2,owner_sub,'private','confirmed','JPY',100 FROM receipts WHERE id=$1`, mixed, hidden)
	for sub, want := range map[string]bool{alice: true, bob: false} {
		if item, ok := ids(list(sub, receipts.ReviewQuery{}))[mixed]; !ok || (item.ImageKey != nil) != want {
			t.Errorf("%s: image of a page shared with a private receipt", sub)
		}
	}
	f.exec(t, "UPDATE receipts SET deleted_at=now() WHERE id IN ($1,$2)", mixed, hidden)

	// 종류를 골라도 건수는 전체이고, 내 항목만 보면 건수도 내 것만 센다.
	kind := receipts.ReviewTransaction
	check(list(alice, receipts.ReviewQuery{Kind: &kind}), 3, 7, 2, transaction, secrets[alice][3])
	check(list(alice, receipts.ReviewQuery{Mine: true}), 2, 5, 2, slices.Concat([]domain.ID{open, failed, queued, transaction}, secrets[alice])...)

	// 쪽을 이어 읽으면 빠지거나 겹치는 항목이 없다. 만든 시각이 같은 항목이 섞여 있어도 같다.
	f.exec(t, "UPDATE receipts SET created_at=date_trunc('hour', now())")
	want := list(alice, receipts.ReviewQuery{}).Items
	var got []receipts.ReviewItem
	query := receipts.ReviewQuery{PageRequest: ports.PageRequest{Limit: ptr(2)}}
	for {
		page := list(alice, query)
		got = append(got, page.Items...)
		if page.NextCursor == nil {
			break
		}
		query.Cursor = page.NextCursor
	}
	if !slices.EqualFunc(got, want, func(a, b receipts.ReviewItem) bool { return a.ID == b.ID }) {
		t.Errorf("pages returned %d items, want %d in the same order", len(got), len(want))
	}
	if _, err := repo.ReviewItems(t.Context(), alice, receipts.ReviewQuery{PageRequest: ports.PageRequest{Cursor: ptr("broken")}}); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("broken cursor = %v", err)
	}
}

func checkMatch(t *testing.T, f fixture) {
	store := pgreceipts.MatchStore{Source: f.store}
	hidden := f.transaction(t, bob, "private", "confirmed")
	target := f.transaction(t, bob, "shared", "confirmed")
	account := newID(t)
	f.exec(t, `INSERT INTO ledger_accounts (id,name,kind,currency,owner_sub,visibility,mask) VALUES ($1,'card','credit_card','JPY',$2,'private','1234')`, account, bob)
	f.exec(t, `WITH entry AS (INSERT INTO ledger_entries (id,transaction_id,account_id,amount_minor,base_minor_jpy) VALUES ($1,$2,$3,-1200,-1200))
		INSERT INTO ledger_splits (id,transaction_id,category_id,amount_minor,currency,base_minor_jpy)
		SELECT $4,$2,id,1200,'JPY',1200 FROM ledger_categories ORDER BY sort_order LIMIT 1`, newID(t), target, account, newID(t))
	secret := f.receipt(t, bob, "private", "confirmed", &hidden)
	shared := f.receipt(t, bob, "shared", "confirmed", &target)
	f.receipt(t, bob, "shared", "rejected", nil)
	f.receipt(t, bob, "shared", "duplicate", nil)

	// 네 단계의 근거를 하나씩만 넣어도 후보가 나온다.
	total := int64(1200)
	for name, fingerprint := range map[string]receipt.Fingerprint{
		"file":       {SHA256: []string{sha("a")}},
		"approval":   {ApprovalNo: "A-1", TotalMinor: &total, Currency: "JPY"},
		"same day":   {IssuedOn: "2026-12-20", TotalMinor: &total, Currency: "JPY"},
		"same photo": {DHash: []uint64{1<<64 - 1 - 0x3f}, TotalMinor: &total, Currency: "JPY"},
		"different":  {SHA256: []string{sha("b")}, DHash: []uint64{1<<64 - 1 - 0x7f}, IssuedOn: "2026-12-21", ApprovalNo: "A-2", TotalMinor: &total, Currency: "JPY"},
	} {
		for sub, want := range map[string][]domain.ID{alice: {shared}, bob: {secret, shared}} {
			if name == "different" {
				want = nil
			}
			found, err := store.DuplicateCandidates(t.Context(), sub, receipts.DuplicateCandidate{ReceiptID: newID(t), Fingerprint: fingerprint})
			must(t, err)
			var got []domain.ID
			for _, candidate := range found {
				got = append(got, candidate.ReceiptID)
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s: %s gets %d duplicate candidates, want %d", name, sub, len(got), len(want))
			}
			if len(found) > 0 && sub == alice {
				own := found[0].Fingerprint
				if own.Minute == nil || *own.Minute != 720 || len(own.DHash) != 1 || own.DHash[0] != 1<<64-1 || found[0].TransactionID == nil || *found[0].TransactionID != target {
					t.Errorf("%s: fingerprint was not read back", name)
				}
			}
		}
	}

	// 공동 영수증이 비공개 거래에 붙어 있으면 상대에게는 거래가 없는 영수증이다.
	f.exec(t, "UPDATE receipts SET transaction_id=$2 WHERE id=$1", shared, hidden)
	found, err := store.DuplicateCandidates(t.Context(), alice, receipts.DuplicateCandidate{ReceiptID: newID(t),
		Fingerprint: receipt.Fingerprint{ApprovalNo: "A-1", TotalMinor: &total, Currency: "JPY"}})
	must(t, err)
	if len(found) != 1 || found[0].TransactionID != nil {
		t.Error("a private transaction ID is returned with a shared receipt")
	}
	f.exec(t, "UPDATE receipts SET transaction_id=$2 WHERE id=ANY($1)", []domain.ID{secret, shared}, target)

	query := receipts.MatchQuery{Total: money.Money{Minor: 1200, Currency: "JPY"}, From: "2026-12-19", To: "2026-12-21"}
	mine, err := store.MatchTargets(t.Context(), alice, query)
	must(t, err)
	if len(mine) != 1 || mine[0].TransactionID != target || mine[0].Last4 != nil || !slices.Equal(mine[0].ReceiptIDs, []domain.ID{shared}) {
		t.Errorf("alice gets %d targets with private data", len(mine))
	}
	theirs, err := store.MatchTargets(t.Context(), bob, query)
	must(t, err)
	if len(theirs) != 2 || theirs[1].Last4 == nil || *theirs[1].Last4 != "1234" || len(theirs[1].ReceiptIDs) != 2 {
		t.Errorf("bob gets %d targets", len(theirs))
	}
	for name, other := range map[string]receipts.MatchQuery{
		"refund":   {Total: money.Money{Minor: -1200, Currency: "JPY"}, From: query.From, To: query.To},
		"currency": {Total: money.Money{Minor: 1200, Currency: "KRW"}, From: query.From, To: query.To},
		"date":     {Total: query.Total, From: "2026-12-21", To: "2026-12-22"},
	} {
		if none, err := store.MatchTargets(t.Context(), bob, other); err != nil || len(none) != 0 {
			t.Errorf("%s: %d targets (%v)", name, len(none), err)
		}
	}
	f.exec(t, "UPDATE ledger_transactions SET type='refund' WHERE id=$1", target)
	query.Total.Minor = -1200
	if refunds, err := store.MatchTargets(t.Context(), alice, query); err != nil || len(refunds) != 1 || refunds[0].Total.Minor != 1200 {
		t.Errorf("%d refunds (%v)", len(refunds), err)
	}
}
