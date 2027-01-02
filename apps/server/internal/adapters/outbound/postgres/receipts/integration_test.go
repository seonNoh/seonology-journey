package receipts_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"log/slog"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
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
	pgmail "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/mailimport"
	pgreceipts "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/mailimport"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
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

// outside는 R2와 모델을 대신한다.
type outside struct {
	objects map[string][]byte
	answers []string
}

func (o *outside) PresignUpload(_ context.Context, request ports.ObjectUpload) (ports.SignedURL, error) {
	return ports.SignedURL{URL: "https://storage.invalid/" + request.Key}, nil
}

func (o *outside) PresignDownload(_ context.Context, key string, _ time.Duration) (ports.SignedURL, error) {
	return ports.SignedURL{URL: "https://storage.invalid/" + key}, nil
}

func (o *outside) GetObjectContent(_ context.Context, key string, _ *ports.ByteRange, _ int64) (ports.ObjectContent, error) {
	return ports.ObjectContent{Bytes: o.objects[key]}, nil
}

func (o *outside) Recognize(context.Context, app.RecognizeInput) (app.Recognition, error) {
	usage := app.Usage{Model: "gemini-flash", PromptTokens: 10, CompletionTokens: 5, CostUSD: "0.00015"}
	if len(o.answers) == 0 {
		return app.Recognition{Usage: usage}, app.ErrRefused
	}
	raw := o.answers[0]
	o.answers = o.answers[1:]
	return app.Recognition{Raw: json.RawMessage(raw), Usage: usage}, nil
}

func (*outside) ReceiptHasPDF([]app.Page) bool   { return false }
func (*outside) ShouldFallback(error, bool) bool { return false }

type fixture struct {
	*app.Service
	store pgreceipts.Store
	db    *postgres.Store
	conn  *pgx.Conn
	outside
	card domain.ID
}

func (f *fixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	_, err := f.conn.Exec(t.Context(), sql, args...)
	must(t, err)
}

func value[T any](t *testing.T, f *fixture, sql string, args ...any) T {
	t.Helper()
	var found T
	must(t, f.conn.QueryRow(t.Context(), sql, args...).Scan(&found))
	return found
}

func open(t *testing.T) *fixture {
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
	f := &fixture{outside: outside{objects: map[string][]byte{}}}
	f.conn, err = pgx.Connect(ctx, dsn)
	must(t, err)
	t.Cleanup(func() { _ = f.conn.Close(context.Background()) })
	f.exec(t, "CREATE EXTENSION postgis; CREATE EXTENSION vector; CREATE EXTENSION pgcrypto")
	f.db, err = postgres.Open(ctx, dsn, migrations.Files)
	must(t, err)
	t.Cleanup(f.db.Close)
	users := postgres.Users{Store: f.db}
	for sub, name := range map[string]domain.Username{alice: domain.UserSeon, bob: domain.UserKkogu} {
		must(t, users.Upsert(ctx, domain.User{Sub: sub, Username: name, DisplayName: string(name), Role: domain.RoleJourneyAdmin, HomeTZ: "Asia/Tokyo", CreatedAt: time.Now()}))
	}
	books := pgledger.Repository{Source: f.db}
	writer := &ledger.Service{Tx: f.db, Settings: books, Accounts: books, Categories: books, Merchants: books, Rules: books, Transactions: books,
		Rates: books, History: books}
	f.store = pgreceipts.Store{Source: f.db}
	f.Service = &app.Service{Tx: f.db, Jobs: pgkit.Jobs{Source: f.db}, Repo: f.store, Trips: f.store, Matches: pgreceipts.MatchStore{Source: f.db},
		Ledger: writer, Merchants: books, Storage: &f.outside, Recognizer: &f.outside, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now: func() time.Time { return time.Date(2026, 12, 21, 3, 0, 0, 0, time.UTC) }}
	account, err := writer.CreateAccount(ctx, alice, ledger.AccountInput{ID: newID(t), Kind: ledger.AccountCreditCard, Name: "card", Currency: "JPY", Mask: ptr("1234")})
	must(t, err)
	f.card = account.ID
	return f
}

