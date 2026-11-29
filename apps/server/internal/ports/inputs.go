package ports

import (
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// PatchField는 생략(Set=false), 명시적 null(Set=true, Value=nil), 새 값을 구분한다.
type PatchField[T any] struct {
	Set   bool
	Value *T
}

type TripCreateInput struct {
	Title        string
	Summary      *string
	Countries    []string
	Regions      []string
	StartDate    domain.Date
	EndDate      domain.Date
	Timezone     *string
	Status       *domain.TripStatus
	CoverMediaID *domain.ID
	BudgetKRW    *int64
	BudgetJPY    *int64
	LiveShareOn  *bool
	Tags         []string
}

type TripPatchInput struct {
	Version      int
	Title        *string
	Summary      PatchField[string]
	Countries    *[]string
	Regions      *[]string
	StartDate    *domain.Date
	EndDate      *domain.Date
	Timezone     *string
	Status       *domain.TripStatus
	CoverMediaID PatchField[domain.ID]
	BudgetKRW    PatchField[int64]
	BudgetJPY    PatchField[int64]
	LiveShareOn  *bool
	Tags         *[]string
}

type DayPatchInput struct {
	Version     int
	RegionLabel PatchField[string]
	DailyNote   PatchField[string]
}

type CardCreateInput struct {
	DayID            *domain.ID
	Category         domain.CardCategory
	Status           *domain.CardStatus
	Title            string
	Subtitle         *string
	StartAt          *time.Time
	EndAt            *time.Time
	Timezone         *string
	AllDay           *bool
	SortOrder        *float64
	CountryCode      *domain.CountryCode
	PlaceName        *string
	PlaceNameLocal   *string
	Address          *string
	Phone            *string
	Geom             *domain.Point
	GeofenceRadiusM  *int
	ExternalProvider *string
	ExternalPlaceID  *string
	CostAmount       *domain.Amount
	CostCurrency     PatchField[string]
	BookingRef       *string
	Notes            *string
	CalendarSyncOn   *bool
	AlarmMinutes     []int
	Details          domain.CardDetails
}

type CardPatchInput struct {
	Version          int
	DayID            PatchField[domain.ID]
	Category         *domain.CardCategory
	Status           *domain.CardStatus
	Title            *string
	Subtitle         PatchField[string]
	StartAt          PatchField[time.Time]
	EndAt            PatchField[time.Time]
	Timezone         *string
	AllDay           *bool
	SortOrder        *float64
	CountryCode      PatchField[domain.CountryCode]
	PlaceName        PatchField[string]
	PlaceNameLocal   PatchField[string]
	Address          PatchField[string]
	Phone            PatchField[string]
	Geom             PatchField[domain.Point]
	GeofenceRadiusM  *int
	ExternalProvider PatchField[string]
	ExternalPlaceID  PatchField[string]
	CostAmount       PatchField[domain.Amount]
	CostCurrency     PatchField[string]
	BookingRef       PatchField[string]
	Notes            PatchField[string]
	CalendarSyncOn   *bool
	AlarmMinutes     *[]int
	Details          domain.CardDetails
}

type CardReorderItem struct {
	CardID    domain.ID
	Version   int
	DayID     PatchField[domain.ID]
	SortOrder *float64
	StartAt   PatchField[time.Time]
}

type MediaUploadInput struct {
	MediaType domain.MediaType
	SHA256Hex string
	MIMEType  string
	ByteSize  int64
}

type PresignMediaInput struct {
	MediaUploadInput
	Poster *PosterUploadInput
}

type PosterUploadInput struct {
	MIMEType string
	ByteSize int64
}

type ConfirmMediaInput struct {
	MediaID         domain.ID
	ObjectKey       string
	PosterObjectKey *string
	MediaUploadInput
}

type MediaPatchInput struct {
	Version    int
	DayID      PatchField[domain.ID]
	CardID     PatchField[domain.ID]
	IsFavorite *bool
}

type ExpenseCreateInput struct {
	DayID          *domain.ID
	CardID         *domain.ID
	ReceiptMediaID *domain.ID
	Category       string
	MerchantName   string
	Amount         domain.Amount
	Currency       *domain.Currency
	PaymentMethod  *string
	SpentAt        *time.Time
	Notes          *string
}

type ExpensePatchInput struct {
	Version        int
	DayID          PatchField[domain.ID]
	CardID         PatchField[domain.ID]
	ReceiptMediaID PatchField[domain.ID]
	Category       *string
	MerchantName   *string
	Amount         *domain.Amount
	Currency       *domain.Currency
	PaymentMethod  *string
	SpentAt        *time.Time
	Notes          PatchField[string]
}

type ChecklistCreateInput struct {
	GroupName domain.ChecklistGroup
	Title     string
	IsChecked *bool
	SortOrder *float64
}

type ChecklistPatchInput struct {
	Version   int
	GroupName *domain.ChecklistGroup
	Title     *string
	IsChecked *bool
	SortOrder *float64
}

type CalendarConnectInput struct {
	Code        string
	State       string
	RedirectURI string
}

type CalendarPatchInput struct {
	TargetCalendarID *string
	SyncEnabled      *bool
}
