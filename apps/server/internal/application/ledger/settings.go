package ledger

import (
	"context"
	"slices"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

const incomeMonths = 3 // 소득 비례 분담에 쓰는 달 수

func (s *Service) GetSettings(ctx context.Context, userSub string) (HouseholdSettings, error) {
	return s.Settings.Settings(ctx, userSub)
}

func (s *Service) PatchSettings(ctx context.Context, userSub string, in HouseholdSettingsPatch) (HouseholdSettings, error) {
	var saved HouseholdSettings
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		settings, err := s.Settings.Settings(ctx, userSub)
		if err != nil {
			return err
		}
		if err := kit.CheckVersion(settings.Version, in.Version); err != nil {
			return err
		}
		setValue(&settings.BaseCurrency, in.BaseCurrency)
		setValue(&settings.MonthStartDay, in.MonthStartDay)
		setValue(&settings.ShareMode, in.ShareMode)
		setValue(&settings.IncomeGross, in.IncomeGross)
		setPatch(&settings.Home, in.Home)
		settings.UpdatedBy = &userSub
		if _, err := money.CurrencyExponent(settings.BaseCurrency); err != nil {
			return moneyError(err)
		}
		if settings.MonthStartDay < 1 || settings.MonthStartDay > 28 {
			return invalid("월 시작일")
		}
		if settings.Home != nil && !settings.Home.Valid() {
			return invalid("집 위치")
		}
		if settings.ShareBps, err = s.shareRatio(ctx, userSub, settings, in.ShareBps); err != nil {
			return err
		}
		saved, err = s.Settings.SaveSettings(ctx, userSub, settings, in.Version)
		return err
	})
	return saved, err
}

// shareRatio는 저장할 분담 비율이다. 소득 비례는 저장할 때의 최근 3개월 수입으로 정하고 다음에 저장할 때까지 바꾸지 않는다.
func (s *Service) shareRatio(ctx context.Context, userSub string, settings HouseholdSettings, given *map[string]int) (map[string]int, error) {
	members, err := s.Settings.Members(ctx, userSub)
	if err != nil {
		return nil, err
	}
	bps := settings.ShareBps
	if given != nil {
		bps = *given
	}
	switch {
	case settings.ShareMode == money.ShareEqual:
		bps, err = money.ResolveShareBps(money.ShareEqual, members, nil, nil)
	case settings.ShareMode == money.ShareIncome && given == nil:
		today := s.now().In(homeLocation)
		from := time.Date(today.Year(), today.Month()-incomeMonths, 1, 0, 0, 0, 0, homeLocation)
		to := time.Date(today.Year(), today.Month(), 0, 0, 0, 0, 0, homeLocation)
		income, incomeErr := s.History.SharedIncome(ctx, userSub, domain.Date(from.Format(time.DateOnly)), domain.Date(to.Format(time.DateOnly)))
		if incomeErr != nil {
			return nil, incomeErr
		}
		if !slices.ContainsFunc(members, func(member string) bool { return income[member] > 0 }) {
			return bps, nil // 수입 기록이 없으면 지금 비율을 유지한다.
		}
		bps, err = money.ResolveShareBps(money.ShareIncome, members, income, nil)
	case settings.ShareMode == money.ShareIncome, settings.ShareMode == money.ShareCustom:
		bps, err = money.ResolveShareBps(money.ShareCustom, members, nil, bps)
	default:
		return nil, invalid("분담 방식")
	}
	return bps, moneyError(err)
}