func photo(t *testing.T, seed int) []byte {
	t.Helper()
	picture := image.NewGray(image.Rect(0, 0, 90, 160))
	for i := range picture.Pix {
		x, y := i%90, i/90
		picture.Pix[i] = color.Gray{Y: uint8((x*(seed*5+3) + y*(seed*3+7)) % 256)}.Y
	}
	var buffer bytes.Buffer
	must(t, jpeg.Encode(&buffer, picture, nil))
	return buffer.Bytes()
}

type line struct {
	name     string
	quantity string
	amount   int
	category string
}

// answer는 모델의 답이다.
func answer(t *testing.T, number, currency string, lines ...line) string {
	t.Helper()
	total := 0
	items := make([]any, 0, len(lines))
	for _, line := range lines {
		total += line.amount
		items = append(items, map[string]any{"raw": line.name, "ko": nil, "qty": json.Number(line.quantity), "unit_price": nil, "amount": line.amount,
			"discount": nil, "rate": 8, "category": line.category})
	}
	data, err := json.Marshal(map[string]any{"doc_type": "receipt", "receipts": []any{map[string]any{"pages": []int{1}, "lang": "ja", "kind": "sale",
		"merchant": "テスト商店 " + number, "branch": nil, "merchant_ko": "시험", "tel": "03-0000-" + number, "address": nil, "reg_no": nil,
		"issued_date": "2026-12-20", "issued_time": "12:30", "currency": currency, "items": items, "discounts": []any{}, "subtotal": nil,
		"taxes": []any{map[string]any{"rate": 8, "base": total, "tax": nil, "base_includes_tax": true}}, "tax_total": nil, "total": total, "tax_mode": "included",
		"payments":    []any{map[string]any{"method": "credit", "brand": nil, "last4": "1234", "amount": total, "foreign_amount": nil, "foreign_currency": nil}},
		"points_used": nil, "points_earned": 1.5, "receipt_no": number, "approval_no": nil, "people": 2, "handwritten": false, "cut_off": false,
		"unsure": []string{"branch"}, "category": "food.grocery"}}})
	must(t, err)
	return string(data)
}

func (f *fixture) upload(t *testing.T, userSub string, visibility ledger.Visibility, seed int) domain.ID {
	t.Helper()
	data := photo(t, seed)
	sum := sha256.Sum256(data)
	in := app.ScanInput{ID: newID(t), Source: app.SourceCamera, Visibility: &visibility, CapturedAt: ptr(f.Now()), CapturedTZ: ptr("Asia/Tokyo"),
		Location: &domain.Point{Lat: 35.5, Lng: 139.25}, DeviceDraft: json.RawMessage(`{"total":1}`),
		Files: []app.ScanFileInput{{Page: 1, MIMEType: "image/jpeg", ByteSize: int64(len(data)), SHA256Hex: hex.EncodeToString(sum[:])}}}
	created, err := f.CreateScan(t.Context(), userSub, in)
	must(t, err)
	f.objects[created.Scan.Files[0].R2Key] = data
	return in.ID
}

// read는 스캔을 제출하고 등록된 작업을 실행한다.
func (f *fixture) read(t *testing.T, userSub string, id domain.ID, raw string) app.Receipt {
	t.Helper()
	_, err := f.SubmitScan(t.Context(), userSub, id)
	must(t, err)
	f.runJob(t, id, raw)
	scan, err := f.GetScan(t.Context(), userSub, id)
	must(t, err)
	if scan.State != app.ScanDone || len(scan.ReceiptIDs) != 1 {
		t.Fatalf("상태 %s, 영수증 %d장", scan.State, len(scan.ReceiptIDs))
	}
	found, err := f.GetReceipt(t.Context(), userSub, scan.ReceiptIDs[0])
	must(t, err)
	return found
}

func (f *fixture) runJob(t *testing.T, scanID domain.ID, raw string) {
	t.Helper()
	f.answers = []string{raw}
	job := domain.OutboxJob{Attempts: 1, MaxAttempts: 6}
	must(t, f.conn.QueryRow(t.Context(), `SELECT dedup_key,payload,owner_sub FROM outbox_jobs WHERE job_type='receipt.parse' AND payload->>'scan_id'=$1
		ORDER BY id DESC LIMIT 1`, scanID.String()).Scan(&job.DedupKey, &job.Payload, &job.OwnerSub))
	must(t, f.JobHandlers()[app.ParseJob](t.Context(), job))
}

