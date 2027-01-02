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

// VariantKind는 원본에서 만든 파일의 종류이다.
type VariantKind string

const (
	VariantSmall    VariantKind = "sm"
	VariantLarge    VariantKind = "lg"
	VariantPoster   VariantKind = "poster"
	VariantPlayback VariantKind = "playback"
	VariantPreview  VariantKind = "preview"
	VariantMotion   VariantKind = "motion"
	// VariantShare는 위치를 뺀 공유용 JPEG이다. 로그인한 사람에게 보내는 응답에는 넣지 않는다.
	VariantShare VariantKind = "share"
)

func (v VariantKind) Valid() bool {
	switch v {
	case VariantSmall, VariantLarge, VariantPoster, VariantPlayback, VariantPreview, VariantMotion, VariantShare:
		return true
	default:
		return false
	}
}

// OriginalState는 원본이 서버에 있는지이다. 동영상은 재생본이 먼저 올라온다.
type OriginalState string

const (
	OriginalPending OriginalState = "pending"
	OriginalStored  OriginalState = "stored"
	OriginalSkipped OriginalState = "skipped" // 원본을 보관하지 않는 동영상
)

func (v OriginalState) Valid() bool {
	switch v {
	case OriginalPending, OriginalStored, OriginalSkipped:
		return true
	default:
		return false
	}
}

// ProcessingStatus는 SHA-256 대조와 썸네일을 마쳤는지이다.
type ProcessingStatus string

const (
	ProcessingPending ProcessingStatus = "pending"
	ProcessingReady   ProcessingStatus = "ready"
	ProcessingFailed  ProcessingStatus = "failed"
)

func (v ProcessingStatus) Valid() bool {
	switch v {
	case ProcessingPending, ProcessingReady, ProcessingFailed:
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
