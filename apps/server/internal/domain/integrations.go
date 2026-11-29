package domain

import "time"

type Station struct {
	ID          string      `json:"id"`
	Provider    string      `json:"provider"`
	Name        string      `json:"name"`
	NameLocal   *string     `json:"name_local,omitempty"`
	CountryCode CountryCode `json:"country_code"`
	Geom        *Point      `json:"geom,omitempty"`
}

type TransitSegment struct {
	Mode            TransitMode `json:"mode"`
	Operator        *string     `json:"operator,omitempty"`
	LineName        *string     `json:"line_name,omitempty"`
	TrainOrFlightNo *string     `json:"train_or_flight_no,omitempty"`
	DepStation      *Station    `json:"dep_station,omitempty"`
	ArrStation      *Station    `json:"arr_station,omitempty"`
	DepPlatform     *string     `json:"dep_platform,omitempty"`
	ArrPlatform     *string     `json:"arr_platform,omitempty"`
	StartAt         *time.Time  `json:"start_at,omitempty"`
	EndAt           *time.Time  `json:"end_at,omitempty"`
	DurationMin     *int        `json:"duration_min,omitempty"`
	Polyline        *string     `json:"polyline,omitempty"`
	ICCardFare      *Amount     `json:"ic_card_fare,omitempty"`
	Currency        *Currency   `json:"currency,omitempty"`
}

type TransitRoute struct {
	Provider      string
	StartAt       *time.Time
	EndAt         *time.Time
	DurationMin   *int
	DistanceM     *int
	TransferCount *int
	ICCardFare    *Amount
	Currency      *Currency
	Polyline      *string
	Segments      []TransitSegment
}

type Place struct {
	ID          string
	Provider    string
	Name        string
	NameLocal   *string
	CountryCode CountryCode
	Address     *string
	Geom        *Point
	Phone       *string
	WebsiteURL  *string
	Rating      *float64
	PhotoRefs   []string
}

type LodgingCandidate struct {
	Place
	Details *LodgingDetails
}

type VoucherDraft struct {
	MediaID        ID
	Category       CardCategory
	Title          string
	BookingRef     *string
	StartAt        *time.Time
	EndAt          *time.Time
	PlaceName      *string
	PlaceNameLocal *string
	CostAmount     *Amount
	CostCurrency   *string
	Details        CardDetails
}

type CalendarListEntry struct {
	ID         string
	Summary    string
	Primary    bool
	Timezone   *string
	AccessRole *string
}

type HereContext struct {
	NextDeparture       *DepartureContext
	NearbyCards         []NearbyCard
	ReservationBriefing *ReservationBriefing
}

type DepartureContext struct {
	Card    PlanCard
	LeaveAt time.Time
	Route   *TransitRoute
}

type NearbyCard struct {
	Card      PlanCard
	DistanceM float64
}

type ReservationBriefing struct {
	Card            PlanCard
	VoucherMediaIDs []ID
}

type LocationPresence struct {
	Point
	AccuracyM  float64
	BatteryPct *int `json:",omitempty"`
	RecordedAt time.Time
}

type PartnerPresence struct {
	Username  Username
	Online    bool
	Location  *LocationPresence
	UpdatedAt time.Time
}

type TripEvent struct {
	Type   TripEventType
	Data   TripEventData
	SentAt time.Time
}

type TripEventData interface {
	eventType() TripEventType
}

func (e TripEvent) Valid() bool {
	return e.Data != nil && e.Type == e.Data.eventType()
}

type CardChanged struct {
	Action  CardAction
	Card    PlanCard
	Version int
	Actor   Username
}

type MediaUpdated struct {
	MediaID      ID
	CardID       *ID
	ThumbSMURL   *string
	AIStatus     AIStatus
	AITags       []string
	BurstGroupID *ID
}

type ContextAlert struct {
	Departure  *DepartureContext
	NearbyCard *NearbyCard
}

func (LocationPresence) eventType() TripEventType { return EventPresenceLocation }
func (PartnerPresence) eventType() TripEventType  { return EventPresencePartner }
func (CardChanged) eventType() TripEventType      { return EventCardChanged }
func (MediaUpdated) eventType() TripEventType     { return EventMediaUpdated }
func (ContextAlert) eventType() TripEventType     { return EventContextAlert }
