package ledger

import (
	"context"
	"errors"
	"math/big"
	"slices"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const merchantNameLimit = 200

// sameMerchant는 다른 이름이어도 같은 가게로 보는 유사도이다. 인식 정확도의 가게 이름 기준과 같다.
var sameMerchant = big.NewRat(9, 10)

func (s *Service) ListMerchants(ctx context.Context, userSub string, query MerchantQuery) (ports.Page[Merchant], error) {
	return s.Merchants.Merchants(ctx, userSub, query)
}

func (s *Service) PatchMerchant(ctx context.Context, userSub string, id domain.ID, in MerchantPatch) (Merchant, error) {
	var saved Merchant
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		merchant, err := s.Merchants.Merchant(ctx, userSub, id)
		if err != nil {
			return err
		}
		if err := kit.CheckVersion(merchant.Version, in.Version); err != nil {
			return err
		}
		if in.MergeInto != nil {
			if *in.MergeInto == id {
				return invalid("합칠 가게")
			}
			saved, err = s.Merchants.MergeMerchant(ctx, userSub, id, *in.MergeInto, in.Version)
			return err
		}
		before := merchant.NameNorm
		if in.Name != nil {
			if merchant.Name, err = text(*in.Name, "가게 이름", merchantNameLimit); err != nil {
				return err
			}
			if merchant.NameNorm = money.NormalizeMerchant(merchant.Name); merchant.NameNorm == "" {
				return invalid("가게 이름")
			}
		}
		if err := patchText(&merchant.NameKo, in.NameKo, "가게 이름", merchantNameLimit); err != nil {
			return err
		}
		setPatch(&merchant.PlaceID, in.PlaceID)
		setPatch(&merchant.DefaultCategoryID, in.DefaultCategoryID)
		setPatch(&merchant.DefaultScope, in.DefaultScope)
		if !validScope(merchant.DefaultScope) {
			return invalid("분담 구분")
		}
		if in.DefaultCategoryID.Value != nil {
			if err := s.categoryExists(ctx, userSub, *in.DefaultCategoryID.Value); err != nil {
				return err
			}
		}
		if saved, err = s.Merchants.SaveMerchant(ctx, userSub, merchant, in.Version); err != nil || before == merchant.NameNorm {
			return err
		}
		// 영수증에는 계속 옛 이름이 인쇄되므로 옛 이름으로도 찾을 수 있게 한다.
		if err := s.Merchants.AddAlias(ctx, userSub, id, before, AliasUser); err != nil {
			return err
		}
		saved, err = s.Merchants.Merchant(ctx, userSub, id)
		return err
	})
	return saved, err
}

func (s *Service) categoryExists(ctx context.Context, userSub string, id domain.ID) error {
	_, err := s.Categories.Category(ctx, userSub, id)
	if errors.Is(err, domain.ErrNotFound) {
		return invalid("분류")
	}
	return err
}

func validScope(scope *Scope) bool {
	return scope == nil || *scope == ScopeShared || *scope == ScopePersonal
}

// setMerchant는 거래의 가게를 정한다. 공개 범위를 정한 뒤에 부른다.
// 공동 거래의 새 이름은 가게로 저장하고, 개인 거래의 새 이름은 거래의 merchant_text에만 남긴다.
func (s *Service) setMerchant(ctx context.Context, userSub string, tx *Transaction, id ports.PatchField[domain.ID], name ports.PatchField[string]) error {
	typed, err := optionalText(name.Value, "가게 이름", merchantNameLimit)
	if err != nil {
		return err
	}
	switch {
	case id.Value != nil:
		merchant, err := s.Merchants.Merchant(ctx, userSub, *id.Value)
		if errors.Is(err, domain.ErrNotFound) {
			return invalid("가게")
		} else if err != nil {
			return err
		}
		tx.MerchantID, tx.MerchantName = &merchant.ID, &merchant.Name
		if typed == nil {
			return nil
		}
		tx.MerchantName = typed
		alias := money.NormalizeMerchant(*typed)
		if tx.Visibility == VisibilityPrivate || alias == "" || alias == merchant.NameNorm {
			return nil
		}
		return s.Merchants.AddAlias(ctx, userSub, merchant.ID, alias, AliasUser)
	case id.Set || name.Set:
		tx.MerchantID, tx.MerchantName = nil, typed
	}
	if tx.MerchantID != nil || tx.MerchantName == nil {
		return nil
	}
	norm := money.NormalizeMerchant(*tx.MerchantName)
	if norm == "" {
		return nil
	}
	found, err := s.findMerchant(ctx, userSub, *tx.MerchantName, norm)
	if err != nil {
		return err
	}
	if found != nil {
		tx.MerchantID = &found.ID
		return nil
	}
	if tx.Visibility == VisibilityPrivate {
		return nil
	}
	newMerchant := Merchant{Name: *tx.MerchantName, NameNorm: norm, CountryCode: countryOf(tx.Total.Currency)}
	if newMerchant.ID, err = newID(); err != nil {
		return err
	}
	saved, err := s.Merchants.SaveMerchant(ctx, userSub, newMerchant, 0)
	tx.MerchantID = &saved.ID
	return err
}

func (s *Service) findMerchant(ctx context.Context, userSub, name, norm string) (*Merchant, error) {
	candidates, err := s.Merchants.FindMerchants(ctx, userSub, MerchantLookup{NameNorm: norm})
	if err != nil {
		return nil, err
	}
	for _, same := range []func(Merchant) bool{
		func(m Merchant) bool { return m.NameNorm == norm || slices.Contains(m.Aliases, norm) },
		func(m Merchant) bool { return m.NameKo != nil && money.NormalizeMerchant(*m.NameKo) == norm },
		func(m Merchant) bool { return money.Similarity(m.Name, name).Cmp(sameMerchant) >= 0 },
	} {
		if at := slices.IndexFunc(candidates, same); at >= 0 {
			return &candidates[at], nil
		}
	}
	return nil, nil
}

func countryOf(currency string) string {
	switch currency {
	case "JPY":
		return "JP"
	case "KRW":
		return "KR"
	}
	return "OTHER"
}
