package ledger

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	defaultPriority = 100
	ruleValueLimit  = 200
)

func (s *Service) ListRules(ctx context.Context, userSub string, page ports.PageRequest) (ports.Page[CategoryRule], error) {
	return s.Rules.Rules(ctx, userSub, page)
}

func (s *Service) CreateRule(ctx context.Context, userSub string, in CategoryRuleInput) (CategoryRule, error) {
	if !in.ID.Valid() {
		return CategoryRule{}, invalid("규칙 식별자")
	}
	rule := CategoryRule{ID: in.ID, Field: in.Field, Operator: in.Operator, Value: in.Value, CategoryID: in.CategoryID, Scope: in.Scope,
		Priority: defaultPriority, Source: RuleByUser, Enabled: true}
	var saved CategoryRule
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.checkRule(ctx, userSub, &rule); err != nil {
			return err
		}
		var err error
		if saved, err = s.Rules.SaveRule(ctx, userSub, rule, 0); err != nil || !in.ApplyToPast {
			return err
		}
		return s.applyRule(ctx, userSub, saved)
	})
	return saved, err
}

func (s *Service) PatchRule(ctx context.Context, userSub string, id domain.ID, in CategoryRulePatch) (CategoryRule, error) {
	rule, err := s.Rules.Rule(ctx, userSub, id)
	if err != nil {
		return CategoryRule{}, err
	}
	if err := kit.CheckVersion(rule.Version, in.Version); err != nil {
		return CategoryRule{}, err
	}
	setValue(&rule.Operator, in.Operator)
	setValue(&rule.Value, in.Value)
	setValue(&rule.CategoryID, in.CategoryID)
	setPatch(&rule.Scope, in.Scope)
	setValue(&rule.Priority, in.Priority)
	setValue(&rule.Enabled, in.Enabled)
	if err := s.checkRule(ctx, userSub, &rule); err != nil {
		return CategoryRule{}, err
	}
	return s.Rules.SaveRule(ctx, userSub, rule, in.Version)
}

func (s *Service) DeleteRule(ctx context.Context, userSub string, id domain.ID) error {
	return s.Rules.DeleteRule(ctx, userSub, id)
}

func (s *Service) checkRule(ctx context.Context, userSub string, r *CategoryRule) error {
	switch r.Field {
	case RuleMerchant, RuleItem:
		r.Value = money.NormalizeMerchant(r.Value)
	case RuleRegNo:
		r.Value = normalizeRegNo(r.Value)
	default:
		return invalid("규칙의 대상")
	}
	if r.Value == "" || utf8.RuneCountInString(r.Value) > ruleValueLimit {
		return invalid("규칙의 값")
	}
	if r.Operator != RuleEquals && r.Operator != RulePrefix && r.Operator != RuleContains {
		return invalid("규칙의 조건")
	}
	if !validScope(r.Scope) {
		return invalid("분담 구분")
	}
	return s.categoryExists(ctx, userSub, r.CategoryID)
}

// normalizeRegNo는 등록번호의 글자와 숫자만 남긴다.
func normalizeRegNo(value string) string {
	return strings.Map(func(char rune) rune {
		if char >= '0' && char <= '9' || char >= 'A' && char <= 'Z' {
			return char
		}
		return -1
	}, strings.ToUpper(value))
}

// applyRule은 지난 거래의 분류를 바꾼다. 사람이 고른 일이므로 이미 확인한 거래에도 적용한다.
func (s *Service) applyRule(ctx context.Context, userSub string, rule CategoryRule) error {
	targets, err := s.Rules.RuleTargets(ctx, userSub, rule)
	if err != nil || len(targets) == 0 {
		return err
	}
	ids := make([]domain.ID, len(targets))
	for i, target := range targets {
		ids[i] = target.ID
	}
	transactions, err := s.Transactions.LockTransactions(ctx, userSub, ids)
	if err != nil {
		return err
	}
	var touched []domain.ID
	for _, tx := range transactions {
		if tx.DeletedAt != nil || len(tx.Splits) != 1 || tx.Splits[0].CategoryID == rule.CategoryID {
			continue
		}
		_, accounts, err := s.apply(ctx, userSub, tx, TransactionPatch{Version: tx.Version, CategoryID: &rule.CategoryID})
		if err != nil {
			return err
		}
		touched = append(touched, accounts...)
	}
	return s.Accounts.TouchAccounts(ctx, userSub, touched)
}

// learn은 사람이 고른 분류를 규칙으로 남긴다. 규칙은 두 사람이 함께 보므로 개인 거래에서는 만들지 않는다.
func (s *Service) learn(ctx context.Context, userSub string, tx Transaction, scope *Scope) error {
	if tx.Visibility == VisibilityPrivate || tx.MerchantName == nil || len(tx.Splits) != 1 {
		return nil
	}
	value := money.NormalizeMerchant(*tx.MerchantName)
	if value == "" {
		return nil
	}
	id, err := newID()
	if err != nil {
		return err
	}
	_, err = s.Rules.SaveRule(ctx, userSub, CategoryRule{ID: id, Field: RuleMerchant, Operator: RuleEquals, Value: value,
		CategoryID: tx.Splits[0].CategoryID, Scope: scope, Priority: defaultPriority, Source: RuleLearned, Hits: 1, Enabled: true}, 0)
	return err
}

func (s *Service) Classify(ctx context.Context, userSub string, in ClassifyInput) (Classification, error) {
	var merchant *Merchant
	if in.MerchantID != nil {
		value, err := s.Merchants.Merchant(ctx, userSub, *in.MerchantID)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return Classification{}, err
		}
		if err == nil {
			merchant = &value
		}
	}
	in.RegNo, in.ItemName = normalizeRegNo(in.RegNo), money.NormalizeMerchant(in.ItemName)
	names := []string{money.NormalizeMerchant(in.MerchantName)}
	if merchant != nil {
		if names[0] == "" {
			names[0] = merchant.NameNorm
		} else if names[0] != merchant.NameNorm {
			names = append(names, merchant.NameNorm)
		}
		if in.RegNo == "" && merchant.RegNo != nil {
			in.RegNo = normalizeRegNo(*merchant.RegNo)
		}
	}
	for _, name := range names {
		in.MerchantName = name
		rules, err := s.Rules.MatchRules(ctx, userSub, in)
		if err != nil {
			return Classification{}, err
		}
		if len(rules) > 0 {
			return Classification{CategoryID: rules[0].CategoryID, Source: ClassifiedByRule, Scope: rules[0].Scope}, nil
		}
	}
	var result Classification
	if merchant != nil {
		result.Scope = merchant.DefaultScope
		if merchant.DefaultCategoryID != nil {
			result.CategoryID, result.Source = *merchant.DefaultCategoryID, ClassifiedByMerchant
			return result, nil
		}
	}
	categories, err := s.Categories.CategoriesByCode(ctx, userSub, []string{in.ModelCode, codeMisc})
	if err != nil {
		return Classification{}, err
	}
	if category, ok := categories[in.ModelCode]; ok && in.ModelCode != "" {
		result.CategoryID, result.Source = category.ID, ClassifiedByModel
		return result, nil
	}
	category, ok := categories[codeMisc]
	if !ok {
		return Classification{}, errors.New("기본 분류가 없습니다")
	}
	result.CategoryID = category.ID
	return result, nil
}
