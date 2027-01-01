// Package places는 장소, 방문, 평가, 찜, 기록 제외 구역과 방문을 만드는 작업을 처리한다.
//
// Service는 화면의 요청을, Recorder는 사진, 위치, 영수증, 일정에서 온 신호와 작업을 맡는다.
// 후보 판정, 사진 묶음, 신뢰도는 domain/place가 계산한다. application, receipts, syncer, discover가
// 이 패키지를 가져오므로 이 패키지는 그 패키지들을 가져오지 않는다.
package places

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	VisitReceiptJob    = "visit.receipt"
	VisitClusterJob    = "visit.cluster"
	TripCoordinatesJob = "trip.coordinates" // 매일 04:30 예약. 소유자와 내용이 없다
	CardLegsJob        = "card.legs"
)

const (
	// MaxBatch는 /visits:batch와 /locations:batch가 한 번에 받는 건수이다.
	MaxBatch = 500
	// MaxGoogleLookups는 trip.coordinates가 한 번 실행할 때 쓰는 Google 이름 검색 수이다. 하루 한도를 사람의 검색과 나눠 쓴다.
	MaxGoogleLookups = 50
	// PushKindVisitReview는 방문 확인 알림의 data.kind이다.
	PushKindVisitReview = "visit_review"

	clusterWindow = 5 * time.Minute
	legsWindow    = time.Minute
	// commitMargin은 작업을 등록한 트랜잭션이 커밋될 때까지 기다리는 시간이다.
	commitMargin = 30 * time.Second
)

// ErrPrivateZone은 기록 제외 구역 안의 신호를 한 건만 저장하려 한 경우이다. HTTP에서는 400이다.
var ErrPrivateZone = fmt.Errorf("%w: 기록 제외 구역", domain.ErrValidation)

// ReceiptVisitPayload는 visit.receipt의 내용이다.
type ReceiptVisitPayload struct {
	ReceiptID domain.ID `json:"receipt_id"`
}

// ClusterPayload는 visit.cluster의 내용이다. Day는 UTC 날짜이며 앞뒤 날짜에 걸친 묶음도 함께 읽는다.
type ClusterPayload struct {
	Day domain.Date `json:"day"`
}

// LegsPayload는 card.legs의 내용이다. 여행 전체의 이동을 다시 계산한다.
type LegsPayload struct {
	TripID domain.ID `json:"trip_id"`
}

// NewVisitReceiptJob은 영수증을 확정, 거절, 삭제하거나 공개 범위를 바꾼 트랜잭션에서 등록한다.
// 작업은 등록할 때가 아니라 실행할 때의 영수증을 보고 방문을 만들거나 정리한다. version은 중복 방지 키에만 쓴다.
func NewVisitReceiptJob(ownerSub string, receiptID domain.ID, version int) kit.Job {
	return kit.Job{Type: VisitReceiptJob, DedupKey: VisitReceiptJob + ":" + receiptID.String() + ":" + strconv.Itoa(version),
		Payload: ReceiptVisitPayload{ReceiptID: receiptID}, OwnerSub: &ownerSub}
}

// NewVisitClusterJob은 takenAt에 생긴 사진이나 위치 신호를 저장한 트랜잭션에서 등록한다.
// 5분 동안 같은 사람의 같은 날짜로 등록한 작업은 하나가 된다.
func NewVisitClusterJob(userSub string, takenAt, now time.Time) kit.Job {
	day := domain.Date(takenAt.UTC().Format(time.DateOnly))
	key, runAt := coalesce(VisitClusterJob+":"+userSub+":"+string(day), clusterWindow, now)
	return kit.Job{Type: VisitClusterJob, DedupKey: key, Payload: ClusterPayload{Day: day}, OwnerSub: &userSub, RunAt: runAt}
}

// NewCardLegsJob은 카드의 시각, 순서, 장소를 바꾼 트랜잭션에서 등록한다. 1분 동안 같은 여행으로 등록한 작업은 하나가 된다.
func NewCardLegsJob(tripID domain.ID, now time.Time) kit.Job {
	key, runAt := coalesce(CardLegsJob+":"+tripID.String(), legsWindow, now)
	return kit.Job{Type: CardLegsJob, DedupKey: key, Payload: LegsPayload{TripID: tripID}, TripID: &tripID, RunAt: runAt}
}

