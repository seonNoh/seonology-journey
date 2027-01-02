package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres"
	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	pgledger "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/household"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/mailimport"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/notices"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/syncer"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
	"git.seonology.com/seonology/seonology-journey/apps/server/migrations"
)

// 6단계의 종단 간 시험이다. 운영과 같은 조립으로 띄운 서버, 키가 없는 서버, 시계를 바꿀 수 있는 서비스로 나누어 확인한다.
func TestS6Integration(t *testing.T) {
	t.Run("서버", checkS6Server)
	t.Run("키가 없는 서버", checkS6WithoutKeys)
	t.Run("시각", checkS6Clock)
}

// 로그와 상대의 기기에 나오면 안 되는 값이다. 다른 숫자나 식별자와 우연히 같지 않게 정했다.
const (
	s6IDm          = "01FE23DC45BA6789"
	s6Raw          = "비밀 원문 架空カフェ"
	s6CafeMinor    = 271828
	s6MarketMinor  = 314159
	s6CancelMinor  = 161803
	s6OldMinor     = 577215
	s6FixedMinor   = 577216
	s6PrivateMinor = 141421
	s6BudgetMinor  = 86602
	s6MailMinor    = 173205
)

var s6Hidden = []string{s6IDm, strings.ToLower(s6IDm), s6Raw, "架空カフェ", "架空市場", "架空取消", "架空訂正", "架空電器", "시험 메일 제목", "ZX-90210",
	"架空書店", "비밀 통장", "271828", "314159", "161803", "577215", "577216", "141421", "86602", "173205", "271,828", "173,205"}

// s6Fixture는 암호화 키, 메일함, 휴대폰 알림을 모두 설정한 서버이다.
type s6Fixture struct {
	*bookFixture
	box     *fakeMailbox
	phone   *fakePhone
	logFile string
}

func (f *s6Fixture) with(t *testing.T) *s6Fixture {
	copied := *f
	copied.bookFixture = f.bookFixture.with(t)
	return &copied
}

func checkS6Server(t *testing.T) {
	_ = integrationContext(t)
	f := &s6Fixture{box: &fakeMailbox{mails: map[string]fakeMail{}}, phone: &fakePhone{}, logFile: filepath.Join(t.TempDir(), "server.log")}
	mail := httptest.NewServer(f.box)
	t.Cleanup(mail.Close)
	key := make([]byte, 32)
	_, err := rand.Read(key)
	must(t, err)
	phone := fcmServer{Server: httptest.NewServer(f.phone)}
	t.Cleanup(phone.Close)
	f.bookFixture = newBookFixture(t, append(phone.settings(t), serverLogSetting+f.logFile,
		"JOURNEY_LEDGER_ENC_KEY="+base64.StdEncoding.EncodeToString(key),
		"JOURNEY_MAIL_JMAP_URL="+mail.URL+"/.well-known/jmap", "JOURNEY_MAIL_USERNAME=inbox", "JOURNEY_MAIL_PASSWORD=fixture",
		"JOURNEY_MAIL_AUTHSERV_ID=mx.journey.test", "JOURNEY_MAIL_ALLOWED_SENDERS=one@home.example=seon,two@home.example=kkogu")...)
	f.alice.request("POST", "/api/v1/push/devices", object{"provider": "fcm", "token": "phone"}, 201, nil)
	for _, check := range []struct {
		name string
		run  func(*testing.T, *s6Fixture)
	}{
		{"정기 지출과 카드 대금", checkPlansServer},
		{"결제 알림과 명세서의 동시 저장", checkCaptureAndStatement},
		{"영수증과 결제 초안", checkReceiptOverDraft},
		{"취소와 정정", checkCancelAndCorrection},
		{"교통카드", checkTransit},
		{"명세서", checkImports},
		{"메일", checkMail},
		{"예산 알림", checkBudgetNotice},
		{"가계 현황의 공개 범위", checkHouseholdAudience},
		{"동기화", checkS6Sync},
	} {
		if !t.Run(check.name, func(t *testing.T) { check.run(t, f.with(t)) }) {
			f.reportJobs(t)
		}
	}
	f.checkBooks(t, 10)
	if dead := f.count(t, "outbox_jobs WHERE status='dead' OR last_error IS NOT NULL"); dead != 0 {
		f.reportJobs(t)
		t.Errorf("실패한 작업 %d건", dead)
	}
	f.checkLog(t)
}

// reportJobs는 끝나지 않은 작업과 이유를 시험의 출력에 남긴다.
func (f *s6Fixture) reportJobs(t *testing.T) {
	t.Helper()
	rows, err := f.db.Query(f.alice.ctx, "SELECT job_type||' '||status||' '||attempts||' '||coalesce(last_error,'') FROM outbox_jobs WHERE status<>'done' OR last_error IS NOT NULL")
	must(t, err)
	jobs, err := pgx.CollectRows(rows, pgx.RowTo[string])
	must(t, err)
	for _, job := range jobs {
		t.Log(job)
	}
}

// checkLog는 서버가 남긴 모든 로그에 금액, 가게, 원문, 카드 번호가 없는지 확인한다.
func (f *s6Fixture) checkLog(t *testing.T) {
	t.Helper()
	raw, err := os.ReadFile(f.logFile)
	must(t, err)
	if !bytes.Contains(raw, []byte("mail rejected")) {
		t.Fatalf("로그 %d바이트에 메일 거절 기록이 없습니다", len(raw))
	}
	for _, hidden := range s6Hidden {
		if n := bytes.Count(raw, []byte(hidden)); n != 0 {
			t.Errorf("로그에 %q가 %d번 있습니다", hidden, n)
		}
	}
	t.Logf("로그 %d바이트, 금지한 값 %d개 0건", len(raw), len(s6Hidden))
}

// job은 예약 작업을 지금 실행하고 끝날 때까지 기다린다.
func (f *s6Fixture) job(t *testing.T, kind string) {
	t.Helper()
	id := newFixtureID(t)
	f.exec(t, "INSERT INTO outbox_jobs (id,job_type,dedup_key,payload) VALUES ($1::uuid,$2,$2||':'||$1::uuid::text,'{}')", id, kind)
	eventually(t, func() bool { return f.count(t, "outbox_jobs WHERE id=$1 AND status='done'", id) == 1 })
}

// idle은 지금 실행할 수 있는 작업을 모두 마칠 때까지 기다린다.
func (f *s6Fixture) idle(t *testing.T, kinds ...string) {
	t.Helper()
	eventually(t, func() bool {
		return f.count(t, "outbox_jobs WHERE job_type=ANY($1) AND status IN ('queued','running') AND (status='running' OR next_run_at<=now())", kinds) == 0
	})
}

// waitOver는 영수증을 기다리는 24시간이 지난 것으로 바꾸고 결제를 다시 처리하게 한다.
func (f *s6Fixture) waitOver(t *testing.T, id string) {
	t.Helper()
	f.idle(t, ledger.CaptureMatchJob)
	f.exec(t, "UPDATE ledger_captures SET created_at=created_at-interval '26 hours' WHERE id=$1", id)
	f.exec(t, "UPDATE outbox_jobs SET next_run_at=now() WHERE job_type='capture.match' AND status='queued' AND payload->>'capture_id'=$1", id)
	f.idle(t, ledger.CaptureMatchJob)
}

func (f *s6Fixture) capture(api apiClient, id string) gen.Capture {
	api.t.Helper()
	var capture gen.Capture
	api.request("GET", "/api/v1/ledger/captures/"+id, nil, 200, &capture)
	return capture
}

func (f *s6Fixture) transaction(api apiClient, id gen.ID) gen.Transaction {
	api.t.Helper()
	var tx gen.Transaction
	api.request("GET", "/api/v1/ledger/transactions/"+id.String(), nil, 200, &tx)
	return tx
}

func deviceDedup(t *testing.T) string {
	t.Helper()
	key := make([]byte, 32)
	_, err := rand.Read(key)
	must(t, err)
	return hex.EncodeToString(key)
}

// noticed는 휴대폰이 읽은 결제 알림이다.
func (f *s6Fixture) noticed(t *testing.T, minor int64, merchant string, at time.Time, changes ...object) object {
	t.Helper()
	return merged(object{"id": newFixtureID(t), "source": "notification", "kind": "payment", "dedup_key": deviceDedup(t), "amount": amount(minor, "JPY"),
		"merchant_text": merchant, "occurred_at": at, "occurred_tz": "Asia/Tokyo", "card_last4": "1234", "masked_text": s6Raw + " " + merchant}, changes...)
}

func (f *s6Fixture) collect(api apiClient, captures ...object) gen.CaptureBatchResult {
	api.t.Helper()
	var batch gen.CaptureBatchResult
	api.request("POST", "/api/v1/ledger/captures", object{"captures": captures}, 200, &batch)
	return batch
}

