package receipts

import (
	"errors"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func sample(name string, amount int64, change func(*PriceSample)) PriceSample {
	norm, value, unit := itemName(name)
	result := PriceSample{NameRaw: name, NameNorm: norm, AmountMinor: amount, SizeValue: value, SizeUnit: unit, BoughtOn: "2026-12-20", Currency: "JPY"}
	if change != nil {
		change(&result)
	}
	return result
}

func TestGroupPrices(t *testing.T) {
	groups := GroupPrices([]PriceSample{
		sample("牛乳 1000ml", 250, nil),
		sample("牛乳 500ml", 150, nil),
		sample("牛乳 1000ml", 460, func(s *PriceSample) { s.Quantity = pointer("2") }),
		sample("牛乳 1000ml", 260, func(s *PriceSample) { s.DiscountMinor = 20 }),
		sample("牛乳 200g", 100, nil),
		sample("たまご", 300, nil),
		sample("たまご", 0, nil),
	})
	if len(groups) != 3 {
		t.Fatalf("품목 %d개", len(groups))
	}
	for _, group := range groups {
		if group.Name != "牛乳 1000ml" {
			continue
		}
		if len(group.Points) != 4 {
			t.Fatalf("구매 기록 %d건", len(group.Points))
		}
		// 500ml가 더 싸 보여도 100ml당 가격은 1,000ml가 낮다.
		if group.Lowest.UnitPrice.Minor != 230 || *group.Lowest.PerUnit != "23" || *group.Points[1].PerUnit != "30" || *group.Points[3].PerUnit != "24" {
			t.Errorf("최저가 %d, 100ml당 %s", group.Lowest.UnitPrice.Minor, *group.Lowest.PerUnit)
		}
	}
}

func TestPricePoint(t *testing.T) {
	for name, test := range map[string]struct {
		sample  PriceSample
		one     int64
		perUnit string
	}{
		"반올림":   {sample("米 300g", 100, nil), 100, "33.3"},
		"한 개":   {sample("たまご 10個", 298, nil), 298, "29.8"},
		"세 개":   {sample("茶 500ml", 200, func(s *PriceSample) { s.Quantity = pointer("3") }), 67, "13.3"},
		"달러":    {sample("tea 500ml", 199, func(s *PriceSample) { s.Currency = "USD" }), 199, "0.398"},
		"용량 없음": {sample("袋", 5, nil), 5, ""},
	} {
		t.Run(name, func(t *testing.T) {
			got, ok := test.sample.Point()
			if !ok || got.UnitPrice.Minor != test.one || trimmed(got.PerUnit) != test.perUnit {
				t.Errorf("가격 %d, 단위당 %s", got.UnitPrice.Minor, trimmed(got.PerUnit))
			}
		})
	}
}

func TestSearchItemsRejects(t *testing.T) {
	f := newFixture(t)
	for _, q := range []string{"", "  ", "a\x00b"} {
		if _, err := f.SearchItems(t.Context(), owner, PriceQuery{Q: q}); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%q: %v", q, err)
		}
	}
}
