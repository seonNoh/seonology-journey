// Package media는 사진과 동영상의 업로드, 변환, 분석, 갤러리, 이동 경로를 처리한다.
//
// 기능마다 구조체와 파일을 나눈다. 저장소 인터페이스는 쓰는 구조체와 같은 파일에 두고, 여러 기능이 함께 쓰는 것만 이 파일에 둔다.
//
//	Uploads    upload*.go   조각 전송. UploadUseCases
//	Processor  process*.go  media.process, media.verify
//	Analyzer   analyze*.go  media.analyze, media.group, Searcher
//	Library    library*.go  갤러리, 일괄 처리, 지도, 정리, 앨범. LibraryUseCases, AlbumUseCases, DetailReader
//	Tracks     tracks*.go   이동 경로. TrackUseCases
//
// 형식 판정, 동영상 정보, 비슷한 사진, 연속 사진의 계산은 domain/media가 맡는다. libvips는 convert 패키지에서만 가져온다.
// 저장소와 모델은 트랜잭션 밖에서 부른다.
package media

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	mediafile "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	ProcessJob = "media.process" // SHA-256 대조(동영상 원본은 VerifyJob), 썸네일, 촬영 정보, 여행과 날짜 연결
	VerifyJob  = "media.verify"  // 동영상 원본의 SHA-256 대조. 오래 걸리므로 따로 실행한다
	AnalyzeJob = "media.analyze" // 설명, 태그, 임베딩, 동영상 장면
	GroupJob   = "media.group"   // 연속 사진 묶기와 대표 선정
	// ShareCopyJob은 위치를 뺀 공유용 JPEG을 만든다. application/share가 처리한다.
	ShareCopyJob = "share.copy"
)

const (
	// PartSize보다 큰 파일은 이 크기의 조각으로 나눠 보낸다.
	PartSize = 8 << 20
	// MaxSignParts는 한 번에 서명하는 조각 수이다.
	MaxSignParts = 100
	// PartURLTTL은 조각과 한 번에 보내는 파일의 주소가 유효한 시간이다.
	PartURLTTL = time.Hour
	// UploadRetention은 끝내지 않은 업로드를 남겨 두는 기간이다.
	UploadRetention = 3 * 24 * time.Hour
	// MaxBatch는 /media:batch가 한 번에 받는 사진 수이다.
	MaxBatch = 500

	groupWindow = time.Minute
	// commitMargin은 작업을 등록한 트랜잭션이 커밋될 때까지 기다리는 시간이다.
	commitMargin = 30 * time.Second
)

// 작업의 payload는 GroupJob을 빼고 모두 사진 번호이다. 실패 목록과 확인함이 to_jsonb(media_items.id) = payload로 여행을 찾는다.
// 끝난 작업의 키가 7일 동안 남으므로, 다시 실행해야 하는 이유의 번호를 cause로 키에 넣는다.

// NewProcessJob은 업로드를 끝낸 트랜잭션에서 등록한다. 포스터가 늦게 오거나 원본을 다시 올려도 처리되도록 업로드 번호를 키에 넣는다.
func NewProcessJob(mediaID, uploadID domain.ID, tripID *domain.ID, userSub string) kit.Job {
	return mediaJob(ProcessJob, mediaID, uploadID, tripID, &userSub)
}

// NewVerifyJob은 동영상의 원본 업로드를 끝낸 트랜잭션에서 등록한다.
func NewVerifyJob(mediaID, uploadID domain.ID, tripID *domain.ID, userSub string) kit.Job {
	return mediaJob(VerifyJob, mediaID, uploadID, tripID, &userSub)
}

// NewAnalyzeJob은 썸네일을 저장한 트랜잭션에서 등록한다. cause는 media.process 작업의 번호이다.
func NewAnalyzeJob(mediaID, cause domain.ID, tripID *domain.ID, userSub *string) kit.Job {
	return mediaJob(AnalyzeJob, mediaID, cause, tripID, userSub)
}

// NewShareCopyJob은 원본을 허용한 공유 링크를 만든 트랜잭션에서 등록한다.
func NewShareCopyJob(mediaID, linkID domain.ID, tripID *domain.ID, userSub string) kit.Job {
	return mediaJob(ShareCopyJob, mediaID, linkID, tripID, &userSub)
}

