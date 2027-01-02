package ledger

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type statement struct {
	sql  string
	args []any
}

// recorder는 DB 대신 보낸 문장을 기록하고 빈 결과를 준다.
type recorder struct{ sent []statement }

func (r *recorder) DB(context.Context) kit.Queryer { return r }
func (r *recorder) record(sql string, args []any)  { r.sent = append(r.sent, statement{sql, args}) }
func (r *recorder) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	r.record(sql, args)
	return pgconn.NewCommandTag("UPDATE 1"), nil
}
func (r *recorder) Query(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
	r.record(sql, args)
	return noRows{}, nil
}
func (r *recorder) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	r.record(sql, args)
	return noRows{}
}
func (r *recorder) SendBatch(_ context.Context, batch *pgx.Batch) pgx.BatchResults {
	for _, query := range batch.QueuedQueries {
		r.record(query.SQL, query.Arguments)
	}
	return noResults{}
}

type noRows struct{ pgx.Rows }

func (noRows) Next() bool                    { return false }
func (noRows) Err() error                    { return nil }
func (noRows) Close()                        {}
func (noRows) CommandTag() pgconn.CommandTag { return pgconn.CommandTag{} }

// Scan은 조건을 만족한 것으로 답해 다음 문장까지 보내게 한다.
func (noRows) Scan(targets ...any) error {
	for _, target := range targets {
		switch value := target.(type) {
		case *bool:
			*value = true
		case *[]byte:
			*value = []byte("null")
		}
	}
	return nil
}

type noResults struct{}

func (noResults) Exec() (pgconn.CommandTag, error) { return pgconn.CommandTag{}, nil }
func (noResults) Query() (pgx.Rows, error)         { return noRows{}, nil }
func (noResults) QueryRow() pgx.Row                { return noRows{} }
func (noResults) Close() error                     { return nil }

func sqlID() domain.ID { return domain.ID(uuid.Must(uuid.NewV7())) }

func at[T any](value T) *T { return &value }

func fullQuery() app.TransactionQuery {
	return app.TransactionQuery{From: at(domain.Date("2026-05-01")), To: at(domain.Date("2026-05-31")), TripID: at(sqlID()), CategoryID: at(sqlID()),
		AccountID: at(sqlID()), PlaceID: at(sqlID()), PayerSub: at("a"), Type: at(app.TypeExpense), ReviewState: at(app.ReviewNeeded), MinJPY: at(int64(1)), Q: "카페 100%"}
}

var (
	readsPrivate = regexp.MustCompile(`(?:FROM|JOIN|UPDATE)\s+(ledger_accounts|ledger_transactions|ledger_captures|recurring_rules|card_statements|receipts|receipt_scans)(?:\s+(?:AS\s+)?([a-z]\w*))?\b`)
	placeholder  = regexp.MustCompile(`\$(\d+)`)
)