func (f *fixture) confirm(t *testing.T, userSub string, current app.Receipt) app.ConfirmResult {
	t.Helper()
	result, err := f.ConfirmReceipt(t.Context(), userSub, current.ID, app.ConfirmInput{Version: current.Version, SplitByItem: true, AccountID: &f.card})
	must(t, err)
	return result
}

func TestReceiptsIntegration(t *testing.T) {
	f := open(t)
	t.Run("lifecycle", func(t *testing.T) { checkLifecycle(t, f) })
	f.exec(t, "DELETE FROM receipt_scans")
	t.Run("private", func(t *testing.T) { checkPrivate(t, f) })
	f.exec(t, "DELETE FROM receipt_scans")
	t.Run("prices", func(t *testing.T) { checkPrices(t, f) })
	f.exec(t, "DELETE FROM receipt_scans")
	t.Run("stats", func(t *testing.T) { checkStats(t, f) })
	f.exec(t, "DELETE FROM receipt_scans")
	t.Run("booking", func(t *testing.T) { checkBooking(t, f) })
}

func checkLifecycle(t *testing.T, f *fixture) {
	id := f.upload(t, alice, ledger.VisibilityShared, 1)

	// 동시에 제출해도 작업은 하나이다.
	var wait sync.WaitGroup
	failures := make([]error, 4)
	for i := range failures {
		wait.Go(func() { _, failures[i] = f.SubmitScan(context.Background(), alice, id) })
	}
	wait.Wait()
	must(t, errors.Join(failures...))
	if count := value[int](t, f, "SELECT count(*) FROM outbox_jobs WHERE job_type='receipt.parse'"); count != 1 {
		t.Fatalf("receipt.parse 작업 %d건", count)
	}

	got := f.read(t, alice, id, answer(t, "0001", "JPY", line{"牛乳 1000ml", "2", 400, "food.grocery"}, line{"洗剤", "1.250", 300, "living"}))
	scan, err := f.GetScan(t.Context(), bob, id)
	must(t, err)
	if scan.Location == nil || scan.Location.Lat != 35.5 || scan.Location.Lng != 139.25 || string(scan.DeviceDraft) != `{"total": 1}` ||
		scan.Usage.CostUSD != "0.00015" || len(scan.Usage.Calls) != 1 || scan.Files[0].DHash == nil || *scan.Files[0].WidthPX != 90 || scan.Attempts != 1 {
		t.Errorf("스캔을 그대로 읽지 못했습니다: 비용 %s, 시도 %d", scan.Usage.CostUSD, scan.Attempts)
	}
	if text := value[string](t, f, "SELECT dhash::text FROM receipt_files WHERE scan_id=$1", id); text != fmt.Sprintf("%064b", *scan.Files[0].DHash) {
		t.Error("이미지 해시가 다릅니다")
	}
	if got.ReviewState != app.ReviewNeeded || *got.TotalMinor != 700 || *got.IssuedOn != "2026-12-20" || *got.PointsEarned != "1.5" && *got.PointsEarned != "1.50" ||
		*got.People != 2 || !slices.Equal(got.Unsure, []string{"branch"}) || len(got.Taxes) != 1 || len(got.Checks) == 0 || !strings.HasPrefix(got.Images[0].URL, "https://") {
		t.Errorf("영수증을 그대로 읽지 못했습니다: %s %d", got.ReviewState, *got.TotalMinor)
	}
	if first, second := got.Items[0], got.Items[1]; *first.Quantity != "2" || *first.SizeValue != "1000" || *second.Quantity != "1.25" || *first.TaxRate != "8" {
		t.Errorf("품목 숫자 %s %s %s", *first.Quantity, *first.SizeValue, *second.Quantity)
	}
	if got.Suggested.AccountID == nil || *got.Suggested.AccountID != f.card || !same(got.Suggested.CategoryID, got.Items[0].CategoryID) || got.Suggested.Scope != ledger.ScopeShared {
		t.Error("확인 화면의 추천 값이 다릅니다")
	}
	if count := value[int](t, f, "SELECT count(*) FROM outbox_jobs WHERE dedup_key=$1", app.MatchKey(got.ID, got.Version)); count != 1 {
		t.Errorf("receipt.match 작업 %d건", count)
	}

	result := f.confirm(t, bob, got)
	if result.Transaction.Total.Minor != 700 || len(result.Transaction.Splits) != 2 || !slices.Equal(result.Transaction.ReceiptIDs, []domain.ID{got.ID}) ||
		*result.Receipt.ConfirmedBy != bob || !same(result.Receipt.TransactionID, &result.Transaction.ID) {
		t.Fatalf("거래 금액 %d, 분류 %d개", result.Transaction.Total.Minor, len(result.Transaction.Splits))
	}

	// 품목 순서를 바꾸고, 하나를 지우고, 하나를 넣는다.
	kept := result.Receipt.Items[1]
	items := []app.ReceiptItemInput{{ID: &kept.ID, NameRaw: kept.NameRaw, Quantity: kept.Quantity, AmountMinor: 500, CategoryID: kept.CategoryID}, {NameRaw: "袋", AmountMinor: 200}}
	patched, err := f.PatchReceipt(t.Context(), alice, got.ID, app.ReceiptPatch{Version: result.Receipt.Version, Items: &items})
	must(t, err)
	if len(patched.Items) != 2 || patched.Items[0].ID != kept.ID || patched.Items[0].Line != 1 || patched.Version != result.Receipt.Version+1 {
		t.Errorf("고친 품목 %d개", len(patched.Items))
	}
	if value[int](t, f, "SELECT count(*) FROM receipt_corrections WHERE receipt_id=$1 AND field='items' AND before IS NOT NULL AND user_sub=$2", got.ID, alice) != 1 {
		t.Error("고친 값을 기록하지 않았습니다")
	}
	var conflict domain.VersionConflictError
	if _, err := f.PatchReceipt(t.Context(), alice, got.ID, app.ReceiptPatch{Version: got.Version}); !errors.As(err, &conflict) || conflict.CurrentVersion != patched.Version {
		t.Errorf("옛 버전: %v", err)
	}

	// 다시 확정하면 거래를 새로 만들지 않고 분류를 고친다.
	again := f.confirm(t, alice, patched)
	if again.Transaction.ID != result.Transaction.ID || value[int](t, f, "SELECT count(*) FROM ledger_transactions WHERE deleted_at IS NULL") != 1 {
		t.Error("같은 결제를 두 번 저장했습니다")
	}

	// 다시 인식해도 사람이 확정한 값은 그대로이다.
	_, err = f.RetryScan(t.Context(), alice, id)
	must(t, err)
	f.runJob(t, id, answer(t, "9999", "JPY", line{"別の品", "1", 1, "living"}))
	current, err := f.GetReceipt(t.Context(), alice, got.ID)
	must(t, err)
	if *current.TotalMinor != 700 || current.ReviewState != app.ReviewConfirmed || current.Version != again.Receipt.Version {
		t.Errorf("확정한 영수증을 바꿨습니다: %s %d", current.ReviewState, *current.TotalMinor)
	}
	if scan, err = f.GetScan(t.Context(), alice, id); err != nil || scan.Usage.CostUSD != "0.0003" || len(scan.Usage.Calls) != 2 {
		t.Errorf("비용 합계 %s, 오류 %v", scan.Usage.CostUSD, err)
	}

	rejected, err := f.RejectReceipt(t.Context(), alice, got.ID, current.Version)
	must(t, err)
	if rejected.TransactionID != nil || value[int](t, f, "SELECT count(*) FROM ledger_transactions WHERE deleted_at IS NULL") != 0 {
		t.Error("제외한 영수증의 거래가 남았습니다")
	}

	must(t, f.DeleteScan(t.Context(), alice, id))
	for _, err := range []error{second(f.GetScan(t.Context(), alice, id)), second(f.GetReceipt(t.Context(), alice, got.ID)), f.DeleteScan(t.Context(), alice, id)} {
		if !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("지운 스캔: %v", err)
		}
	}
	if value[int](t, f, "SELECT count(*) FROM receipts WHERE id=$1 AND deleted_at IS NOT NULL", got.ID) != 1 {
		t.Error("영수증을 휴지통으로 옮기지 않았습니다")
	}
}

