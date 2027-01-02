package http

import (
	"context"

	"github.com/oapi-codegen/nullable"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// 업로드는 저장소를 부르고 응답에 만료되는 주소가 들어 있어 saveOnce를 쓰지 않는다. 같은 요청은 업로드 번호로 구분한다.

func (a *API) CreateUpload(ctx context.Context, req gen.CreateUploadRequestObject) (gen.CreateUploadResponseObject, error) {
	view, err := a.Uploads.CreateUpload(ctx, sub(ctx), uploadInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.CreateUpload201JSONResponse(uploadModel(view)), nil
}

func (a *API) GetUpload(ctx context.Context, req gen.GetUploadRequestObject) (gen.GetUploadResponseObject, error) {
	view, err := a.Uploads.GetUpload(ctx, sub(ctx), domain.ID(req.Id))
	if err != nil {
		return nil, err
	}
	return gen.GetUpload200JSONResponse(uploadModel(view)), nil
}

func (a *API) SignUploadParts(ctx context.Context, req gen.SignUploadPartsRequestObject) (gen.SignUploadPartsResponseObject, error) {
	targets, err := a.Uploads.SignParts(ctx, sub(ctx), domain.ID(req.Id), mapItems(req.Body.Numbers, intInput))
	if err != nil {
		return nil, err
	}
	return gen.SignUploadParts200JSONResponse{Parts: mapItems(targets, func(part media.PartTarget) gen.PartTarget {
		return gen.PartTarget{Number: int32Model(part.Number), Target: uploadTargetModel(part.Target)}
	})}, nil
}

func (a *API) CompleteUpload(ctx context.Context, req gen.CompleteUploadRequestObject) (gen.CompleteUploadResponseObject, error) {
	parts := mapItems(optionalSlice(req.Body.Parts), func(part gen.CompletedPart) ports.ObjectPart {
		return ports.ObjectPart{Number: intInput(part.Number), ETag: part.Etag}
	})
	detail, err := a.Uploads.CompleteUpload(ctx, sub(ctx), domain.ID(req.Id), parts)
	if err != nil {
		return nil, err
	}
	return gen.CompleteUpload200JSONResponse(mediaDetailModel(detail)), nil
}

func (a *API) AbortUpload(ctx context.Context, req gen.AbortUploadRequestObject) (gen.AbortUploadResponseObject, error) {
	if err := a.Uploads.AbortUpload(ctx, sub(ctx), domain.ID(req.Id)); err != nil {
		return nil, err
	}
	return gen.AbortUpload204Response{}, nil
}

func uploadInput(body gen.MediaUploadCreateRequest) media.UploadInput {
	return media.UploadInput{
		ID: idInput(body.Id), MediaID: idInput(body.MediaId), Role: media.UploadRole(body.Role), TripID: mapPointer(uploadValue(body.TripId), idInput),
		MIMEType: body.MimeType, ByteSize: body.ByteSize, SHA256Hex: body.Sha256Hex, OriginalSkipped: isTrue(body.OriginalSkipped),
		Metadata: media.UploadMetadata{
			OriginalName: uploadValue(body.OriginalName), TakenAt: body.TakenAt, TakenTZ: body.TakenTz,
			Location: mapPointer(uploadValue(body.Location), func(point gen.Coordinates) domain.Point { return domain.Point(point) }),
			WidthPx:  mapPointer(body.WidthPx, intInput), HeightPx: mapPointer(body.HeightPx, intInput), DurationMs: mapPointer(body.DurationMs, intInput),
			IsMotionPhoto: isTrue(body.IsMotionPhoto), CameraMakeModel: uploadValue(body.CameraMakeModel), FaceScore: body.FaceScore,
		},
	}
}

// uploadValue는 보내지 않은 값과 null을 모두 nil로 바꾼다.
func uploadValue[T any](value nullable.Nullable[T]) *T {
	if got, err := value.Get(); err == nil {
		return &got
	}
	return nil
}

func uploadModel(view media.UploadView) gen.MediaUpload {
	return gen.MediaUpload{
		ExistingMediaId: nullableID(view.ExistingMediaID),
		ExpiresAt:       view.ExpiresAt,
		Id:              idModel(view.ID),
		MediaId:         idModel(view.MediaID),
		PartCount:       int32Model(view.PartCount()),
		PartSize:        nullableInt(view.PartSize),
		Role:            gen.UploadRole(view.Role),
		Status:          gen.MediaUploadStatus(view.Status),
		Target:          nullableValue(mapPointer(view.Target, uploadTargetModel)),
		UploadedParts: mapItems(view.Parts, func(part ports.ObjectPart) gen.UploadedPart {
			return gen.UploadedPart{Number: int32Model(part.Number), Etag: part.ETag, ByteSize: part.ByteSize}
		}),
	}
}

func uploadTargetModel(signed ports.SignedURL) gen.UploadTarget {
	headers := signed.Headers
	if headers == nil {
		headers = map[string]string{}
	}
	return gen.UploadTarget{Url: signed.URL, Method: gen.PUT, Headers: headers, ExpiresAt: signed.ExpiresAt}
}