func mediaJob(kind string, mediaID, cause domain.ID, tripID *domain.ID, userSub *string) kit.Job {
	return kit.Job{Type: kind, DedupKey: kind + ":" + mediaID.String() + ":" + cause.String(), Payload: mediaID, TripID: tripID, OwnerSub: userSub}
}

// GroupPayload는 media.group의 내용이다. 여행이 없는 사진은 TripID가 nil이고, Day는 UTC 날짜이다.
// 자정을 넘긴 묶음이 나뉘지 않도록 작업은 Day의 앞뒤 사진도 함께 읽는다.
type GroupPayload struct {
	TripID *domain.ID  `json:"trip_id,omitempty"`
	Day    domain.Date `json:"day"`
}

// NewGroupJob은 임베딩을 저장하거나 묶음의 기준이 바뀐 트랜잭션에서 등록한다. 1분 동안 같은 여행의 같은 날짜로 등록한 작업은 하나가 된다.
func NewGroupJob(tripID *domain.ID, takenAt, now time.Time) kit.Job {
	scope := "none"
	if tripID != nil {
		scope = tripID.String()
	}
	day := domain.Date(takenAt.UTC().Format(time.DateOnly))
	start := now.UTC().Truncate(groupWindow)
	return kit.Job{Type: GroupJob, DedupKey: GroupJob + ":" + scope + ":" + string(day) + ":" + strconv.FormatInt(start.Unix(), 10),
		Payload: GroupPayload{TripID: tripID, Day: day}, TripID: tripID, RunAt: start.Add(groupWindow + commitMargin)}
}

// EnqueueRestored는 휴지통에서 되살린 사진의 묶음과 방문을 다시 계산하는 작업을 등록한다. 되살린 트랜잭션에서 부른다.
// 방문 작업은 휴지통의 사진을 건너뛰고, 대표를 지운 묶음은 남은 사진에서 대표를 다시 골랐을 수 있다.
func EnqueueRestored(ctx context.Context, queue kit.JobQueue, item domain.MediaItem, now time.Time) error {
	if item.TakenAt == nil {
		return nil
	}
	jobs := []kit.Job{NewGroupJob(item.TripID, *item.TakenAt, now)}
	if item.Geom != nil {
		jobs = append(jobs, places.NewVisitClusterJob(item.UploaderSub, *item.TakenAt, now))
	}
	for _, job := range jobs {
		if _, err := queue.EnqueueJob(ctx, job); err != nil {
			return err
		}
	}
	return nil
}

// JobHandlers는 작업 처리기에 등록할 함수를 제공한다. Processor와 Analyzer가 구현한다.
type JobHandlers interface {
	JobHandlers() map[string]func(context.Context, domain.OutboxJob) error
}

// prefix는 파일을 두는 폴더이다. 연도는 사진 번호에 든 시각으로 정하므로 원본과 파생 파일을 따로 올려도 같은 폴더가 된다.
func prefix(id domain.ID) string {
	var millis int64
	for _, b := range id[:6] {
		millis = millis<<8 | int64(b)
	}
	return fmt.Sprintf("media/%04d/%s/", time.UnixMilli(millis).UTC().Year(), id)
}

// OriginalKey는 원본의 위치이다. NAS 복사는 media/**/original.*를 대상으로 한다.
func OriginalKey(id domain.ID, format mediafile.Format) string {
	return prefix(id) + "original." + format.Extension()
}

// VariantKey는 파생 파일의 위치이다. 4단계까지 trips/에 저장한 사진의 새 파일도 여기에 둔다.
func VariantKey(id domain.ID, kind domain.VariantKind, format mediafile.Format) string {
	return prefix(id) + string(kind) + "." + format.Extension()
}

// UploadUseCases는 /uploads이다. *Uploads가 구현한다.
// 저장소를 부르므로 kit.Save를 쓰지 않고 업로드 번호로 중복을 막는다.
type UploadUseCases interface {
	// CreateUpload는 같은 번호와 같은 내용이면 이어서 보낼 상태를 반환하고, 내용이 다르면 domain.ErrConflict이다.
	CreateUpload(ctx context.Context, userSub string, in UploadInput) (UploadView, error)
	GetUpload(ctx context.Context, userSub string, id domain.ID) (UploadView, error)
	SignParts(ctx context.Context, userSub string, id domain.ID, numbers []int) ([]PartTarget, error)
	// CompleteUpload는 저장소의 조각 목록으로 합친다. parts는 대조에만 쓰며 비어 있어도 된다. 다른 요청이 합치는 중이면 domain.ErrConflict이다.
	CompleteUpload(ctx context.Context, userSub string, id domain.ID, parts []ports.ObjectPart) (Detail, error)
	AbortUpload(ctx context.Context, userSub string, id domain.ID) error
}