func raw(t *testing.T, api apiClient, path string) string {
	t.Helper()
	status, body := api.send(t, "GET", path, nil, nil)
	if status != 200 {
		t.Fatalf("GET %s: %d %s", path, status, body)
	}
	return string(body)
}

func checkPlansServer(t *testing.T, f *s6Fixture) {
	bank := f.account(f.alice, "생활비 통장", "bank", "JPY", object{"opening_minor": 500000, "opening_on": f.today()})
	var rule gen.RecurringRule
	f.alice.request("POST", "/api/v1/ledger/recurring", object{"id": newFixtureID(t), "name": "시험 통신비", "type": "expense",
		"rrule": "FREQ=MONTHLY;BYMONTHDAY=" + f.now.Format("2"), "account_id": bank.Id, "category_id": f.categories["telecom"], "amount": amount(4321, "JPY")}, 201, &rule)
	if got := value(rule.NextOn); got.String() != f.today() {
		t.Fatalf("첫 예정일 %s", got)
	}
	f.job(t, ledger.RecurringJob)
	f.job(t, ledger.RecurringJob)
	if n := f.count(t, "ledger_transactions WHERE recurring_id=$1", rule.Id.String()); n != 1 {
		t.Fatalf("같은 회차의 거래 %d건", n)
	}
	var page gen.RecurringRulePage
	f.bob.request("GET", "/api/v1/ledger/recurring", nil, 200, &page)
	occurrence := object{"version": page.Items[0].Version, "action": "confirm", "due_on": f.today()}
	var done gen.RecurringOccurrence
	f.bob.request("POST", "/api/v1/ledger/recurring/"+rule.Id.String()+"/occurrences", occurrence, 200, &done)
	if tx := value(done.Transaction); tx.Status != "posted" || tx.Total.Minor != 4321 {
		t.Errorf("확정한 회차 %s %d", tx.Status, tx.Total.Minor)
	}
	occurrence["version"] = done.Rule.Version
	f.alice.request("POST", "/api/v1/ledger/recurring/"+rule.Id.String()+"/occurrences", occurrence, 409, nil)

	card := f.account(f.alice, "할부 카드", "credit_card", "JPY", object{"closing_day": 15, "payment_day": 10, "payment_month_offset": 1, "settle_account_id": bank.Id})
	due := time.Date(f.now.Year(), f.now.Month()+2, 10, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
	bought := create(f.alice, f.expense(t, card.Id, "living", 10000, "JPY", object{"installment": object{"count": 3, "fee_minor": 300, "first_due": due}}))
	if terms := value(bought.Installment); terms.Count != 3 || terms.FirstDue.String() != due {
		t.Errorf("저장한 할부 %+v", terms)
	}
	var principal, charges int
	must(t, f.db.QueryRow(f.alice.ctx, `SELECT sum(c.principal_minor),count(*) FROM installment_charges c INNER JOIN installment_plans p ON p.id=c.plan_id
		WHERE p.purchase_transaction_id=$1`, bought.Id.String()).Scan(&principal, &charges))
	if principal != 10000 || charges != 3 {
		t.Errorf("회차 %d건의 원금 합 %d", charges, principal)
	}
	f.job(t, ledger.StatementsJob)
	var statements gen.CardStatementPage
	f.bob.request("GET", "/api/v1/ledger/statements?account="+card.Id.String(), nil, 200, &statements)
	if len(statements.Items) == 0 {
		t.Error("카드 대금이 없습니다")
	}

	// 사람이 입력한 잔액은 계산한 값으로 바꾸지 않고, 다시 실행해도 행이 늘지 않는다.
	f.exec(t, "INSERT INTO balance_snapshots (account_id,on_date,balance_minor,base_minor_jpy,source) VALUES ($1,$2::text::date,7,7,'user')", bank.Id.String(), f.today())
	f.job(t, ledger.SnapshotJob)
	rows := f.count(t, "balance_snapshots")
	f.job(t, ledger.SnapshotJob)
	if again := f.count(t, "balance_snapshots"); rows < 2 || again != rows {
		t.Errorf("잔액 기록 %d건, 다시 실행한 뒤 %d건", rows, again)
	}
	if f.count(t, "balance_snapshots WHERE account_id=$1 AND source='user' AND balance_minor=7", bank.Id.String()) != 1 {
		t.Error("사람이 입력한 잔액을 바꿨습니다")
	}

	var goal gen.SavingsGoal
	f.alice.request("POST", "/api/v1/ledger/goals", object{"id": newFixtureID(t), "name": "여행 적금", "target": amount(100000, "JPY")}, 201, &goal)
	f.bob.request("POST", "/api/v1/ledger/goals/"+goal.Id.String()+"/entries", object{"id": newFixtureID(t), "amount_minor": 12000, "added_on": f.today()}, 201, &goal)
	if goal.SavedMinor != 12000 {
		t.Errorf("모은 금액 %d", goal.SavedMinor)
	}
}

const paypayHeader = "取引日,出金金額（円）,入金金額（円）,海外出金金額,通貨,変換レート（円）,利用国,取引内容,取引先,取引方法,支払い区分,利用者,取引番号\n"

// preview는 명세서를 올려 상태와 본문을 받는다. 여러 고루틴에서 불러도 된다.
func (f *s6Fixture) preview(t *testing.T, api apiClient, account gen.ID, file []byte) (int, gen.ImportPreview) {
	t.Helper()
	var form bytes.Buffer
	writer := multipart.NewWriter(&form)
	must(t, writer.WriteField("account_id", account.String()))
	part, err := writer.CreateFormFile("file", "statement.csv")
	must(t, err)
	_, err = part.Write(file)
	must(t, cmp.Or(err, writer.Close()))
	req, err := http.NewRequestWithContext(api.ctx, http.MethodPost, api.addr+"/api/v1/ledger/imports:preview", &form)
	must(t, err)
	req.Header.Set("Authorization", "Bearer "+api.token)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	must(t, err)
	defer func() { _ = resp.Body.Close() }()
	var preview gen.ImportPreview
	if resp.StatusCode == http.StatusOK {
		must(t, json.NewDecoder(resp.Body).Decode(&preview))
	}
	return resp.StatusCode, preview
}

// 같은 결제의 알림과 명세서를 동시에 저장해도 거래는 하나이다.
func checkCaptureAndStatement(t *testing.T, f *s6Fixture) {
	card := f.account(f.alice, "시험 카드", "credit_card", "JPY", object{"mask": "1234"})
	line := f.now.Format("2006/01/02 15:04:05") + fmt.Sprintf(",%d,-,-,-,-,-,支払い,架空カフェ,PayPay残高,-,-,80000000000000000001\n", s6CafeMinor)
	status, preview := f.preview(t, f.alice, card.Id, []byte(paypayHeader+line))
	if status != 200 || preview.NewCount != 1 || preview.ProfileId.IsNull() {
		t.Fatalf("미리 보기 %d, 새 줄 %d건", status, preview.NewCount)
	}
	notice := f.noticed(t, s6CafeMinor, "架空カフェ", f.now)
	var wait sync.WaitGroup
	for path, body := range map[string]object{"/api/v1/ledger/captures": {"captures": []object{notice}}, "/api/v1/ledger/imports": {"import_id": preview.ImportId}} {
		wait.Go(func() {
			if status, answer := f.alice.send(t, "POST", path, body, nil); status != 200 {
				t.Errorf("%s: %d %s", path, status, answer)
			}
		})
	}
	wait.Wait()
	f.idle(t, ledger.ImportJob, ledger.CaptureMatchJob)
	const linked = "ledger_captures WHERE amount_minor=$1 AND transaction_id=(SELECT id FROM ledger_transactions WHERE deleted_at IS NULL AND total_minor=$1)"
	eventually(t, func() bool {
		return f.count(t, "ledger_transactions WHERE deleted_at IS NULL AND total_minor=$1", s6CafeMinor) == 1 && f.count(t, linked, s6CafeMinor) == 2
	})
	if got := f.balance(f.alice, card.Id); got != -s6CafeMinor {
		t.Errorf("결제 한 번의 잔액 %d", got)
	}
	// 같은 알림을 다시 보내도 저장하지 않는다.
	if again := f.collect(f.alice, notice); again.Duplicates != 1 {
		t.Errorf("다시 보낸 알림의 중복 %d건", again.Duplicates)
	}
	if n := f.count(t, "ledger_captures WHERE raw_enc IS NOT NULL AND position(convert_to($1,'UTF8') IN raw_enc)>0", s6Raw); n != 0 {
		t.Errorf("암호화하지 않은 원문 %d건", n)
	}
	if n := f.count(t, "ledger_captures WHERE raw_enc IS NOT NULL AND raw_key_id IS NOT NULL"); n == 0 {
		t.Error("저장한 원문이 없습니다")
	}
	f.bob.request("GET", "/api/v1/ledger/captures/"+notice["id"].(string), nil, 404, nil)
}

// 24시간을 기다려 만든 초안에 영수증이 붙으면 영수증의 값으로 바뀌고 거래는 늘지 않는다.
func checkReceiptOverDraft(t *testing.T, f *s6Fixture) {
	notice := f.noticed(t, s6MarketMinor, "架空市場", f.now)
	f.collect(f.alice, notice)
	id := notice["id"].(string)
	f.idle(t, ledger.CaptureMatchJob)
	if got := f.capture(f.alice, id); got.State != "waiting" || !got.TransactionId.IsNull() {
		t.Fatalf("영수증을 기다리는 결제 %s", got.State)
	}
	f.waitOver(t, id)
	draft := f.transaction(f.alice, value(f.capture(f.alice, id).TransactionId))
	if draft.ReviewState != "needs_review" || draft.Total.Minor != s6MarketMinor {
		t.Fatalf("결제로 만든 초안 %s", draft.ReviewState)
	}
	receipt := f.scanned(f.alice, 61, f.printedReceipt("架空市場", s6MarketMinor))
	f.model.taken(t)
	if value(receipt.TransactionId) != draft.Id {
		t.Fatalf("영수증의 거래 %s, 초안 %s", value(receipt.TransactionId), draft.Id)
	}
	f.idle(t, ledger.CaptureMatchJob)
	saved := f.transaction(f.alice, draft.Id)
	if !slices.Equal(saved.ReceiptIds, []gen.ID{receipt.Id}) || len(saved.Splits) != 1 || saved.Splits[0].CategoryId.String() != f.categories["food.grocery"] {
		t.Errorf("영수증으로 바꾼 초안 %+v", saved)
	}
	if n := f.count(t, "ledger_transactions WHERE deleted_at IS NULL AND total_minor=$1", s6MarketMinor); n != 1 {
		t.Errorf("같은 결제의 거래 %d건", n)
	}
	if got := f.capture(f.alice, id); got.State != "matched" {
		t.Errorf("영수증이 붙은 결제 %s", got.State)
	}
}

func checkCancelAndCorrection(t *testing.T, f *s6Fixture) {
	card := f.account(f.alice, "취소 카드", "credit_card", "JPY", object{"mask": "5678"})
	at := f.now.Add(-30 * time.Minute)
	pay := func(minor int64, merchant string, when time.Time, kind string) string {
		notice := f.noticed(t, minor, merchant, when, object{"card_last4": "5678", "kind": kind})
		f.collect(f.alice, notice)
		f.waitOver(t, notice["id"].(string))
		return notice["id"].(string)
	}
	paid := value(f.capture(f.alice, pay(s6CancelMinor, "架空取消", at, "payment")).TransactionId)
	canceled := f.capture(f.alice, pay(s6CancelMinor, "架空取消", f.now, "cancel"))
	if tx := f.transaction(f.alice, paid); tx.Status != "voided" || value(canceled.TransactionId) != paid || canceled.State != "matched" {
		t.Errorf("취소한 거래 %s, 취소 알림 %s", tx.Status, canceled.State)
	}
	if got := f.balance(f.alice, card.Id); got != 0 {
		t.Errorf("취소한 뒤의 잔액 %d", got)
	}
	old := value(f.capture(f.alice, pay(s6OldMinor, "架空訂正", at, "payment")).TransactionId)
	corrected := f.capture(f.alice, pay(s6FixedMinor, "架空訂正", f.now, "correction"))
	if tx := f.transaction(f.alice, old); tx.Status != "voided" || corrected.TransactionId.IsNull() || value(corrected.TransactionId) == old {
		t.Errorf("정정 전의 거래 %s, 정정 알림 %s", tx.Status, corrected.State)
	}
	if got := f.balance(f.alice, card.Id); got != -s6FixedMinor {
		t.Errorf("정정한 뒤의 잔액 %d", got)
	}
}

// 두 사람이 같은 카드를 읽어도 한 번만 저장하고, 카드 번호는 어디에도 남지 않는다.
func checkTransit(t *testing.T, f *s6Fixture) {
	card := f.account(f.alice, "교통카드", "transit_card", "JPY", object{"owner_sub": "admin-1"})
	ride := func(serial int, balance int64, changes ...object) object {
		return merged(object{"id": newFixtureID(t), "source": "nfc", "kind": "payment", "dedup_key": deviceDedup(t), "amount": amount(230, "JPY"), "occurred_on": f.today(),
			"transit": object{"card_id": s6IDm, "serial": serial, "balance_minor": balance, "process": 1,
				"from": object{"region": 0, "line": 1, "station": 2}, "to": object{"region": 0, "line": 1, "station": 5}}}, changes...)
	}
	mine := object{"account_id": card.Id}
	status, answer := f.alice.send(t, "POST", "/api/v1/ledger/captures", object{"captures": []object{ride(101, 5000, mine), ride(102, 4770, mine)}}, nil)
	if status != 200 || strings.Contains(strings.ToUpper(string(answer)), s6IDm) {
		t.Fatalf("교통카드 저장 %d", status)
	}
	if batch := f.collect(f.bob, ride(101, 5000), ride(102, 4770)); batch.Duplicates != 2 || len(batch.Captures) != 0 {
		t.Errorf("상대가 읽은 같은 카드의 중복 %d건, 보낸 기록 %d건", batch.Duplicates, len(batch.Captures))
	}
	f.idle(t, ledger.CaptureMatchJob)
	if n := f.count(t, `ledger_transactions t INNER JOIN ledger_entries e ON e.transaction_id=t.id INNER JOIN ledger_splits s ON s.transaction_id=t.id
		INNER JOIN ledger_categories c ON c.id=s.category_id WHERE e.account_id=$1 AND t.type='expense' AND t.review_state='auto' AND c.code LIKE 'transport%'`, card.Id.String()); n != 2 {
		t.Errorf("전철 거래 %d건", n)
	}
	f.bob.request("PUT", "/api/v1/ledger/transit-stations/0-1-2", object{"name": "가공역"}, 200, nil)
	var page gen.CapturePage
	f.alice.request("GET", "/api/v1/ledger/captures?limit=100", nil, 200, &page)
	named := 0
	for _, capture := range page.Items {
		if from := value(capture.FromStation); capture.Source == "nfc" && value(from.Name) == "가공역" {
			named++
		}
	}
	if named != 2 {
		t.Errorf("역 이름이 나온 기록 %d건", named)
	}
	for _, table := range []string{"ledger_captures", "ledger_transactions", "outbox_jobs", "sync_changes", "idempotency_keys", "notifications"} {
		if n := f.count(t, table+" r WHERE r::text ILIKE '%'||$1||'%'", s6IDm); n != 0 {
			t.Errorf("%s에 카드 번호가 %d건 있습니다", table, n)
		}
	}
}

func checkImports(t *testing.T, f *s6Fixture) {
	card := f.account(f.alice, "명세서 통장", "e_money", "JPY")
	file, err := os.ReadFile("../../internal/application/ledger/testdata/imports/paypay.csv")
	must(t, err)
	status, preview := f.preview(t, f.alice, card.Id, file)
	if status != 200 || preview.NewCount != 5 || preview.ErrorCount != 0 || len(preview.Rows) != 5 {
		t.Fatalf("미리 보기 %d, 새 줄 %d건, 오류 %d건, 줄 %d건", status, preview.NewCount, preview.ErrorCount, len(preview.Rows))
	}
	if n := f.count(t, "ledger_captures WHERE account_id=$1", card.Id.String()); n != 0 {
		t.Errorf("미리 보기에서 결제 %d건을 저장했습니다", n)
	}
	skipped := preview.Rows[4].Line
	commit := object{"import_id": preview.ImportId, "exclude_lines": []int32{skipped}}
	var saved, again gen.BatchResult
	f.bob.request("POST", "/api/v1/ledger/imports", commit, 404, nil)
	f.alice.request("POST", "/api/v1/ledger/imports", commit, 200, &saved)
	f.idle(t, ledger.ImportJob, ledger.CaptureMatchJob)
	f.alice.request("POST", "/api/v1/ledger/imports", commit, 200, &again)
	if len(saved.Succeeded) != 4 || len(again.Succeeded) != 4 {
		t.Errorf("확정한 결제 %d건, 다시 확정한 결제 %d건", len(saved.Succeeded), len(again.Succeeded))
	}
	if n := f.count(t, "ledger_captures WHERE account_id=$1", card.Id.String()); n != 4 {
		t.Errorf("저장한 결제 %d건", n)
	}
	f.alice.request("POST", "/api/v1/ledger/imports", object{"import_id": preview.ImportId}, 409, nil)
	if n := f.count(t, "ledger_imports WHERE state='done'"); n < 1 {
		t.Error("ledger.import가 끝나지 않았습니다")
	}
	if _, preview = f.preview(t, f.alice, card.Id, file); preview.NewCount != 1 || preview.DuplicateCount != 4 {
		t.Errorf("다시 본 명세서의 새 줄 %d건, 중복 %d건", preview.NewCount, preview.DuplicateCount)
	}
	overlap, err := os.ReadFile("../../internal/application/ledger/testdata/imports/paypay_overlap.csv")
	must(t, err)
	if _, preview = f.preview(t, f.alice, card.Id, overlap); preview.DuplicateCount == 0 {
		t.Error("기간이 겹치는 명세서에서 중복을 찾지 못했습니다")
	}

	row := f.now.Format("2006/01/02 15:04:05") + ",100,-,-,-,-,-,支払い,架空,PayPay残高,-,-,7%019d\n"
	lines := func(count int) []byte {
		var file bytes.Buffer
		file.WriteString(paypayHeader)
		for i := range count {
			fmt.Fprintf(&file, row, i)
		}
		return file.Bytes()
	}
	for name, file := range map[string][]byte{"5MiB를 넘는 파일": bytes.Repeat([]byte("a"), ledger.MaxImportBytes+1), "5,001줄": lines(5000)} {
		if status, _ := f.preview(t, f.alice, card.Id, file); status != http.StatusRequestEntityTooLarge {
			t.Errorf("%s: %d", name, status)
		}
	}
	started := time.Now() // 머리글을 포함해 5,000줄이다
	if status, preview := f.preview(t, f.alice, card.Id, lines(4999)); status != 200 || preview.NewCount != 4999 {
		t.Errorf("5,000줄의 미리 보기 %d, 새 줄 %d건", status, preview.NewCount)
	}
	t.Logf("5,000줄의 미리 보기 %s", time.Since(started).Round(time.Millisecond))
}

// fakeMail은 JMAP으로 읽는 메일 한 통이다.
type fakeMail struct {
	messageID, from string
	results         []string // Authentication-Results. 맨 위가 첫 값이다
	subject         string
	html, text      string
	pdf             string
	polled          bool
}

// fakeMailbox는 공개 주소를 알려 주는 JMAP 서버이다. 공개 주소로 나간 요청은 여기에 오지 않는다.
type fakeMailbox struct {
	mu       sync.Mutex
	mails    map[string]fakeMail
	rejected int // 인증하지 않은 요청
}

func (m *fakeMailbox) deliver(mails ...fakeMail) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, mail := range mails {
		m.mails[fmt.Sprintf("m%03d", len(m.mails)+1)] = mail
	}
}

