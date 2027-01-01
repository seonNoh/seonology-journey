package ledger

import (
	"context"
	"errors"
	"regexp"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	categoryNameLimit = 40
	iconLimit         = 40

	codeMisc        = "misc"
	codeOtherIncome = "in.other"
)

var categoryCode = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,30}(\.[a-z0-9_-]{1,30})?$`)

func (s *Service) ListCategories(ctx context.Context, userSub string, page ports.PageRequest) (ports.Page[Category], error) {
	return s.Categories.Categories(ctx, userSub, page)
}

func (s *Service) CreateCategory(ctx context.Context, userSub string, in CategoryInput) (Category, error) {
	// SortOrder가 0이면 저장소가 맨 뒤의 순서를 정한다.
	category := Category{ID: in.ID, ParentID: in.ParentID, Code: in.Code, NameKo: in.NameKo, NameJa: in.NameJa, Flow: in.Flow,
		CostType: CostVariable, Icon: in.Icon}
	if !in.ID.Valid() || !categoryCode.MatchString(in.Code) {
		return Category{}, invalid("분류 코드")
	}
	if in.Flow != FlowExpense && in.Flow != FlowIncome && in.Flow != FlowNonConsumption {
		return Category{}, invalid("분류 종류")
	}
	if in.ParentID != nil {
		parent, err := s.Categories.Category(ctx, userSub, *in.ParentID)
		if errors.Is(err, domain.ErrNotFound) {
			return Category{}, invalid("상위 분류")
		} else if err != nil {
			return Category{}, err
		}
		if parent.ParentID != nil || parent.Flow != in.Flow {
			return Category{}, invalid("상위 분류")
		}
		category.CostType = parent.CostType
	}
	setValue(&category.CostType, in.CostType)
	if err := checkCategory(&category); err != nil {
		return Category{}, err
	}
	return s.Categories.SaveCategory(ctx, userSub, category, 0)
}

func (s *Service) PatchCategory(ctx context.Context, userSub string, id domain.ID, in CategoryPatch) (Category, error) {
	category, err := s.Categories.Category(ctx, userSub, id)
	if err != nil {
		return Category{}, err
	}
	if err := kit.CheckVersion(category.Version, in.Version); err != nil {
		return Category{}, err
	}
	setValue(&category.NameKo, in.NameKo)
	setValue(&category.NameJa, in.NameJa)
	setValue(&category.CostType, in.CostType)
	setValue(&category.Icon, in.Icon)
	setValue(&category.SortOrder, in.SortOrder)
	if in.Archived != nil {
		if !*in.Archived {
			category.ArchivedAt = nil
		} else if category.ArchivedAt == nil {
			now := s.now()
			category.ArchivedAt = &now
		}
	}
	if err := checkCategory(&category); err != nil {
		return Category{}, err
	}
	return s.Categories.SaveCategory(ctx, userSub, category, in.Version)
}

func checkCategory(c *Category) error {
	var err error
	if c.NameKo, err = text(c.NameKo, "분류 이름", categoryNameLimit); err != nil {
		return err
	}
	if c.NameJa, err = text(c.NameJa, "분류 이름", categoryNameLimit); err != nil {
		return err
	}
	if c.Icon, err = text(c.Icon, "아이콘", iconLimit); err != nil {
		return err
	}
	if c.CostType != CostFixed && c.CostType != CostVariable {
		return invalid("고정비 구분")
	}
	return nil
}
