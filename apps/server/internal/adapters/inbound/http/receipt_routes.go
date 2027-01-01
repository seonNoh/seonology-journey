package http

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/receipt"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// 영수증의 응답에는 만료되는 서명 주소가 들어 있다. 멱등 키에 저장하지 않고, 다시 온 요청에는 지금 상태로 새로 만들어 답한다.

// CreateReceiptScan은 같은 멱등 키로 다시 오면 업로드 주소를 새로 발급한다.
func (a *API) CreateReceiptScan(ctx context.Context, req gen.CreateReceiptScanRequestObject) (gen.CreateReceiptScanResponseObject, error) {
	input, err := receiptScanInput(*req.Body)
	if err != nil {
		return nil, err
	}
	create := func(ctx context.Context) (receipts.ScanCreated, error) {
		return a.Receipts.CreateScan(ctx, sub(ctx), input)
	}
	model, err := saveOnce(ctx, a, http.StatusCreated, create, receiptScanCreatedModel, rebuildWith(create, receiptScanCreatedModel))
	if err != nil {
		return nil, err
	}
	return gen.CreateReceiptScan201JSONResponse(model), nil
}

func rebuildWith[V, T any](read func(context.Context) (V, error), model func(V) T) kit.Option[T] {
	return kit.SkipStoreResponse(func(ctx context.Context) (T, error) {
		value, err := read(ctx)
		if err != nil {
			var empty T
			return empty, err
		}
		return model(value), nil
	})
}

func (a *API) GetReceiptScan(ctx context.Context, req gen.GetReceiptScanRequestObject) (gen.GetReceiptScanResponseObject, error) {
	value, err := a.Receipts.GetScan(ctx, sub(ctx), domain.ID(req.Id))
	if err != nil {
		return nil, err
	}
	return gen.GetReceiptScan200JSONResponse(receiptScanModel(value)), nil
}

// SubmitReceiptScan은 이미 제출한 스캔이면 지금 상태로 답한다. openapi.yaml의 성공 응답은 202 하나이다.
func (a *API) SubmitReceiptScan(ctx context.Context, req gen.SubmitReceiptScanRequestObject) (gen.SubmitReceiptScanResponseObject, error) {
	model, err := saveOnce(ctx, a, http.StatusAccepted, func(ctx context.Context) (receipts.Scan, error) {
		return a.Receipts.SubmitScan(ctx, sub(ctx), domain.ID(req.Id))
	}, receiptScanModel)
	if err != nil {
		return nil, err
	}
	return gen.SubmitReceiptScan202JSONResponse(model), nil
}

func (a *API) RetryReceiptScan(ctx context.Context, req gen.RetryReceiptScanRequestObject) (gen.RetryReceiptScanResponseObject, error) {
	model, err := saveOnce(ctx, a, http.StatusAccepted, func(ctx context.Context) (receipts.Scan, error) {
		return a.Receipts.RetryScan(ctx, sub(ctx), domain.ID(req.Id))
	}, receiptScanModel)
	if err != nil {
		return nil, err
	}
	return gen.RetryReceiptScan202JSONResponse(model), nil
}

func (a *API) DeleteReceiptScan(ctx context.Context, req gen.DeleteReceiptScanRequestObject) (gen.DeleteReceiptScanResponseObject, error) {
	if err := runOnce(ctx, a, func(ctx context.Context) error {
		return a.Receipts.DeleteScan(ctx, sub(ctx), domain.ID(req.Id))
	}); err != nil {
		return nil, err
	}
	return gen.DeleteReceiptScan204Response{}, nil
}

func (a *API) ListReceipts(ctx context.Context, req gen.ListReceiptsRequestObject) (gen.ListReceiptsResponseObject, error) {
	query := receipts.ReceiptQuery{
		PageRequest: ports.PageRequest{Cursor: req.Params.Cursor, Limit: req.Params.Limit},
		State:       (*receipts.ReviewState)(req.Params.State),
		TripID:      (*domain.ID)(req.Params.Trip),
		From:        mapPointer(req.Params.From, dateInput),
		To:          mapPointer(req.Params.To, dateInput),
	}
	page, err := a.Receipts.ListReceipts(ctx, sub(ctx), query)
	if err != nil {
		return nil, err
	}
	return gen.ListReceipts200JSONResponse{Items: mapItems(page.Items, receiptModel), NextCursor: nullableValue(page.NextCursor)}, nil
}

