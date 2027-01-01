package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/syncer"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type fakeSyncChanges struct {
	page syncer.Page
	err  error
	got  []any
}

func (f *fakeSyncChanges) ListChanges(_ context.Context, userSub, cursor, from string, limit *int) (syncer.Page, error) {
	f.got = []any{userSub, cursor, from, *limit}
	return f.page, f.err
}

func TestHandleListSyncChanges(t *testing.T) {
	id, err := domain.ParseID("01890000-0000-7000-8000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	budget, version, at := int64(9007199254740993), 3, time.Date(2026, 12, 30, 3, 0, 0, 0, time.UTC)
	season := "winter"
	upsert := func(entity syncer.Entity, data any) syncer.Change {
		return syncer.Change{Key: syncer.Key{Entity: entity, ID: id.String()}, Op: syncer.Upsert, Version: &version, Data: data}
	}
	service := &fakeSyncChanges{page: syncer.Page{NextCursor: "next", HasMore: true, Changes: []syncer.Change{
		upsert(syncer.Trip, domain.Trip{ID: id, Title: "교토", StartDate: "2026-12-30", EndDate: "2026-12-31", BudgetJPY: &budget, Version: 3}),
		upsert(syncer.TripDay, domain.TripDay{ID: id, TripID: id, DayNumber: 1, TravelDate: "2026-12-30", Version: 3}),
		upsert(syncer.PlanCard, domain.PlanCard{ID: id, TripID: id, Category: domain.CategoryDining, Details: &domain.DiningDetails{}, Version: 3}),
		upsert(syncer.Checklist, domain.Checklist{ID: id, TripID: id, GroupName: domain.ChecklistPacking, Version: 3}),
		upsert(syncer.ChecklistTemplate, syncer.Template{ID: id, Name: "겨울", Season: &season, Items: []syncer.TemplateItem{{Group: domain.ChecklistPacking, Title: "장갑"}}, Version: 3}),
		upsert(syncer.Media, ports.MediaView{Versioned: ports.Versioned[domain.MediaItem]{Value: domain.MediaItem{ID: id, Version: 3}, Version: 3}}),
		upsert(syncer.UserSettings, syncer.Settings{Values: json.RawMessage(`{"locale":"ja","hide_amounts":true}`), Version: 3}),
		upsert(syncer.Notification, syncer.Notice{ID: id, Kind: "trip.daily_digest", CreatedAt: at, Version: 3}),
		{Key: syncer.Key{Entity: syncer.Trip, ID: id.String()}, Op: syncer.Delete},
	}}}
	cursor, from, limit := "cursor", gen.Start, 9
	ctx := context.WithValue(t.Context(), userKey{}, domain.User{Sub: "sub-seon"})
	response, err := HandleListSyncChanges(ctx, service, gen.ListSyncChangesRequestObject{Params: gen.ListSyncChangesParams{Cursor: &cursor, From: &from, Limit: &limit}})
	if err != nil {
		t.Fatal(err)
	}
	if service.got[0] != "sub-seon" || service.got[1] != "cursor" || service.got[2] != "start" || service.got[3] != 9 {
		t.Fatalf("arguments %v", service.got)
	}
	recorder := httptest.NewRecorder()
	if err := response.VisitListSyncChangesResponse(recorder); err != nil {
		t.Fatal(err)
	}
	var body struct {
		Changes []struct {
			Entity, ID, Op string
			Version        *int
			Data           json.RawMessage
		}
		NextCursor string
		HasMore    bool
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if recorder.Code != 200 || body.NextCursor != "next" || !body.HasMore || len(body.Changes) != 9 {
		t.Fatalf("status %d body %s", recorder.Code, recorder.Body)
	}
	// 항목마다 openapi 스키마로 되돌렸을 때 값이 같아야 한다.
	models := []any{new(gen.Trip), new(gen.TripDay), new(gen.PlanCard), new(gen.Checklist), new(gen.ChecklistTemplate), new(gen.MediaItem), new(gen.UserSettings), new(gen.Notification)}
	for i, model := range models {
		change := body.Changes[i]
		if change.Op != "upsert" || change.Version == nil || *change.Version != 3 {
			t.Errorf("change %+v", change)
		}
		if err := json.Unmarshal(change.Data, model); err != nil {
			t.Errorf("%s: %v", change.Entity, err)
		}
	}
	if trip := models[0].(*gen.Trip); trip.BudgetJpy.MustGet() != budget || trip.Title != "교토" {
		t.Errorf("trip %+v", trip)
	}
	if template := models[4].(*gen.ChecklistTemplate); len(template.Items) != 1 || template.Items[0].GroupName != "packing" || template.Season.MustGet() != "winter" {
		t.Errorf("template %+v", template)
	}
	if settings := models[6].(*gen.UserSettings); settings.Locale != "ja" || !settings.HideAmounts || settings.Theme != "system" || settings.TrackMode != "off" ||
		settings.Notify == nil || settings.CapturePackages == nil || settings.Version != 3 {
		t.Errorf("settings %+v", settings)
	}
	if notice := models[7].(*gen.Notification); notice.Params == nil || !notice.CreatedAt.Equal(at) {
		t.Errorf("notification %+v", notice)
	}
	if last := body.Changes[8]; last.Op != "delete" || last.Version != nil || last.Data != nil {
		t.Errorf("delete %+v", last)
	}

	service.err = domain.ErrCursorExpired
	if _, err := HandleListSyncChanges(ctx, service, gen.ListSyncChangesRequestObject{Params: gen.ListSyncChangesParams{Limit: &limit}}); !errors.Is(err, domain.ErrCursorExpired) {
		t.Fatalf("expired cursor: %v", err)
	}
	if _, err := syncData(struct{}{}); err == nil {
		t.Fatal("unknown data was accepted")
	}
}

// 가계부와 영수증도 조회 응답과 같은 본문으로 보낸다. 본문의 칸이 생성한 모델과 다르면 실패한다.
func TestSyncLedgerModels(t *testing.T) {
	fake, big := &fakeReceipts{}, int64(9007199254740993)
	id, at := fake.id(), time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC)
	month, name, approval := domain.Date("2027-01-01"), "가게", "SECRET-APPROVAL"
	receipt := fake.receipt()
	receipt.ApprovalNo = &approval
	scan := fake.scanOf(receipts.ScanDone)
	scan.RawResult, scan.Usage = json.RawMessage(`{"raw":"SECRET-RAW"}`), receipts.UsageLog{CostUSD: "0.123456"}
	total := money.Money{Minor: big, Currency: "JPY"}
	tests := map[syncer.Entity]struct{ data, model, direct any }{}
	add := func(entity syncer.Entity, data, model, direct any) {
		tests[entity] = struct{ data, model, direct any }{data, model, direct}
	}
	settings := ledger.HouseholdSettings{BaseCurrency: "JPY", MonthStartDay: 1, ShareMode: money.ShareEqual, Home: &domain.Point{Lat: 1, Lng: 2}, Version: 3}
	add(syncer.HouseholdSettings, settings, new(gen.HouseholdSettings), householdSettingsModel(settings))
	account := ledger.Account{ID: id, Name: "카드", Kind: ledger.AccountCreditCard, Currency: "JPY", Visibility: ledger.VisibilityShared, BalanceMinor: -big, BalanceOn: month, Version: 3}
	add(syncer.Account, account, new(gen.Account), accountModel(account))
	category := ledger.Category{ID: id, Code: "food", NameKo: "식비", NameJa: "食費", Flow: ledger.FlowExpense, Version: 3}
	add(syncer.Category, category, new(gen.LedgerCategory), ledgerCategoryModel(category))
	merchant := ledger.Merchant{ID: id, Name: name, Version: 3}
	add(syncer.Merchant, merchant, new(gen.Merchant), merchantModel(merchant))
	rule := ledger.CategoryRule{ID: id, Value: name, CategoryID: id, Version: 3}
	add(syncer.CategoryRule, rule, new(gen.CategoryRule), categoryRuleModel(rule))
	budget := ledger.Budget{ID: id, Kind: ledger.BudgetMonthly, Month: &month, Amount: total, Rollover: ledger.RolloverBoth, CarriedMinor: -300, Version: 3}
	add(syncer.Budget, budget, new(gen.Budget), budgetModel(budget))
	transaction := ledger.Transaction{ID: id, Type: ledger.TypeExpense, Status: ledger.StatusPosted, ReviewState: ledger.ReviewConfirmed, OccurredAt: at, OccurredTZ: "Asia/Tokyo",
		BookedOn: month, Total: total, BaseJPY: big, MerchantName: &name, Scope: ledger.ScopeShared, Visibility: ledger.VisibilityShared,
		Entries:    []ledger.TransactionEntry{{ID: id, AccountID: id, AmountMinor: -big, BaseJPY: -big, AmountState: "final"}},
		Splits:     []ledger.TransactionSplit{{ID: id, CategoryID: id, Amount: total, BaseJPY: big}},
		Shares:     []ledger.TransactionShare{{UserSub: "sub-seon", ShareBps: 10000, OwedJPY: big}},
		ReceiptIDs: []domain.ID{id}, CreatedBy: "sub-seon", CreatedAt: at, UpdatedAt: at, Version: 3}
	add(syncer.Transaction, transaction, new(gen.Transaction), transactionModel(transaction))
	add(syncer.ReceiptScan, scan, new(gen.ReceiptScan), receiptScanModel(scan))
	add(syncer.Receipt, receipt, new(gen.Receipt), receiptModel(receipt))

	for entity, test := range tests {
		change, err := syncChangeModel(syncer.Change{Key: syncer.Key{Entity: entity, ID: id.String()}, Op: syncer.Upsert, Data: test.data})
		if err != nil {
			t.Fatalf("%s: %v", entity, err)
		}
		if !change.Entity.Valid() {
			t.Errorf("%s is not in the SyncEntity enum", entity)
		}
		got, err := json.Marshal(change.Data)
		if err != nil {
			t.Fatal(err)
		}
		direct, err := json.Marshal(test.direct)
		if err != nil {
			t.Fatal(err)
		}
		if !sameJSON(t, got, direct) {
			t.Errorf("%s: %s, want %s", entity, got, direct)
		}
		decoder := json.NewDecoder(bytes.NewReader(got))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(test.model); err != nil {
			t.Errorf("%s: %v", entity, err)
		}
		for _, secret := range []string{"SECRET", "receipts/secret", "0.123456", "12.5", "location", "usage", "raw_result", "approval_no", "r2_key"} {
			if strings.Contains(string(got), secret) {
				t.Errorf("%s exposes %s: %s", entity, secret, got)
			}
		}
	}
	saved := tests[syncer.Transaction].model.(*gen.Transaction)
	if saved.MerchantName.MustGet() != name || saved.Status != "posted" || saved.Total.Minor != big || saved.Entries[0].AmountMinor != -big ||
		len(saved.ReceiptIds) != 1 || saved.CaptureIds == nil || saved.MediaIds == nil {
		t.Errorf("transaction %+v", saved)
	}
	if saved := tests[syncer.Budget].model.(*gen.Budget); saved.CarriedMinor != -300 || saved.Amount.Minor != big {
		t.Errorf("budget %+v", saved)
	}
}

// sameJSON은 숫자의 표기까지 비교한다.
func sameJSON(t *testing.T, a, b []byte) bool {
	t.Helper()
	var values [2]any
	for i, raw := range [][]byte{a, b} {
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if err := decoder.Decode(&values[i]); err != nil {
			t.Fatal(err)
		}
	}
	return reflect.DeepEqual(values[0], values[1])
}
