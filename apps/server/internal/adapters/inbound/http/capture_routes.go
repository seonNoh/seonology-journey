// listCaptures, getCapture, createCaptures, resolveCapture, listCaptureRules, listTransitStations, putTransitStation. a.Captures를 쓴다.

package http

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// captureRatePreparer는 결제로 거래를 만들 때 쓸 환율을 미리 받는다. 외부 서비스를 부르므로 saveOnce가 트랜잭션을 열기 전에 실행한다.
type captureRatePreparer interface {
	PrepareResolve(ctx context.Context, userSub string, id domain.ID, in ledger.CaptureResolution) error
}

var _ captureRatePreparer = (*ledger.Captures)(nil)

func (a *API) ListCaptures(ctx context.Context, req gen.ListCapturesRequestObject) (gen.ListCapturesResponseObject, error) {
	page, err := a.Captures.ListCaptures(ctx, sub(ctx), ledger.CaptureQuery{PageRequest: pageRequest(req.Params.Cursor, req.Params.Limit),
		State: (*ledger.CaptureState)(req.Params.State)})
	if err != nil {
		return nil, err
	}
	return gen.ListCaptures200JSONResponse{Items: mapItems(page.Items, captureModel), NextCursor: nullableValue(page.NextCursor)}, nil
}

func (a *API) GetCapture(ctx context.Context, req gen.GetCaptureRequestObject) (gen.GetCaptureResponseObject, error) {
	value, err := a.Captures.GetCapture(ctx, sub(ctx), domain.ID(req.Id))
	if err != nil {
		return nil, err
	}
	return gen.GetCapture200JSONResponse(captureModel(value)), nil
}

// CreateCaptures의 오류에는 본문의 값을 넣지 않는다. 본문에는 교통카드 번호와 알림 문구가 있다.
func (a *API) CreateCaptures(ctx context.Context, req gen.CreateCapturesRequestObject) (gen.CreateCapturesResponseObject, error) {
	inputs := make([]ledger.CaptureInput, len(req.Body.Captures))
	for i, value := range req.Body.Captures {
		var err error
		if inputs[i], err = captureInput(value); err != nil {
			return nil, err
		}
	}
	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (ledger.CaptureBatch, error) {
		return a.Captures.CreateCaptures(ctx, sub(ctx), inputs)
	}, func(value ledger.CaptureBatch) gen.CaptureBatchResult {
		return gen.CaptureBatchResult{Captures: mapItems(value.Captures, captureModel), Duplicates: int32(value.Duplicates)}
	})
	if err != nil {
		return nil, err
	}
	return gen.CreateCaptures200JSONResponse(model), nil
}

func (a *API) ResolveCapture(ctx context.Context, req gen.ResolveCaptureRequestObject) (gen.ResolveCaptureResponseObject, error) {
	id := domain.ID(req.Id)
	input := ledger.CaptureResolution{Version: int(req.Body.Version), Action: ledger.CaptureAction(req.Body.Action),
		TransactionID: (*domain.ID)(req.Body.TransactionId), AccountID: (*domain.ID)(req.Body.AccountId), CategoryID: (*domain.ID)(req.Body.CategoryId),
		Scope: mapPointer(req.Body.Scope, scopeInput), TripID: mapPatch(req.Body.TripId, func(id gen.ID) domain.ID { return domain.ID(id) })}
	if preparer, ok := a.Captures.(captureRatePreparer); ok {
		if err := preparer.PrepareResolve(ctx, sub(ctx), id, input); err != nil {
			return nil, err
		}
	}
	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (ledger.Capture, error) {
		return a.Captures.ResolveCapture(ctx, sub(ctx), id, input)
	}, captureModel)
	if err != nil {
		return nil, err
	}
	return gen.ResolveCapture200JSONResponse(model), nil
}

func (a *API) ListCaptureRules(ctx context.Context, _ gen.ListCaptureRulesRequestObject) (gen.ListCaptureRulesResponseObject, error) {
	rules, err := a.Captures.ListCaptureRules(ctx, sub(ctx))
	if err != nil {
		return nil, err
	}
	return gen.ListCaptureRules200JSONResponse{Items: mapItems(rules, captureRuleModel), NextCursor: nullableValue[string](nil)}, nil
}

func (a *API) ListTransitStations(ctx context.Context, _ gen.ListTransitStationsRequestObject) (gen.ListTransitStationsResponseObject, error) {
	stations, err := a.Captures.ListStations(ctx, sub(ctx))
	if err != nil {
		return nil, err
	}
	return gen.ListTransitStations200JSONResponse{Items: mapItems(stations, transitStationModel), NextCursor: nullableValue[string](nil)}, nil
}

func (a *API) PutTransitStation(ctx context.Context, req gen.PutTransitStationRequestObject) (gen.PutTransitStationResponseObject, error) {
	code, err := transitCode(req.Code)
	if err != nil {
		return nil, err
	}
	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (ledger.TransitStation, error) {
		return a.Captures.PutStation(ctx, sub(ctx), code, req.Body.Name)
	}, transitStationModel)
	if err != nil {
		return nil, err
	}
	return gen.PutTransitStation200JSONResponse(model), nil
}

var transitCodePattern = regexp.MustCompile(`^([0-9]{1,3})-([0-9]{1,3})-([0-9]{1,3})$`)

// transitCode는 주소의 「지역-노선-역」이다.
func transitCode(value string) (ledger.TransitCode, error) {
	parts := transitCodePattern.FindStringSubmatch(value)
	if parts == nil {
		return ledger.TransitCode{}, domain.ErrValidation
	}
	var numbers [3]int
	for i := range numbers {
		var err error
		if numbers[i], err = strconv.Atoi(parts[i+1]); err != nil {
			return ledger.TransitCode{}, domain.ErrValidation
		}
	}
	return ledger.TransitCode{Region: numbers[0], Line: numbers[1], Station: numbers[2]}, nil
}

func captureInput(value gen.CaptureInput) (ledger.CaptureInput, error) {
	input := ledger.CaptureInput{ID: domain.ID(value.Id), Source: ledger.CaptureSource(value.Source), Kind: (*ledger.CaptureKind)(value.Kind),
		AccountID:    mapPatch(value.AccountId, func(id gen.ID) domain.ID { return domain.ID(id) }).Value,
		MerchantText: mapPatch(value.MerchantText, identity[string]).Value, OccurredAt: value.OccurredAt, OccurredOn: mapPointer(value.OccurredOn, dateInput),
		OccurredTZ: value.OccurredTz, CardLast4: value.CardLast4, DedupKey: value.DedupKey}
	if value.Amount != nil {
		amount, err := moneyInput(*value.Amount)
		if err != nil {
			return input, err
		}
		input.Amount = &amount
	}
	if masked := mapPatch(value.MaskedText, secret.NewText).Value; masked != nil && !masked.Empty() {
		input.MaskedText = masked
	}
	if value.Parsed != nil {
		raw, err := json.Marshal(value.Parsed)
		if err != nil {
			return input, domain.ErrValidation
		}
		input.Parsed = raw
	}
	if use := value.Transit; use != nil {
		station := func(code gen.TransitStationCode) ledger.TransitCode {
			return ledger.TransitCode{Region: int(code.Region), Line: int(code.Line), Station: int(code.Station)}
		}
		input.Transit = &ledger.TransitUse{CardID: secret.NewText(use.CardId), Serial: int(use.Serial), BalanceMinor: use.BalanceMinor,
			Process: int(use.Process), From: mapPatch(use.From, station).Value, To: mapPatch(use.To, station).Value}
	}
	return input, nil
}