func (a *API) GetReceipt(ctx context.Context, req gen.GetReceiptRequestObject) (gen.GetReceiptResponseObject, error) {
	value, err := a.Receipts.GetReceipt(ctx, sub(ctx), domain.ID(req.Id))
	if err != nil {
		return nil, err
	}
	return gen.GetReceipt200JSONResponse(receiptModel(value)), nil
}

func (a *API) PatchReceipt(ctx context.Context, req gen.PatchReceiptRequestObject) (gen.PatchReceiptResponseObject, error) {
	id := domain.ID(req.Id)
	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (receipts.Receipt, error) {
		return a.Receipts.PatchReceipt(ctx, sub(ctx), id, receiptPatchInput(*req.Body))
	}, receiptModel, a.currentReceipt(id))
	if err != nil {
		return nil, err
	}
	return gen.PatchReceipt200JSONResponse(model), nil
}

func (a *API) currentReceipt(id domain.ID) kit.Option[gen.Receipt] {
	return rebuildWith(func(ctx context.Context) (receipts.Receipt, error) { return a.Receipts.GetReceipt(ctx, sub(ctx), id) }, receiptModel)
}

// receiptConfirmer는 receipts.Service가 UseCases 밖에서 제공하는 확정 기능이다.
type receiptConfirmer interface {
	// PrepareConfirm은 외화 영수증의 환율을 저장 트랜잭션보다 먼저 받아 둔다.
	PrepareConfirm(ctx context.Context, userSub string, id domain.ID) error
	GetConfirmed(ctx context.Context, userSub string, id domain.ID) (receipts.ConfirmResult, error)
}

func (a *API) ConfirmReceipt(ctx context.Context, req gen.ConfirmReceiptRequestObject) (gen.ConfirmReceiptResponseObject, error) {
	id := domain.ID(req.Id)
	confirmer, ok := a.Receipts.(receiptConfirmer)
	if !ok {
		return nil, errNotImplemented
	}
	if err := confirmer.PrepareConfirm(ctx, sub(ctx), id); err != nil {
		return nil, err
	}
	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (receipts.ConfirmResult, error) {
		return a.Receipts.ConfirmReceipt(ctx, sub(ctx), id, receiptConfirmInput(*req.Body))
	}, receiptConfirmModel, rebuildWith(func(ctx context.Context) (receipts.ConfirmResult, error) {
		return confirmer.GetConfirmed(ctx, sub(ctx), id)
	}, receiptConfirmModel))
	if err != nil {
		return nil, err
	}
	return gen.ConfirmReceipt200JSONResponse(model), nil
}

func (a *API) RejectReceipt(ctx context.Context, req gen.RejectReceiptRequestObject) (gen.RejectReceiptResponseObject, error) {
	id := domain.ID(req.Id)
	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (receipts.Receipt, error) {
		return a.Receipts.RejectReceipt(ctx, sub(ctx), id, int(req.Body.Version))
	}, receiptModel, a.currentReceipt(id))
	if err != nil {
		return nil, err
	}
	return gen.RejectReceipt200JSONResponse(model), nil
}

func (a *API) SearchReceiptItems(ctx context.Context, req gen.SearchReceiptItemsRequestObject) (gen.SearchReceiptItemsResponseObject, error) {
	page, err := a.Receipts.SearchItems(ctx, sub(ctx), receipts.PriceQuery{
		PageRequest: ports.PageRequest{Cursor: req.Params.Cursor, Limit: req.Params.Limit}, Q: req.Params.Q})
	if err != nil {
		return nil, err
	}
	return gen.SearchReceiptItems200JSONResponse{Items: mapItems(page.Items, func(value receipts.PriceHistory) gen.PriceHistory {
		return gen.PriceHistory{Name: value.Name, Points: mapItems(value.Points, pricePointModel), Lowest: nullableValue(mapPointer(value.Lowest, pricePointModel))}
	}), NextCursor: nullableValue(page.NextCursor)}, nil
}

func toID(value gen.ID) domain.ID   { return domain.ID(value) }
func fromID(value domain.ID) gen.ID { return gen.ID(value) }
func toInt(value int32) int         { return int(value) }
func fromInt(value int) int32       { return int32(value) }