// 공개 범위가 있는 표를 읽는 모든 문장은 별칭마다 VisibleClause가 있거나, 아래에 이유를 적은 예외여야 한다.
func TestEveryReadChecksVisibility(t *testing.T) {
	db := &recorder{}
	repo := Repository{db}
	ctx, id, me := t.Context(), sqlID(), "me"
	_, _ = repo.Accounts(ctx, me, app.AccountQuery{})
	_, _ = repo.AccountsByID(ctx, me, []domain.ID{id})
	_, _ = repo.SaveAccount(ctx, me, app.Account{ID: id}, 0)
	_, _ = repo.SaveAccount(ctx, me, app.Account{ID: id}, 3)
	_, _ = repo.BalanceOn(ctx, me, id, "2026-05-10")
	_ = repo.SaveSnapshot(ctx, me, app.Snapshot{AccountID: id})
	_, _ = repo.SharedIncome(ctx, me, "2026-02-01", "2026-04-30")
	_, _ = repo.Transaction(ctx, me, id)
	_, _ = repo.Transactions(ctx, me, fullQuery())
	_, _ = repo.LockTransactions(ctx, me, []domain.ID{id})
	tx := app.Transaction{ID: id, TripID: &id, DayID: &id, MediaIDs: []domain.ID{id},
		Entries: []app.TransactionEntry{{ID: id, Original: &money.Money{Minor: 1, Currency: "KRW"}}}, Splits: []app.TransactionSplit{{ID: id}}, Shares: []app.TransactionShare{{UserSub: me}}}
	if _, err := repo.SaveTransaction(ctx, me, tx, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SaveTransaction(ctx, me, tx, 4); err != nil {
		t.Fatal(err)
	}
	_ = repo.DeleteTransaction(ctx, me, id)
	_, _ = repo.RestoreTransaction(ctx, me, id, 1)
	_ = repo.SetReceiptVisibility(ctx, me, id, app.VisibilityShared)
	for _, field := range []app.RuleField{app.RuleMerchant, app.RuleItem, app.RuleRegNo} {
		_, _ = repo.RuleTargets(ctx, me, app.CategoryRule{Field: field, CategoryID: id})
	}

	// 예외: 문장에 들어 있는 글과 그 문장에서 확인하지 않는 별칭.
	exceptions := []struct{ contains, alias string }{
		{accountBalance, "t"},                      // D1: 잔액은 비공개 거래도 더한다
		{"t.booked_on<=$3::text::date),0)", "t"},   // 위와 같은 잔액
		{"SELECT version FROM ledger_", ""},        // UpdateVersion의 현재 버전. 서비스가 먼저 공개 범위를 확인한다
		{"r.owner_sub<>$2", "r"},                   // 상대의 영수증이 연결되어 있는지만 확인한다
		{"r.owner_sub=$2 AND r.visibility<>", "r"}, // 내 영수증만 바꾼다
		{"n.owner_sub=$2 AND n.visibility<>", "n"},
		{"n.owner_sub=$2 AND n.visibility<>", "r"},
		{"n.owner_sub=$2 AND n.visibility<>", "o"},
		{"t.type='income' AND t.visible_to IS NULL", "t"}, // 두 사람이 모두 볼 수 있는 수입만 더한다. 내 비공개 수입까지 넣으면 비율이 사람마다 달라진다
		{"t.type='income' AND t.visible_to IS NULL", "a"}, // 그 거래의 계정 주인
		{"coalesce(a.owner_sub,'shared')=", "a"},          // 볼 수 있는 거래의 계정 주인. 계정의 내용은 읽지 않는다
	}
	if len(db.sent) < 30 {
		t.Fatalf("기록한 문장 %d개", len(db.sent))
	}
	checked := 0
	for _, sent := range db.sent {
		// 자리 번호는 1부터 빠짐없이 쓰고 인자의 수와 같아야 한다. 다르면 PostgreSQL이 형식을 정하지 못한다.
		used := map[int]bool{}
		for _, match := range placeholder.FindAllStringSubmatch(sent.sql, -1) {
			number, _ := strconv.Atoi(match[1])
			used[number] = true
		}
		for number := range len(sent.args) {
			if !used[number+1] {
				t.Errorf("쓰지 않는 $%d: %s", number+1, sent.sql)
			}
		}
		if len(used) != len(sent.args) {
			t.Errorf("자리 %d개, 인자 %d개: %s", len(used), len(sent.args), sent.sql)
		}
		for _, match := range readsPrivate.FindAllStringSubmatch(sent.sql, -1) {
			alias := match[2]
			if strings.ToUpper(alias) == alias { // WHERE, SET
				alias = ""
			}
			if slices.ContainsFunc(exceptions, func(e struct{ contains, alias string }) bool {
				return e.alias == alias && strings.Contains(sent.sql, e.contains)
			}) {
				continue
			}
			checked++
			clause := false
			for i, arg := range sent.args {
				clause = clause || arg == me && strings.Contains(sent.sql, kit.VisibleClause(alias, i+1))
			}
			if !clause {
				t.Errorf("%s %q의 공개 범위를 확인하지 않음: %s", match[1], alias, sent.sql)
			}
		}
	}
	if checked < 40 {
		t.Fatalf("확인한 조회 %d개", checked)
	}
}

// 검색 조건으로 제외 건수가 달라지면 상대의 개인 거래를 짐작할 수 있다.
func TestHiddenCountIgnoresFilters(t *testing.T) {
	query := fullQuery()
	sql, args := hiddenCountSQL("me", query)
	want := []any{"me", "2026-05-01", "2026-05-31", *query.TripID}
	if !slices.Equal(args, want) || strings.Contains(sql, "ILIKE") || strings.Contains(sql, "category") || !strings.HasPrefix(sql, "SELECT count(*) FROM") {
		t.Fatalf("%s %v", sql, args)
	}
	plain, plainArgs := hiddenCountSQL("me", app.TransactionQuery{From: query.From, To: query.To, TripID: query.TripID})
	if plain != sql || !slices.Equal(plainArgs, args) {
		t.Fatalf("검색 조건에 따라 달라짐: %s", plain)
	}
	deleted, _ := hiddenCountSQL("me", app.TransactionQuery{Deleted: true})
	if !strings.Contains(deleted, "r.deleted_at IS NOT NULL") {
		t.Fatal(deleted)
	}
}

// 이전 queries.sql의 잔액은 LEFT JOIN의 조건 때문에 지운 거래의 줄까지 더했다.
func TestBalanceSkipsDeleted(t *testing.T) {
	if !strings.Contains(accountBalance, "INNER JOIN ledger_transactions") || strings.Contains(accountBalance, "LEFT JOIN") ||
		!strings.Contains(accountBalance, "t.deleted_at IS NULL AND t.status<>'voided'") || strings.Contains(accountBalance, "visible_to") {
		t.Fatal(accountBalance)
	}
}

func TestTouchAccountsLocksInOrder(t *testing.T) {
	db := &recorder{}
	if err := (Repository{db}).TouchAccounts(t.Context(), "me", nil); err != nil || len(db.sent) != 0 {
		t.Fatal("계정이 없는데 문장을 보냄")
	}
	if err := (Repository{db}).TouchAccounts(t.Context(), "me", []domain.ID{sqlID()}); err != nil {
		t.Fatal(err)
	}
	if sql := db.sent[0].sql; !strings.Contains(sql, "ORDER BY id FOR NO KEY UPDATE") || strings.Contains(sql, "version") {
		t.Fatal(sql)
	}
}

func TestListPaging(t *testing.T) {
	id := sqlID()
	cursor := kit.DateCursor{On: "2026-05-10", ID: id}
	sql, args := listSQL("me", app.TransactionQuery{}, 50, &cursor)
	if args[0] != 51 || !strings.Contains(sql, "(r.booked_on,r.id)<($3::text::date,$4)") || !strings.HasSuffix(sql, "ORDER BY r.booked_on DESC,r.id DESC LIMIT $1") ||
		args[2] != "2026-05-10" || args[3] != id {
		t.Fatalf("%s %v", sql, args)
	}
	// 합계는 쪽을 나누기 전의 값이므로 커서와 LIMIT이 없다.
	if totals, _ := totalsSQL("me", app.TransactionQuery{}); strings.Contains(totals, "LIMIT") {
		t.Fatal(totals)
	}
	db := &recorder{}
	if _, err := (Repository{db}).Transactions(t.Context(), "me", app.TransactionQuery{PageRequest: ports.PageRequest{Cursor: at("?")}}); err == nil || len(db.sent) != 0 {
		t.Fatalf("잘못된 커서 %v", err)
	}
	if _, err := (Repository{db}).Transactions(t.Context(), "me", fullQuery()); err != nil || len(db.sent) != 3 {
		t.Fatalf("목록 한 번에 보낸 문장 %d개, %v", len(db.sent), err)
	}
}

func TestLikePattern(t *testing.T) {
	if got := likePattern(`50%_\`); got != `%50\%\_\\%` {
		t.Fatal(got)
	}
}

func TestRuleHits(t *testing.T) {
	for _, sample := range []struct {
		operator app.RuleOperator
		value    string
		want     bool
	}{
		{app.RuleEquals, "lawson", true}, {app.RuleEquals, "lawson2", false}, {app.RulePrefix, "lawson2", true}, {app.RulePrefix, "thelawson", false},
		{app.RuleContains, "thelawson", true}, {app.RuleContains, "", false},
	} {
		if got := ruleHits(app.CategoryRule{Operator: sample.operator, Value: "lawson"}, sample.value); got != sample.want {
			t.Errorf("%s %q = %v", sample.operator, sample.value, got)
		}
	}
}

// 동기화는 하위 조회에서도 조회하는 사람을 $2로 확인한다.
func TestSyncSources(t *testing.T) {
	for name, source := range map[string]struct {
		from, columns string
		scoped        bool
	}{
		"household_settings": {SettingsSync.From, SettingsSync.Columns, SettingsSync.Scoped},
		"account":            {AccountSync.From, AccountSync.Columns, AccountSync.Scoped},
		"category":           {CategorySync.From, CategorySync.Columns, CategorySync.Scoped},
		"merchant":           {MerchantSync.From, MerchantSync.Columns, MerchantSync.Scoped},
		"category_rule":      {RuleSync.From, RuleSync.Columns, RuleSync.Scoped},
		"transaction":        {TransactionSync.From, TransactionSync.Columns, TransactionSync.Scoped},
		"recurring_rule":     {RecurringSync.From, RecurringSync.Columns, RecurringSync.Scoped},
		"card_statement":     {StatementSync.From, StatementSync.Columns, StatementSync.Scoped},
		"capture":            {CaptureSync.From, CaptureSync.Columns, CaptureSync.Scoped},
		"capture_rule":       {CaptureRuleSync.From, CaptureRuleSync.Columns, CaptureRuleSync.Scoped},
		"savings_goal":       {GoalSync.From, GoalSync.Columns, GoalSync.Scoped},
	} {
		if !strings.HasSuffix(source.from, " r") || source.scoped != strings.Contains(source.columns, "$2") || strings.Contains(source.columns, "$1") {
			t.Errorf("%s: %+v", name, source)
		}
	}
}
