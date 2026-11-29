package domain

import (
	"encoding/json"
	"fmt"
)

// CardDetails는 카테고리별로 저장하는 카드의 상세 정보이다.
// 카테고리 판별 값은 plan_cards.category에 따로 저장한다.
type CardDetails interface {
	Category() CardCategory
	Validate() error
	cardDetails()
}

type ScheduleDetails struct {
	ActivityType    *string `json:"activity_type,omitempty"`
	OpeningHours    *string `json:"opening_hours,omitempty"`
	AdmissionFee    *Amount `json:"admission_fee,omitempty"`
	DressOrPrepNote *string `json:"dress_or_prep_note,omitempty"`
}

type TransitDetails struct {
	Mode               *TransitMode     `json:"mode,omitempty"`
	Operator           *string          `json:"operator,omitempty"`
	LineName           *string          `json:"line_name,omitempty"`
	TrainOrFlightNo    *string          `json:"train_or_flight_no,omitempty"`
	DepStation         *string          `json:"dep_station,omitempty"`
	ArrStation         *string          `json:"arr_station,omitempty"`
	DepPlatform        *string          `json:"dep_platform,omitempty"`
	ArrPlatform        *string          `json:"arr_platform,omitempty"`
	SeatInfo           *string          `json:"seat_info,omitempty"`
	ICCardFare         *Amount          `json:"ic_card_fare,omitempty"`
	TransferCount      *int             `json:"transfer_count,omitempty"`
	Polyline           *string          `json:"polyline,omitempty"`
	Segments           []TransitSegment `json:"segments,omitempty"`
	DurationMin        *int             `json:"duration_min,omitempty"`
	WalkingDurationMin *int             `json:"walking_duration_min,omitempty"`
	WalkingDistanceM   *int             `json:"walking_distance_m,omitempty"`
	DelayStatus        *string          `json:"delay_status,omitempty"`
}

type LodgingDetails struct {
	HotelType       *HotelType `json:"hotel_type,omitempty"`
	CheckInTime     *string    `json:"check_in_time,omitempty"`
	CheckOutTime    *string    `json:"check_out_time,omitempty"`
	RoomType        *string    `json:"room_type,omitempty"`
	MealPlan        *MealPlan  `json:"meal_plan,omitempty"`
	OnsenHours      *string    `json:"onsen_hours,omitempty"`
	Phone           *string    `json:"phone,omitempty"`
	PINOrAccessCode *string    `json:"pin_or_access_code,omitempty"`
	Nights          *int       `json:"nights,omitempty"`
}

type DiningDetails struct {
	MealSlot              *MealSlot `json:"meal_slot,omitempty"`
	Cuisine               *string   `json:"cuisine,omitempty"`
	SignatureMenu         *string   `json:"signature_menu,omitempty"`
	ReservationURL        *string   `json:"reservation_url,omitempty"`
	TablelogOrNaverRating *float64  `json:"tablelog_or_naver_rating,omitempty"`
	BusinessHours         *string   `json:"business_hours,omitempty"`
}

type VisitCandidateDetails struct {
	Priority             *VisitPriority `json:"priority,omitempty"`
	RecommendedTimeOfDay *string        `json:"recommended_time_of_day,omitempty"`
	EstimatedStayMin     *int           `json:"estimated_stay_min,omitempty"`
	SourceURL            *string        `json:"source_url,omitempty"`
	ReasonMemo           *string        `json:"reason_memo,omitempty"`
}

type EtcDetails struct {
	SubType      *EtcSubType    `json:"sub_type,omitempty"`
	ReferenceURL *string        `json:"reference_url,omitempty"`
	KVItems      []KeyValueItem `json:"kv_items,omitempty"`
}

type KeyValueItem struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

func (*ScheduleDetails) cardDetails()       {}
func (*TransitDetails) cardDetails()        {}
func (*LodgingDetails) cardDetails()        {}
func (*DiningDetails) cardDetails()         {}
func (*VisitCandidateDetails) cardDetails() {}
func (*EtcDetails) cardDetails()            {}

