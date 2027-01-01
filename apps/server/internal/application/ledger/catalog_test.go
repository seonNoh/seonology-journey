package ledger

import (
	"context"
	"errors"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// saves는 저장한 값을 기록한다. 나머지는 memory가 답한다.
type saves struct {
	*memory
	category Category
	merchant Merchant
	settings HouseholdSettings
	income   map[string]int64
	from, to domain.Date
	merged   []domain.ID
}

func (s *saves) SaveCategory(_ context.Context, _ string, category Category, _ int) (Category, error) {
	s.category = category
	return category, nil
}
func (s *saves) SaveMerchant(_ context.Context, _ string, merchant Merchant, _ int) (Merchant, error) {
	s.merchant = merchant
	return merchant, nil
}
func (s *saves) MergeMerchant(_ context.Context, _ string, from, into domain.ID, _ int) (Merchant, error) {
	s.merged = []domain.ID{from, into}
	return Merchant{ID: into}, nil
}
func (s *saves) SaveSettings(_ context.Context, _ string, settings HouseholdSettings, _ int) (HouseholdSettings, error) {
	s.settings = settings
	return settings, nil
}
func (s *saves) SharedIncome(_ context.Context, _ string, from, to domain.Date) (map[string]int64, error) {
	s.from, s.to = from, to
	return s.income, nil
}

func newCatalog(t *testing.T) (*txWorld, *saves) {
	w := newWorld(t)
	s := &saves{memory: w.memory}
	w.service.Categories, w.service.Merchants, w.service.Settings, w.service.History = s, s, s, s
	return w, s
}

func TestCategoryRules(t *testing.T) {
	w, s := newCatalog(t)
	fixed, child := txID(t), txID(t)
	w.categories[fixed] = Category{ID: fixed, Code: "home", Flow: FlowExpense, CostType: CostFixed, NameKo: "집", NameJa: "家", Icon: "home", Version: 2}
	w.categories[child] = Category{ID: child, ParentID: &fixed, Code: "home.rent", Flow: FlowExpense}
	base := CategoryInput{ID: txID(t), Code: "home.gas", NameKo: " 가스 ", NameJa: "ガス", Icon: "flame", Flow: FlowExpense, ParentID: &fixed}
	if _, err := w.service.CreateCategory(t.Context(), userA, base); err != nil || s.category.CostType != CostFixed || s.category.NameKo != "가스" {
		t.Fatalf("상위 분류의 고정비 구분 %+v, %v", s.category, err)
	}
	for name, edit := range map[string]func(*CategoryInput){
		"코드":        func(in *CategoryInput) { in.Code = "Home Gas" },
		"종류":        func(in *CategoryInput) { in.Flow = "gift" },
		"없는 상위":     func(in *CategoryInput) { in.ParentID = pointer(txID(t)) },
		"세 단계":      func(in *CategoryInput) { in.ParentID = &child },
		"상위와 다른 종류": func(in *CategoryInput) { in.Flow = FlowIncome },
		"이름":        func(in *CategoryInput) { in.NameJa = " " },
		"아이콘":       func(in *CategoryInput) { in.Icon = "" },
		"고정비 구분":    func(in *CategoryInput) { in.CostType = pointer(CostType("rare")) },
	} {
		in := base
		edit(&in)
		if _, err := w.service.CreateCategory(t.Context(), userA, in); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := w.service.PatchCategory(t.Context(), userA, fixed, CategoryPatch{Version: 1}); !errors.Is(err, domain.ErrVersionConflict) {
		t.Fatalf("버전 %v", err)
	}
	if _, err := w.service.PatchCategory(t.Context(), userA, fixed, CategoryPatch{Version: 2, Archived: pointer(true)}); err != nil || s.category.ArchivedAt == nil || s.category.NameKo != "집" {
		t.Fatalf("보관 %+v, %v", s.category, err)
	}
	w.categories[fixed] = s.category
	if _, err := w.service.PatchCategory(t.Context(), userA, fixed, CategoryPatch{Version: 2, Archived: pointer(false)}); err != nil || s.category.ArchivedAt != nil {
		t.Fatalf("보관 해제 %+v, %v", s.category, err)
	}
}

func TestPatchMerchant(t *testing.T) {
	w, s := newCatalog(t)
	id := txID(t)
	w.merchants = []Merchant{{ID: id, Name: "Old Shop", NameNorm: "oldshop", DefaultCategoryID: &w.food, Version: 3}}
	patch := func(in MerchantPatch) error {
		in.Version = 3
		_, err := w.service.PatchMerchant(t.Context(), userA, id, in)
		return err
	}
	for name, in := range map[string]MerchantPatch{
		"자기와 합치기": {MergeInto: &id}, "빈 이름": {Name: pointer(" ")}, "기호만 있는 이름": {Name: pointer("-・-")},
		"없는 분류": {DefaultCategoryID: change(txID(t))}, "분담 구분": {DefaultScope: change(Scope("half"))},
	} {
		if err := patch(in); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := patch(MerchantPatch{DefaultCategoryID: ports.PatchField[domain.ID]{Set: true}}); err != nil || s.merchant.DefaultCategoryID != nil || len(w.aliases) != 0 {
		t.Fatalf("기본 분류 지우기 %+v, %v", s.merchant, err)
	}
	if err := patch(MerchantPatch{Name: pointer("New Shop")}); err != nil || s.merchant.NameNorm != "newshop" || len(w.aliases) != 1 || w.aliases[0] != "oldshop" {
		t.Fatalf("이름 %+v %v, %v", s.merchant, w.aliases, err)
	}
	other := txID(t)
	if err := patch(MerchantPatch{MergeInto: &other}); err != nil || s.merged[0] != id || s.merged[1] != other {
		t.Fatalf("합치기 %v, %v", s.merged, err)
	}
}

// 띄어쓰기, 한국어 이름, 별칭이 다른 같은 가게는 새로 만들지 않고, 거래에 적은 이름을 남긴다.
func TestSetMerchant(t *testing.T) {
	w := newWorld(t)
	id := txID(t)
	w.merchants = []Merchant{{ID: id, Name: "Seven Eleven", NameNorm: money.NormalizeMerchant("Seven Eleven"), NameKo: pointer("세븐일레븐"), Aliases: []string{"711"}}}
	for _, name := range []string{"SEVEN-ELEVEN", "세븐 일레븐", "7 11"} {
		in := w.input(TypeExpense, 100)
		in.MerchantName = &name
		if tx := w.create(userA, in); tx.MerchantID == nil || *tx.MerchantID != id || len(w.merchants) != 1 {
			t.Errorf("%s: %+v", name, tx.MerchantID)
		}
	}
	in := w.input(TypeExpense, 100)
	in.MerchantName = pointer("Seven Eleven Diner") // 비슷하지만 다른 가게는 합치지 않는다.
	if tx := w.create(userA, in); *tx.MerchantID == id || len(w.merchants) != 2 {
		t.Fatalf("다른 가게 %+v", w.merchants)
	}
	in.ID, in.MerchantID, in.MerchantName = txID(t), &id, pointer("SEJ Shibuya")
	if w.create(userA, in); len(w.aliases) != 1 || w.aliases[0] != "sejshibuya" {
		t.Fatalf("별칭 %v", w.aliases)
	}
	in.ID, in.Visibility = txID(t), pointer(VisibilityPrivate)
	in.MerchantName = pointer("비밀 지점")
	if w.create(userA, in); len(w.aliases) != 1 {
		t.Fatalf("개인 거래의 별칭 %v", w.aliases)
	}
	in.ID, in.MerchantID = txID(t), pointer(txID(t))
	if _, err := w.service.Create(t.Context(), userA, in); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("없는 가게 %v", err)
	}
}

func TestShareRatio(t *testing.T) {
	w, s := newCatalog(t)
	patch := func(in HouseholdSettingsPatch) error {
		in.Version = 1
		_, err := w.service.PatchSettings(t.Context(), userA, in)
		return err
	}
	for name, in := range map[string]HouseholdSettingsPatch{
		"통화": {BaseCurrency: pointer("XXX")}, "0일": {MonthStartDay: pointer(0)}, "29일": {MonthStartDay: pointer(29)}, "방식": {ShareMode: pointer(money.ShareMode("random"))},
		"비율의 합":  {ShareMode: pointer(money.ShareCustom), ShareBps: &map[string]int{userA: 6000, userB: 5000}},
		"없는 사람":  {ShareMode: pointer(money.ShareCustom), ShareBps: &map[string]int{userA: 5000, "other": 5000}},
		"잘못된 위치": {Home: change(domain.Point{Lat: 91})},
	} {
		if err := patch(in); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// 2026-05-10에 저장하면 2월 1일부터 4월 30일까지의 수입으로 정한다.
	s.income = map[string]int64{userA: 600000, userB: 400000}
	if err := patch(HouseholdSettingsPatch{ShareMode: pointer(money.ShareIncome)}); err != nil || s.settings.ShareBps[userA] != 6000 || s.settings.ShareBps[userB] != 4000 ||
		s.from != "2026-02-01" || s.to != "2026-04-30" || *s.settings.UpdatedBy != userA {
		t.Fatalf("소득 비례 %+v %s~%s, %v", s.settings, s.from, s.to, err)
	}
	s.income, w.bps = nil, map[string]int{userA: 7000, userB: 3000}
	if err := patch(HouseholdSettingsPatch{ShareMode: pointer(money.ShareIncome)}); err != nil || s.settings.ShareBps[userA] != 7000 {
		t.Fatalf("수입 기록 없음 %+v, %v", s.settings.ShareBps, err)
	}
}

func TestRuleInput(t *testing.T) {
	w := newWorld(t)
	base := CategoryRuleInput{ID: txID(t), Field: RuleRegNo, Operator: RuleEquals, Value: "t-1234 5678 90123", CategoryID: w.food}
	if rule, err := w.service.CreateRule(t.Context(), userA, base); err != nil || rule.Value != "T1234567890123" || rule.Source != RuleByUser || !rule.Enabled {
		t.Fatalf("등록번호 %+v, %v", rule, err)
	}
	for name, edit := range map[string]func(*CategoryRuleInput){
		"식별자": func(in *CategoryRuleInput) { in.ID = domain.ID{} }, "대상": func(in *CategoryRuleInput) { in.Field = "memo" },
		"조건": func(in *CategoryRuleInput) { in.Operator = "regex" }, "값": func(in *CategoryRuleInput) { in.Value = " - " },
		"분류": func(in *CategoryRuleInput) { in.CategoryID = txID(t) }, "분담 구분": func(in *CategoryRuleInput) { in.Scope = pointer(Scope("half")) },
	} {
		in := base
		edit(&in)
		if _, err := w.service.CreateRule(t.Context(), userA, in); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