func (m *fakeMailbox) waiting() (count int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, mail := range m.mails {
		if !mail.polled {
			count++
		}
	}
	return count
}

func (m *fakeMailbox) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if user, password, ok := r.BasicAuth(); !ok || user != "inbox" || password != "fixture" {
		m.rejected++
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.URL.Path == "/.well-known/jmap":
		writeFixture(w, `{"apiUrl":"https://mail.journey.test/jmap/","downloadUrl":"https://mail.journey.test/jmap/download/{accountId}/{blobId}/{name}?accept={type}",
			"primaryAccounts":{"urn:ietf:params:jmap:mail":"acc"}}`)
	case strings.HasPrefix(r.URL.Path, "/jmap/download/acc/"):
		id, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/jmap/download/acc/"), "/")
		_, _ = io.WriteString(w, m.mails[id].pdf)
	case r.URL.Path == "/jmap/":
		var request struct {
			MethodCalls []json.RawMessage `json:"methodCalls"`
		}
		if json.NewDecoder(r.Body).Decode(&request) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		replies := []any{}
		for _, raw := range request.MethodCalls {
			var name, tag string
			var args struct {
				IDs    []string        `json:"ids"`
				Update map[string]any  `json:"update"`
				Ignore json.RawMessage `json:"-"`
			}
			if json.Unmarshal(raw, &[]any{&name, &args, &tag}) != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			replies = append(replies, []any{name, m.answer(name, args.IDs, args.Update), tag})
		}
		_ = json.NewEncoder(w).Encode(object{"methodResponses": replies})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (m *fakeMailbox) answer(name string, ids []string, update map[string]any) object {
	var pending []string
	for id, mail := range m.mails {
		if !mail.polled {
			pending = append(pending, id)
		}
	}
	slices.Sort(pending)
	switch name {
	case "Mailbox/query":
		return object{"ids": []string{"in"}}
	case "Email/query":
		return object{"ids": pending}
	case "Email/set":
		updated := object{}
		for id := range update {
			mail := m.mails[id]
			mail.polled = true
			m.mails[id], updated[id] = mail, nil
		}
		return object{"updated": updated}
	}
	if ids == nil {
		ids = pending
	}
	list := []object{}
	for _, id := range ids {
		mail, ok := m.mails[id]
		if !ok {
			continue
		}
		attachments := []object{}
		if mail.pdf != "" {
			attachments = append(attachments, object{"blobId": id, "type": "application/pdf", "name": "receipt.pdf", "size": len(mail.pdf)})
		}
		email := object{"id": id, "messageId": []string{mail.messageID}, "receivedAt": time.Now().UTC().Format(time.RFC3339), "subject": mail.subject,
			"header:From:asAddresses:all": [][]object{{{"email": mail.from}}}, "header:Authentication-Results:asText:all": mail.results,
			"header:Authentication-Results:asRaw:all": mail.results, "attachments": attachments, "textBody": []object{}, "htmlBody": []object{}}
		values := object{}
		if mail.text != "" {
			email["textBody"], values["1"] = []object{{"partId": "1", "type": "text/plain"}}, object{"value": mail.text}
		}
		if mail.html != "" {
			email["htmlBody"], values["2"] = []object{{"partId": "2", "type": "text/html"}}, object{"value": mail.html}
		}
		email["bodyValues"] = values
		list = append(list, email)
	}
	return object{"list": list}
}

const (
	trustedResult = "mx.journey.test; dkim=pass header.d=home.example"
	hotelMail     = `<html><body>예약<script type="application/ld+json">{"@context":"http://schema.org","@type":"LodgingReservation","reservationNumber":"ZX-90210",
		"reservationStatus":"http://schema.org/%s","reservationFor":{"@type":"LodgingBusiness","name":"시험 호텔","address":{"addressCountry":"JP"}},
		"checkinTime":"%s","checkoutTime":"%s"}</script></body></html>`
)

func (f *s6Fixture) mails(api apiClient) []gen.MailMessage {
	api.t.Helper()
	var page gen.MailMessagePage
	api.request("GET", "/api/v1/mail/messages?limit=100", nil, 200, &page)
	return page.Items
}

// receive는 메일을 확인하고 처리를 마칠 때까지 기다린다.
func (f *s6Fixture) receive(t *testing.T, mails ...fakeMail) {
	t.Helper()
	f.box.deliver(mails...)
	f.job(t, mailimport.PollJob)
	if left := f.box.waiting(); left != 0 {
		t.Fatalf("확인하지 않은 메일 %d통", left)
	}
	f.idle(t, mailimport.ImportJob)
}

func checkMail(t *testing.T, f *s6Fixture) {
	// 위조한 결과, 다른 도메인의 서명, 허용하지 않은 사람의 메일은 아무것도 저장하지 않는다.
	f.receive(t,
		fakeMail{messageID: "forged@home.example", from: "one@home.example", results: []string{"mx.journey.test; dkim=fail header.d=home.example", trustedResult}, subject: "시험 메일 제목"},
		fakeMail{messageID: "other@home.example", from: "one@home.example", results: []string{"mx.other.test; dkim=pass header.d=home.example", trustedResult}},
		fakeMail{messageID: "domain@home.example", from: "one@home.example", results: []string{"mx.journey.test; dkim=pass header.d=evil.example"}},
		fakeMail{messageID: "stranger@evil.example", from: "stranger@evil.example", results: []string{"mx.journey.test; dkim=pass header.d=evil.example"}},
		fakeMail{messageID: "none@home.example", from: "one@home.example"})
	if n := f.count(t, "mail_messages"); n != 0 {
		t.Fatalf("거절해야 할 메일 %d통을 저장했습니다", n)
	}

	reading, err := json.Marshal(object{"kind": "payment", "payments": []object{{"kind": "payment", "merchant": "架空電器", "amount": s6MailMinor, "currency": "JPY",
		"date": f.today(), "time": nil, "card_last4": "1234"}}, "bookings": []object{}})
	must(t, err)
	f.model.expect(modelAnswer{content: string(reading)})
	paid := fakeMail{messageID: "paid@home.example", from: "one@home.example", results: []string{trustedResult}, subject: "시험 메일 제목", text: "架空電器 173,205円 をご利用いただきました。"}
	f.receive(t, paid)
	calls := f.model.taken(t)
	if len(calls) != 1 || calls[0].header.Get("x-litellm-enable-message-redaction") != "true" {
		t.Errorf("메일을 읽은 모델 호출 %d번", len(calls))
	}
	mails := f.mails(f.alice)
	if len(mails) != 1 || mails[0].State != "done" || value(mails[0].Kind) != "payment" || value(mails[0].Subject) != "시험 메일 제목" || len(mails[0].CaptureIds) != 1 {
		t.Fatalf("결제 메일 %+v", mails)
	}
	if got := f.capture(f.alice, mails[0].CaptureIds[0].String()); got.Source != "email" || value(got.Amount).Minor != s6MailMinor {
		t.Errorf("메일의 결제 %s", got.Source)
	}
	if others := f.mails(f.bob); len(others) != 0 {
		t.Errorf("상대에게 보이는 메일 %d통", len(others))
	}
	// 같은 메일이 다시 와도 한 번만 처리한다.
	f.receive(t, paid)
	if n := f.count(t, "mail_messages"); n != 1 {
		t.Errorf("다시 받은 메일 %d통", n)
	}
	// Message-ID는 보낸 사람이 정한다. 상대가 같은 값의 메일을 먼저 받았어도 내 메일을 중복으로 버리지 않는다.
	f.model.expect(modelAnswer{content: `{"kind":"other","payments":[],"bookings":[]}`})
	f.receive(t, fakeMail{messageID: paid.messageID, from: "two@home.example", results: []string{trustedResult}, subject: "안내", text: "알림"})
	f.model.taken(t)
	if own, others := f.mails(f.alice), f.mails(f.bob); len(own) != 1 || len(others) != 1 || others[0].Id == own[0].Id {
		t.Errorf("같은 Message-ID의 메일 %d통과 %d통", len(own), len(others))
	}
	if n := f.count(t, "mail_messages m WHERE position(convert_to('시험 메일 제목','UTF8') IN m.subject_enc)>0 OR position(convert_to('173,205','UTF8') IN m.raw_enc)>0"); n != 0 {
		t.Errorf("암호화하지 않은 메일 %d통", n)
	}

	f.model.expect(answer(t, "receipt", f.printedReceipt("架空書店", 2310)))
	f.receive(t, fakeMail{messageID: "pdf@home.example", from: "one@home.example", results: []string{trustedResult}, subject: "영수증", pdf: "%PDF-1.7\n% fixture\n%%EOF\n"})
	mails = f.mails(f.alice)
	if len(mails) != 2 || value(mails[0].Kind) != "receipt" || len(mails[0].ScanIds) != 1 {
		t.Fatalf("첨부가 있는 메일 %+v", mails)
	}
	receipt := f.settled(f.alice, f.finished(f.alice, mails[0].ScanIds[0]))
	if value(receipt.TotalMinor) != 2310 || receipt.ReviewState != "needs_review" {
		t.Errorf("첨부한 영수증의 합계 %d, %s", value(receipt.TotalMinor), receipt.ReviewState)
	}
	f.model.taken(t)
	// 메일의 영수증은 본인이 공개하기로 정할 때까지 상대에게 보이지 않는다.
	paths := []string{"/api/v1/receipts/" + receipt.Id.String(), "/api/v1/receipt-scans/" + receipt.ScanId.String()}
	for _, path := range paths {
		f.bob.request("GET", path, nil, 404, nil)
	}
	f.alice.request("PATCH", paths[0], object{"version": receipt.Version, "visibility": "shared"}, 200, nil)
	for _, path := range paths {
		f.bob.request("GET", path, nil, 200, nil)
	}
	checkMailBookings(t, f)
}

func checkMailBookings(t *testing.T, f *s6Fixture) {
	start := f.now.AddDate(0, 0, 30)
	trip := f.trip(start.Format(time.DateOnly), start.AddDate(0, 0, 2).Format(time.DateOnly))
	day := func(days int) string { return start.AddDate(0, 0, days).Format(time.DateOnly) }
	hotel := func(name, status, in, out string) gen.ReceiptScan {
		t.Helper()
		f.receive(t, fakeMail{messageID: name + "@home.example", from: "one@home.example", results: []string{trustedResult}, subject: "예약",
			html: fmt.Sprintf(hotelMail, status, in, out)})
		mail := f.mails(f.alice)[0]
		if value(mail.Kind) != "booking" || len(mail.ScanIds) != 1 {
			t.Fatalf("예약 메일 %s %s", mail.State, value(mail.FailureCode))
		}
		var scan gen.ReceiptScan
		f.alice.request("GET", "/api/v1/receipt-scans/"+mail.ScanIds[0].String(), nil, 200, &scan)
		return scan
	}
	confirm := func(scan gen.ReceiptScan, status int, body object) (result gen.BookingConfirmResult) {
		t.Helper()
		path := "/api/v1/receipt-scans/" + scan.Id.String()
		f.bob.request("GET", path, nil, 404, nil) // 초안은 메일을 전달한 본인만 확인한다
		f.bob.request("POST", path+"/booking:confirm", merged(object{"version": scan.Version}, body), 404, nil)
		f.alice.request("POST", path+"/booking:confirm", merged(object{"version": scan.Version}, body), status, &result)
		return result
	}

	created := hotel("created", "ReservationConfirmed", day(0)+"T15:00:00+09:00", day(1)+"T10:00:00+09:00")
	if draft := value(created.Booking); draft.Action != "create" || draft.State != "open" || value(draft.BookingRef) != "ZX-90210" || draft.SuggestedTripId.IsNull() {
		t.Fatalf("새 예약의 초안 %s %s", draft.Action, draft.State)
	}
	create := object{"action": "create", "trip_id": trip.Trip.ID}
	done := confirm(created, 200, create)
	card := value(done.Card)
	if value(done.Scan.Booking).State != "accepted" || value(card.DayId).String() != trip.Days[0].ID {
		t.Errorf("확정한 예약 %s", value(done.Scan.Booking).State)
	}
	confirm(done.Scan, 409, create)

	updated := hotel("updated", "ReservationConfirmed", day(0)+"T17:00:00+09:00", day(1)+"T10:00:00+09:00")
	draft := value(updated.Booking)
	if draft.Action != "update" || value(draft.TargetCardId) != card.Id || value(draft.TargetCardVersion) != card.Version {
		t.Fatalf("바뀐 예약의 초안 %s", draft.Action)
	}
	// 초안을 본 뒤에 상대가 카드를 고쳤으면 덮어쓰지 않는다.
	f.bob.request("PATCH", "/api/v1/cards/"+card.Id.String(), object{"version": card.Version, "notes": "수정"}, 200, &card)
	confirm(updated, 409, object{"action": "update", "card_id": card.Id, "card_version": value(draft.TargetCardVersion)})
	done = confirm(updated, 200, object{"action": "update", "card_id": card.Id, "card_version": card.Version})
	card = value(done.Card)
	if at := value(card.StartAt); at.In(homeLocation).Hour() != 17 || value(card.Notes) != "수정" {
		t.Errorf("바꾼 카드의 시각 %s", at)
	}

	canceled := hotel("canceled", "ReservationCancelled", day(0)+"T17:00:00+09:00", day(1)+"T10:00:00+09:00")
	if draft := value(canceled.Booking); draft.Action != "cancel" || value(draft.TargetCardId) != card.Id {
		t.Fatalf("취소한 예약의 초안 %s", draft.Action)
	}
	confirm(canceled, 200, object{"action": "cancel", "card_id": card.Id, "card_version": card.Version})
	if n := f.count(t, "plan_cards WHERE id=$1 AND deleted_at IS NULL", card.Id.String()); n != 0 {
		t.Error("취소한 예약의 카드가 남아 있습니다")
	}
}

// fakePhone은 FCM이 받은 본문을 모은다.
type fakePhone struct {
	mu     sync.Mutex
	bodies []string
}

func (p *fakePhone) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/fcm-token" {
		writeFixture(w, `{"access_token":"test-fcm-access","token_type":"Bearer","expires_in":3600}`)
		return
	}
	body, _ := io.ReadAll(r.Body)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.bodies = append(p.bodies, string(body))
	writeFixture(w, `{"name":"projects/fixture/messages/example"}`)
}

