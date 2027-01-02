package http

import (
	"context"
	"mime"
	"net/http"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/share"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// archiveWriteTimeout은 zip을 한 번 쓸 때의 제한이다. 전체 시간은 제한하지 않는다.
const archiveWriteTimeout = 2 * time.Minute

// CreateDownload의 응답에는 토큰이 있으므로 Idempotency-Key가 와도 저장하지 않는다. 다시 부르면 새 주소를 만든다.
func (a *API) CreateDownload(ctx context.Context, req gen.CreateDownloadRequestObject) (gen.CreateDownloadResponseObject, error) {
	if a.Shares == nil { // 서비스를 연결하기 전
		return nil, errNotImplemented
	}
	input := share.DownloadInput{TripID: (*domain.ID)(req.Body.TripId), AlbumID: (*domain.ID)(req.Body.AlbumId)}
	if req.Body.MediaIds != nil {
		input.MediaIDs = mapItems(*req.Body.MediaIds, func(id gen.ID) domain.ID { return domain.ID(id) })
	}
	result, err := a.Shares.CreateDownload(ctx, sub(ctx), input)
	if err != nil {
		return nil, err
	}
	return gen.CreateDownload201JSONResponse{SkippedCount: int32(result.Skipped),
		Items: mapItems(result.Files, func(file share.DownloadFile) gen.DownloadFile {
			return gen.DownloadFile{Url: file.URL, FileName: file.FileName, ItemCount: int32(file.ItemCount), ByteSize: file.ByteSize, ExpiresAt: file.ExpiresAt}
		})}, nil
}

func (p PublicRoutes) download(w http.ResponseWriter, r *http.Request) {
	if !p.Limits.AllowArchive(r) {
		tooManyRequests(w, r, publicArchivesPerMinute)
		return
	}
	archive, err := p.Shares.OpenArchive(r.Context(), r.PathValue("token"))
	if err != nil {
		p.fail(w, r, err)
		return
	}
	// 서버의 쓰기 제한 30초를 이 응답에서만 쓸 때마다 갱신하는 제한으로 바꾼다. 읽기 제한은 본문이 없는 요청이면 net/http가 해제한다.
	control := http.NewResponseController(w)
	if err := control.SetWriteDeadline(time.Now().Add(archiveWriteTimeout)); err != nil {
		p.fail(w, r, err)
		return
	}
	header := w.Header()
	header.Set("Content-Type", "application/zip")
	header.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": archive.FileName}))
	if r.Method == http.MethodHead {
		return
	}
	body := &archiveWriter{ResponseWriter: w, control: control, timeout: archiveWriteTimeout}
	err = p.Shares.WriteArchive(r.Context(), body, archive)
	switch {
	case err == nil:
	case !body.started:
		header.Del("Content-Disposition")
		p.fail(body, r, err)
	default:
		if r.Context().Err() == nil {
			p.log().Error("archive stream failed", "error", err)
		}
		// 이미 200을 보냈다. 정상으로 끝내면 잘린 파일이 완성된 것처럼 저장되므로 연결을 끊는다.
		_ = control.SetWriteDeadline(time.Now().Add(-time.Second))
	}
}

// archiveWriter는 쓸 때마다 쓰기 제한을 갱신한다. 받는 쪽이 멈추면 쓰기가 실패하여 R2 연결도 닫힌다.
type archiveWriter struct {
	http.ResponseWriter
	control *http.ResponseController
	timeout time.Duration
	started bool
}

func (w *archiveWriter) Write(data []byte) (int, error) {
	if err := w.control.SetWriteDeadline(time.Now().Add(w.timeout)); err != nil {
		return 0, err
	}
	w.started = true
	return w.ResponseWriter.Write(data)
}
