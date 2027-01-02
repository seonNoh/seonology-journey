package ports

import (
	"context"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// MeUseCase는 로그인한 관리자의 프로필과 연결 상태를 조회한다.
type MeUseCase interface {
	// GetMe는 사용자 프로필·캘린더 연결·파트너 접속 상태를 반환한다.
	GetMe(ctx context.Context, userSub string) (Me, error)
}

// TripUseCase는 여정과 그 기간에 속한 일차를 관리한다.
type TripUseCase interface {
	// ListTrips는 상태·연도·태그 조건에 맞는 여정을 조회한다.
	ListTrips(ctx context.Context, userSub string, query TripListQuery) (Page[domain.Trip], error)
	// GetTrip은 여정과 순서대로 정렬한 일차를 조회한다.
	GetTrip(ctx context.Context, userSub string, tripID domain.ID) (TripDetail, error)
	// CreateTrip은 여정과 시작일부터 종료일까지의 일차를 생성한다.
	CreateTrip(ctx context.Context, userSub string, input TripCreateInput) (TripDetail, error)
	// PatchTrip은 버전이 일치할 때 여정을 수정한다.
	PatchTrip(ctx context.Context, userSub string, tripID domain.ID, input TripPatchInput) (domain.Trip, error)
	// DeleteTrip은 여정을 삭제한다.
	DeleteTrip(ctx context.Context, userSub string, tripID domain.ID) error
}

// DayUseCase는 여정 일차의 지역·메모를 관리한다.
type DayUseCase interface {
	// GetTripDay는 지정한 여정의 일차를 조회한다.
	GetTripDay(ctx context.Context, userSub string, tripID, dayID domain.ID) (Versioned[domain.TripDay], error)
	// PatchTripDay는 버전이 일치할 때 일차의 지역·메모를 수정한다.
	PatchTripDay(ctx context.Context, userSub string, tripID, dayID domain.ID, input DayPatchInput) (Versioned[domain.TripDay], error)
}

// CardUseCase는 카테고리별 플랜 카드·순서·일차 배정을 관리한다.
type CardUseCase interface {
	// ListPlanCards는 여정과 카테고리·일차·미배정 조건에 맞는 카드를 조회한다.
	ListPlanCards(ctx context.Context, userSub string, tripID domain.ID, query CardListQuery) (Page[domain.PlanCard], error)
	// CreatePlanCard는 여정에 카드를 추가한다.
	CreatePlanCard(ctx context.Context, userSub string, tripID domain.ID, input CardCreateInput) (domain.PlanCard, error)
	// PatchPlanCard는 버전이 일치할 때 카드를 수정한다.
	PatchPlanCard(ctx context.Context, userSub string, cardID domain.ID, input CardPatchInput) (domain.PlanCard, error)
	// DeletePlanCard는 카드를 삭제한다.
	DeletePlanCard(ctx context.Context, userSub string, cardID domain.ID) error
	// ReorderPlanCards는 버전을 검사하고 카드의 순서와 일차 배정을 일괄 반영한다.
	ReorderPlanCards(ctx context.Context, userSub string, tripID domain.ID, items []CardReorderItem) error
	// ParseTravelVoucher는 바우처를 보관하고 카드 초안을 추출한다.
	ParseTravelVoucher(ctx context.Context, userSub string, tripID domain.ID, document Document) (domain.VoucherDraft, error)
}

// MediaUseCase는 미디어 직접 업로드와 갤러리를 관리한다.
type MediaUseCase interface {
	// PresignMediaUpload는 업로드 요청 정보에 대한 서명 URL 또는 기존 미디어를 반환한다.
	PresignMediaUpload(ctx context.Context, userSub string, tripID domain.ID, input PresignMediaInput) (MediaPresignResult, error)
	// ConfirmMediaUpload는 객체 업로드를 확인하고 메타데이터 등록과 후속 작업을 접수한다.
	ConfirmMediaUpload(ctx context.Context, userSub string, tripID domain.ID, input ConfirmMediaInput) (MediaView, error)
	// ListMedia는 갤러리 조건과 커서에 맞는 미디어를 조회한다.
	ListMedia(ctx context.Context, userSub string, query MediaListQuery) (Page[MediaView], error)
	// PatchMedia는 버전이 일치할 때 배정 또는 즐겨찾기 상태를 수정한다.
	PatchMedia(ctx context.Context, userSub string, mediaID domain.ID, input MediaPatchInput) (MediaView, error)
	// DeleteMedia는 미디어를 삭제한다.
	DeleteMedia(ctx context.Context, userSub string, mediaID domain.ID) error
}

// ExpenseUseCase는 여정 지출·영수증·통화별 합계를 관리한다.
type ExpenseUseCase interface {
	// ListExpenses는 여정 지출을 페이지 단위로 반환하고 전체 통화별 합계를 제공한다.
	ListExpenses(ctx context.Context, userSub string, tripID domain.ID, page PageRequest) (ExpensePage, error)
	// CreateExpense는 여정 지출을 등록한다.
	CreateExpense(ctx context.Context, userSub string, tripID domain.ID, input ExpenseCreateInput) (Versioned[domain.Expense], error)
	// PatchExpense는 버전이 일치할 때 지출 정보를 수정한다.
	PatchExpense(ctx context.Context, userSub string, id domain.ID, input ExpensePatchInput) (Versioned[domain.Expense], error)
	// DeleteExpense는 지출 항목을 삭제한다.
	DeleteExpense(ctx context.Context, userSub string, id domain.ID) error
}

// ChecklistUseCase는 여정 체크리스트와 항목별 완료 상태를 관리한다.
type ChecklistUseCase interface {
	// ListChecklists는 여정과 그룹에 맞는 항목을 페이지 단위로 조회한다.
	ListChecklists(ctx context.Context, userSub string, tripID domain.ID, query ChecklistListQuery) (Page[Versioned[domain.Checklist]], error)
	// CreateChecklist는 목록에 새 항목을 추가한다.
	CreateChecklist(ctx context.Context, userSub string, tripID domain.ID, input ChecklistCreateInput) (Versioned[domain.Checklist], error)
	// PatchChecklist는 버전이 일치할 때 항목을 수정한다.
	PatchChecklist(ctx context.Context, userSub string, id domain.ID, input ChecklistPatchInput) (Versioned[domain.Checklist], error)
	// DeleteChecklist는 목록에서 항목을 삭제한다.
	DeleteChecklist(ctx context.Context, userSub string, id domain.ID) error
}

// CalendarUseCase는 사용자 캘린더 연결과 여정 동기화를 관리한다.
type CalendarUseCase interface {
	// ConnectGoogleCalendar는 Google 인가 코드를 교환하고 연결 정보를 저장한다.
	ConnectGoogleCalendar(ctx context.Context, userSub string, input CalendarConnectInput) (CalendarConnectionView, error)
	PatchGoogleCalendar(ctx context.Context, userSub string, input CalendarPatchInput) (CalendarConnectionView, error)
	// ListGoogleCalendars는 연결한 계정의 캘린더를 조회한다.
	ListGoogleCalendars(ctx context.Context, userSub string, page PageRequest) (Page[domain.CalendarListEntry], error)
	// SyncTripCalendar는 여정 전체를 다시 동기화할 작업을 접수한다.
	SyncTripCalendar(ctx context.Context, userSub string, tripID domain.ID) error
	// DisconnectGoogleCalendar는 사용자의 Google 캘린더 연결을 해제한다.
	DisconnectGoogleCalendar(ctx context.Context, userSub string) error
}

// SearchUseCase는 교통·숙소·일반 장소의 통합 검색을 제공한다.
type SearchUseCase interface {
	// SearchTransitRoutes는 출발지·도착지·시각에 맞는 이동 경로를 조회한다.
	SearchTransitRoutes(ctx context.Context, query TransitSearchQuery) (Page[domain.TransitRoute], error)
	// SearchStations는 교통 역과 정류장을 검색한다.
	SearchStations(ctx context.Context, query PlaceSearchQuery) (Page[domain.Station], error)
	// SearchLodging은 여러 공급자의 숙소 검색 결과를 병합해 반환한다.
	SearchLodging(ctx context.Context, query PlaceSearchQuery) (Page[domain.LodgingCandidate], error)
	// SearchPlaces는 일반 장소를 검색한다.
	SearchPlaces(ctx context.Context, query PlaceSearchQuery) (Page[domain.Place], error)
}

// ContextUseCase는 사용자의 현재 위치를 바탕으로 현장 안내를 제공한다.
type ContextUseCase interface {
	// GetHereContext는 다음 출발, 주변 카드와 예약 안내를 조회한다.
	GetHereContext(ctx context.Context, userSub string, tripID domain.ID, point domain.Point) (domain.HereContext, error)
}

// RealtimeRoomUseCase는 여정의 연결과 선택적 위치 공유를 관리한다.
type RealtimeRoomUseCase interface {
	// Join은 인증된 사용자를 여정 방에 등록하고 해당 연결의 이벤트 스트림을 반환한다.
	Join(ctx context.Context, userSub string, tripID domain.ID) (RoomSubscription, error)
	// Leave는 연결 하나를 여정 방에서 해제한다.
	Leave(ctx context.Context, userSub string, tripID domain.ID, subscriptionID string) error
	// UpdateLocation은 여정의 공유 조건을 만족하는 위치 이벤트를 반영한다.
	UpdateLocation(ctx context.Context, userSub string, tripID domain.ID, subscriptionID string, location domain.LocationPresence) error
}

type Me struct {
	User               domain.User
	CalendarConnection *CalendarConnectionView
	Partner            domain.PartnerPresence
}

type TripDetail struct {
	Trip domain.Trip
	Days []Versioned[domain.TripDay]
}

// Versioned는 저장 엔터티와 별도로 API에 전달할 버전을 담는다.
type Versioned[T any] struct {
	Value   T
	Version int
}

// PageRequest는 목록의 선택적 커서와 페이지 크기이다.
type PageRequest struct {
	Cursor *string
	Limit  *int
}

// Page는 목록 항목과 다음 페이지의 커서를 담는다.
type Page[T any] struct {
	Items      []T
	NextCursor *string
}

type TripListQuery struct {
	PageRequest
	Status *domain.TripStatus
	Year   *int
	Tag    *string
}

type CardListQuery struct {
	PageRequest
	Category   *domain.CardCategory
	DayID      *domain.ID
	Unassigned *bool
}

type MediaListQuery struct {
	PageRequest
	TripID         *domain.ID
	DayID          *domain.ID
	CardID         *domain.ID
	MediaType      *domain.MediaType
	Place          *string
	AITag          *string
	Scene          *domain.Scene
	Query          *string
	CollapseBursts *bool
	Favorite       *bool
	// AlbumID가 있으면 앨범 순서로 정렬한다.
	AlbumID *domain.ID
	VisitID *domain.ID
	// From과 To는 촬영지 날짜이며 양 끝을 포함한다. 촬영 날짜가 없는 사진은 등록한 날짜로 비교한다.
	From *domain.Date
	To   *domain.Date
	// Deleted가 true이면 휴지통의 사진만, 아니면 휴지통을 뺀 사진만 읽는다.
	Deleted *bool
	// NeedsPlayback은 원본은 있고 재생본이 없어 휴대폰의 변환이 필요한 동영상이다.
	NeedsPlayback *bool
}

type ChecklistListQuery struct {
	PageRequest
	Group *domain.ChecklistGroup
}

type ExpensePage struct {
	Page[Versioned[domain.Expense]]
	Totals ExpenseTotals
}

type ExpenseTotals struct {
	JPY domain.Amount
	KRW domain.Amount
}

type MediaView struct {
	Versioned[domain.MediaItem]
	OriginalURL *string
	ThumbSMURL  *string
	ThumbLGURL  *string
	// Variants에는 공유용 사본(domain.VariantShare)을 넣지 않는다. nil이면 응답에서 뺀다.
	Variants []MediaVariantView
	// MatchMs는 문장 검색에 맞은 동영상 장면의 시각이다.
	MatchMs *int
}

// MediaVariantView는 조회 주소를 붙인 파생 파일이다.
type MediaVariantView struct {
	Kind     domain.VariantKind
	URL      string
	MIMEType string
	ByteSize int64
	WidthPx  *int
	HeightPx *int
}

type MediaPresignResult struct {
	Upload *PresignedMedia
	Media  *MediaView
}

type PresignedMedia struct {
	MediaID domain.ID
	PresignedObject
	Poster *PresignedObject
}

type PresignedObject struct {
	ObjectKey string
	SignedURL
}

type CalendarConnectionView struct {
	GoogleEmail      string
	TargetCalendarID string
	SyncEnabled      bool
	UpdatedAt        time.Time
}

type RoomSubscription struct {
	ID     string
	Events <-chan domain.TripEvent
}