func (p *fakePhone) received(kind notices.Kind) (bodies []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, body := range p.bodies {
		if strings.Contains(body, `"`+string(kind)+`"`) {
			bodies = append(bodies, body)
		}
	}
	return bodies
}

func checkBudgetNotice(t *testing.T, f *s6Fixture) {
	cash := f.account(f.alice, "예산 현금", "cash", "JPY")
	f.alice.request("PUT", "/api/v1/ledger/budgets", object{"month": f.now.Format("2006-01") + "-01",
		"budgets": []object{{"category_id": f.categories["leisure"], "amount": amount(100000, "JPY")}}}, 200, nil)
	create(f.alice, f.expense(t, cash.Id, "leisure", s6BudgetMinor, "JPY", object{"merchant_name": "架空書店"}))
	f.job(t, ledger.BudgetCheckJob)
	f.job(t, ledger.BudgetCheckJob)
	f.idle(t, notices.PushJob)
	for _, sub := range []string{"admin-1", "admin-2"} {
		if n := f.count(t, "notifications WHERE user_sub=$1 AND kind='budget_threshold' AND link='/ledger/budgets'", sub); n != 1 {
			t.Errorf("%s의 예산 알림 %d건", sub, n)
		}
	}
	pushed := f.phone.received(notices.KindBudgetThreshold)
	if len(pushed) != 1 {
		t.Fatalf("예산 푸시 %d건", len(pushed))
	}
	for _, body := range f.phone.bodies {
		for _, hidden := range s6Hidden {
			if strings.Contains(body, hidden) {
				t.Errorf("푸시에 %q가 있습니다", hidden)
			}
		}
	}
}