// coalesce는 now가 든 구간의 중복 방지 키와, 그 구간이 끝나 모두 커밋된 뒤의 실행 시각이다.
// 끝난 작업의 키가 7일 동안 남으므로 구간을 키에 넣어야 다음 변경이 다시 등록된다.
func coalesce(subject string, window time.Duration, now time.Time) (string, time.Time) {
	start := now.UTC().Truncate(window)
	return subject + ":" + strconv.FormatInt(start.Unix(), 10), start.Add(window + commitMargin)
}

// ReceiptVisitKey는 영수증으로 만든 방문의 중복 방지 키이다. 영수증을 거절하거나 개인으로 바꿨을 때 지울 방문을 이 키로 찾는다.
func ReceiptVisitKey(receiptID domain.ID) string { return "receipt:" + receiptID.String() }

// UseCases는 HTTP가 쓰는 장소 기능이다. *Service가 구현한다. userSub는 요청한 사람이다.
type UseCases interface {
	PlaceUseCases
	VisitUseCases
	WishUseCases
	ZoneUseCases
}

type PlaceUseCases interface {
	ListPlaces(ctx context.Context, userSub string, query PlaceQuery) (ports.Page[SavedPlace], error)
	// CreatePlace는 같은 Google 장소 번호의 장소가 있으면 새로 만들지 않고 그 장소를 반환한다.
	CreatePlace(ctx context.Context, userSub string, in PlaceInput) (SavedPlace, error)
	// GetPlace는 저장한 자료를 먼저 읽고 Hot Pepper와 Google을 각각 제한 시간 안에 동시에 부른다.
	GetPlace(ctx context.Context, userSub string, id domain.ID) (Detail, error)
	// PatchPlace에 MergeInto가 있으면 기록을 옮기고 남은 장소를 반환한다.
	PatchPlace(ctx context.Context, userSub string, id domain.ID, in PlacePatch) (SavedPlace, error)
	// ResolvePlaces는 전화번호, 장소 번호, 저장한 장소의 이름 순서로 찾고, 후보가 없을 때만 Google 이름 검색을 쓴다.
	ResolvePlaces(ctx context.Context, userSub string, in ResolveInput) ([]Candidate, error)
}

type VisitUseCases interface {
	ListVisits(ctx context.Context, userSub string, query VisitQuery) (ports.Page[Visit], error)
	// CreateVisit은 VisitRecorder로 저장한다. 구역 안이면 ErrPrivateZone이다.
	CreateVisit(ctx context.Context, userSub string, in VisitInput) (Visit, error)
	PatchVisit(ctx context.Context, userSub string, id domain.ID, in VisitPatch) (Visit, error)
	DeleteVisit(ctx context.Context, userSub string, id domain.ID) error
	// RateVisit은 요청한 사람의 평가 전체를 바꾼다. rating.UserSub는 무시한다.
	RateVisit(ctx context.Context, userSub string, id domain.ID, rating Rating) (Visit, error)
	AddDish(ctx context.Context, userSub string, visitID domain.ID, in DishInput) (Dish, error)
	PatchDish(ctx context.Context, userSub string, id domain.ID, in DishPatch) (Dish, error)
	DeleteDish(ctx context.Context, userSub string, id domain.ID) error
}

type WishUseCases interface {
	ListWishes(ctx context.Context, userSub string, query WishQuery) (ports.Page[Wish], error)
	// CreateWish는 이미 찜한 장소이면 LikedBy에 요청한 사람을 더해 그 찜을 반환한다.
	CreateWish(ctx context.Context, userSub string, in WishInput) (Wish, error)
	PatchWish(ctx context.Context, userSub string, id domain.ID, in WishPatch) (Wish, error)
	DeleteWish(ctx context.Context, userSub string, id domain.ID) error
}

type ZoneUseCases interface {
	ListZones(ctx context.Context, userSub string) ([]Zone, error)
	CreateZone(ctx context.Context, userSub string, in ZoneInput) (Zone, error)
	DeleteZone(ctx context.Context, userSub string, id domain.ID) error
}

// Lookup은 추천이 장소의 내용을 읽는 기능이다. *Service가 구현하고 대표 사진의 서명 주소를 채운다.
type Lookup interface {
	// PlacesByID는 없거나 합쳐진 장소를 결과에서 뺀다.
	PlacesByID(ctx context.Context, userSub string, ids []domain.ID) (map[domain.ID]SavedPlace, error)
}

