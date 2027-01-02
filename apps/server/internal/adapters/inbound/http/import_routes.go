// listImportProfiles, previewImport, commitImport. a.Imports를 쓴다.

package http

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// importFieldLimit은 파일이 아닌 칸의 크기이다.
const importFieldLimit = 64 << 10

// ListImportProfiles는 형식이 몇 개뿐이므로 나누지 않고 모두 보낸다.
func (a *API) ListImportProfiles(ctx context.Context, _ gen.ListImportProfilesRequestObject) (gen.ListImportProfilesResponseObject, error) {
	profiles, err := a.Imports.ListProfiles(ctx, sub(ctx))
	if err != nil {
		return nil, err
	}
	return gen.ListImportProfiles200JSONResponse{NextCursor: nullableValue[string](nil), Items: mapItems(profiles, func(value ledger.ImportProfile) gen.ImportProfile {
		return gen.ImportProfile{Id: idModel(value.ID), Name: value.Name, Builtin: value.Builtin, Spec: jsonObjectModel(value.Spec)}
	})}, nil
}

// PreviewImport는 Idempotency-Key를 저장하지 않는다. 다시 보내면 새로 미리 보며, 거래와 결제는 바뀌지 않는다.
func (a *API) PreviewImport(ctx context.Context, req gen.PreviewImportRequestObject) (gen.PreviewImportResponseObject, error) {
	if sub(ctx) == "" {
		return nil, domain.ErrUnauthorized
	}
	input, err := importFileInput(req.Body)
	if err != nil {
		return nil, err
	}
	value, err := a.Imports.Preview(ctx, sub(ctx), input)
	if err != nil {
		return nil, err
	}
	return gen.PreviewImport200JSONResponse(importPreviewModel(value)), nil
}

func (a *API) CommitImport(ctx context.Context, req gen.CommitImportRequestObject) (gen.CommitImportResponseObject, error) {
	input := ledger.ImportCommit{ImportID: idInput(req.Body.ImportId)}
	if req.Body.ExcludeLines != nil {
		for _, line := range *req.Body.ExcludeLines {
			input.ExcludeLines = append(input.ExcludeLines, int(line))
		}
	}
	if req.Body.SaveProfile != nil {
		var err error
		if input.SaveProfile, err = json.Marshal(*req.Body.SaveProfile); err != nil {
			return nil, domain.ErrValidation
		}
	}
	model, err := saveOnce(ctx, a, http.StatusOK, func(ctx context.Context) (ledger.BatchResult, error) {
		return a.Imports.Commit(ctx, sub(ctx), input)
	}, batchResultModel)
	if err != nil {
		return nil, err
	}
	return gen.CommitImport200JSONResponse(model), nil
}

// importFileInput은 파일을 디스크에 쓰지 않고 읽는다. 명세서의 평문은 임시 파일로도 남기지 않는다.
func importFileInput(form *multipart.Reader) (ledger.ImportFile, error) {
	var input ledger.ImportFile
	if form == nil {
		return input, domain.ErrValidation
	}
	seen := map[string]bool{}
	for {
		part, err := form.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return input, requestError(err)
		}
		name, limit := part.FormName(), importFieldLimit
		switch name {
		case "file":
			limit = ledger.MaxImportBytes
		case "account_id", "profile_id", "profile":
		default:
			continue
		}
		if seen[name] {
			return input, domain.ErrValidation
		}
		seen[name] = true
		data, err := io.ReadAll(io.LimitReader(part, int64(limit)+1))
		switch {
		case err != nil:
			return input, requestError(err)
		case len(data) > limit && name == "file":
			return input, ledger.ErrTooLarge
		case len(data) > limit:
			return input, domain.ErrValidation
		}
		if err := setImportField(&input, name, data); err != nil {
			return input, err
		}
	}
	if !seen["file"] || !seen["account_id"] || input.ProfileID != nil && len(input.Spec) > 0 {
		return input, domain.ErrValidation
	}
	return input, nil
}

func setImportField(input *ledger.ImportFile, name string, data []byte) error {
	switch name {
	case "file":
		input.Data = data
		return nil
	case "profile":
		if !json.Valid(data) {
			return domain.ErrValidation
		}
		input.Spec = data
		return nil
	}
	id, err := domain.ParseID(string(data))
	if err != nil || !id.Valid() {
		return domain.ErrValidation
	}
	if name == "account_id" {
		input.AccountID = id
	} else {
		input.ProfileID = &id
	}
	return nil
}

func importPreviewModel(value ledger.ImportPreview) gen.ImportPreview {
	return gen.ImportPreview{
		ImportId: idModel(value.ID), ProfileId: nullableID(value.ProfileID), Encoding: value.Encoding,
		Columns: nonNil(value.Columns), Sample: mapItems(value.Sample, nonNil[string]),
		Rows: mapItems(value.Rows, func(row ledger.ImportRow) gen.ImportRow {
			return gen.ImportRow{Line: int32(row.Line), Status: gen.ImportRowStatus(row.Status), OccurredOn: nullableDate(row.OccurredOn),
				Amount: nullableValue(mapPointer(row.Amount, moneyModel)), MerchantText: nullableValue(row.MerchantText),
				TransactionId: nullableID(row.TransactionID), Message: nullableValue(row.Message)}
		}),
		NewCount: int32(value.New), DuplicateCount: int32(value.Duplicates), MatchedCount: int32(value.Matched),
		SkippedCount: int32(value.Skipped), ErrorCount: int32(value.Errors),
	}
}
