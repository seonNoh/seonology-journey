package ports

import (
	"context"
	"fmt"
	"io"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// TransitPort는 경로·역 검색과 실시간 운행 상태 조회를 제공한다.
type TransitPort interface {
	// SearchRoutes는 좌표·국가·출발 시각에 맞는 경로를 조회한다.
	SearchRoutes(ctx context.Context, query TransitSearchQuery) (Page[domain.TransitRoute], error)
	// SearchStations는 이름으로 역과 정류장을 찾는다.
	SearchStations(ctx context.Context, query PlaceSearchQuery) (Page[domain.Station], error)
	// GetRealtimeStatus는 공급자가 게시한 운행 상태를 조회한다.
	GetRealtimeStatus(ctx context.Context, query RealtimeStatusQuery) (RealtimeStatus, error)
}

// LodgingPort는 숙소 후보와 상세 정보를 조회한다.
type LodgingPort interface {
	// SearchLodging은 검색 조건에 맞는 숙소를 찾는다.
	SearchLodging(ctx context.Context, query PlaceSearchQuery) (Page[domain.LodgingCandidate], error)
	// GetLodgingDetail은 공급자 식별자로 숙소 상세를 조회한다.
	GetLodgingDetail(ctx context.Context, ref ProviderRef) (domain.LodgingCandidate, error)
}

// PlacesPort는 숙소와 독립적으로 일반 장소를 검색한다.
type PlacesPort interface {
	SearchPlaces(ctx context.Context, query PlaceSearchQuery) (Page[domain.Place], error)
}

// DocumentParserPort는 바우처에서 플랜 카드 초안을 추출한다.
type DocumentParserPort interface {
	// ParseTravelVoucher는 이미지나 PDF에서 예약 정보를 읽는다.
	ParseTravelVoucher(ctx context.Context, document Document) (domain.VoucherDraft, error)
}

// VisionPort는 사진 장면·검색 태그·캡션·품질 점수를 제공한다.
type VisionPort interface {
	// AnalyzePhoto는 사진을 분석한다.
	AnalyzePhoto(ctx context.Context, photo Document) (PhotoAnalysis, error)
}

// EmbeddingPort는 이미지와 텍스트를 동일 공간의 벡터로 변환한다.
type EmbeddingPort interface {
	// EmbedImage는 이미지에서 1024차원 벡터를 생성한다.
	EmbedImage(ctx context.Context, image Document) (domain.Embedding, error)
	// EmbedText는 검색어에서 1024차원 벡터를 생성한다.
	EmbedText(ctx context.Context, text string) (domain.Embedding, error)
}

// BatchCurationPort는 여정 앨범의 대표 사진을 선별하는 작업을 관리한다.
type BatchCurationPort interface {
	// SubmitAlbumCuration은 앨범 선별 작업을 접수하고 공급자 작업 ID를 반환한다.
	SubmitAlbumCuration(ctx context.Context, request AlbumCurationRequest) (string, error)
	// GetJobResult는 공급자 작업 ID에 해당하는 상태와 선별 결과를 조회한다.
	GetJobResult(ctx context.Context, jobID string) (AlbumCurationResult, error)
}

// CalendarPort는 연결된 캘린더의 일정과 목록을 관리한다.
type CalendarPort interface {
	// UpsertCardEvent는 카드 일정과 알람을 등록하거나 변경한다.
	UpsertCardEvent(ctx context.Context, request CalendarEventRequest) (domain.CalendarEventMapping, error)
	// DeleteCardEvent는 매핑에 해당하는 캘린더 일정을 삭제한다.
	DeleteCardEvent(ctx context.Context, credentials CalendarCredentials, mapping domain.CalendarEventMapping) error
	// ListCalendars는 연결된 계정에서 선택할 수 있는 캘린더를 조회한다.
	ListCalendars(ctx context.Context, credentials CalendarCredentials, page PageRequest) (Page[domain.CalendarListEntry], error)
}

// StoragePort는 원본 및 파생 파일의 객체 저장소를 제공한다.
type StoragePort interface {
	// PresignUpload는 지정한 객체를 직접 업로드할 수 있는 URL과 헤더를 발급한다.
	PresignUpload(ctx context.Context, request ObjectUpload) (SignedURL, error)
	// PresignDownload는 지정한 객체를 조회할 수 있는 URL을 발급한다.
	PresignDownload(ctx context.Context, key string, ttl time.Duration) (SignedURL, error)
	// GetObjectBytes는 전체 객체 또는 지정한 바이트 구간을 읽는다.
	GetObjectBytes(ctx context.Context, key string, byteRange *ByteRange) ([]byte, error)
	// GetObjectContent는 전체 객체 또는 지정한 바이트 구간을 크기 한도 안에서 메타데이터와 함께 읽는다.
	GetObjectContent(ctx context.Context, key string, byteRange *ByteRange, maxBytes int64) (ObjectContent, error)
	// PutObject는 읽기 스트림을 객체로 저장한다.
	PutObject(ctx context.Context, key string, mimeType string, body io.Reader) error
	// DeleteObject는 지정한 객체를 삭제한다.
	DeleteObject(ctx context.Context, key string) error
}

// ErrNoSuchUpload는 조각 전송이 이미 끝났거나, 취소되었거나, 저장소가 정리한 경우이다.
// 합치기를 다시 시도하다가 받으면 HeadObject로 파일이 이미 만들어졌는지 확인한다. domain.ErrNotFound로도 판별된다.
var ErrNoSuchUpload = fmt.Errorf("조각 전송: %w", domain.ErrNotFound)

// MediaStoragePort는 큰 원본을 다루는 객체 저장소이다. 파일을 메모리에 모두 올리지 않는다.
type MediaStoragePort interface {
	StoragePort
	// PresignObject는 유효 기간, 같은 주소 유지, 저장할 파일 이름을 정해 조회 주소를 발급한다.
	PresignObject(ctx context.Context, request ObjectDownload) (SignedURL, error)
	// HeadObject는 내용을 읽지 않고 크기와 형식을 확인한다.
	HeadObject(ctx context.Context, key string) (ObjectInfo, error)
	// OpenObject는 내용을 흘려 읽는다. 전체 시간 제한은 없고 호출한 쪽의 ctx를 따르므로 반드시 Close한다.
	OpenObject(ctx context.Context, key string, byteRange *ByteRange) (ObjectStream, error)

	// CreateMultipart는 조각 전송을 시작하고 전송 번호를 반환한다.
	CreateMultipart(ctx context.Context, key, mimeType string) (string, error)
	// PresignPart는 조각 하나를 올릴 주소를 발급한다. 크기가 byteSize와 다른 조각은 저장소가 거절한다.
	PresignPart(ctx context.Context, request PartUpload) (SignedURL, error)
	// ListParts는 올라간 조각을 번호 순서로 모두 반환한다.
	ListParts(ctx context.Context, key, uploadID string) ([]ObjectPart, error)
	// CompleteMultipart는 조각을 번호 순서로 합친다. 조각이 없거나 ETag가 다르면 domain.ErrValidation이다.
	CompleteMultipart(ctx context.Context, key, uploadID string, parts []ObjectPart) error
	// AbortMultipart는 전송을 취소하고 올라간 조각을 지운다.
	AbortMultipart(ctx context.Context, key, uploadID string) error
}

// NotificationPort는 사용자 푸시와 여정 실시간 이벤트를 전달한다.
type NotificationPort interface {
	// SendPush는 대상 사용자에게 푸시 알림을 전송한다.
	SendPush(ctx context.Context, userSub string, message PushMessage) error
	// BroadcastTripEvent는 여정 방에 이벤트를 전달한다.
	BroadcastTripEvent(ctx context.Context, tripID domain.ID, event domain.TripEvent) error
}

// ErrQuotaExceeded는 서버가 정한 하루 한도를 다 써서 공급자를 부르지 않았다는 뜻이다.
// 공급자가 돌려준 429와 구분할 때 쓴다. domain.ErrRateLimited로도 판별된다.
var ErrQuotaExceeded = fmt.Errorf("하루 호출 한도: %w", domain.ErrRateLimited)

// DailyQuota는 공급자 호출 수를 날짜별로 센다.
type DailyQuota interface {
	// TakeN은 key의 day 사용량에 count를 더한다. limit을 넘으면 더하지 않고 ErrQuotaExceeded를 반환한다.
	TakeN(ctx context.Context, key, day string, count, limit int) error
}

type ProviderRef struct {
	Provider string
	ID       string
}

type TransitSearchQuery struct {
	PageRequest
	CountryCode domain.CountryCode
	Origin      domain.Point
	Destination domain.Point
	DepartureAt *time.Time
	Modes       []domain.TransitMode
	// Traffic은 실시간 교통을 반영한다. Google에서는 더 비싼 등급이므로 출발 알림에만 쓴다.
	Traffic bool
}

// RouteMatrixQuery는 출발지 하나에서 도착지 여러 곳까지의 이동 시간을 묻는다.
type RouteMatrixQuery struct {
	CountryCode  domain.CountryCode
	Origin       domain.Point
	Destinations []domain.Point
	Mode         domain.TransitMode
}

// RouteMatrixElement는 도착지 한 곳의 결과이다. 경로가 없으면 두 값이 모두 nil이다.
type RouteMatrixElement struct {
	DurationMin *int
	DistanceM   *int
}

// GoogleSuggestQuery는 입력 중인 글자로 장소를 찾는다. Near가 있으면 그 주변을 먼저 보여 준다.
type GoogleSuggestQuery struct {
	Input        string
	SessionToken string
	Language     string
	CountryCode  *domain.CountryCode
	Near         *domain.Point
}

type GoogleSuggestion struct {
	PlaceID string
	Name    string
	Address *string
	Types   []string
}

// GoogleNearbyQuery는 한 지점 주변의 장소를 찾는다.
type GoogleNearbyQuery struct {
	Center   domain.Point
	RadiusM  float64
	Types    []string
	Language string
	Limit    int
}

// GooglePlace는 Google이 돌려준 장소이다. 화면에 보여 주기만 하며 ID와 30일 동안의 좌표 외에는 저장하지 않는다.
// 평점과 사진은 LLM과 임베딩에 넣지 않는다.
type GooglePlace struct {
	ID              string
	Name            string
	Geom            *domain.Point
	Address         *string
	PrimaryType     *string
	Types           []string
	MapsURL         *string
	Phone           *string
	WebsiteURL      *string
	Rating          *float64
	UserRatingCount *int
	CurrentHours    *GoogleHours
	RegularHours    *GoogleHours
	Photos          []GooglePhoto
}

type GoogleHours struct {
	OpenNow             *bool
	NextOpenAt          *time.Time
	NextCloseAt         *time.Time
	WeekdayDescriptions []string
}

// GooglePhoto는 사진과 작성자이다. 작성자 이름을 반드시 함께 표시한다. URL은 GetPhotos가 채운다.
type GooglePhoto struct {
	Name     string
	URL      string
	WidthPx  int
	HeightPx int
	Authors  []GooglePhotoAuthor
}

type GooglePhotoAuthor struct {
	Name string
	URL  *string
}

type PlaceSearchQuery struct {
	PageRequest
	Query       string
	Language    string
	CountryCode *domain.CountryCode
}

type RealtimeStatusQuery struct {
	Provider        string
	CountryCode     domain.CountryCode
	Operator        string
	LineName        string
	TrainOrFlightNo string
}

type RealtimeStatus struct {
	DelayStatus string
	UpdatedAt   time.Time
}

type Document struct {
	MIMEType  string
	ObjectKey string
	Body      io.Reader
}

type PhotoAnalysis struct {
	Scene   domain.Scene
	Tags    []string
	Caption string
	Score   float32
}

const AlbumCurationMaxPhotos = 1000

type AlbumCurationRequest struct {
	TripID domain.ID
	Photos []CurationPhoto
}

type CurationPhoto struct {
	MediaID domain.ID
	URL     string
}

type AlbumCurationResult struct {
	Status         domain.OutboxStatus
	HighlightIDs   []domain.ID
	CoverCandidate *domain.ID
	FailedMediaIDs []domain.ID
}

type CalendarCredentials struct {
	RefreshToken string
}

type CalendarEventRequest struct {
	Credentials CalendarCredentials
	CalendarID  string
	Card        domain.PlanCard
	Mapping     *domain.CalendarEventMapping
}

type ObjectUpload struct {
	Key       string
	MIMEType  string
	ByteSize  int64
	SHA256Hex string
	Metadata  map[string]string
	TTL       time.Duration
}

type ObjectContent struct {
	Bytes    []byte
	MIMEType string
	Metadata map[string]string
}

// ObjectDownload는 조회 주소의 조건이다.
type ObjectDownload struct {
	Key string
	TTL time.Duration
	// Stable은 서명 시각을 6시간 단위로 내려 같은 시간대에 같은 주소를 만든다. TTL은 6시간보다 길어야 하고,
	// 실제로 남는 시간은 TTL에서 최대 6시간을 뺀 값이다. 중지하면 바로 끊겨야 하는 공유와 원본의 주소에는 쓰지 않는다.
	Stable bool
	// FileName이 있으면 브라우저가 화면에 열지 않고 이 이름으로 저장한다.
	FileName string
}

type PartUpload struct {
	Key      string
	UploadID string
	Number   int
	ByteSize int64
	TTL      time.Duration
}

// ObjectPart는 올라간 조각이다. 번호는 1부터이다.
type ObjectPart struct {
	Number   int
	ETag     string
	ByteSize int64
}

// ObjectInfo의 ByteSize는 구간을 지정해 읽으면 그 구간의 크기이다.
type ObjectInfo struct {
	ByteSize int64
	MIMEType string
	Metadata map[string]string
}

type ObjectStream struct {
	ObjectInfo
	io.ReadCloser
}

// ByteRange는 양 끝을 포함하는 바이트 범위이다.
type ByteRange struct {
	Start int64
	End   int64
}

type SignedURL struct {
	URL       string
	Headers   map[string]string
	ExpiresAt time.Time
}

type PushMessage struct {
	Title string
	Body  string
	Data  map[string]string
}

type CalendarTransitionEvent struct {
	TripID  domain.ID
	Mapping domain.CalendarEventMapping
}
