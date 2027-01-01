package ledger

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func TestExpenseMapping(t *testing.T) {
	for category, code := range map[string]string{"meal": "food.eatout", "transport": "travel.transport", "lodging": "travel.lodging", "shopping": "souvenir", "etc": "misc"} {
		if expenseCode(category) != code || expenseCategory(code) != category {
			t.Errorf("%s: %s, %s", category, expenseCode(category), expenseCategory(code))
		}
	}
	if expenseCode("unknown") != "misc" || expenseCategory("food.grocery") != "etc" || expenseCategory("") != "etc" {
		t.Error("모르는 분류는 기타여야 한다")
	}
	for method, kind := range map[string]app.AccountKind{"cash": app.AccountCash, "ic": app.AccountTransitCard, "card": app.AccountCreditCard} {
		if expenseKind(method) != kind || expenseMethod(kind) != method {
			t.Errorf("%s: %s, %s", method, expenseKind(method), expenseMethod(kind))
		}
	}
	if expenseKind("suica") != app.AccountCreditCard || expenseMethod(app.AccountBank) != "card" || expenseMethod("") != "card" {
		t.Error("모르는 결제 수단은 카드여야 한다")
	}
}

func TestExpenseMoney(t *testing.T) {
	for amount, minor := range map[domain.Amount]int64{0: 0, 49: 0, 50: 1, 10025: 100, 10050: 101, 35099: 351, -49: 0, -50: -1, -10050: -101} {
		got := expenseMoney(amount, domain.CurrencyKRW)
		if got != (money.Money{Minor: minor, Currency: "KRW"}) || expenseAmount(got) != domain.Amount(minor*100) {
			t.Errorf("%d: %+v", amount, got)
		}
	}
}

func TestExpensePatch(t *testing.T) {
	first, second, added := sqlID(), sqlID(), sqlID()
	at0 := time.Date(2026, 5, 10, 3, 0, 0, 0, time.UTC)
	row := func(edit func(*expenseRow)) expenseRow {
		v := expenseRow{shown: money.Money{Minor: 1200, Currency: "JPY"}, splits: 1, media: []domain.ID{first, second}}
		v.Category, v.MerchantName, v.PaymentMethod, v.SpentAt = "etc", "가게", "card", at0
		v.Amount, v.Currency = expenseAmount(v.shown), domain.CurrencyJPY
		if edit != nil {
			edit(&v)
		}
		return v
	}
	same := func(v expenseRow) ports.ExpensePatchInput {
		return ports.ExpensePatchInput{Version: 1, Category: &v.Category, MerchantName: &v.MerchantName, Amount: &v.Amount, Currency: &v.Currency,
			PaymentMethod: &v.PaymentMethod, SpentAt: &v.SpentAt}
	}
	split := row(func(v *expenseRow) { v.splits = 3 })
	dollar := row(func(v *expenseRow) { v.converted = true })
	refund := row(func(v *expenseRow) { v.refund, v.shown.Minor, v.Amount = true, -1200, -120000 })
	for _, v := range []expenseRow{row(nil), split, dollar, refund} {
		patch, err := v.patch(same(v))
		if err != nil || patch.Total != nil || patch.MerchantName.Set || patch.OccurredAt != nil || patch.MediaIDs != nil {
			t.Errorf("같은 값을 보낸 수정: %+v, %v", patch, err)
		}
	}

	amount, won, meal := domain.Amount(150050), domain.CurrencyKRW, "meal"
	for name, sample := range map[string]struct {
		row expenseRow
		in  ports.ExpensePatchInput
	}{
		"나눈 거래의 금액":  {split, ports.ExpensePatchInput{Amount: &amount}},
		"나눈 거래의 통화":  {split, ports.ExpensePatchInput{Currency: &won}},
		"나눈 거래의 분류":  {split, ports.ExpensePatchInput{Category: &meal}},
		"다른 통화의 금액":  {dollar, ports.ExpensePatchInput{Amount: &amount}},
		"다른 통화의 통화":  {dollar, ports.ExpensePatchInput{Currency: &won}},
		"환불을 양수로 변경": {refund, ports.ExpensePatchInput{Amount: &amount}},
		"지출을 음수로 변경": {row(nil), ports.ExpensePatchInput{Amount: at(domain.Amount(-100))}},
	} {
		if _, err := sample.row.patch(sample.in); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if patch, err := row(nil).patch(ports.ExpensePatchInput{Amount: &amount}); err != nil || *patch.Total != (money.Money{Minor: 1501, Currency: "JPY"}) {
		t.Errorf("금액: %+v, %v", patch.Total, err)
	}
	if patch, err := refund.patch(ports.ExpensePatchInput{Amount: at(domain.Amount(-50000))}); err != nil || patch.Total.Minor != 500 {
		t.Errorf("환불 금액: %+v, %v", patch.Total, err)
	}
	for _, sample := range []struct {
		value *domain.ID
		want  []domain.ID
	}{{&added, []domain.ID{added, second}}, {nil, []domain.ID{second}}} {
		patch, err := row(nil).patch(ports.ExpensePatchInput{ReceiptMediaID: ports.PatchField[domain.ID]{Set: true, Value: sample.value}})
		if err != nil || !slices.Equal(*patch.MediaIDs, sample.want) {
			t.Errorf("사진: %v, %v", patch.MediaIDs, err)
		}
	}
}

// 두 표를 합친 문장에도 거래와 계정의 공개 범위가 있어야 한다.
func TestExpenseSQLChecksVisibility(t *testing.T) {
	db := &recorder{}
	r := Expenses{Repository: Repository{db}}
	_, _, _ = r.List(t.Context(), "me", sqlID(), ports.PageRequest{})
	_, _ = r.Get(t.Context(), "me", sqlID())
	if len(db.sent) != 3 {
		t.Fatalf("문장 %d개", len(db.sent))
	}
	for _, sent := range db.sent {
		if sent.args[0] != "me" || !strings.Contains(sent.sql, kit.VisibleClause("r", 1)) || !strings.Contains(sent.sql, kit.VisibleClause("a", 1)) {
			t.Errorf("공개 범위 없음: %s", sent.sql)
		}
	}
}