// DetailReader는 상세 하나를 읽는다. *Library가 구현하고 Uploads가 완료 응답에 쓴다.
type DetailReader interface {
	// GetMedia는 휴지통의 사진도 반환한다.
	GetMedia(ctx context.Context, userSub string, id domain.ID) (Detail, error)
}

// LibraryUseCases는 갤러리이다. *Library가 구현한다.
type LibraryUseCases interface {
	DetailReader
	// ListMedia는 query.Query가 있으면 Searcher의 순서를 유지한다.
	ListMedia(ctx context.Context, userSub string, query ports.MediaListQuery) (ports.Page[ports.MediaView], error)
	// ListDates는 최근 날짜부터 모두 반환한다. Query, Cursor, Limit은 쓰지 않는다.
	ListDates(ctx context.Context, userSub string, query ports.MediaListQuery) ([]DateCount, error)
	// BatchMedia는 한 건이 충돌해도 나머지를 저장한다.
	BatchMedia(ctx context.Context, userSub string, in BatchInput) (BatchResult, error)
	// TrashMedia는 DELETE /media/{id}이다. 30일 휴지통으로 옮긴다.
	TrashMedia(ctx context.Context, userSub string, id domain.ID) error
	ListClusters(ctx context.Context, userSub string, query ClusterQuery) ([]Cluster, error)
	ListCleanup(ctx context.Context, userSub string, tripID *domain.ID, page ports.PageRequest) (ports.Page[CleanupGroup], error)
}

// AlbumUseCases는 앨범이다. *Library가 구현한다.
// album_items에는 변경 순번 트리거가 없으므로 사진을 넣거나 빼거나 옮기거나 되살리면 albums.version을 올린다.
type AlbumUseCases interface {
	ListAlbums(ctx context.Context, userSub string, tripID *domain.ID, page ports.PageRequest) (ports.Page[Album], error)
	CreateAlbum(ctx context.Context, userSub string, in AlbumInput) (Album, error)
	PatchAlbum(ctx context.Context, userSub string, id domain.ID, in AlbumPatch) (Album, error)
	DeleteAlbum(ctx context.Context, userSub string, id domain.ID) error
	UpdateAlbumItems(ctx context.Context, userSub string, id domain.ID, in AlbumItems) (Album, error)
}

// TrackUseCases는 이동 경로이다. *Tracks가 구현한다.
type TrackUseCases interface {
	ListTracks(ctx context.Context, userSub string, tripID domain.ID, page ports.PageRequest) (ports.Page[Track], error)
	// UploadTracks는 기록 제외 구역 안의 점을 빼고, 구역을 지나는 선은 나눈다. 같은 사람의 같은 시작 시각이면 저장하지 않는다.
	UploadTracks(ctx context.Context, userSub string, tripID domain.ID, tracks []TrackInput) error
}

// Searcher는 문장 검색이다. *Analyzer가 구현하고 Library가 쓴다.
type Searcher interface {
	// Search는 query의 나머지 조건으로 먼저 거른 뒤 가까운 순서로 반환한다.
	Search(ctx context.Context, userSub string, query ports.MediaListQuery) (ports.Page[SearchHit], error)
}

// Converter는 사진을 변환한다. convert 패키지가 구현하며 파드에서 한 번에 한 장만 변환한다.
//
// path는 내려받은 임시 파일이다. 형식이 format과 다르거나 mediafile.MaxPhotoPixels를 넘으면 domain.ErrValidation이다.
// 결과에는 위치를 포함한 메타데이터가 없고 색은 sRGB이며 사진은 바로 서 있다.
type Converter interface {
	// Thumbnails는 긴 변 512, 품질 75의 sm과 긴 변 2048, 품질 80의 lg를 WebP로 만든다.
	Thumbnails(ctx context.Context, path string, format mediafile.Format) (Thumbnails, error)
	// ShareCopy는 원래 크기의 JPEG이다.
	ShareCopy(ctx context.Context, path string, format mediafile.Format) (Image, error)
}