// 상대의 비공개 계정과 잔액만 공개한 계정의 거래는 가계 현황에서도 보이지 않는다.
func checkHouseholdAudience(t *testing.T, f *s6Fixture) {
	opening := func(minor int64) object {
		return object{"opening_minor": minor, "opening_on": f.today(), "owner_sub": "admin-1"}
	}
	secretAccount := f.account(f.alice, "비밀 통장", "bank", "JPY", opening(s6PrivateMinor), object{"visibility": "private"})
	shown := f.account(f.alice, "잔액 공개 통장", "bank", "JPY", opening(200000), object{"visibility": "balance_only"})
	create(f.alice, f.expense(t, secretAccount.Id, "food.eatout", 1000, "JPY", object{"visibility": "private", "scope": "personal", "merchant_name": "架空取消"}))
	hidden := create(f.alice, f.expense(t, shown.Id, "food.eatout", 30000, "JPY", object{"visibility": "private", "scope": "personal", "merchant_name": "架空訂正"}))
	month := f.now.Format("2006-01")
	read := func(api apiClient) (overview gen.HouseholdOverview) {
		t.Helper()
		api.request("GET", "/api/v1/household/overview?month="+month, nil, 200, &overview)
		return overview
	}
	mine, theirs := read(f.alice), read(f.bob)
	if theirs.NetWorthMinorJpy != mine.NetWorthMinorJpy-(s6PrivateMinor-1000) || theirs.HiddenAccounts != 1 || mine.HiddenAccounts != 0 {
		t.Errorf("순자산 %d와 %d, 가린 계정 %d개와 %d개", mine.NetWorthMinorJpy, theirs.NetWorthMinorJpy, mine.HiddenAccounts, theirs.HiddenAccounts)
	}
	if spent := func(o gen.HouseholdOverview) int64 { return o.Trend[len(o.Trend)-1].ConsumptionMinorJpy }; spent(mine)-spent(theirs) != 31000 {
		t.Errorf("소비 지출 %d와 %d", spent(mine), spent(theirs))
	}
	for _, path := range []string{"/api/v1/household/overview?month=" + month, "/api/v1/household/reports/" + month, "/api/v1/household/weeks/" + f.today()} {
		body := raw(t, f.bob, path)
		for _, private := range []string{"비밀 통장", "架空取消", secretAccount.Id.String(), hidden.Id.String(), "141421"} {
			if strings.Contains(body, private) {
				t.Errorf("%s: 상대의 응답에 %q가 있습니다", path, private)
			}
		}
	}
	for _, source := range []string{"estat", "kosis"} {
		f.alice.request("GET", "/api/v1/household/benchmarks/"+source+"?month="+month, nil, 503, nil)
	}
}