// BatchUseCases는 한 번에 여러 건을 올리는 요청이다. *Recorder가 구현한다. MaxBatch를 넘으면 domain.ErrValidation이다.
type BatchUseCases interface {
	// ImportVisits는 구역 안의 방문을 건너뛰고 나머지를 저장한다.
	ImportVisits(ctx context.Context, userSub string, visits []VisitInput) (BatchResult, error)
	// UploadLocations는 구역 안의 위치를 버린 뒤 저장하고 visit.cluster를 등록한다.
	UploadLocations(ctx context.Context, userSub string, points []LocationPoint) error
}

// VisitRecorder는 방문을 새로 저장하는 유일한 입구이다. *Recorder가 구현한다.
//
// 구현은 다음을 한 트랜잭션에서 처리한다. 바깥에 트랜잭션이 있으면 이어 쓴다.
//   - 구역: 직접 입력이 아닌 신호가 요청한 사람의 기록 제외 구역 안이면 저장하지 않는다.
//   - 중복: 같은 DedupKey가 있으면 저장하지 않는다. 지운 방문의 키도 남아 있어 다시 생기지 않는다.
//   - 장소: PlaceID, Google 장소 번호, 좌표 순서로 정한다. Google에서 받은 좌표로 시·군·구를 정하지 않는다.
//   - 합치기: 60분 안에 같은 장소의 방문이 있으면 함께 간 사람을 더하고 신뢰도를 place.CombineConfidence로 합친다.
//     사람이 확정하거나 제외한 방문의 상태는 바꾸지 않는다.
//   - 확정: State가 없으면 place.Confirmed로 정한다. 확정한 방문의 장소는 in_use를 켠다.
type VisitRecorder interface {
	RecordVisit(ctx context.Context, userSub string, signal Signal) (Recorded, error)
}

// Jobs는 작업 처리기에 등록할 함수를 제공한다. *Recorder가 구현하며 네 작업을 모두 담는다.
type Jobs interface {
	JobHandlers() map[string]func(context.Context, domain.OutboxJob) error
}

// 저장소의 규칙은 ledger/ports.go와 같다. 덧붙이는 규칙은 다음과 같다.
//
//   - 장소, 방문, 찜은 두 사람이 함께 본다. 거래와 영수증의 금액이 들어가는 조회에는 pgkit.VisibleClause를 넣는다.
//   - 저장하는 방문이 확정이거나 찜을 저장하면 같은 트랜잭션에서 장소의 in_use를 켜고 version을 올린다. 다시 끄지 않는다.
//   - PlaceRepo, VisitRepo, WishRepo, ZoneRepo는 PG/places의 Store가, SignalRepo, ReceiptVisitRepo,
//     CoordinateRepo, LegRepo는 SignalStore가 구현한다.

type PlaceRepo interface {
	Places(ctx context.Context, userSub string, query PlaceQuery) (ports.Page[SavedPlace], error)
	// PlacesByID는 합쳐진 장소를 결과에서 뺀다.
	PlacesByID(ctx context.Context, userSub string, ids []domain.ID) (map[domain.ID]SavedPlace, error)
	// Place는 합쳐진 장소이면 남은 장소를 반환한다.
	Place(ctx context.Context, userSub string, id domain.ID) (SavedPlace, error)
	// History는 한 번의 묶음 조회로 읽는다. today는 DaysSince의 기준이다.
	History(ctx context.Context, userSub string, id domain.ID, today domain.Date) (History, error)
	// InsertPlace는 source가 user인 장소를 만들고 in_use를 켠다.
	InsertPlace(ctx context.Context, userSub string, in PlaceInput, areaCode *string) (SavedPlace, error)
	// StartUsing은 장소 자료의 행에 in_use를 켠다. googlePlaceID가 있으면 비어 있는 번호를 채운다.
	StartUsing(ctx context.Context, userSub string, id domain.ID, googlePlaceID *string) (SavedPlace, error)
	// LockProfile은 저장한 메모가 없으면 Version이 0인 빈 값을 반환한다.
	LockProfile(ctx context.Context, userSub string, placeID domain.ID) (Profile, error)
	SaveProfile(ctx context.Context, userSub string, profile Profile, expected int) (Profile, error)
	// MergePlace는 방문, 찜, 카드, 거래, 가게, 사진, 메모를 into로 옮기고 from에 merged_into를 적는다.
	// 거래의 장소만 바뀌므로 상대의 비공개 거래도 옮기되 내용은 반환하지 않는다.
	MergePlace(ctx context.Context, userSub string, from, into domain.ID) error
	// Catalog는 place.FindCandidates에 넣을 행이다. 전화번호, Google 장소 번호, 150m 안, 같은 시·군·구의 비슷한 이름을 넉넉히 찾는다.
	Catalog(ctx context.Context, userSub string, lookup place.Lookup) ([]CatalogPlace, error)
	// AreaAt은 좌표가 든 시·군·구이다. 바다 위의 점은 500m 안에서 가장 가까운 곳이고, 없으면 nil이다.
	AreaAt(ctx context.Context, at domain.Point) (*Area, error)
	// AreasNamed는 글에서 읽은 지역 이름과 같은 시·군·구를 찾는다.
	AreasNamed(ctx context.Context, text string, country *domain.CountryCode) ([]Area, error)
}