func same[T comparable](a, b *T) bool { return a != nil && b != nil && *a == *b }

func second[T any](_ T, err error) error { return err }

// checkPrivate는 상대의 개인 영수증이 목록, 상세, 중복, 가격 이력에 나오지 않는지 확인한다.
func checkPrivate(t *testing.T, f *fixture) {
	raw := answer(t, "0001", "JPY", line{"牛乳 1000ml", "1", 200, "food.grocery"})
	shared := f.read(t, alice, f.upload(t, alice, ledger.VisibilityShared, 1), raw)
	result := f.confirm(t, alice, shared)
	private, err := f.PatchReceipt(t.Context(), alice, shared.ID, app.ReceiptPatch{Version: result.Receipt.Version, Visibility: ptr(ledger.VisibilityPrivate)})
	must(t, err)
	for table, id := range map[string]domain.ID{"receipt_scans": private.ScanID, "receipts": private.ID, "ledger_transactions": result.Transaction.ID} {
		if got := value[string](t, f, "SELECT visibility FROM "+table+" WHERE id=$1", id); got != "private" {
			t.Errorf("%s의 공개 범위 %s", table, got)
		}
	}

	for name, err := range map[string]error{
		"GetScan":        second(f.GetScan(t.Context(), bob, private.ScanID)),
		"GetReceipt":     second(f.GetReceipt(t.Context(), bob, private.ID)),
		"SubmitScan":     second(f.SubmitScan(t.Context(), bob, private.ScanID)),
		"RetryScan":      second(f.RetryScan(t.Context(), bob, private.ScanID)),
		"DeleteScan":     f.DeleteScan(t.Context(), bob, private.ScanID),
		"PatchReceipt":   second(f.PatchReceipt(t.Context(), bob, private.ID, app.ReceiptPatch{Version: private.Version, People: ports.PatchField[int]{Set: true}})),
		"ConfirmReceipt": second(f.ConfirmReceipt(t.Context(), bob, private.ID, app.ConfirmInput{Version: private.Version})),
		"RejectReceipt":  second(f.RejectReceipt(t.Context(), bob, private.ID, private.Version)),
	} {
		if !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for userSub, want := range map[string]int{alice: 1, bob: 0} {
		page, err := f.ListReceipts(t.Context(), userSub, app.ReceiptQuery{From: ptr(domain.Date("2026-12-20")), To: ptr(domain.Date("2026-12-20"))})
		must(t, err)
		if len(page.Items) != want {
			t.Errorf("%s의 목록 %d건", userSub, len(page.Items))
		}
		scan := f.upload(t, userSub, ledger.VisibilityShared, 1)
		var sums []string
		must(t, f.conn.QueryRow(t.Context(), "SELECT array_agg(sha256_hex) FROM receipt_files WHERE scan_id=$1", scan).Scan(&sums))
		ids, err := f.store.ReceiptsByFile(t.Context(), userSub, sums)
		must(t, err)
		if len(ids) != want {
			t.Errorf("%s에게 보이는 같은 파일 %d건", userSub, len(ids))
		}
	}
	// 같은 파일을 상대가 올려도 개인 영수증과 비교하지 않는다.
	other := f.read(t, bob, f.upload(t, bob, ledger.VisibilityShared, 1), raw)
	if other.ReviewState != app.ReviewNeeded || other.DuplicateOf != nil {
		t.Errorf("상대의 개인 영수증을 알 수 있습니다: %s", other.ReviewState)
	}
	// 사진 한 장에 찍힌 두 영수증 가운데 하나만 개인이면, 상대는 공동 영수증을 사진 없이 본다.
	pair := f.read(t, alice, f.upload(t, alice, ledger.VisibilityShared, 5), answer(t, "0005", "JPY", line{"パン", "1", 180, "food.grocery"}))
	f.exec(t, `INSERT INTO receipts (id,scan_id,seq,pages,owner_sub,visibility,review_state,currency,total_minor)
		SELECT $2,scan_id,2,pages,owner_sub,'private','confirmed','JPY',100 FROM receipts WHERE id=$1`, pair.ID, newID(t))
	for userSub, want := range map[string]int{alice: 1, bob: 0} {
		found, err := f.GetReceipt(t.Context(), userSub, pair.ID)
		must(t, err)
		if len(found.Images) != want {
			t.Errorf("%s에게 보낸 사진 %d장", userSub, len(found.Images))
		}
	}
	// 내 개인 영수증도 가격 이력에는 넣지 않는다.
	prices, err := f.SearchItems(t.Context(), alice, app.PriceQuery{Q: "牛乳"})
	must(t, err)
	if len(prices.Items) != 0 || other.Items[0].LastPrice != nil {
		t.Errorf("개인 영수증의 가격 %d건", len(prices.Items))
	}
	if _, err := f.PatchReceipt(t.Context(), bob, other.ID, app.ReceiptPatch{Version: other.Version, Visibility: ptr(ledger.VisibilityShared)}); err != nil {
		t.Errorf("바뀌지 않은 공개 범위: %v", err)
	}
	if _, err := f.PatchReceipt(t.Context(), alice, other.ID, app.ReceiptPatch{Version: other.Version + 1, Visibility: ptr(ledger.VisibilityPrivate)}); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("상대의 영수증 공개 범위: %v", err)
	}
}