func receiptScanInput(body gen.ReceiptScanCreateRequest) (receipts.ScanInput, error) {
	input := receipts.ScanInput{
		ID:         domain.ID(body.Id),
		Source:     receipts.Source(body.Source),
		Visibility: (*ledger.Visibility)(body.Visibility),
		TripID:     mapPatch(body.TripId, toID).Value,
		CapturedAt: body.CapturedAt,
		CapturedTZ: body.CapturedTz,
		Location:   mapPatch(body.Location, func(value gen.Coordinates) domain.Point { return domain.Point{Lat: value.Lat, Lng: value.Lng} }).Value,
		Files: mapItems(body.Files, func(file gen.ReceiptFileInput) receipts.ScanFileInput {
			return receipts.ScanFileInput{Page: int(file.Page), MIMEType: string(file.MimeType), ByteSize: file.ByteSize, SHA256Hex: file.Sha256Hex,
				WidthPX: mapPointer(file.WidthPx, toInt), HeightPX: mapPointer(file.HeightPx, toInt)}
		}),
	}
	if body.DeviceDraft != nil {
		draft, err := json.Marshal(body.DeviceDraft)
		if err != nil {
			return input, domain.ErrValidation
		}
		input.DeviceDraft = draft
	}
	return input, nil
}

func receiptPatchInput(body gen.ReceiptPatchRequest) receipts.ReceiptPatch {
	patch := receipts.ReceiptPatch{
		Version:         int(body.Version),
		Kind:            (*receipt.Kind)(body.Kind),
		MerchantName:    mapPatch(body.MerchantName, identity[string]),
		Branch:          mapPatch(body.Branch, identity[string]),
		MerchantID:      mapPatch(body.MerchantId, toID),
		Phone:           mapPatch(body.Phone, identity[string]),
		IssuedAt:        mapPatch(body.IssuedAt, identity[time.Time]),
		IssuedTZ:        body.IssuedTz,
		IssuedOn:        mapPointer(body.IssuedOn, dateInput),
		Currency:        body.Currency,
		TotalMinor:      body.TotalMinor,
		TaxMode:         (*receipt.TaxMode)(body.TaxMode),
		PointsUsedMinor: mapPatch(body.PointsUsedMinor, identity[int64]),
		People:          mapPatch(body.People, toInt),
		Visibility:      (*ledger.Visibility)(body.Visibility),
	}
	if body.Items != nil {
		items := mapItems(*body.Items, func(item gen.ReceiptItemInput) receipts.ReceiptItemInput {
			input := receipts.ReceiptItemInput{ID: mapPointer(item.Id, toID), NameRaw: item.NameRaw, NameKo: mapPatch(item.NameKo, identity[string]).Value,
				Quantity: mapPatch(item.Quantity, identity[string]).Value, UnitPriceMinor: mapPatch(item.UnitPriceMinor, identity[int64]).Value,
				AmountMinor: item.AmountMinor, TaxRate: mapPatch(item.TaxRate, identity[string]).Value, CategoryID: mapPatch(item.CategoryId, toID).Value}
			if item.DiscountMinor != nil {
				input.DiscountMinor = *item.DiscountMinor
			}
			return input
		})
		patch.Items = &items
	}
	return patch
}

// receiptConfirmInput은 split_by_item이 없으면, 분류 하나를 고른 요청만 한 줄로 저장하고 나머지는 품목 분류별로 나눈다.
func receiptConfirmInput(body gen.ReceiptConfirmRequest) receipts.ConfirmInput {
	split := body.CategoryId == nil
	if body.SplitByItem != nil {
		split = *body.SplitByItem
	}
	return receipts.ConfirmInput{
		Version:       int(body.Version),
		TransactionID: mapPointer(body.TransactionId, toID),
		Scope:         (*ledger.Scope)(body.Scope),
		AccountID:     mapPointer(body.AccountId, toID),
		CategoryID:    mapPointer(body.CategoryId, toID),
		SplitByItem:   split,
		OurShareMinor: body.OurShareMinor,
		TripID:        mapPatch(body.TripId, toID),
		PlaceID:       mapPatch(body.PlaceId, toID),
		VisitID:       mapPatch(body.VisitId, toID),
		CardID:        mapPatch(body.CardId, toID),
	}
}