type VisitRepo interface {
	Visits(ctx context.Context, userSub string, query VisitQuery) (ports.Page[Visit], error)
	Visit(ctx context.Context, userSub string, id domain.ID) (Visit, error)
	LockVisit(ctx context.Context, userSub string, id domain.ID) (Visit, error)
	// SaveVisit은 Ratings, Dishes, MediaCount, SpentJPY를 뺀 칸을 저장한다.
	SaveVisit(ctx context.Context, userSub string, visit Visit, expected int) (Visit, error)
	// DeleteVisit은 휴지통으로 옮기고 사진과 거래의 연결을 끊는다.
	DeleteVisit(ctx context.Context, userSub string, id domain.ID) error
	// SaveRating은 userSub의 평가를 저장하고 방문의 version과 updated_at도 바꾼다. visit_ratings에는 변경 순번 트리거가 없다.
	SaveRating(ctx context.Context, userSub string, visitID domain.ID, rating Rating) (Visit, error)
	LockDish(ctx context.Context, userSub string, id domain.ID) (Dish, error)
	SaveDish(ctx context.Context, userSub string, dish Dish, expected int) (Dish, error)
	DeleteDish(ctx context.Context, userSub string, id domain.ID) error
}

type WishRepo interface {
	Wishes(ctx context.Context, userSub string, query WishQuery) (ports.Page[Wish], error)
	LockWish(ctx context.Context, userSub string, id domain.ID) (Wish, error)
	// LockActiveWish는 그 장소의 보관하지 않은 찜이다. 없으면 domain.ErrNotFound이다.
	LockActiveWish(ctx context.Context, userSub string, placeID domain.ID) (Wish, error)
	SaveWish(ctx context.Context, userSub string, wish Wish, expected int) (Wish, error)
	DeleteWish(ctx context.Context, userSub string, id domain.ID) error
}

// ZoneRepo는 userSub가 만든 구역만 읽고 쓴다. 다른 사람의 구역은 있는지도 알리지 않는다.
type ZoneRepo interface {
	Zones(ctx context.Context, userSub string) ([]Zone, error)
	InsertZone(ctx context.Context, userSub string, in ZoneInput) (Zone, error)
	DeleteZone(ctx context.Context, userSub string, id domain.ID) error
	// InZones는 points와 같은 순서로, 구역 안이면 참을 반환한다. ST_DWithin으로 확인한다.
	InZones(ctx context.Context, userSub string, points []domain.Point) ([]bool, error)
}

// SignalRepo는 방문 신호와 visit.cluster가 쓰는 저장소이다.
type SignalRepo interface {
	// LockMergeTargets는 같은 사람과 장소의 저장이 겹치지 않게 잠근 뒤, 휴지통에 없는 방문을 시각이 가까운 순서로 반환한다.
	LockMergeTargets(ctx context.Context, userSub string, query MergeQuery) ([]Visit, error)
	// VisitsByKey는 중복 방지 키가 있는 방문이다. 지운 방문은 값이 nil이다.
	VisitsByKey(ctx context.Context, userSub string, keys []string) (map[string]*Visit, error)
	// LinkMedia는 아직 방문에 연결하지 않은 userSub의 사진만 연결한다.
	LinkMedia(ctx context.Context, userSub string, visitID domain.ID, mediaIDs []domain.ID) error
	// SaveLocations는 같은 시각의 위치가 이미 있으면 건너뛴다.
	SaveLocations(ctx context.Context, userSub string, points []LocationPoint) error
	ClusterSources(ctx context.Context, userSub string, from, to time.Time) (ClusterSources, error)
	// NearestPlaces는 discover/place_match.sql의 결과이며 가중치가 큰 순서로 3곳까지이다.
	NearestPlaces(ctx context.Context, at domain.Point) ([]CatalogPlace, error)
}