// 상대의 기기에는 결제와 원문이 가지 않고, 새 항목의 본문은 조회한 응답과 같다.
func checkS6Sync(t *testing.T, f *s6Fixture) {
	last := syncer.Entities()
	if len(last) != 30 || !slices.Equal(last[25:], []syncer.Entity{syncer.RecurringRule, syncer.CardStatement, syncer.Capture, syncer.CaptureRule, syncer.SavingsGoal}) {
		t.Fatalf("동기화 항목 %d종 %v", len(last), last)
	}
	copies := func(api apiClient) (string, map[string]map[string]string) {
		t.Helper()
		var all strings.Builder
		items := map[string]map[string]string{}
		for cursor, order := "", 0; ; {
			body := raw(t, api, "/api/v1/sync/changes?limit=500&cursor="+cursor)
			all.WriteString(body)
			var page struct {
				Changes []struct {
					Entity, ID, Op string
					Data           json.RawMessage
				}
				NextCursor string
				HasMore    bool
			}
			must(t, json.Unmarshal([]byte(body), &page))
			for _, change := range page.Changes {
				at := slices.Index(last, syncer.Entity(change.Entity))
				if at < order {
					t.Errorf("%s가 %s 뒤에 나왔습니다", change.Entity, last[order])
				}
				order = at
				if items[change.Entity] == nil {
					items[change.Entity] = map[string]string{}
				}
				items[change.Entity][change.ID] = string(change.Data)
			}
			if cursor = page.NextCursor; !page.HasMore {
				return all.String(), items
			}
		}
	}
	mine, alice := copies(f.alice)
	theirs, bob := copies(f.bob)
	if len(alice["capture"]) == 0 || len(bob["capture"]) != 0 {
		t.Errorf("내 결제 %d건, 상대의 기기에 있는 결제 %d건", len(alice["capture"]), len(bob["capture"]))
	}
	for name, body := range map[string]string{"내 기기": mine, "상대의 기기": theirs} {
		for _, private := range []string{s6Raw, s6IDm, strings.ToLower(s6IDm), "raw_enc", "raw_key_id", "rawKeyId", "dedup", "masked_text"} {
			if strings.Contains(body, private) {
				t.Errorf("%s에 %q가 있습니다", name, private)
			}
		}
	}
	if strings.Contains(theirs, "비밀 통장") || strings.Contains(theirs, "架空電器") {
		t.Error("상대의 기기에 비공개 계정이나 메일의 결제가 있습니다")
	}
	for entity, path := range map[string]string{"recurring_rule": "/api/v1/ledger/recurring", "card_statement": "/api/v1/ledger/statements", "capture": "/api/v1/ledger/captures",
		"capture_rule": "/api/v1/ledger/capture-rules", "savings_goal": "/api/v1/ledger/goals"} {
		for api, items := range map[*apiClient]map[string]map[string]string{&f.alice: alice, &f.bob: bob} {
			var page struct{ Items []json.RawMessage }
			must(t, json.Unmarshal([]byte(raw(t, *api, path+"?limit=100")), &page))
			if len(page.Items) != len(items[entity]) || len(page.Items) == 0 && entity != "capture" {
				t.Errorf("%s: 조회 %d건, 동기화 %d건", entity, len(page.Items), len(items[entity]))
			}
			for _, item := range page.Items {
				var id struct{ ID string }
				must(t, json.Unmarshal(item, &id))
				if !sameJSON(t, item, []byte(cmp.Or(items[entity][id.ID], "null"))) {
					t.Errorf("%s %s: 조회한 응답과 동기화한 본문이 다릅니다\n%s\n%s", entity, id.ID, item, items[entity][id.ID])
				}
			}
		}
	}
}

// 키를 등록하기 전에도 서버는 시작하고, 원문이 없는 결제는 저장한다.
func checkS6WithoutKeys(t *testing.T) {
	f := &s6Fixture{bookFixture: newBookFixture(t)}
	card := f.account(f.alice, "시험 카드", "credit_card", "JPY", object{"mask": "1234"})
	notice := f.noticed(t, 1200, "架空カフェ", f.now)
	f.alice.request("POST", "/api/v1/ledger/captures", object{"captures": []object{notice}}, 503, nil)
	if n := f.count(t, "ledger_captures"); n != 0 {
		t.Errorf("원문이 있는 결제 %d건을 저장했습니다", n)
	}
	delete(notice, "masked_text")
	if batch := f.collect(f.alice, notice); len(batch.Captures) != 1 {
		t.Errorf("원문이 없는 결제 %d건", len(batch.Captures))
	}
	f.alice.request("POST", "/api/v1/ledger/captures", object{"captures": []object{{"id": newFixtureID(t), "source": "nfc", "kind": "payment", "dedup_key": deviceDedup(t),
		"amount": amount(230, "JPY"), "occurred_on": f.today(), "transit": object{"card_id": s6IDm, "serial": 1, "balance_minor": 10, "process": 1}}}}, 503, nil)
	if status, _ := f.preview(t, f.alice, card.Id, []byte(paypayHeader)); status != 503 {
		t.Errorf("명세서 미리 보기 %d", status)
	}
	f.alice.request("GET", "/api/v1/household/benchmarks/estat?month="+f.now.Format("2006-01"), nil, 503, nil)
	f.alice.request("GET", "/api/v1/household/overview?month="+f.now.Format("2006-01"), nil, 200, nil)
	if mails := f.mails(f.alice); len(mails) != 0 {
		t.Errorf("메일 %d통", len(mails))
	}
	// 설정이 없는 작업은 실패하지 않고 끝난다.
	f.job(t, mailimport.PollJob)
	f.job(t, household.BenchmarkJob)
	f.job(t, ledger.WeeklyJob)
	if n := f.count(t, "outbox_jobs WHERE last_error IS NOT NULL OR job_type='push.notify'"); n != 0 {
		f.reportJobs(t)
		t.Errorf("실패했거나 보낼 수 없는 작업 %d건", n)
	}
}