func (*ScheduleDetails) Category() CardCategory       { return CategorySchedule }
func (*TransitDetails) Category() CardCategory        { return CategoryTransit }
func (*LodgingDetails) Category() CardCategory        { return CategoryLodging }
func (*DiningDetails) Category() CardCategory         { return CategoryDining }
func (*VisitCandidateDetails) Category() CardCategory { return CategoryVisitCandidate }
func (*EtcDetails) Category() CardCategory            { return CategoryEtc }

func (d *ScheduleDetails) Validate() error {
	if d == nil {
		return fmt.Errorf("%w: schedule details", ErrValidation)
	}
	return nil
}

func (d *TransitDetails) Validate() error {
	if d == nil || !validOptional(d.Mode) || (d.TransferCount != nil && *d.TransferCount < 0) {
		return fmt.Errorf("%w: transit details", ErrValidation)
	}
	for _, n := range []*int{d.DurationMin, d.WalkingDurationMin, d.WalkingDistanceM} {
		if n != nil && *n < 0 {
			return ErrValidation
		}
	}
	for _, segment := range d.Segments {
		if !segment.Mode.Valid() || !validOptional(segment.Currency) {
			return fmt.Errorf("%w: transit segment", ErrValidation)
		}
	}
	return nil
}

func (d *LodgingDetails) Validate() error {
	if d == nil || !validOptional(d.HotelType) || !validOptional(d.MealPlan) ||
		(d.Nights != nil && *d.Nights < 1) {
		return fmt.Errorf("%w: lodging details", ErrValidation)
	}
	return nil
}

func (d *DiningDetails) Validate() error {
	if d == nil || !validOptional(d.MealSlot) {
		return fmt.Errorf("%w: dining details", ErrValidation)
	}
	return nil
}

func (d *VisitCandidateDetails) Validate() error {
	if d == nil || !validOptional(d.Priority) ||
		(d.EstimatedStayMin != nil && *d.EstimatedStayMin < 0) {
		return fmt.Errorf("%w: visit_candidate details", ErrValidation)
	}
	return nil
}

func (d *EtcDetails) Validate() error {
	if d == nil || !validOptional(d.SubType) {
		return fmt.Errorf("%w: etc details", ErrValidation)
	}
	return nil
}

// Validate는 카테고리·상태 값과 상세 유형 및 일차 배정 조건을 검사한다.
func (c PlanCard) Validate() error {
	if !c.Category.Valid() || !c.Status.Valid() || !validOptional(c.CountryCode) || !validOptional(c.Geom) {
		return fmt.Errorf("%w: plan card", ErrValidation)
	}
	if c.DayID == nil && (c.Category == CategoryTransit || c.Category == CategoryLodging ||
		(c.Category == CategorySchedule && c.Status == CardConfirmed)) {
		return fmt.Errorf("%w: day_id", ErrValidation)
	}
	if c.Details == nil || c.Details.Category() != c.Category {
		return fmt.Errorf("%w: details.category", ErrValidation)
	}
	return c.Details.Validate()
}

// Validate는 여정 상태와 날짜 범위를 검사한다.
func (t Trip) Validate() error {
	if !t.Status.Valid() || !t.StartDate.Valid() || !t.EndDate.Valid() || t.EndDate < t.StartDate {
		return fmt.Errorf("%w: trip", ErrValidation)
	}
	return nil
}

func validOptional[T interface{ Valid() bool }](value *T) bool {
	return value == nil || (*value).Valid()
}

func DecodeCardDetails(category CardCategory, data []byte) (CardDetails, error) {
	var details CardDetails
	switch category {
	case CategorySchedule:
		details = &ScheduleDetails{}
	case CategoryTransit:
		details = &TransitDetails{}
	case CategoryLodging:
		details = &LodgingDetails{}
	case CategoryDining:
		details = &DiningDetails{}
	case CategoryVisitCandidate:
		details = &VisitCandidateDetails{}
	case CategoryEtc:
		details = &EtcDetails{}
	default:
		return nil, ErrValidation
	}
	if err := json.Unmarshal(data, details); err != nil {
		return nil, ErrValidation
	}
	return details, details.Validate()
}
