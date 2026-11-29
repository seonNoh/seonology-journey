package domain

type Username string

const (
	UserSeon  Username = "seon"
	UserKkogu Username = "kkogu"
)

func (v Username) Valid() bool {
	switch v {
	case UserSeon, UserKkogu:
		return true
	default:
		return false
	}
}

type Role string

const (
	RoleJourneyAdmin Role = "journey-admin"
)

func (v Role) Valid() bool {
	switch v {
	case RoleJourneyAdmin:
		return true
	default:
		return false
	}
}

type CountryCode string

const (
	CountryKR    CountryCode = "KR"
	CountryJP    CountryCode = "JP"
	CountryOther CountryCode = "OTHER"
)

func (v CountryCode) Valid() bool {
	switch v {
	case CountryKR, CountryJP, CountryOther:
		return true
	default:
		return false
	}
}

type Currency string

const (
	CurrencyJPY Currency = "JPY"
	CurrencyKRW Currency = "KRW"
)

func (v Currency) Valid() bool {
	switch v {
	case CurrencyJPY, CurrencyKRW:
		return true
	default:
		return false
	}
}

type TripStatus string

const (
	TripPlanning  TripStatus = "planning"
	TripOngoing   TripStatus = "ongoing"
	TripCompleted TripStatus = "completed"
)

func (v TripStatus) Valid() bool {
	switch v {
	case TripPlanning, TripOngoing, TripCompleted:
		return true
	default:
		return false
	}
}

type CardCategory string

const (
	CategorySchedule       CardCategory = "schedule"
	CategoryTransit        CardCategory = "transit"
	CategoryLodging        CardCategory = "lodging"
	CategoryDining         CardCategory = "dining"
	CategoryVisitCandidate CardCategory = "visit_candidate"
	CategoryEtc            CardCategory = "etc"
)

func (v CardCategory) Valid() bool {
	switch v {
	case CategorySchedule, CategoryTransit, CategoryLodging, CategoryDining, CategoryVisitCandidate, CategoryEtc:
		return true
	default:
		return false
	}
}

type CardStatus string

const (
	CardCandidate CardStatus = "candidate"
	CardPlanned   CardStatus = "planned"
	CardConfirmed CardStatus = "confirmed"
	CardCompleted CardStatus = "completed"
	CardSkipped   CardStatus = "skipped"
)

func (v CardStatus) Valid() bool {
	switch v {
	case CardCandidate, CardPlanned, CardConfirmed, CardCompleted, CardSkipped:
		return true
	default:
		return false
	}
}

type MediaType string

const (
	MediaPhoto   MediaType = "photo"
	MediaVideo   MediaType = "video"
	MediaVoucher MediaType = "voucher"
)

func (v MediaType) Valid() bool {
	switch v {
	case MediaPhoto, MediaVideo, MediaVoucher:
		return true
	default:
		return false
	}
}

type AIStatus string

const (
	AIPending AIStatus = "pending"
	AIDone    AIStatus = "done"
	AIFailed  AIStatus = "failed"
)

func (v AIStatus) Valid() bool {
	switch v {
	case AIPending, AIDone, AIFailed:
		return true
	default:
		return false
	}
}

type Scene string

const (
	SceneFood         Scene = "food"
	SceneScenery      Scene = "scenery"
	ScenePortrait     Scene = "portrait"
	SceneArchitecture Scene = "architecture"
	SceneTransit      Scene = "transit"
	SceneLodging      Scene = "lodging"
	SceneNight        Scene = "night"
)

func (v Scene) Valid() bool {
	switch v {
	case SceneFood, SceneScenery, ScenePortrait, SceneArchitecture, SceneTransit, SceneLodging, SceneNight:
		return true
	default:
		return false
	}
}

type ChecklistGroup string

const (
	ChecklistPacking  ChecklistGroup = "packing"
	ChecklistBooking  ChecklistGroup = "booking"
	ChecklistTodo     ChecklistGroup = "todo"
	ChecklistShopping ChecklistGroup = "shopping"
)

func (v ChecklistGroup) Valid() bool {
	switch v {
	case ChecklistPacking, ChecklistBooking, ChecklistTodo, ChecklistShopping:
		return true
	default:
		return false
	}
}