func receiptScanModel(value receipts.Scan) gen.ReceiptScan {
	model := gen.ReceiptScan{
		Booking:     nullableValue(mapPointer(value.Booking, voucherDraftModel)),
		CapturedAt:  nullableValue(value.CapturedAt),
		CapturedTz:  nullableValue(value.CapturedTZ),
		CreatedAt:   value.CreatedAt,
		DocType:     nullableValue(mapPointer(value.DocType, func(kind receipt.DocType) string { return string(kind) })),
		FailureCode: nullableValue(value.FailureCode),
		Id:          gen.ID(value.ID),
		OwnerSub:    value.OwnerSub,
		ReceiptIds:  mapItems(value.ReceiptIDs, fromID),
		Source:      gen.ReceiptSource(value.Source),
		State:       gen.ReceiptScanState(value.State),
		TripId:      nullableValue(mapPointer(value.TripID, fromID)),
		Version:     int32(value.Version),
		Visibility:  gen.ReceiptScanVisibility(value.Visibility),
	}
	if len(value.DeviceDraft) > 0 {
		draft := new(gen.JsonObject)
		if json.Unmarshal(value.DeviceDraft, draft) == nil {
			model.DeviceDraft = draft
		}
	}
	return model
}

func receiptScanCreatedModel(value receipts.ScanCreated) gen.ReceiptScanCreated {
	return gen.ReceiptScanCreated{
		Scan:                receiptScanModel(value.Scan),
		DuplicateReceiptIds: mapItems(value.DuplicateReceiptIDs, fromID),
		Uploads: mapItems(value.Uploads, func(upload receipts.PageUpload) gen.ReceiptPageUpload {
			headers := upload.Target.Headers
			if headers == nil {
				headers = map[string]string{}
			}
			return gen.ReceiptPageUpload{Page: int32(upload.Page), Target: gen.UploadTarget{Method: http.MethodPut, Url: upload.Target.URL,
				Headers: headers, ExpiresAt: upload.Target.ExpiresAt}}
		}),
	}
}

func receiptModel(value receipts.Receipt) gen.Receipt {
	return gen.Receipt{
		Address: nullableValue(value.Address),
		Branch:  nullableValue(value.Branch),
		Checks: mapItems(value.Checks, func(check receipt.Check) gen.ReceiptCheck {
			return gen.ReceiptCheck{Code: gen.ReceiptCheckCode(check.Code), Passed: check.Passed, ActualMinor: nullableValue(check.ActualMinor),
				ExpectedMinor: nullableValue(check.ExpectedMinor)}
		}),
		ConfirmedAt: nullableValue(value.ConfirmedAt),
		ConfirmedBy: nullableValue(value.ConfirmedBy),
		CreatedAt:   value.CreatedAt,
		Currency:    nullableValue(value.Currency),
		CutOff:      value.CutOff,
		Discounts: mapItems(value.Discounts, func(discount receipts.ReceiptDiscount) gen.ReceiptDiscount {
			return gen.ReceiptDiscount{Name: discount.Name, AmountMinor: discount.AmountMinor}
		}),
		DuplicateOf: nullableValue(mapPointer(value.DuplicateOf, fromID)),
		Handwritten: value.Handwritten,
		Id:          gen.ID(value.ID),
		Images: mapItems(value.Images, func(image receipts.PageImage) gen.ReceiptPageImage {
			return gen.ReceiptPageImage{Page: int32(image.Page), Url: image.URL, WidthPx: nullableValue(mapPointer(image.WidthPX, fromInt)),
				HeightPx: nullableValue(mapPointer(image.HeightPX, fromInt))}
		}),
		IssuedAt:     nullableValue(value.IssuedAt),
		IssuedOn:     nullableValue(mapPointer(value.IssuedOn, func(on domain.Date) openapi_types.Date { return dateModel(on) })),
		IssuedTz:     nullableValue(value.IssuedTZ),
		Items:        mapItems(value.Items, receiptItemModel),
		Kind:         gen.ReceiptKind(value.Kind),
		Lang:         nullableValue(value.Lang),
		MerchantId:   nullableValue(mapPointer(value.MerchantID, fromID)),
		MerchantKo:   nullableValue(value.MerchantKo),
		MerchantName: nullableValue(value.MerchantName),
		OwnerSub:     value.OwnerSub,
		Payments: mapItems(value.Payments, func(payment receipts.ReceiptPayment) gen.ReceiptPayment {
			return gen.ReceiptPayment{Method: gen.ReceiptPaymentMethod(payment.Method), Brand: nullableValue(payment.Brand), Last4: nullableValue(payment.Last4),
				AmountMinor: nullableValue(payment.AmountMinor), AccountId: nullableValue(mapPointer(payment.AccountID, fromID))}
		}),
		People:          nullableValue(mapPointer(value.People, fromInt)),
		Phone:           nullableValue(value.Phone),
		PointsEarned:    nullableValue(value.PointsEarned),
		PointsUsedMinor: nullableValue(value.PointsUsedMinor),
		ReceiptNo:       nullableValue(value.ReceiptNo),
		RegNo:           nullableValue(value.RegNo),
		ReviewState:     gen.ReceiptReviewState(value.ReviewState),
		ScanId:          gen.ID(value.ScanID),
		Seq:             int32(value.Seq),
		SubtotalMinor:   nullableValue(value.SubtotalMinor),
		Suggested:       receiptSuggestionModel(value.Suggested),
		TaxMinor:        nullableValue(value.TaxMinor),
		TaxMode:         nullableValue(mapPointer(value.TaxMode, func(mode receipt.TaxMode) gen.ReceiptTaxMode { return gen.ReceiptTaxMode(mode) })),
		Taxes: mapItems(value.Taxes, func(tax receipts.ReceiptTax) gen.ReceiptTax {
			return gen.ReceiptTax{Rate: tax.Rate, BaseMinor: nullableValue(tax.BaseMinor), TaxMinor: nullableValue(tax.TaxMinor), Included: nullableValue(tax.Included)}
		}),
		TimeKnown:     value.TimeKnown,
		TotalMinor:    nullableValue(value.TotalMinor),
		TransactionId: nullableValue(mapPointer(value.TransactionID, fromID)),
		Unsure:        nonNil(value.Unsure),
		Version:       int32(value.Version),
		Visibility:    gen.ReceiptVisibility(value.Visibility),
	}
}