// s6Clock은 시각을 바꿀 수 있는 서비스이다. 조립은 서버와 같은 newStage6를 쓴다.
type s6Clock struct {
	*testing.T
	ctx      context.Context
	conn     *pgx.Conn
	tracer   *roundTrips
	books    *ledger.Service
	services stage6Services
	handlers jobHandlers
	now      *time.Time
	pushed   *[]ports.PushMessage
}

type recordedPushes struct{ messages *[]ports.PushMessage }

func (r recordedPushes) PushDevice(_ context.Context, _ ports.PushDevice, message ports.PushMessage) error {
	*r.messages = append(*r.messages, message)
	return nil
}

func checkS6Clock(t *testing.T) {
	f := newS6Clock(t)
	for kind := range stage6Limits {
		if f.handlers[kind] == nil {
			t.Errorf("%s의 처리 함수가 없습니다", kind)
		}
	}
	for _, check := range []struct {
		name string
		run  func(s6Clock)
	}{{"말일의 정기 지출", checkMonthEnd}, {"할부 수수료", checkInstallmentFee}, {"예산 알림의 횟수", checkAlertLimits}, {"조용한 시간", checkQuietTime}, {"DB 왕복", checkOverviewTrips}} {
		t.Run(check.name, func(t *testing.T) { f := f; f.T = t; check.run(f) })
	}
}

func newS6Clock(t *testing.T) s6Clock {
	t.Helper()
	ctx := integrationContext(t)
	dsn := startPostgres(t, ctx)
	f := s6Clock{T: t, ctx: ctx, tracer: new(roundTrips), now: new(time.Time), pushed: new([]ports.PushMessage), handlers: jobHandlers{}}
	store, err := postgres.OpenWithTracer(ctx, dsn, migrations.Files, f.tracer)
	must(t, err)
	t.Cleanup(store.Close)
	f.conn, err = pgx.Connect(ctx, dsn)
	must(t, err)
	t.Cleanup(func() { _ = f.conn.Close(context.Background()) })
	for sub, name := range map[string]domain.Username{"admin-1": domain.UserSeon, "admin-2": domain.UserKkogu} {
		must(t, postgres.Users{Store: store}.Upsert(ctx, domain.User{Sub: sub, Username: name, DisplayName: string(name),
			Role: domain.RoleJourneyAdmin, HomeTZ: "Asia/Tokyo", CreatedAt: time.Now().UTC()}))
	}
	key := make([]byte, 32)
	_, err = rand.Read(key)
	must(t, err)
	box, err := secret.New(key, nil)
	must(t, err)
	repo := pgledger.Repository{Source: store}
	f.books = &ledger.Service{Tx: store, Settings: repo, Accounts: repo, Categories: repo, Merchants: repo, Rules: repo, Transactions: repo, History: repo,
		Budgets: repo, Rates: repo, Summaries: repo, Settlements: repo}
	cards := &application.Service{Repositories: application.Repositories{Settings: postgres.UserSettings{Store: store}, PushDevices: postgres.PushDevices{Store: store},
		Cards: postgres.Cards{Store: store}}}
	f.services = newStage6(stage6Deps{Config: config{LedgerSecret: box, ProviderEnv: providerEnvironment(func(string) string { return "" })}, Store: store, Jobs: pgkit.Jobs{Source: store}, Ledger: f.books, Repo: repo,
		Receipts: &receipts.Service{}, Cards: cards, Log: slog.New(slog.DiscardHandler)})
	clock := func() time.Time { return *f.now }
	f.books.Now, f.services.plans.Now, f.services.alerts.Now, f.services.notices.Now = clock, clock, clock, clock
	f.services.captures.Now, f.services.household.Now = clock, clock
	f.services.notices.Sender = recordedPushes{f.pushed}
	for _, group := range f.services.jobs() {
		for kind, handler := range group {
			f.handlers[kind] = handler
		}
	}
	f.exec("INSERT INTO push_devices (id,user_sub,provider,endpoint) VALUES ($1,'admin-1','fcm','phone')", kitID(t))
	return f
}

func (f s6Clock) exec(sql string, args ...any) {
	f.Helper()
	_, err := f.conn.Exec(f.ctx, sql, args...)
	must(f.T, err)
}

func (f s6Clock) count(sql string, args ...any) (count int) {
	f.Helper()
	must(f.T, f.conn.QueryRow(f.ctx, "SELECT count(*) FROM "+sql, args...).Scan(&count))
	return count
}

// at은 지금을 도쿄의 시각으로 바꾼다.
func (f s6Clock) at(value string) {
	f.Helper()
	at, err := time.ParseInLocation("2006-01-02 15:04", value, homeLocation)
	must(f.T, err)
	*f.now = at
}

func (f s6Clock) run(kind string) {
	f.Helper()
	must(f.T, f.handlers[kind](f.ctx, domain.OutboxJob{ID: kitID(f.T), JobType: kind, Payload: []byte("{}")}))
}

func (f s6Clock) account(name string, kind ledger.AccountKind, edit func(*ledger.AccountInput)) domain.ID {
	f.Helper()
	in := ledger.AccountInput{ID: kitID(f.T), Name: name, Kind: kind, Currency: "JPY"}
	if edit != nil {
		edit(&in)
	}
	_, err := f.books.CreateAccount(f.ctx, "admin-1", in)
	must(f.T, err)
	return in.ID
}

func (f s6Clock) category(code string) *domain.ID {
	f.Helper()
	var id domain.ID
	must(f.T, f.conn.QueryRow(f.ctx, "SELECT id FROM ledger_categories WHERE code=$1", code).Scan(&id))
	return &id
}

func (f s6Clock) spend(account domain.ID, code string, minor int64, edit func(*ledger.TransactionInput)) ledger.Transaction {
	f.Helper()
	in := ledger.TransactionInput{ID: kitID(f.T), Type: ledger.TypeExpense, OccurredAt: *f.now, OccurredTZ: "Asia/Tokyo",
		Total: money.Money{Minor: minor, Currency: "JPY"}, AccountID: &account, CategoryID: f.category(code)}
	if edit != nil {
		edit(&in)
	}
	tx, err := f.books.Create(f.ctx, "admin-1", in)
	must(f.T, err)
	return tx
}

func ptr[T any](value T) *T { return &value }

// 31일이 없는 달에는 말일에 나가고, 두 파드가 함께 실행해도 회차마다 거래가 하나이다.
func checkMonthEnd(f s6Clock) {
	f.at("2027-01-31 00:10")
	rule, err := f.services.plans.CreateRecurring(f.ctx, "admin-1", ledger.RecurringRuleInput{ID: kitID(f.T), Name: "집세", Type: ledger.TypeExpense, RRule: "FREQ=MONTHLY;BYMONTHDAY=31",
		AccountID: f.account("집세 통장", ledger.AccountBank, nil), CategoryID: f.category("home.rent"), Amount: money.Money{Minor: 80000, Currency: "JPY"}})
	must(f.T, err)
	for _, day := range []string{"2027-01-31", "2027-02-28", "2027-03-31", "2027-04-30"} {
		f.at(day + " 00:10")
		var wait sync.WaitGroup
		for range 2 {
			wait.Go(func() {
				if err := f.handlers[ledger.RecurringJob](f.ctx, domain.OutboxJob{}); err != nil {
					f.Error(err)
				}
			})
		}
		wait.Wait()
		f.run(ledger.RecurringJob)
	}
	rows, err := f.conn.Query(f.ctx, "SELECT recurring_on::text FROM ledger_transactions WHERE recurring_id=$1 ORDER BY 1", rule.ID)
	must(f.T, err)
	dates, err := pgx.CollectRows(rows, pgx.RowTo[string])
	must(f.T, err)
	if !slices.Equal(dates, []string{"2027-01-31", "2027-02-28", "2027-03-31", "2027-04-30"}) {
		f.Errorf("만든 회차 %v", dates)
	}
}