type OutboxStatus string

const (
	OutboxQueued  OutboxStatus = "queued"
	OutboxRunning OutboxStatus = "running"
	OutboxDone    OutboxStatus = "done"
	OutboxDead    OutboxStatus = "dead"
)

func (v OutboxStatus) Valid() bool {
	switch v {
	case OutboxQueued, OutboxRunning, OutboxDone, OutboxDead:
		return true
	default:
		return false
	}
}

type TransitMode string

const (
	TransitRail       TransitMode = "rail"
	TransitShinkansen TransitMode = "shinkansen"
	TransitSubway     TransitMode = "subway"
	TransitBus        TransitMode = "bus"
	TransitFlight     TransitMode = "flight"
	TransitFerry      TransitMode = "ferry"
	TransitTaxi       TransitMode = "taxi"
	TransitCar        TransitMode = "car"
	TransitWalk       TransitMode = "walk"
)

func (v TransitMode) Valid() bool {
	switch v {
	case TransitRail, TransitShinkansen, TransitSubway, TransitBus, TransitFlight, TransitFerry, TransitTaxi, TransitCar, TransitWalk:
		return true
	default:
		return false
	}
}

type HotelType string

const (
	Hotel   HotelType = "hotel"
	Ryokan  HotelType = "ryokan"
	Pension HotelType = "pension"
	Airbnb  HotelType = "airbnb"
)

func (v HotelType) Valid() bool {
	switch v {
	case Hotel, Ryokan, Pension, Airbnb:
		return true
	default:
		return false
	}
}

type MealPlan string

const (
	MealPlanBreakfast MealPlan = "breakfast"
	MealPlanHalfBoard MealPlan = "half_board"
	MealPlanNone      MealPlan = "none"
)

func (v MealPlan) Valid() bool {
	switch v {
	case MealPlanBreakfast, MealPlanHalfBoard, MealPlanNone:
		return true
	default:
		return false
	}
}

type MealSlot string

const (
	MealBreakfast MealSlot = "breakfast"
	MealLunch     MealSlot = "lunch"
	MealDinner    MealSlot = "dinner"
	MealCafe      MealSlot = "cafe"
)

func (v MealSlot) Valid() bool {
	switch v {
	case MealBreakfast, MealLunch, MealDinner, MealCafe:
		return true
	default:
		return false
	}
}

type VisitPriority string

const (
	VisitMust     VisitPriority = "must"
	VisitWant     VisitPriority = "want"
	VisitOptional VisitPriority = "optional"
)

func (v VisitPriority) Valid() bool {
	switch v {
	case VisitMust, VisitWant, VisitOptional:
		return true
	default:
		return false
	}
}

type EtcSubType string

const (
	EtcLuggage   EtcSubType = "luggage"
	EtcSIMWiFi   EtcSubType = "sim_wifi"
	EtcInsurance EtcSubType = "insurance"
	EtcExchange  EtcSubType = "exchange"
	EtcMemo      EtcSubType = "memo"
)

func (v EtcSubType) Valid() bool {
	switch v {
	case EtcLuggage, EtcSIMWiFi, EtcInsurance, EtcExchange, EtcMemo:
		return true
	default:
		return false
	}
}

type CardAction string

const (
	CardCreated   CardAction = "created"
	CardUpdated   CardAction = "updated"
	CardReordered CardAction = "reordered"
	CardDeleted   CardAction = "deleted"
)

func (v CardAction) Valid() bool {
	switch v {
	case CardCreated, CardUpdated, CardReordered, CardDeleted:
		return true
	default:
		return false
	}
}

type TripEventType string

const (
	EventPresenceLocation TripEventType = "presence.location"
	EventPresencePartner  TripEventType = "presence.partner"
	EventCardChanged      TripEventType = "card.changed"
	EventMediaUpdated     TripEventType = "media.updated"
	EventContextAlert     TripEventType = "context.alert"
)

func (v TripEventType) Valid() bool {
	switch v {
	case EventPresenceLocation, EventPresencePartner, EventCardChanged, EventMediaUpdated, EventContextAlert:
		return true
	default:
		return false
	}
}
