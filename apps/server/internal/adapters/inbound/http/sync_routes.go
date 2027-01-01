package http

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/oapi-codegen/nullable"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/syncer"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// SyncChanges는 변경 목록을 만든다. *syncer.Service가 구현한다.
type SyncChanges interface {
	ListChanges(ctx context.Context, userSub, cursor, from string, limit *int) (syncer.Page, error)
}

var _ SyncChanges = (*syncer.Service)(nil)

func (a *API) ListSyncChanges(ctx context.Context, request gen.ListSyncChangesRequestObject) (gen.ListSyncChangesResponseObject, error) {
	return HandleListSyncChanges(ctx, a.Sync, request)
}

// HandleListSyncChanges는 GET /api/v1/sync/changes에 응답한다.
func HandleListSyncChanges(ctx context.Context, service SyncChanges, request gen.ListSyncChangesRequestObject) (gen.ListSyncChangesResponseObject, error) {
	var cursor, from string
	if request.Params.Cursor != nil {
		cursor = *request.Params.Cursor
	}
	if request.Params.From != nil {
		from = string(*request.Params.From)
	}
	page, err := service.ListChanges(ctx, sub(ctx), cursor, from, request.Params.Limit)
	if err != nil {
		return nil, err
	}
	result := gen.ListSyncChanges200JSONResponse{Changes: make([]gen.SyncChange, 0, len(page.Changes)),
		NextCursor: page.NextCursor, HasMore: page.HasMore}
	for _, change := range page.Changes {
		model, err := syncChangeModel(change)
		if err != nil {
			return nil, err
		}
		result.Changes = append(result.Changes, model)
	}
	return result, nil
}

func syncChangeModel(change syncer.Change) (gen.SyncChange, error) {
	model := gen.SyncChange{Entity: gen.SyncEntity(change.Entity), Id: change.ID, Op: gen.SyncChangeOp(change.Op),
		Version: nullable.NewNullNullable[int32]()}
	if change.Version != nil {
		model.Version.Set(int32(*change.Version))
	}
	if change.Op == syncer.Delete {
		return model, nil
	}
	data, err := syncData(change.Data)
	if err != nil {
		return model, fmt.Errorf("sync %s: %w", change.Entity, err)
	}
	model.Data = &data
	return model, nil
}

// syncData는 항목을 그 항목의 조회 응답과 같은 형식으로 바꾼다.
func syncData(value any) (gen.JsonObject, error) {
	var model any
	switch value := value.(type) {
	case domain.Trip:
		model = tripModel(value)
	case domain.TripDay:
		model = tripDayModel(value)
	case domain.PlanCard:
		model = planCardModel(value)
	case domain.Checklist:
		model = checklistModel(value)
	case syncer.Template:
		model = syncTemplateModel(value)
	case ports.MediaView:
		model = mediaItemModel(value)
	case syncer.Settings:
		settings, err := syncSettingsModel(value)
		if err != nil {
			return nil, err
		}
		model = settings
	case syncer.Notice:
		model = syncNoticeModel(value)
	case ledger.HouseholdSettings:
		model = householdSettingsModel(value)
	case ledger.Account:
		model = accountModel(value)
	case ledger.Category:
		model = ledgerCategoryModel(value)
	case ledger.Merchant:
		model = merchantModel(value)
	case ledger.CategoryRule:
		model = categoryRuleModel(value)
	case ledger.Budget:
		model = budgetModel(value)
	case ledger.Transaction:
		model = transactionModel(value)
	case receipts.Scan:
		model = receiptScanModel(value)
	case receipts.Receipt:
		model = receiptModel(value)
	default:
		return nil, fmt.Errorf("unsupported data %T", value)
	}
	raw, err := json.Marshal(model)
	if err != nil {
		return nil, err
	}
	// 큰 정수가 float64를 거치며 바뀌지 않도록 숫자의 표기를 그대로 둔다.
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var data gen.JsonObject
	err = decoder.Decode(&data)
	return data, err
}

func syncTemplateModel(value syncer.Template) gen.ChecklistTemplate {
	return gen.ChecklistTemplate{
		Id: gen.ID(value.ID),
		Items: mapItems(value.Items, func(item syncer.TemplateItem) gen.ChecklistTemplateItem {
			return gen.ChecklistTemplateItem{GroupName: gen.ChecklistGroup(item.Group), Title: item.Title}
		}),
		Name:    value.Name,
		Season:  nullableValue(mapPointer(value.Season, func(value string) gen.ChecklistTemplateSeason { return gen.ChecklistTemplateSeason(value) })),
		Version: int32(value.Version),
	}
}

// syncSettingsModel은 저장된 칸을 기본값 위에 덮는다.
func syncSettingsModel(value syncer.Settings) (gen.UserSettings, error) {
	settings := gen.UserSettings{Locale: "ko", Theme: "system", TrackMode: "off",
		QuietFrom: nullable.NewNullNullable[string](), QuietTo: nullable.NewNullNullable[string]()}
	if len(value.Values) > 0 {
		if err := json.Unmarshal(value.Values, &settings); err != nil {
			return settings, err
		}
	}
	settings.CapturePackages = nonNil(settings.CapturePackages)
	if settings.Notify == nil {
		settings.Notify = map[string]bool{}
	}
	settings.Version = int32(value.Version)
	return settings, nil
}

func syncNoticeModel(value syncer.Notice) gen.Notification {
	params := value.Params
	if params == nil {
		params = map[string]string{}
	}
	return gen.Notification{
		CreatedAt: value.CreatedAt,
		Id:        gen.ID(value.ID),
		Kind:      value.Kind,
		Link:      nullableValue(value.Link),
		Params:    params,
		ReadAt:    nullableValue(value.ReadAt),
		Version:   int32(value.Version),
	}
}