func checkInstallmentFee(f s6Clock) {
	f.at("2027-01-05 12:00")
	card := f.account("할부 카드", ledger.AccountCreditCard, func(in *ledger.AccountInput) { in.ClosingDay, in.PaymentDay = ptr(15), ptr(10) })
	bought := f.spend(card, "living", 10000, func(in *ledger.TransactionInput) {
		in.Installment, in.MerchantName = &ledger.Installment{Count: 3, FeeMinor: 300, FirstDue: "2027-02-10"}, ptr("架空家具")
	})
	plan, err := f.books.Installments.(*ledger.Plans).Repo.InstallmentPlan(f.ctx, bought.ID)
	must(f.T, err)
	var principal, fees int64
	for _, charge := range plan.Charges {
		principal, fees = principal+charge.PrincipalMinor, fees+charge.FeeMinor
	}
	if len(plan.Charges) != 3 || principal != 10000 || fees != 300 {
		f.Fatalf("회차 %d건, 원금 %d, 수수료 %d", len(plan.Charges), principal, fees)
	}
	f.at("2027-02-10 00:10")
	f.run(ledger.StatementsJob)
	f.run(ledger.StatementsJob)
	plan, err = f.services.plans.Repo.InstallmentPlan(f.ctx, bought.ID)
	must(f.T, err)
	fee := plan.Charges[0].FeeTransactionID
	if fee == nil || plan.Charges[1].FeeTransactionID != nil || f.count("ledger_transactions WHERE note LIKE '할부 수수료%'") != 1 {
		f.Fatalf("첫 회차의 수수료 거래 %v", fee)
	}
	if _, err := f.books.GetTransaction(f.ctx, "admin-2", *fee); err != nil {
		f.Fatalf("공유한 수수료: %v", err)
	}
	bought, err = f.books.GetTransaction(f.ctx, "admin-1", bought.ID)
	must(f.T, err)
	_, err = f.books.Patch(f.ctx, "admin-1", bought.ID, ledger.TransactionPatch{Version: bought.Version, Visibility: ptr(ledger.VisibilityPrivate), Scope: ptr(ledger.ScopePersonal)})
	must(f.T, err)
	if _, err := f.books.GetTransaction(f.ctx, "admin-2", *fee); err == nil {
		f.Error("구매를 비공개로 바꿨지만 상대에게 수수료가 보입니다")
	}
	// 비공개로 바꾼 뒤의 회차도 비공개로 만든다.
	f.at("2027-03-10 00:10")
	f.run(ledger.StatementsJob)
	if n := f.count("ledger_transactions WHERE note LIKE '할부 수수료%' AND visibility='private'"); n != 2 {
		f.Errorf("비공개 수수료 %d건", n)
	}
}

func (f s6Clock) notices(sub string, kind notices.Kind) int {
	f.Helper()
	return f.count("notifications WHERE user_sub=$1 AND kind=$2", sub, string(kind))
}

func checkAlertLimits(f s6Clock) {
	f.at("2027-06-10 12:00")
	cash := f.account("예산 현금", ledger.AccountCash, nil)
	_, err := f.books.ReplaceBudgets(f.ctx, "admin-1", ledger.BudgetReplace{Month: ptr(domain.Date("2027-06-01")), Budgets: []ledger.BudgetInput{
		{Amount: money.Money{Minor: 12000, Currency: "JPY"}}, {CategoryID: f.category("leisure"), Amount: money.Money{Minor: 10000, Currency: "JPY"}}}})
	must(f.T, err)
	f.spend(cash, "leisure", 8100, nil)
	check := func(day string, threshold, forecast int) {
		f.Helper()
		f.at(day + " 09:00")
		f.run(ledger.BudgetCheckJob)
		f.run(ledger.BudgetCheckJob)
		for _, sub := range []string{"admin-1", "admin-2"} {
			if one, two := f.notices(sub, notices.KindBudgetThreshold), f.notices(sub, notices.KindBudgetForecast); one != threshold || two != forecast {
				f.Errorf("%s %s: 예산 도달 %d건, 초과 예상 %d건", day, sub, one, two)
			}
		}
	}
	check("2027-06-11", 1, 0) // 금요일. 초과 예상의 첫날이다
	f.at("2027-06-11 20:00")
	f.spend(cash, "leisure", 2000, nil)
	check("2027-06-12", 2, 1)
	check("2027-06-13", 2, 1) // 같은 주에는 다시 알리지 않는다
	if n := f.count("notifications WHERE dedup_key LIKE 'budget_threshold:%:80'") + f.count("notifications WHERE dedup_key LIKE 'budget_threshold:%:100'"); n != 4 {
		f.Errorf("80%%와 100%% 알림 %d건", n)
	}
	f.deliver()
	if len(*f.pushed) != 3 {
		f.Errorf("한 사람의 기기에 보낸 알림 %d건", len(*f.pushed))
	}
}

// deliver는 등록된 푸시 작업을 실행 시각의 순서로 모두 실행하고 그 시각을 반환한다.
func (f s6Clock) deliver() (times []time.Time) {
	f.Helper()
	type pushJob struct {
		ID      domain.ID
		Owner   *string
		Payload json.RawMessage
		At      time.Time
	}
	rows, err := f.conn.Query(f.ctx, "UPDATE outbox_jobs SET status='done' WHERE job_type='push.notify' AND status='queued' RETURNING id,owner_sub,payload,next_run_at")
	must(f.T, err)
	jobs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[pushJob])
	must(f.T, err)
	slices.SortFunc(jobs, func(a, b pushJob) int { return a.At.Compare(b.At) })
	for _, job := range jobs {
		if job.At.After(*f.now) {
			*f.now = job.At
		}
		must(f.T, f.handlers[notices.PushJob](f.ctx, domain.OutboxJob{ID: job.ID, JobType: notices.PushJob, OwnerSub: job.Owner, Payload: job.Payload}))
		if *job.Owner == "admin-1" {
			times = append(times, job.At)
		}
	}
	return times
}

// 조용한 시간의 알림은 끝나는 시각에 하나로 묶고, 자동 저장은 10분마다 하나로 묶는다. 문구에는 금액과 가게가 없다.
func checkQuietTime(f s6Clock) {
	f.deliver()
	*f.pushed = nil
	f.exec(`INSERT INTO user_settings (user_sub,settings) VALUES ('admin-1','{"quiet_from":"22:00","quiet_to":"07:00"}')`)
	f.at("2027-07-01 23:10")
	cash := f.account("밤의 현금", ledger.AccountCash, nil)
	notify := func(minor int64) {
		f.Helper()
		tx := f.spend(cash, "food.eatout", minor, func(in *ledger.TransactionInput) { in.MerchantName = ptr("架空食堂") })
		for range 2 {
			_, err := f.services.notices.Notify(f.ctx, ledger.AutoConfirmedNotice("admin-1", tx))
			must(f.T, err)
		}
	}
	notify(271829)
	f.run(ledger.WeeklyJob)
	notify(314160)
	times := f.deliver()
	if len(times) != 1 || !times[0].Equal(time.Date(2027, 7, 2, 7, 0, 5, 0, homeLocation)) || len(*f.pushed) != 1 || (*f.pushed)[0].Data["count"] != "3" {
		f.Errorf("조용한 시간 뒤의 푸시 %v, %+v", times, *f.pushed)
	}
	f.at("2027-07-02 12:01")
	notify(271830)
	f.at("2027-07-02 12:08")
	notify(314161)
	if times = f.deliver(); len(times) != 1 || !times[0].Equal(time.Date(2027, 7, 2, 12, 10, 5, 0, homeLocation)) || len(*f.pushed) != 2 {
		f.Errorf("10분 동안의 자동 저장 %v, 푸시 %d건", times, len(*f.pushed))
	}
	for _, message := range *f.pushed {
		shown := fmt.Sprint(message)
		for _, hidden := range []string{"2718", "3141", "架空食堂"} {
			if strings.Contains(shown, hidden) {
				f.Errorf("푸시에 %q가 있습니다: %s", hidden, shown)
			}
		}
	}
	if n := f.notices("admin-1", notices.KindAutoConfirmed); n != 4 {
		f.Errorf("알림함의 자동 저장 %d건", n)
	}
}

// 가계 현황은 거래가 있어도 DB를 세 번 안에 읽는다.
func checkOverviewTrips(f s6Clock) {
	f.at("2027-06-20 12:00")
	trips := func(name string, limit int32, read func() error) {
		f.Helper()
		before := f.tracer.queries.Load() + f.tracer.batches.Load()
		must(f.T, read())
		used := f.tracer.queries.Load() + f.tracer.batches.Load() - before
		if f.Logf("%s: DB 왕복 %d번", name, used); used > limit {
			f.Errorf("%s: DB 왕복 %d번", name, used)
		}
	}
	for _, sub := range []string{"admin-1", "admin-2"} {
		trips("가계 현황 "+sub, 3, func() error {
			overview, err := f.services.household.GetOverview(f.ctx, sub, "2027-06")
			if err == nil && (len(overview.Trend) == 0 || overview.NetWorthJPY == 0) {
				f.Error("빈 가계 현황")
			}
			return err
		})
		trips("주간 요약 "+sub, 3, func() error { _, err := f.services.household.GetWeek(f.ctx, sub, "2027-06-10"); return err })
	}
}
