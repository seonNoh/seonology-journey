package domain

import (
	"encoding/json"
	"time"
)

type User struct {
	Sub         string
	Username    Username
	DisplayName string
	Role        Role
	HomeTZ      string
	CreatedAt   time.Time
	LastLoginAt *time.Time
}

type Trip struct {
	ID           ID
	Title        string
	Summary      *string
	Countries    []string
	Regions      []string
	StartDate    Date
	EndDate      Date
	Timezone     string
	Status       TripStatus
	CoverMediaID *ID
	BudgetKRW    *int64
	BudgetJPY    *int64
	LiveShareOn  bool
	Tags         []string
	CreatedBy    string
	UpdatedBy    string
	Version      int
	CreatedAt    time.Time
	UpdatedAt    time.Time
	// DeletedAt은 휴지통으로 옮긴 시각이다.
	DeletedAt *time.Time
}

type TripDay struct {
	Version     int
	ID          ID
	TripID      ID
	DayNumber   int
	TravelDate  Date
	RegionLabel *string
	DailyNote   *string
}

type PlanCard struct {
	ID               ID
	TripID           ID
	DayID            *ID
	Category         CardCategory
	Status           CardStatus
	Title            string
	Subtitle         *string
	StartAt          *time.Time
	EndAt            *time.Time
	Timezone         string
	AllDay           bool
	SortOrder        float64
	CountryCode      *CountryCode
	PlaceName        *string
	PlaceNameLocal   *string
	Address          *string
	Phone            *string
	Geom             *Point
	CoordSource      *string // 좌표를 받은 곳. 저장소가 정하며 요청으로 바꿀 수 없다
	GeofenceRadiusM  int
	ExternalProvider *string
	ExternalPlaceID  *string
	CostAmount       *Amount
	CostCurrency     *string
	BookingRef       *string
	Notes            *string
	CalendarSyncOn   bool
	AlarmMinutes     []int
	Details          CardDetails
	CreatedBy        string
	UpdatedBy        string
	Version          int
	CreatedAt        time.Time
	UpdatedAt        time.Time
	// DeletedAt은 휴지통으로 옮긴 시각이다.
	DeletedAt *time.Time
}

type MediaItem struct {
	Version         int
	ID              ID
	TripID          *ID
	DayID           *ID
	CardID          *ID
	UploaderSub     string
	MediaType       MediaType
	R2OriginalKey   string
	R2ThumbSMKey    *string
	R2ThumbLGKey    *string
	SHA256Hex       string
	MIMEType        string
	ByteSize        int64
	WidthPx         *int
	HeightPx        *int
	TakenAt         *time.Time
	TakenTZ         *string
	Geom            *Point
	PlaceLabel      *string
	CameraMakeModel *string
	ExifRaw         json.RawMessage
	AIStatus        AIStatus
	AITags          []string
	AIScene         *Scene
	AICaption       *string
	AIScore         *float32
	BurstGroupID    *ID
	IsGroupPrimary  bool
	IsFavorite      bool
	Embedding       *Embedding
	CreatedAt       time.Time
	// DeletedAt은 휴지통으로 옮긴 시각이다.
	DeletedAt *time.Time
}

type Expense struct {
	Version        int
	ID             ID
	TripID         ID
	DayID          *ID
	CardID         *ID
	ReceiptMediaID *ID
	Category       string
	MerchantName   string
	Amount         Amount
	Currency       Currency
	PaymentMethod  string
	SpentAt        time.Time
	Notes          *string
	CreatedBy      string
}

type Checklist struct {
	Version   int
	ID        ID
	TripID    ID
	GroupName ChecklistGroup
	Title     string
	IsChecked bool
	SortOrder float64
	UpdatedBy *string
	UpdatedAt time.Time
	// DeletedAt은 휴지통으로 옮긴 시각이다.
	DeletedAt *time.Time
}

type CalendarConnection struct {
	TransitionID     *ID
	UserSub          string
	GoogleEmail      string
	TargetCalendarID string
	EncryptedToken   []byte
	SyncEnabled      bool
	UpdatedAt        time.Time
}

type CalendarEventMapping struct {
	CardID        ID
	CalendarID    string
	GoogleEventID string
	ETag          *string
	LastSyncedVer int
	LastSyncedAt  time.Time
}

type ProviderCache struct {
	CacheKey  string
	Provider  string
	Payload   json.RawMessage
	ExpiresAt time.Time
}

type OutboxJob struct {
	TripID      *ID
	ID          ID
	JobType     string
	DedupKey    *string
	Payload     json.RawMessage
	Status      OutboxStatus
	Attempts    int
	MaxAttempts int
	NextRunAt   time.Time
	LastError   *string
	CreatedAt   time.Time
	UpdatedAt   time.Time
	// LeaseUntil은 작업을 맡은 파드가 살아 있다고 보는 기한이다.
	LeaseUntil *time.Time
	// OwnerSub는 작업의 상태와 실패를 볼 사용자이다.
	OwnerSub *string
	// Progress는 0부터 1까지의 진행률이다.
	Progress *float32
}
