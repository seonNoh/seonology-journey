package ledger

import (
	"fmt"
	"slices"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

// SettlementRow는 정산에 넣을 거래 하나이다. 두 사람이 모두 볼 수 있는 거래만 담는다.
//
// ledger_shares.settled_minor_jpy에는 정산할 때의 차액(낸 돈 − 부담액)을 사람마다 기록한다. 부담액만 기록하면
// 정산한 뒤에 낸 계정을 바꾼 거래의 차이를 알 수 없다. 정산하지 않은 금액은 지금의 차액에서 이 값을 뺀 것이다.
type SettlementRow struct {
	ID             domain.ID
	InRange        bool // 고른 기간의 거래
	Live           bool // 지출이나 환불이고 취소되거나 휴지통에 있지 않은 거래
	Scope          Scope
	BeneficiarySub *string
	Estimated      bool           // 개인 계정에서 나간 금액에 추정이 있는 거래
	Paid           []PersonAmount // 계정 주인마다 낸 금액. 공동 계정은 UserSub가 nil이고 환불은 음수
	Shares         []TransactionShare
}

// expenses는 거래를 정산할 지출로 바꾼다. 공동 계정에서 나간 금액은 뺀다.
func (r SettlementRow) expenses() ([]money.SharedExpense, []money.PersonalExpense, error) {
	if !r.Live {
		return nil, nil, nil
	}
	var payers []PersonAmount
	joint := false
	for _, paid := range r.Paid {
		switch {
		case paid.PaidJPY == 0:
		case paid.UserSub == nil:
			joint = true
		default:
			payers = append(payers, paid)
		}
	}
	if r.Scope == ScopePersonal {
		var personal []money.PersonalExpense
		for _, paid := range payers {
			if r.BeneficiarySub != nil && *r.BeneficiarySub != *paid.UserSub {
				personal = append(personal, money.PersonalExpense{Payer: *paid.UserSub, Beneficiary: *r.BeneficiarySub, Total: paid.PaidJPY})
			}
		}
		return nil, personal, nil
	}

	bps, left := make(map[string]int, len(r.Shares)), make(map[string]int64, len(r.Shares))
	for _, share := range r.Shares {
		bps[share.UserSub], left[share.UserSub] = share.ShareBps, share.OwedJPY
	}
	var shared []money.SharedExpense
	for i, paid := range payers {
		var owed map[string]int64
		if !joint && i == len(payers)-1 {
			// 모두 개인 계정에서 냈으면 저장된 부담액을 그대로 쓴다. 두 사람이 나눠 냈으면 마지막 사람이 나머지를 맡는다.
			owed = left
		} else {
			var err error
			if owed, err = money.ComputeShares(paid.PaidJPY, bps, *paid.UserSub); err != nil {
				return nil, nil, fmt.Errorf("거래 %s의 분담: %w", r.ID, err)
			}
			for user, amount := range owed {
				left[user] -= amount
			}
		}
		shared = append(shared, money.SharedExpense{Payer: *paid.UserSub, Total: paid.PaidJPY, Owed: owed})
	}
	return shared, nil, nil
}

// SettledShares는 이 거래를 정산했을 때 저장할 분담이다. SettledJPY가 지금의 차액이다.
// 대신 낸 개인 지출에는 분담이 없으므로 쓴 사람이 전부 부담하는 분담을 만든다.
func (r SettlementRow) SettledShares() ([]TransactionShare, error) {
	net, err := r.net()
	if err != nil {
		return nil, err
	}
	shares := slices.Clone(r.Shares)
	for i := range shares {
		shares[i].SettledJPY = net[shares[i].UserSub]
		delete(net, shares[i].UserSub)
	}
	if len(net) == 0 {
		return shares, nil
	}
	if len(shares) > 0 || r.BeneficiarySub == nil {
		return nil, fmt.Errorf("거래 %s에 분담하지 않은 사람이 있습니다", r.ID)
	}
	total := yen(0)
	for _, paid := range r.Paid {
		if total, err = total.Add(yen(paid.PaidJPY)); err != nil {
			return nil, err
		}
	}
	for user, amount := range net {
		share := TransactionShare{UserSub: user, SettledJPY: amount}
		if user == *r.BeneficiarySub {
			share.ShareBps, share.OwedJPY = fullBps, total.Minor
		}
		shares = append(shares, share)
	}
	return shares, nil
}

// net은 사람마다 낸 돈에서 부담액을 뺀 금액이다. 모두 더하면 0이다.
func (r SettlementRow) net() (map[string]int64, error) {
	shared, personal, err := r.expenses()
	if err != nil {
		return nil, err
	}
	result, err := money.ComputeSettlement(shared, personal, nil)
	if err != nil {
		return nil, fmt.Errorf("거래 %s의 정산: %w", r.ID, err)
	}
	net := make(map[string]int64, len(result.People))
	for user, person := range result.People {
		net[user] = person.Net
	}
	return net, nil
}

// NewSettlementFigures는 거래를 정산 계산의 입력으로 바꾼다.
//   - 고른 기간의 거래는 낸 돈과 부담액에 넣고, 이미 정산한 금액을 조정으로 뺀다.
//   - 정산한 뒤에 고치거나 지운 다른 기간의 거래는 차이만 조정에 넣는다.
func NewSettlementFigures(rows []SettlementRow) (SettlementFigures, error) {
	var figures SettlementFigures
	adjusted := make(map[string]money.Money)
	adjust := func(user string, amount int64) error {
		sum, err := yen(adjusted[user].Minor).Add(yen(amount))
		adjusted[user] = sum
		return err
	}
	for _, row := range rows {
		shared, personal, err := row.expenses()
		if err != nil {
			return SettlementFigures{}, err
		}
		net, err := row.net()
		if err != nil {
			return SettlementFigures{}, err
		}
		counted := row.InRange && row.Live
		if counted {
			figures.Shared, figures.Personal = append(figures.Shared, shared...), append(figures.Personal, personal...)
			if row.Estimated && len(shared)+len(personal) > 0 {
				figures.EstimatedCount++
			}
		}
		open := make(map[string]int64, len(net)) // 아직 정산하지 않은 차액
		for user, amount := range net {
			open[user] = amount
		}
		for _, share := range row.Shares {
			open[share.UserSub] -= share.SettledJPY
		}
		changed := false
		for user, amount := range open {
			changed = changed || amount != 0
			if counted {
				amount -= net[user]
			}
			if err := adjust(user, amount); err != nil {
				return SettlementFigures{}, err
			}
		}
		if changed {
			figures.TransactionIDs = append(figures.TransactionIDs, row.ID)
		}
	}

	var from, to string
	total := yen(0)
	for user, amount := range adjusted {
		var err error
		if total, err = total.Add(amount); err != nil {
			return SettlementFigures{}, err
		}
		if amount.Minor > 0 {
			from = user
		} else if amount.Minor < 0 {
			to = user
		}
	}
	if total.Minor != 0 || len(adjusted) > 2 {
		return SettlementFigures{}, fmt.Errorf("정산한 금액의 합이 0이 아닙니다")
	}
	if from != "" {
		figures.Transfers = []money.SettlementTransfer{{From: from, To: to, Amount: adjusted[from].Minor}}
	}
	return figures, nil
}

// previewSettlement는 두 사람의 차액을 구한다. 낸 돈이 없는 사람도 0으로 넣는다.
func previewSettlement(from, to domain.Date, members []string, figures SettlementFigures) (SettlementPreview, error) {
	result, err := money.ComputeSettlement(figures.Shared, figures.Personal, figures.Transfers)
	if err != nil {
		return SettlementPreview{}, err
	}
	preview := SettlementPreview{From: from, To: to, AmountJPY: result.Amount, EstimatedCount: figures.EstimatedCount, People: []SettlementPerson{}}
	if result.Amount > 0 {
		preview.FromSub, preview.ToSub = &result.From, &result.To
	}
	for user := range result.People {
		if !slices.Contains(members, user) {
			members = append(slices.Clone(members), user)
		}
	}
	for _, user := range members {
		person := result.People[user]
		preview.People = append(preview.People, SettlementPerson{UserSub: user, PaidJPY: person.Paid, OwedJPY: person.Owed, AdjustedJPY: person.Adjusted})
	}
	return preview, nil
}

func checkPeriod(from, to domain.Date) error {
	if !from.Valid() || !to.Valid() || from > to {
		return invalid("정산 기간")
	}
	return nil
}