func checkPrices(t *testing.T, f *fixture) {
	f.exec(t, "INSERT INTO fx_rates (rate_date,base,quote,rate,source) VALUES ('2026-12-19','JPY','KRW',9,'manual') ON CONFLICT DO NOTHING")
	first := f.read(t, alice, f.upload(t, alice, ledger.VisibilityShared, 1), answer(t, "0001", "JPY", line{"おいしい牛乳 1000ml", "1", 250, "food.grocery"}, line{"たまご 10個", "1", 300, "food.grocery"}))
	// 확정하지 않은 가격은 쓰지 않는다.
	page, err := f.SearchItems(t.Context(), alice, app.PriceQuery{Q: "牛乳"})
	must(t, err)
	if len(page.Items) != 0 {
		t.Error("확정하지 않은 가격을 보냈습니다")
	}
	f.confirm(t, alice, first)
	next := f.read(t, bob, f.upload(t, bob, ledger.VisibilityShared, 9), answer(t, "0002", "JPY", line{"おいしい牛乳 500ml", "2", 240, "food.grocery"}, line{"牛乳 200g", "1", 90, "food.grocery"}))
	last := next.Items[0].LastPrice
	if last == nil || last.UnitPrice.Minor != 250 || *last.PerUnit != "25" || last.ReceiptID != first.ID || next.Items[1].LastPrice != nil {
		t.Errorf("지난 가격 %+v", last)
	}
	f.confirm(t, bob, next)
	page, err = f.SearchItems(t.Context(), bob, app.PriceQuery{Q: " 牛乳 "})
	must(t, err)
	if len(page.Items) != 2 {
		t.Fatalf("품목 %d개", len(page.Items))
	}
	for _, item := range page.Items {
		if strings.HasPrefix(item.Name, "おいしい") && (len(item.Points) != 2 || *item.Lowest.PerUnit != "24" || item.Lowest.UnitPrice.Minor != 120) {
			t.Errorf("구매 기록 %d건, 최저가 100ml당 %s", len(item.Points), *item.Lowest.PerUnit)
		}
	}
	one := 1
	names := make([]string, 0)
	query := app.PriceQuery{Q: "牛乳", PageRequest: ports.PageRequest{Limit: &one}}
	for {
		page, err := f.SearchItems(t.Context(), bob, query)
		must(t, err)
		names = append(names, page.Items[0].Name)
		if query.Cursor = page.NextCursor; query.Cursor == nil {
			break
		}
	}
	if len(names) != 2 || names[0] == names[1] {
		t.Errorf("쪽마다 읽은 품목 %v", names)
	}
}

