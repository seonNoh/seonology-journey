package ledger

import (
	"errors"
	"testing"
	"time"
)

func chargeSums(charges []InstallmentCharge) (principal, fee int64) {
	for _, charge := range charges {
		principal, fee = principal+charge.Principal, fee+charge.Fee
	}
	return principal, fee
}

// 10,000엔을 3회로 나누면 원금의 합이 결제 금액과 같다.
func TestSplitInstallment(t *testing.T) {
	charges, err := SplitInstallment(InstallmentTerms{Total: 10000, Fee: 305, Count: 3, FirstDue: day(t, "2027-01-27")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []InstallmentCharge{{day(t, "2027-01-27"), 3334, 103}, {day(t, "2027-02-27"), 3333, 101}, {day(t, "2027-03-27"), 3333, 101}}
	for i, charge := range charges {
		if charge != want[i] {
			t.Errorf("%d회: %+v, want %+v", i+1, charge, want[i])
		}
	}
	for count := MinInstallments; count <= MaxInstallments; count++ {
		for _, total := range []int64{1, 59, 10000, 123457, 999_999_999_999_999} {
			charges, err := SplitInstallment(InstallmentTerms{Total: total, Fee: 777, Count: count, FirstDue: day(t, "2027-01-31")}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if principal, fee := chargeSums(charges); len(charges) != count || principal != total || fee != 777 {
				t.Fatalf("%d엔 %d회: 원금 %d, 수수료 %d", total, count, principal, fee)
			}
		}
	}
}

func TestInstallmentDueDates(t *testing.T) {
	pay := 31
	for _, sample := range []struct {
		first string
		pay   *int
		want  []string
	}{
		{"2027-01-31", nil, []string{"2027-01-31", "2027-02-28", "2027-03-31", "2027-04-30"}},
		{"2028-02-29", &pay, []string{"2028-02-29", "2028-03-31", "2028-04-30", "2028-05-31"}},
		{"2027-02-26", &pay, []string{"2027-02-26", "2027-03-26", "2027-04-26", "2027-05-26"}},
	} {
		charges, err := SplitInstallment(InstallmentTerms{Total: 4000, Count: 4, FirstDue: day(t, sample.first), PaymentDay: sample.pay}, nil)
		if err != nil {
			t.Fatal(err)
		}
		for i, want := range sample.want {
			if !charges[i].DueOn.Equal(day(t, want)) {
				t.Errorf("%s %d회: %s, want %s", sample.first, i+1, charges[i].DueOn.Format(time.DateOnly), want)
			}
		}
	}
}

func TestSplitInstallmentKeepsPaid(t *testing.T) {
	paid := []InstallmentCharge{{day(t, "2027-01-26"), 3334, 100}}
	charges, err := SplitInstallment(InstallmentTerms{Total: 12001, Fee: 300, Count: 3, FirstDue: day(t, "2027-01-27")}, paid)
	if err != nil || charges[0] != paid[0] || charges[1].Principal != 4334 || charges[2].Principal != 4333 || !charges[1].DueOn.Equal(day(t, "2027-02-27")) {
		t.Fatalf("%+v %v", charges, err)
	}
	if principal, fee := chargeSums(charges); principal != 12001 || fee != 300 {
		t.Fatalf("원금 %d, 수수료 %d", principal, fee)
	}
	two := append(paid, InstallmentCharge{day(t, "2027-02-26"), 3333, 100})
	if charges, err := SplitInstallment(InstallmentTerms{Total: 6667, Fee: 200, Count: 2, FirstDue: day(t, "2027-01-27")}, two); err != nil || len(charges) != 2 {
		t.Fatalf("모두 낸 할부: %v", err)
	}
	for name, terms := range map[string]InstallmentTerms{
		"1회":           {Total: 10000, Count: 1},
		"61회":          {Total: 10000, Count: 61},
		"0엔":           {Count: 3},
		"음수 수수료":       {Total: 10000, Fee: -1, Count: 3},
		"낸 금액보다 적은 원금": {Total: 6000, Fee: 200, Count: 3},
		"낸 수수료보다 적음":   {Total: 10000, Fee: 100, Count: 3},
		"남은 회차가 없음":    {Total: 10000, Fee: 200, Count: 2},
	} {
		terms.FirstDue = day(t, "2027-01-27")
		if _, err := SplitInstallment(terms, two); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