func receiptItemModel(value receipts.ReceiptItem) gen.ReceiptItem {
	return gen.ReceiptItem{
		AmountMinor: value.AmountMinor,
		CategoryId:  nullableValue(mapPointer(value.CategoryID, fromID)),
		CategorySource: nullableValue(mapPointer(value.CategorySource, func(source ledger.ClassificationSource) gen.ReceiptItemCategorySource {
			return gen.ReceiptItemCategorySource(source)
		})),
		DiscountMinor:  value.DiscountMinor,
		Id:             gen.ID(value.ID),
		LastPrice:      nullableValue(mapPointer(value.LastPrice, pricePointModel)),
		Line:           int32(value.Line),
		NameKo:         nullableValue(value.NameKo),
		NameRaw:        value.NameRaw,
		Quantity:       nullableValue(value.Quantity),
		SizeUnit:       nullableValue(mapPointer(value.SizeUnit, func(unit string) gen.ReceiptItemSizeUnit { return gen.ReceiptItemSizeUnit(unit) })),
		SizeValue:      nullableValue(value.SizeValue),
		TaxRate:        nullableValue(value.TaxRate),
		UnitPriceMinor: nullableValue(value.UnitPriceMinor),
	}
}

func receiptSuggestionModel(value receipts.Suggestion) gen.ReceiptSuggestion {
	return gen.ReceiptSuggestion{
		AccountId:  nullableValue(mapPointer(value.AccountID, fromID)),
		CardId:     nullableValue(mapPointer(value.CardID, fromID)),
		CategoryId: nullableValue(mapPointer(value.CategoryID, fromID)),
		Matches: mapItems(value.Matches, func(match receipts.TransactionMatch) gen.MatchCandidate {
			return gen.MatchCandidate{TransactionId: gen.ID(match.TransactionID), Score: int32(match.Score), MerchantName: nullableValue(match.MerchantName),
				BookedOn: dateModel(match.BookedOn), Total: moneyModel(match.Total)}
		}),
		PlaceId: nullableValue(mapPointer(value.PlaceID, fromID)),
		Scope:   gen.LedgerScope(value.Scope),
		TripId:  nullableValue(mapPointer(value.TripID, fromID)),
		VisitId: nullableValue(mapPointer(value.VisitID, fromID)),
	}
}

func pricePointModel(value receipts.PricePoint) gen.PricePoint {
	return gen.PricePoint{BoughtOn: dateModel(value.BoughtOn), MerchantName: nullableValue(value.MerchantName), PerUnit: nullableValue(value.PerUnit),
		ReceiptId: gen.ID(value.ReceiptID), UnitPrice: moneyModel(value.UnitPrice)}
}

func receiptConfirmModel(value receipts.ConfirmResult) gen.ReceiptConfirmResult {
	return gen.ReceiptConfirmResult{Receipt: receiptModel(value.Receipt), Transaction: transactionModel(value.Transaction)}
}
