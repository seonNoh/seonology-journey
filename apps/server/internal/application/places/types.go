package places

import (
	"log/slog"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/receipt"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// 이름이 JPY로 끝나는 값은 엔 정수이고, 분류는 domain/place의 상수와 같은 문자열이다.

// Source는 places.source이다. 출처가 다르면 같은 장소라도 행이 다르다.
type Source string

const (
	SourceUser        Source = "user"
	SourceOverture    Source = "overture"
	SourceOSM         Source = "osm"
	SourceTourAPI     Source = "tourapi"
	SourceRoadStation Source = "road_station"
)

// Attribution은 화면에 표시할 출처 문구이다. 직접 등록한 장소는 nil이다.
func (s Source) Attribution() *string {
	text, ok := map[Source]string{
		SourceOverture:    "© Overture Maps Foundation",
		SourceOSM:         "© OpenStreetMap contributors",
		SourceTourAPI:     "한국관광공사",
		SourceRoadStation: "国土交通省",
	}[s]
	if !ok {
		return nil
	}
	return &text
}

// CoordSource는 plan_cards.coord_source이다. google 좌표는 30일 안에 갱신하거나 다른 출처로 바꾼다.
type CoordSource string

const (
	CoordUser        CoordSource = "user"
	CoordGoogle      CoordSource = "google"
	CoordProvider    CoordSource = "provider"
	CoordOverture    CoordSource = "overture"
	CoordOSM         CoordSource = "osm"
	CoordTourAPI     CoordSource = "tourapi"
	CoordRoadStation CoordSource = "road_station"
)

// Name은 원래 이름과 번역한 이름이다.
type Name struct {
	Original string  `json:"original"`
	Ko       *string `json:"ko,omitempty"`
	Ja       *string `json:"ja,omitempty"`
}

// Area는 시·군·구이다.
type Area struct {
	Code        string
	CountryCode domain.CountryCode
	Name        string
	NameKo      *string
	Prefecture  string
	Centroid    domain.Point
}

// CatalogPlace는 장소 자료의 한 행이다. 후보를 찾고 좌표를 옮길 때 쓴다.
type CatalogPlace struct {
	ID            domain.ID
	Source        Source
	Name          Name
	Alias         *string
	Category      string
	CountryCode   domain.CountryCode
	AreaCode      *string
	Address       *string
	Phone         *string
	Geom          domain.Point
	GooglePlaceID *string
	InUse         bool
	DistanceM     *int // 기준 좌표가 있는 조회에만 있다
}

// SavedPlace는 장소와 두 사람이 남긴 기록의 요약이다. 메모 칸은 place_profiles의 값이다.
type SavedPlace struct {
	ID                domain.ID
	Source            Source
	Name              Name
	Alias             *string
	Category          string
	Cuisine           *string
	CountryCode       domain.CountryCode
	AreaCode          *string
	AreaName          *string
	Address           *string
	Phone             *string
	Website           *string
	OpeningHours      *string // OSM opening_hours 문법
	Indoor            *bool
	Geom              domain.Point
	GooglePlaceID     *string
	Memo              *string
	Tags              []string
	CoverKey          *string // R2 키. API로 보내지 않는다
	CoverURL          *string // 서명 주소. 서비스가 CoverKey로 만든다
	Hidden            bool
	VisitCount        int
	LastVisitedOn     *domain.Date
	AverageStars      *float64
	AgainBy           []string // 가장 최근 평가가 「또 가고 싶음」인 사람
	Wished            bool
	SpendPerPersonJPY *int64
	DistanceM         *int // PlaceQuery.Near가 있을 때만
	Version           int
	ProfileVersion    *int // 메모를 저장한 적이 없으면 nil
}

// Profile은 두 사람이 함께 쓰는 장소 메모이다. 동기화의 place_profile 본문이기도 하다.
type Profile struct {
	PlaceID      domain.ID
	Alias        *string
	Memo         *string
	Tags         []string
	Cuisine      *string
	CoverMediaID *domain.ID
	Hidden       bool
	Version      int
}

type Status string

const (
	StatusVisited Status = "visited"
	StatusWished  Status = "wished"
	StatusAll     Status = "all"
)

type Sort string

const (
	SortRecent   Sort = "recent"
	SortStars    Sort = "stars"
	SortVisits   Sort = "visits"
	SortDistance Sort = "distance" // Near가 필요하다
	SortName     Sort = "name"
)

// PlaceQuery의 Q는 이름, 별칭, 먹은 메뉴에서 찾는다.
type PlaceQuery struct {
	ports.PageRequest
	Status   Status
	Q        string
	Category *string
	AreaCode *string
	TripID   *domain.ID
	Sort     Sort
	Near     *domain.Point
}

// PlaceInput에 CatalogID가 있으면 장소를 새로 만들지 않고 그 장소를 쓰기 시작한다.
type PlaceInput struct {
	ID            domain.ID
	Name          string
	Category      string
	Geom          domain.Point
	CountryCode   domain.CountryCode
	Address       *string
	Phone         *string
	Website       *string
	GooglePlaceID *string
	CatalogID     *domain.ID
	Memo          *string
	Tags          []string
}

// PlacePatch는 메모 수정과 합치기이다. ProfileVersion이 nil이면 저장한 메모가 없다고 보고 새로 만든다.
// 요청의 name, category, geom에는 장소의 버전이 없어 충돌을 확인할 수 없으므로 HTTP에서 domain.ErrValidation으로 거절한다.
type PlacePatch struct {
	ProfileVersion *int
	Alias          ports.PatchField[string]
	Memo           ports.PatchField[string]
	Tags           *[]string
	Cuisine        ports.PatchField[string]
	CoverMediaID   ports.PatchField[domain.ID]
	Hidden         *bool
	MergeInto      *domain.ID
}

// Detail은 장소 상세이다. HotPepper와 Google은 받지 못하면 nil이고 나머지 칸은 그대로 반환한다.
type Detail struct {
	Place        SavedPlace
	History      History
	Transactions []ledger.Transaction // 조회하는 사람이 볼 수 있는 거래만
	HotPepper    *HotPepperShop
	Google       *ports.GooglePlace // 저장하지 않는다
}

// History는 한 장소의 지난 기록이다. 금액에는 조회하는 사람이 볼 수 있는 거래만 더한다.
type History struct {
	Stats  Stats
	Visits []Visit
	Dishes []DishSummary
	Media  []ports.MediaView
	Wish   *Wish
}

type Stats struct {
	VisitCount    int
	LastVisitedOn *domain.Date
	DaysSince     *int
	SpentJPY      int64
	AverageJPY    *int64
	PerPersonJPY  *int64
	LastTotal     *money.Money
	Stars         []PersonStars
}

// PersonStars의 Again은 그 사람의 가장 최근 값이다.
type PersonStars struct {
	UserSub string
	Average *float64
	Again   *int
}

// DishSummary는 이름이 같은 메뉴를 합친 것이다.
type DishSummary struct {
	Name       string
	NameKo     *string
	Times      int
	LastPrice  *money.Money
	LikedBy    []string
	DislikedBy []string
	Comment    *string
	CoverKey   *string // R2 키. API로 보내지 않는다
	CoverURL   *string
}

// HotPepperQuery는 같은 가게를 찾는 조건이다.
type HotPepperQuery struct {
	Name string
	At   domain.Point
}

// HotPepperShop의 글자는 Hot Pepper가 준 일본어 원문이다.
type HotPepperShop struct {
	Budget        *string
	BudgetAverage *string
	ClosedDays    *string
	OpeningHours  *string
	URL           string
	Attribution   string
}

// ResolveInput은 장소를 찾을 자료이다. ImageUploadID가 있으면 domain.ErrValidation이다.
type ResolveInput struct {
	Text          *string
	URL           *string
	ImageUploadID *domain.ID
	Country       *domain.CountryCode
	Near          *domain.Point
}

// Candidate는 장소 후보이다. place_visits.candidates에는 이 JSON 이름으로 저장한다.
// 저장하는 후보에는 Google에서 받은 이름, 주소, 좌표를 넣지 않는다.
type Candidate struct {
	Name          Name          `json:"name"`
	Category      *string       `json:"category,omitempty"`
	Address       *string       `json:"address,omitempty"`
	Geom          *domain.Point `json:"geom,omitempty"`
	CatalogID     *domain.ID    `json:"catalog_id,omitempty"`
	GooglePlaceID *string       `json:"google_place_id,omitempty"`
	Confidence    float64       `json:"confidence"`
	SourceText    *string       `json:"source_text,omitempty"`
}

// Mention은 글에서 읽은 가게이다. Area는 글에 적힌 지역 이름이다.
type Mention struct {
	Name  string
	Area  *string
	Phone *string
}

// ResolvedLink는 지도 링크의 주소에서 읽은 값이다. 네이버 지도와 카카오맵은 이름만 쓰고 좌표는 비운다.
type ResolvedLink struct {
	Name          *string
	At            *domain.Point
	GooglePlaceID *string
}

type VisitState string

const (
	VisitSuggested VisitState = "suggested"
	VisitConfirmed VisitState = "confirmed"
	VisitRejected  VisitState = "rejected"
)

type VisitSource string

const (
	VisitManual   VisitSource = "manual"
	VisitPhoto    VisitSource = "photo"
	VisitGeofence VisitSource = "geofence"
	VisitTimeline VisitSource = "timeline"
	VisitReceipt  VisitSource = "receipt"
	VisitCard     VisitSource = "card"
)

// Visit은 방문 한 번이다. 두 사람에게 모두 보인다.
type Visit struct {
	ID         domain.ID
	PlaceID    *domain.ID
	PlaceName  string
	TripID     *domain.ID
	DayID      *domain.ID
	CardID     *domain.ID
	State      VisitState
	Source     VisitSource
	ArrivedAt  time.Time
	LeftAt     *time.Time
	Timezone   string
	VisitedOn  domain.Date // Timezone의 현지 날짜
	AreaCode   *string
	Geom       *domain.Point
	Confidence *float64
	Visitors   []string
	Candidates []Candidate
	Note       *string
	DedupKey   *string // API로 보내지 않는다
	Ratings    []Rating
	Dishes     []Dish
	MediaCount int
	// SpentJPY는 조회하는 사람이 볼 수 있는 거래의 합이다. 동기화에서는 상대의 개인 지출이 드러나지 않도록 nil로 둔다.
	SpentJPY  *int64
	CreatedBy *string
	Version   int
	CreatedAt time.Time
	UpdatedAt time.Time
}

type Rating struct {
	UserSub string
	Stars   *int // 1~5
	Again   *int // 1 또 가고 싶음, 0 보통, -1 그만
	Comment *string
}

type Dish struct {
	ID            domain.ID
	VisitID       domain.ID
	Name          string
	NameKo        *string
	Price         *money.Money
	LikedBy       []string
	DislikedBy    []string
	Comment       *string
	MediaID       *domain.ID
	ReceiptItemID *domain.ID
	Version       int
}

// VisitQuery의 From과 To는 visited_on이며 둘 다 포함한다.
type VisitQuery struct {
	ports.PageRequest
	State   *VisitState
	PlaceID *domain.ID
	TripID  *domain.ID
	From    *domain.Date
	To      *domain.Date
}

// VisitInput은 방문 신호 하나이다. State가 nil이면 직접 입력은 확정하고 나머지는 신뢰도로 정한다.
type VisitInput struct {
	ID            domain.ID // 이미 있는 방문에 합치면 쓰지 않는다
	Source        VisitSource
	State         *VisitState
	PlaceID       *domain.ID
	GooglePlaceID *string // PlaceID가 없을 때 같은 번호의 장소를 찾는다
	PlaceName     *string
	ArrivedAt     time.Time
	LeftAt        *time.Time
	Timezone      string
	Geom          *domain.Point
	TripID        *domain.ID
	CardID        *domain.ID
	Confidence    *float64 // 0~1. 타임라인에만 쓰고 나머지는 서버가 신호로 계산한다
	PhotoCount    *int     // 신뢰도 계산에만 쓰고 저장하지 않는다
	Visitors      []string // 비어 있으면 요청한 사람
	Note          *string
	DedupKey      *string
}

// Signal은 VisitInput에 서버 작업만 아는 값을 더한 것이다.
type Signal struct {
	VisitInput
	MediaIDs   []domain.ID // 방문에 연결할 사진
	Candidates []Candidate // 장소를 정하지 못했을 때 확인함에 보일 후보
}

type Outcome string

const (
	OutcomeCreated   Outcome = "created"
	OutcomeMerged    Outcome = "merged"    // 60분 안에 있는 같은 장소의 방문에 합침
	OutcomeDuplicate Outcome = "duplicate" // 중복 방지 키가 이미 있음
	OutcomePrivate   Outcome = "private"   // 기록 제외 구역. 저장하지 않음
)

// Recorded의 Visit은 OutcomePrivate이거나, OutcomeDuplicate이고 방문이 휴지통에 있으면 nil이다.
type Recorded struct {
	Outcome Outcome
	Visit   *Visit
}

type VisitPatch struct {
	Version   int
	PlaceID   ports.PatchField[domain.ID]
	State     *VisitState
	ArrivedAt *time.Time
	LeftAt    ports.PatchField[time.Time]
	TripID    ports.PatchField[domain.ID]
	Visitors  *[]string
	Note      ports.PatchField[string]
}

type DishInput struct {
	ID            domain.ID
	Name          string
	NameKo        *string
	Price         *money.Money
	ReceiptItemID *domain.ID
	MediaID       *domain.ID
}

// DishPatch의 Verdict는 요청한 사람의 평가이다. 1이면 LikedBy, -1이면 DislikedBy에 넣고, null이나 0이면 두 목록에서 뺀다.
type DishPatch struct {
	Version int
	Name    *string
	NameKo  ports.PatchField[string]
	Verdict ports.PatchField[int]
	Comment ports.PatchField[string]
	MediaID ports.PatchField[domain.ID]
}

// BatchResult의 Duplicates는 합친 방문과 이미 있는 방문의 수이다.
type BatchResult struct {
	Created        int
	Duplicates     int
	SkippedPrivate int
}

type Wish struct {
	ID           domain.ID
	PlaceID      domain.ID
	TripID       *domain.ID
	AddedBy      string
	LikedBy      []string
	Reason       *string
	SourceURL    *string
	Tags         []string
	NotifyNearby bool
	ArchivedAt   *time.Time
	Version      int
	CreatedAt    time.Time
}

// WishQuery의 Archived가 참이면 보관한 찜만, 거짓이면 남은 찜만 반환한다.
type WishQuery struct {
	ports.PageRequest
	TripID   *domain.ID
	Archived bool
}

type WishInput struct {
	ID        domain.ID
	PlaceID   domain.ID
	TripID    *domain.ID
	Reason    *string
	SourceURL *string
	Tags      []string
}

// WishPatch의 Liked는 요청한 사람을 LikedBy에 넣거나 뺀다.
type WishPatch struct {
	Version      int
	TripID       ports.PatchField[domain.ID]
	Liked        *bool
	Reason       ports.PatchField[string]
	Tags         *[]string
	NotifyNearby *bool
	Archived     *bool
}

// Zone은 방문을 기록하지 않는 구역이다. 만든 사람에게만 보인다.
type Zone struct {
	ID      domain.ID
	UserSub string
	Label   string
	Geom    domain.Point
	RadiusM int
	Version int
}

// ZoneInput의 RadiusM은 50~2000이고 nil이면 200이다.
type ZoneInput struct {
	ID      domain.ID
	Label   string
	Geom    domain.Point
	RadiusM *int
}

type PointSource string

const (
	PointFused    PointSource = "fused"
	PointGeofence PointSource = "geofence"
	PointPhoto    PointSource = "photo"
	PointTimeline PointSource = "timeline"
)

// LocationPoint는 30일 뒤에 지우는 위치 신호이다.
type LocationPoint struct {
	RecordedAt time.Time
	At         domain.Point
	AccuracyM  *float64
	Source     PointSource
}

// MergeQuery는 합칠 방문을 찾는 조건이다. 두 시각은 60분을 더하고 뺀 범위이다.
type MergeQuery struct {
	PlaceID *domain.ID
	Geom    *domain.Point // PlaceID가 없을 때 150m 안의 방문을 찾는다
	From    time.Time
	To      time.Time
}

// ClusterSources는 한 사람의 하루치 신호이다.
type ClusterSources struct {
	Photos   []PhotoSample
	Points   []LocationPoint
	Receipts []ReceiptSource // 두 사람에게 공개된 영수증만
	Stops    []CardStop
}

// PhotoSample은 시각과 위치가 있는 사진이다. Category는 사진이 들어 있는 장소의 분류이고 모르면 비어 있다.
type PhotoSample struct {
	MediaID  domain.ID
	TakenAt  time.Time
	Timezone *string
	At       domain.Point
	Category string
	Food     bool // 음식 사진. 90분 안에 있는 영수증의 거래에 붙인다
	TripID   *domain.ID
	VisitID  *domain.ID
}

// CardStop은 이동 시간과 머문 기록을 계산할 일정 카드이다. 좌표가 있는 카드만 순서대로 반환한다.
type CardStop struct {
	CardID  domain.ID
	TripID  domain.ID
	DayID   *domain.ID
	PlaceID *domain.ID
	At      domain.Point
	StartAt *time.Time
	EndAt   *time.Time
}

// Leg는 카드 사이의 이동이다. 직선거리로 어림한 값만 저장한다.
type Leg struct {
	FromCardID domain.ID
	ToCardID   domain.ID
	Mode       string // walk, car
	Minutes    int
	DistanceM  int
}

// ReceiptSource는 방문을 만들 영수증이다. ReviewState는 receipts.review_state이다.
type ReceiptSource struct {
	ReceiptID       domain.ID
	Kind            receipt.Kind
	ReviewState     string
	Visibility      ledger.Visibility
	TransactionID   *domain.ID
	PlaceID         *domain.ID // 거래에 적힌 장소
	VisitID         *domain.ID // 거래에 적힌 방문
	MerchantPlaceID *domain.ID // 가게에 연결된 장소
	TripID          *domain.ID
	CardID          *domain.ID
	MerchantName    *string
	Phone           *string
	RegNo           *string
	IssuedAt        *time.Time
	IssuedTZ        *string
	TimeKnown       bool
	At              *domain.Point // 영수증을 찍은 위치
}

// CardPlace는 좌표를 찾거나 바꿀 일정 카드이다.
type CardPlace struct {
	CardID           domain.ID
	TripID           domain.ID
	Version          int
	Title            string
	PlaceName        *string
	PlaceNameLocal   *string
	Address          *string
	Phone            *string
	CountryCode      *domain.CountryCode
	Geom             *domain.Point
	CoordSource      *CoordSource
	CoordFetchedAt   *time.Time
	PlaceID          *domain.ID
	ExternalProvider *string
	ExternalPlaceID  *string
	TripCountries    []string
	TripRegions      []string
	Nearby           []domain.Point // 같은 날 다른 카드의 좌표
}

// CardCoordinates는 카드에 저장할 좌표이다. Geom이 nil이면 좌표와 출처를 비우고 FetchedAt만 남긴다.
type CardCoordinates struct {
	CardID    domain.ID
	Expected  int // 읽어 온 카드의 버전
	Geom      *domain.Point
	Source    *CoordSource
	PlaceID   *domain.ID
	FetchedAt time.Time
}

var masked = slog.StringValue("***")

// LogValue는 위치, 메모, 금액이 로그에 남지 않도록 가린 값을 반환한다. 로그에는 ID와 결과만 따로 남긴다.
func (CatalogPlace) LogValue() slog.Value    { return masked }
func (SavedPlace) LogValue() slog.Value      { return masked }
func (Profile) LogValue() slog.Value         { return masked }
func (PlaceQuery) LogValue() slog.Value      { return masked }
func (PlaceInput) LogValue() slog.Value      { return masked }
func (PlacePatch) LogValue() slog.Value      { return masked }
func (Detail) LogValue() slog.Value          { return masked }
func (History) LogValue() slog.Value         { return masked }
func (Stats) LogValue() slog.Value           { return masked }
func (DishSummary) LogValue() slog.Value     { return masked }
func (HotPepperQuery) LogValue() slog.Value  { return masked }
func (ResolveInput) LogValue() slog.Value    { return masked }
func (Candidate) LogValue() slog.Value       { return masked }
func (Mention) LogValue() slog.Value         { return masked }
func (ResolvedLink) LogValue() slog.Value    { return masked }
func (Visit) LogValue() slog.Value           { return masked }
func (Rating) LogValue() slog.Value          { return masked }
func (Dish) LogValue() slog.Value            { return masked }
func (VisitInput) LogValue() slog.Value      { return masked } // Signal도 함께 가린다
func (Recorded) LogValue() slog.Value        { return masked }
func (VisitPatch) LogValue() slog.Value      { return masked }
func (DishInput) LogValue() slog.Value       { return masked }
func (DishPatch) LogValue() slog.Value       { return masked }
func (Wish) LogValue() slog.Value            { return masked }
func (WishInput) LogValue() slog.Value       { return masked }
func (WishPatch) LogValue() slog.Value       { return masked }
func (Zone) LogValue() slog.Value            { return masked }
func (ZoneInput) LogValue() slog.Value       { return masked }
func (LocationPoint) LogValue() slog.Value   { return masked }
func (MergeQuery) LogValue() slog.Value      { return masked }
func (ClusterSources) LogValue() slog.Value  { return masked }
func (PhotoSample) LogValue() slog.Value     { return masked }
func (CardStop) LogValue() slog.Value        { return masked }
func (ReceiptSource) LogValue() slog.Value   { return masked }
func (CardPlace) LogValue() slog.Value       { return masked }
func (CardCoordinates) LogValue() slog.Value { return masked }
