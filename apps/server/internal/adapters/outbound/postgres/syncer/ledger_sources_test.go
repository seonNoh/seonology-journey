package syncer

import (
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/syncer"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/migrations"
)

func TestLedgerKeys(t *testing.T) {
	for entity, source := range sources {
		want := "uuid"
		switch entity {
		case app.UserSettings:
			want = "text"
		case app.HouseholdSettings:
			want = "smallint"
		}
		if source.keyType != want {
			t.Errorf("%s key type %s, want %s", entity, source.keyType, want)
		}
	}
	items, _ := sources[app.HouseholdSettings].items("sub-seon", []string{householdID})
	if !strings.Contains(items, "r.id = ANY($1::text[]::smallint[])") {
		t.Errorf("household_settings items: %s", items)
	}
}

// visible_to가 있는 표는 열 안의 하위 조회에서도 사람을 확인해야 한다.
func TestSubqueriesCheckVisibility(t *testing.T) {
	scopedTables := []string{"ledger_accounts", "ledger_transactions", "ledger_captures", "budgets", "receipts", "private_zones"}
	table := regexp.MustCompile(`(?:FROM|JOIN)\s+([a-z_]+)\s+(?:AS\s+)?([a-z]+)\b`)
	checked := 0
	for entity, source := range sources {
		for _, match := range table.FindAllStringSubmatch(source.columns, -1) {
			if !slices.Contains(scopedTables, match[1]) {
				continue
			}
			// 계정 잔액은 두 사람에게 같은 값을 보여 주려고 상대의 비공개 거래도 더한다.
			// 카드 대금의 예정액도 같다. 카드 계정을 볼 수 있는 사람에게만 보낸다.
			if (entity == app.Account || entity == app.CardStatement && match[2] == "t") && match[1] == "ledger_transactions" {
				continue
			}
			checked++
			if !strings.Contains(source.columns, kit.VisibleClause(match[2], 2)) {
				t.Errorf("%s reads %s %s without the visibility condition", entity, match[1], match[2])
			}
		}
		if strings.Contains(source.columns, "$") && !source.scoped {
			t.Errorf("%s has parameters but is not scoped", entity)
		}
	}
	// 정산 계정, 지난 예산, 이월하는 예산의 기간, 지난 지출, 환불 원거래, 거래의 할부 카드, 영수증과 수집한 결제, 스캔의 영수증,
	// 영수증의 거래, 중복, 계정, 사진에 함께 찍힌 영수증,
	// 정기 이체의 받는 계정과 마지막 거래, 카드 대금을 낸 거래, 결제의 계정과 거래, 적립 목표의 계정
	if checked != 19 {
		t.Errorf("%d subqueries were checked, want 19", checked)
	}
}

// visible_to로 거르는 표에는 그 열이 있어야 한다. 없으면 모든 기기의 동기화가 실패한다.
func TestScopedTablesHaveVisibleTo(t *testing.T) {
	files, err := fs.Glob(migrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	schema := ""
	for _, file := range files {
		raw, err := migrations.Files.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		schema += string(raw)
	}
	checked := 0
	for entity, source := range sources {
		table := strings.Fields(source.from)[0]
		if !source.scoped || strings.HasPrefix(table, "(") { // 괄호는 visible_to를 직접 붙인 조회
			continue
		}
		checked++
		create := regexp.MustCompile(`(?s)CREATE TABLE ` + table + ` \(.*?\n\);`).FindString(schema)
		altered := strings.Join(regexp.MustCompile(`ALTER TABLE `+table+`\b[^;]*;`).FindAllString(schema, -1), "")
		if !regexp.MustCompile(`\n\s*(ADD COLUMN\s+)?visible_to\b`).MatchString(create + altered) {
			t.Errorf("%s: %s에 visible_to가 없다", entity, table)
		}
	}
	if checked < 10 {
		t.Errorf("확인한 표 %d개", checked)
	}
}

// 원문, 키의 식별값, 중복 키, 해석한 값은 읽지 않는다. 역의 번호만 parsed에서 꺼낸다.
func TestCaptureSourceHidesRaw(t *testing.T) {
	items, _ := sources[app.Capture].items("sub-seon", []string{"a"})
	for _, column := range []string{"raw_enc", "raw_key_id", "raw_expires_at", "dedup_key", "import_id", "mail_id", "r.*"} {
		if strings.Contains(items, column) {
			t.Errorf("%s을 읽는다", column)
		}
	}
	if rest := regexp.MustCompile(`r\.parsed->'(from|to)'`).ReplaceAllString(items, ""); strings.Contains(rest, "parsed") {
		t.Errorf("parsed를 그대로 읽는다: %s", rest)
	}
}

func TestCarriedBudget(t *testing.T) {
	month, category, owner := domain.Date("2027-01-01"), domain.ID{15: 1}, "sub-seon"
	budget := func(rollover ledger.Rollover) ledger.Budget {
		return ledger.Budget{Kind: ledger.BudgetMonthly, Month: &month, Amount: money.Money{Minor: 1000, Currency: "JPY"}, Rollover: rollover}
	}
	past := `[{"month":"2026-12-01","minor":1000,"currency":"JPY","rollover":"both"},{"month":"2026-11-01","minor":500,"currency":"JPY","rollover":"none"}]`
	spending := `[{"month":"2026-12-01","minor":900},{"month":"2026-11-01","minor":800}]`
	for _, test := range []struct {
		name             string
		rollover         ledger.Rollover
		budgets, spent   string
		category, person bool
		want             int64
	}{
		{name: "both", rollover: ledger.RolloverBoth, budgets: past, spent: spending, want: -200}, // (500-800)+(1000-900)
		{name: "surplus", rollover: ledger.RolloverSurplus, budgets: past, spent: spending, want: 0},
		{name: "category and owner", rollover: ledger.RolloverBoth, budgets: past, spent: spending, category: true, person: true, want: -200},
		{name: "nothing spent", rollover: ledger.RolloverSurplus, budgets: past, want: 1500},
		{name: "no past budget", rollover: ledger.RolloverBoth, spent: spending, want: 0},
	} {
		value := budget(test.rollover)
		if test.category {
			value.CategoryID = &category
		}
		if test.person {
			value.OwnerSub = &owner
		}
		column := func(text string) []byte {
			if text == "" {
				return nil
			}
			return []byte(text)
		}
		if got, err := carried(value, column(test.budgets), column(test.spent)); err != nil || got != test.want {
			t.Errorf("%s: %d %v, want %d", test.name, got, err, test.want)
		}
	}
	for _, broken := range [][2]string{{"{}", "[]"}, {past, "{}"}} {
		if _, err := carried(budget(ledger.RolloverBoth), []byte(broken[0]), []byte(broken[1])); err == nil {
			t.Errorf("%v was accepted", broken)
		}
	}
}