type ReceiptVisitRepo interface {
	// LockReceiptSource는 휴지통에 있는 영수증도 반환한다. ReviewState가 rejected로 바뀐 것과 같이 처리한다.
	LockReceiptSource(ctx context.Context, userSub string, receiptID domain.ID) (source ReceiptSource, deleted bool, err error)
}

// CoordinateRepo는 trip.coordinates가 쓰는 저장소이다. 사람의 요청이 아니므로 userSub를 받지 않는다.
//
// geom이 NULL이고 coord_fetched_at이 있으면 찾아봤지만 확실한 곳이 없는 카드이다. 확인함의 card_place는 이 조건으로 찾고,
// 작업은 coord_fetched_at이 오래된 카드부터 다시 찾는다. 사람이 좌표를 넣으면 조건에서 빠진다.
type CoordinateRepo interface {
	// CardsToLocate는 좌표가 없거나 staleBefore보다 먼저 받은 Google 좌표가 있는 카드이다. 다가오는 여행을 먼저, 교통 카드는 빼고 반환한다.
	CardsToLocate(ctx context.Context, staleBefore time.Time, limit int) ([]CardPlace, error)
	// SaveCardCoordinates는 좌표, 출처, 받은 시각, 장소를 함께 저장하고 version을 올린다.
	// 그사이에 카드가 바뀌었으면 domain.VersionConflictError이다.
	SaveCardCoordinates(ctx context.Context, in CardCoordinates) error
}

// LegRepo는 card.legs가 쓰는 저장소이다.
type LegRepo interface {
	// TripStops는 날짜와 카드 순서대로 반환한다.
	TripStops(ctx context.Context, tripID domain.ID) ([]CardStop, error)
	// ReplaceLegs는 source가 estimate인 이동만 바꾼다. osrm과 user는 남긴다.
	ReplaceLegs(ctx context.Context, tripID domain.ID, legs []Leg) error
}

// LedgerLinker는 거래에 장소와 방문을 적는다. *ledger.Service가 구현한다.
type LedgerLinker interface {
	GetTransaction(ctx context.Context, userSub string, id domain.ID) (ledger.Transaction, error)
	Patch(ctx context.Context, userSub string, id domain.ID, in ledger.TransactionPatch) (ledger.Transaction, error)
}

// TransactionReader는 장소 상세의 거래를 읽는다. *ledger.Service가 구현한다.
type TransactionReader interface {
	ListTransactions(ctx context.Context, userSub string, query ledger.TransactionQuery) (ledger.TransactionPage, error)
}

// Signer는 R2 키를 서명 주소로 바꾼다. ports.StoragePort의 일부이다.
type Signer interface {
	PresignDownload(ctx context.Context, key string, ttl time.Duration) (ports.SignedURL, error)
}

// GoogleDetails는 장소 상세에만 쓴다. outbound/places의 GooglePlacesAdapter가 구현한다.
// 한도를 넘으면 ports.ErrQuotaExceeded이고, 어떤 오류이든 상세의 Google 구역만 비운다.
type GoogleDetails interface {
	GetDetails(ctx context.Context, id, language string) (ports.GooglePlace, error)
	GetPhotos(ctx context.Context, photos []ports.GooglePhoto, maxWidthPx int) ([]ports.GooglePhoto, error)
}

// HotPepper는 outbound/hotpepper가 구현하고 결과를 24시간 보관한다. 같은 가게가 없으면 nil이다.
type HotPepper interface {
	FindShop(ctx context.Context, query HotPepperQuery) (*HotPepperShop, error)
}

// LinkResolver는 지도의 짧은 주소를 푼다. outbound/places/resolve.go가 구현한다.
type LinkResolver interface {
	// ResolveLink는 허용한 지도 주소가 아니면 domain.ErrValidation이다.
	ResolveLink(ctx context.Context, rawURL string) (ResolvedLink, error)
}

// Extractor는 글에서 가게 이름과 지역을 뽑는다. outbound/ai/places.go가 구현한다.
// 사용자가 보낸 글만 넘긴다. Google에서 받은 내용은 넣지 않는다.
type Extractor interface {
	ExtractPlaces(ctx context.Context, text string) ([]Mention, error)
}