func checkStats(t *testing.T, f *fixture) {
	current := f.read(t, alice, f.upload(t, alice, ledger.VisibilityShared, 1), answer(t, "0001", "JPY", line{"牛乳", "1", 200, "food.grocery"}))
	patched, err := f.PatchReceipt(t.Context(), alice, current.ID, app.ReceiptPatch{Version: current.Version, TotalMinor: ptr(int64(210))})
	must(t, err)
	f.confirm(t, alice, patched)
	f.confirm(t, bob, f.read(t, bob, f.upload(t, bob, ledger.VisibilityPrivate, 9), answer(t, "0002", "JPY", line{"パン", "1", 100, "food.grocery"})))
	for _, userSub := range []string{alice, bob} {
		stats, err := f.store.ReviewStats(t.Context(), userSub)
		must(t, err)
		if stats != (app.ReviewStats{Reviewed: 1, TrialWrong: 1, RecentWrong: 1}) {
			t.Errorf("%s의 통계 %+v", userSub, stats)
		}
	}
}

// checkBooking은 메일의 저장, 예약 초안, 카드와의 연결을 실제 SQL로 확인한다.
func checkBooking(t *testing.T, f *fixture) {
	ctx := t.Context()
	mails := pgmail.Store{Source: f.db}
	sub, err := mails.Owner(ctx, "seon")
	must(t, err)
	if _, err := mails.Owner(ctx, "nobody"); sub != alice || !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("사용자 %q, %v", sub, err)
	}
	received := time.Date(2027, 1, 2, 3, 0, 0, 0, time.UTC)
	message := mailimport.NewMessage{ID: newID(t), OwnerSub: alice, Keys: [][]byte{{1}, {2}}, ReceivedAt: received, ExpiresAt: received.AddDate(0, 3, 0)}
	again := mailimport.NewMessage{ID: newID(t), OwnerSub: alice, Keys: [][]byte{{9}, {1}}, ReceivedAt: received, ExpiresAt: received}
	shared := mailimport.NewMessage{ID: newID(t), OwnerSub: bob, Keys: [][]byte{{1}, {2}}, ReceivedAt: received, ExpiresAt: received}
	for _, c := range []struct {
		message mailimport.NewMessage
		want    bool
	}{{message, true}, {message, false}, {again, false}, {shared, true}, {shared, false}} { // 이전 키로 저장한 중복도 찾고, 두 사람이 받은 같은 메일은 따로 저장한다
		if added, err := mails.Create(ctx, c.message); err != nil || added != c.want {
			t.Fatalf("저장 %v, %v", added, err)
		}
	}
	other := mailimport.NewMessage{ID: newID(t), OwnerSub: alice, Keys: [][]byte{{3}}, ReceivedAt: received.Add(-time.Hour), ExpiresAt: received}
	_, err = mails.Create(ctx, other)
	must(t, err)

	trip, day, card := newID(t), newID(t), newID(t)
	f.exec(t, "INSERT INTO trips (id,title,start_date,end_date,timezone,status,created_by,updated_by) VALUES ($1,'시험','2027-02-01','2027-02-03','Asia/Tokyo','planning',$2,$2)", trip, alice)
	f.exec(t, "INSERT INTO trip_days (id,trip_id,day_number,travel_date) VALUES ($1,$2,1,'2027-02-01')", day, trip)
	start := time.Date(2027, 1, 31, 16, 0, 0, 0, time.UTC) // 도쿄의 2월 1일
	found, err := f.store.BookingDay(ctx, trip, start)
	must(t, err)
	if !same(found, &day) {
		t.Errorf("일차 %v", found)
	}
	if found, err = f.store.BookingDay(ctx, trip, start.AddDate(0, 0, -1)); err != nil || found != nil {
		t.Errorf("여행 밖의 일차 %v, %v", found, err)
	}

	draft := domain.VoucherDraft{Category: domain.CategoryLodging, Title: "시험 호텔", BookingRef: ptr("AB-1234"), StartAt: &start, Details: &domain.LodgingDetails{}}
	add := func(mail domain.ID, cancel bool) bool {
		t.Helper()
		added, err := f.AddMailBooking(ctx, alice, app.MailBooking{MailID: mail, Draft: draft, Cancel: cancel})
		must(t, err)
		return added
	}
	last := func() app.Scan {
		t.Helper()
		id := value[domain.ID](t, f, "SELECT id FROM receipt_scans ORDER BY created_at DESC,id DESC LIMIT 1")
		if _, err := f.GetScan(ctx, bob, id); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("상대가 확인하지 않은 메일의 예약을 읽었습니다: %v", err)
		}
		scan, err := f.GetScan(ctx, alice, id)
		must(t, err)
		return scan
	}
	if !add(message.ID, false) || add(message.ID, false) {
		t.Error("같은 메일의 같은 예약을 두 번 저장했습니다")
	}
	if scan := last(); scan.Booking == nil || *scan.BookingAction != app.BookingCreate || *scan.BookingState != app.BookingOpen || !same(scan.SuggestedTripID, &trip) ||
		scan.BookingTarget != nil || !same(scan.MailID, &message.ID) || scan.Booking.MediaID.Valid() {
		t.Errorf("새 예약 %v", scan.BookingAction)
	}
	f.exec(t, `INSERT INTO plan_cards (id,trip_id,day_id,category,title,booking_ref,start_at,cost_amount,cost_currency,details,timezone,created_by,updated_by)
		VALUES ($1,$2,$3,'lodging','옛 이름','ab 1234',$4,1234.50,'JPY','{}','Asia/Tokyo',$5,$5)`, card, trip, day, start, alice)
	if !add(other.ID, true) {
		t.Fatal("취소를 저장하지 않았습니다")
	}
	scan := last()
	if *scan.BookingAction != app.BookingCancel || !same(scan.BookingCardID, &card) || scan.BookingTarget == nil || scan.BookingTarget.Title != "옛 이름" ||
		scan.BookingTarget.Version < 1 || !scan.BookingTarget.StartAt.Equal(start) || *scan.BookingTarget.CostAmount != 123450 {
		t.Errorf("취소할 카드 %+v", scan.BookingTarget)
	}

	outcome := mailimport.Outcome{ID: message.ID, State: mailimport.StateDone, Kind: ptr(mailimport.KindBooking), Subject: &secret.Sealed{Data: []byte("s"), KeyID: "k"},
		Raw: &secret.Sealed{Data: []byte("r"), KeyID: "k"}}
	must(t, f.db.WithinTx(ctx, func(ctx context.Context) error {
		if current, err := mails.Lock(ctx, alice, message.ID); err != nil || current.State != mailimport.StateQueued {
			t.Errorf("처리 전 %s, %v", current.State, err)
		}
		return mails.Finish(ctx, alice, outcome)
	}))
	for user, want := range map[string]int{alice: 2, bob: 1} {
		page, err := mails.List(ctx, user, ports.PageRequest{})
		must(t, err)
		if len(page.Items) != want {
			t.Errorf("%s의 메일 %d통", user, len(page.Items))
		}
		if user == bob && page.Items[0].ID != shared.ID {
			t.Error("상대의 메일이 목록에 있습니다")
		}
		if user == alice && (page.Items[0].ID != message.ID || page.Items[0].SealedSubject == nil || len(page.Items[0].ScanIDs) != 1 || page.Items[1].SealedSubject != nil) {
			t.Error("메일 목록이 다릅니다")
		}
	}
	page, err := mails.List(ctx, alice, ports.PageRequest{Limit: ptr(1)})
	must(t, err)
	page, err = mails.List(ctx, alice, ports.PageRequest{Limit: ptr(1), Cursor: page.NextCursor})
	must(t, err)
	if len(page.Items) != 1 || page.Items[0].ID != other.ID || page.NextCursor != nil {
		t.Error("다음 쪽이 다릅니다")
	}

	// 카드를 지우면 대상이 사라지고, 처리한 초안은 카드의 식별자만 남긴다.
	f.exec(t, "UPDATE plan_cards SET deleted_at=now() WHERE id=$1", card)
	if scan = last(); scan.BookingTarget != nil || !same(scan.BookingCardID, &card) {
		t.Error("지운 카드가 대상으로 남았습니다")
	}
	ids, err := f.store.BookingCards(ctx, alice, "AB1234")
	if err != nil || len(ids) != 0 {
		t.Errorf("지운 카드 %d장, %v", len(ids), err)
	}
}
