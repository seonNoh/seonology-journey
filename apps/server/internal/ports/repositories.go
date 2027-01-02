package ports

import (
	"context"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// UserRepository는 Keycloak 주체 식별자에 대응하는 관리자를 저장한다.
type UserRepository interface {
	// Get은 Keycloak 주체 식별자로 사용자를 조회한다.
	Get(ctx context.Context, sub string) (domain.User, error)
	// Upsert는 사용자 프로필과 최근 로그인 시각을 저장한다.
	Upsert(ctx context.Context, user domain.User) error
}

// TripRepository는 여정 상태와 감사 정보를 저장한다.
type TripRepository interface {
	// List는 검색 조건과 커서에 맞는 여정을 조회한다.
	List(ctx context.Context, query TripListQuery) (Page[domain.Trip], error)
	// Get은 식별자로 여정을 조회한다.
	Get(ctx context.Context, id domain.ID) (domain.Trip, error)
	// Create는 새 여정을 저장한다.
	Create(ctx context.Context, trip domain.Trip) error
	// Update는 현재 버전이 일치할 때만 여정을 수정하고 새 버전을 반환한다.
	Update(ctx context.Context, trip domain.Trip, expectedVersion int) (domain.Trip, error)
	// Delete는 여정을 30일 휴지통으로 옮기고 일차, 준비물, 미디어의 버전을 올린다.
	// 카드의 버전은 BumpVersions로 따로 올린다. 대상이 없으면 ErrNotFound이다.
	Delete(ctx context.Context, id domain.ID) error
	// GetIncludingDeleted는 휴지통에 있는 여정도 조회한다.
	GetIncludingDeleted(ctx context.Context, id domain.ID) (domain.Trip, error)
	// Restore는 deletedAfter보다 뒤에 휴지통으로 옮긴 여정을 되살리고 일차, 준비물, 미디어의 버전을 올린다.
	// 카드의 버전은 BumpVersions로 따로 올린다. 대상이 없으면 ErrNotFound이다.
	Restore(ctx context.Context, id domain.ID, userSub string, deletedAfter time.Time) (domain.Trip, error)
	// ClearCover는 미디어를 표지로 쓰는 여정의 표지를 비운다.
	ClearCover(ctx context.Context, mediaID domain.ID) error
}

// DayRepository는 여정에 속한 일차를 저장한다.
type DayRepository interface {
	// ListByTrip은 여정의 모든 일차를 일차 순서로 조회한다.
	ListByTrip(ctx context.Context, tripID domain.ID) ([]domain.TripDay, error)
	// Get은 지정한 여정 안에서 일차를 조회한다.
	Get(ctx context.Context, tripID, dayID domain.ID) (domain.TripDay, error)
	// CreateMany는 여정에 속한 일차를 일괄 저장한다.
	CreateMany(ctx context.Context, days []domain.TripDay) error
	// Update는 일차의 지역 라벨과 메모를 수정한다.
	Update(ctx context.Context, day domain.TripDay) error
	// DeleteEmptyOutside는 기간 밖이면서 카드가 없는 일차를 삭제한다. 휴지통에 있는 카드도 있는 것으로 본다.
	DeleteEmptyOutside(ctx context.Context, tripID domain.ID, start, end domain.Date) error
	// Renumber는 날짜 순서대로 일차 번호를 1부터 다시 매긴다.
	Renumber(ctx context.Context, tripID domain.ID) error
}

// CardRepository는 플랜 카드와 카테고리별 상세를 저장한다.
type CardRepository interface {
	// List는 여정 안에서 조건과 커서에 맞는 카드를 조회한다.
	List(ctx context.Context, tripID domain.ID, query CardListQuery) (Page[domain.PlanCard], error)
	// Get은 식별자로 카드를 조회한다.
	Get(ctx context.Context, id domain.ID) (domain.PlanCard, error)
	// Create는 새 카드를 저장한다.
	Create(ctx context.Context, card domain.PlanCard) error
	// Update는 현재 버전이 일치할 때만 카드를 수정하고 새 버전을 반환한다.
	Update(ctx context.Context, card domain.PlanCard, expectedVersion int) (domain.PlanCard, error)
	// Delete는 카드를 삭제한다.
	Delete(ctx context.Context, id domain.ID) error
	// BumpVersions는 여정에 속한 카드의 버전을 모두 올린다. 여정의 삭제와 복구를 캘린더와 다른 기기에 알릴 때 쓴다.
	BumpVersions(ctx context.Context, tripID domain.ID) error
	// ListNearby는 좌표와 시간 조건에 맞는 카드 및 거리를 조회한다.
	ListNearby(ctx context.Context, tripID domain.ID, query NearbyCardQuery) ([]domain.NearbyCard, error)
}

// MediaRepository는 업로드한 객체의 메타데이터와 AI 분류를 저장한다.
type MediaRepository interface {
	// List는 갤러리 조건과 선택적 검색 벡터에 맞는 미디어를 조회한다.
	List(ctx context.Context, query MediaListQuery, embedding *domain.Embedding) (Page[domain.MediaItem], error)
	// Get은 식별자로 미디어를 조회한다.
	Get(ctx context.Context, id domain.ID) (domain.MediaItem, error)
	// GetByTripSHA256은 같은 여정에 이미 등록한 원본을 조회한다.
	GetByTripSHA256(ctx context.Context, tripID domain.ID, sha256Hex string) (domain.MediaItem, error)
	// Create는 업로드를 확정한 미디어의 메타데이터를 저장한다.
	Create(ctx context.Context, media domain.MediaItem) error
	// Update는 미디어 메타데이터 또는 AI 분류 결과를 저장한다.
	Update(ctx context.Context, media domain.MediaItem) error
	// Delete는 미디어 레코드를 삭제한다.
	Delete(ctx context.Context, id domain.ID) error
	// CreateUploads는 서명 주소를 발급한 객체를 기록한다. 완료되지 않은 기록은 만료 뒤 객체와 함께 정리된다.
	CreateUploads(ctx context.Context, uploads []MediaUpload) error
	// CompleteUploads는 미디어에 속한 업로드를 완료로 바꾼다.
	CompleteUploads(ctx context.Context, mediaID domain.ID) error
}

// UserSettingsRepository는 사용자별 설정을 저장한다.
type UserSettingsRepository interface {
	// Get은 저장한 설정을 기본값 위에 덮어 반환한다. 저장한 적이 없으면 기본값과 버전 1이다.
	Get(ctx context.Context, userSub string) (UserSettings, error)
	// Save는 현재 버전이 일치할 때만 설정을 저장하고 새 버전을 반환한다.
	Save(ctx context.Context, userSub string, settings UserPreferences, expectedVersion int) (UserSettings, error)
}

// ExpenseRepository는 여정 지출과 통화별 합계를 제공한다.
type ExpenseRepository interface {
	// List는 여정 지출을 커서 단위로 조회한다.
	List(ctx context.Context, tripID domain.ID, page PageRequest) (Page[domain.Expense], error)
	// Totals는 여정 전체의 통화별 지출 합계를 조회한다.
	Totals(ctx context.Context, tripID domain.ID) (ExpenseTotals, error)
	// Get은 식별자로 지출을 조회한다.
	Get(ctx context.Context, id domain.ID) (domain.Expense, error)
	// Create는 새 지출을 저장한다.
	Create(ctx context.Context, expense domain.Expense) error
	// Update는 지출 정보를 수정한다.
	Update(ctx context.Context, expense domain.Expense) error
	// Delete는 지출을 삭제한다.
	Delete(ctx context.Context, id domain.ID) error
}

// ChecklistRepository는 여정의 준비물·예약·할 일·구매 항목을 저장한다.
type ChecklistRepository interface {
	// List는 여정 안에서 그룹과 커서에 맞는 체크리스트 항목을 조회한다.
	List(ctx context.Context, tripID domain.ID, query ChecklistListQuery) (Page[domain.Checklist], error)
	// Get은 식별자로 체크리스트 항목을 조회한다.
	Get(ctx context.Context, id domain.ID) (domain.Checklist, error)
	// Create는 새 체크리스트 항목을 저장한다.
	Create(ctx context.Context, item domain.Checklist) error
	// Update는 체크리스트 항목을 수정한다.
	Update(ctx context.Context, item domain.Checklist) error
	// Delete는 체크리스트 항목을 삭제한다.
	Delete(ctx context.Context, id domain.ID) error
}

// CalendarConnectionRepository는 계정별 캘린더 연결 상태와 암호화된 토큰을 저장한다.
type CalendarConnectionRepository interface {
	// Get은 사용자 식별자로 캘린더 연결 정보를 조회한다.
	Get(ctx context.Context, userSub string) (domain.CalendarConnection, error)
	// ListEnabled는 동기화를 활성화한 계정의 연결 정보를 조회한다.
	ListEnabled(ctx context.Context) ([]domain.CalendarConnection, error)
	// Upsert는 연결 정보와 암호화한 토큰을 저장한다.
	Upsert(ctx context.Context, connection domain.CalendarConnection) error
	// Delete는 사용자 캘린더 연결을 삭제한다.
	Delete(ctx context.Context, userSub string) error
}

// CalendarMappingRepository는 카드와 Google 일정의 동기화 이력을 저장한다.
type CalendarMappingRepository interface {
	// Get은 카드와 대상 캘린더에 대응하는 일정 매핑을 조회한다.
	Get(ctx context.Context, cardID domain.ID, calendarID string) (domain.CalendarEventMapping, error)
	// ListByCard는 카드가 동기화된 모든 캘린더의 매핑을 조회한다.
	ListByCard(ctx context.Context, cardID domain.ID) ([]domain.CalendarEventMapping, error)
	// Upsert는 캘린더 일정의 식별자와 최근 동기화 버전을 저장한다.
	Upsert(ctx context.Context, mapping domain.CalendarEventMapping) error
	// Delete는 카드와 캘린더의 일정 매핑을 삭제한다.
	Delete(ctx context.Context, cardID domain.ID, calendarID string) error
}

// ProviderCacheRepository는 외부 공급자 응답과 만료 시각을 저장한다.
type ProviderCacheRepository interface {
	// Get은 키에 해당하며 기준 시각에 만료되지 않은 응답을 조회한다.
	Get(ctx context.Context, key string, now time.Time) (domain.ProviderCache, error)
	// Upsert는 공급자 응답과 만료 시각을 저장한다.
	Upsert(ctx context.Context, entry domain.ProviderCache) error
}

// OutboxScope는 한 번의 Claim이 가져올 작업 유형이다. Only가 비어 있으면 Except를 뺀 모든 유형을 가져온다.
type OutboxScope struct {
	Only   []string
	Except []string
}

// OutboxRepository는 트랜잭션 아웃박스의 작업과 시도 상태를 관리한다.
type OutboxRepository interface {
	// Enqueue는 현재 트랜잭션에 작업을 적재한다.
	Enqueue(ctx context.Context, job domain.OutboxJob) error
	// Claim은 범위에 드는 실행 가능한 항목을 잠그고 중복 실행을 막도록 처리 상태를 변경한다.
	Claim(ctx context.Context, now time.Time, scope OutboxScope, limit int) ([]domain.OutboxJob, error)
	// Update는 작업 상태와 시도·재시도 정보를 저장한다.
	Update(ctx context.Context, job domain.OutboxJob) error
}

// TxManager는 한 작업의 저장과 아웃박스 적재를 같은 트랜잭션으로 묶는다.
type TxManager interface {
	// WithinTx는 콜백에 트랜잭션 컨텍스트를 전달하고 반환 오류에 따라 커밋하거나 롤백한다.
	WithinTx(ctx context.Context, fn func(context.Context) error) error
}

// Savepointer는 트랜잭션의 일부만 되돌릴 수 있게 한다.
type Savepointer interface {
	// Savepoint는 이미 열린 트랜잭션 안에서 콜백을 실행하고, 오류를 반환하면 콜백이 바꾼 것만 되돌린다. 바깥의 변경은 그대로 남는다.
	Savepoint(ctx context.Context, fn func(context.Context) error) error
}

// Clock은 유스케이스가 현재 시각을 읽는 기준이다.
type Clock interface {
	// Now는 현재 시각을 반환한다.
	Now(ctx context.Context) time.Time
}

// IDGenerator는 새 도메인 식별자를 발급한다.
type IDGenerator interface {
	// NewID는 새 UUIDv7을 반환한다.
	NewID(ctx context.Context) (domain.ID, error)
}

// MediaUpload는 서명 주소를 발급한 객체 하나이다.
type MediaUpload struct {
	ID        domain.ID
	MediaID   domain.ID
	TripID    domain.ID
	Role      string
	ObjectKey string
	MIMEType  string
	ByteSize  int64
	SHA256Hex string
	CreatedBy string
	ExpiresAt time.Time
}

// UserPreferences는 user_settings.settings에 저장하는 값이다. 이름은 API의 UserSettings와 같다.
type UserPreferences struct {
	Locale          string          `json:"locale"`
	Theme           string          `json:"theme"`
	HideAmounts     bool            `json:"hide_amounts"`
	LedgerLock      bool            `json:"ledger_lock"`
	QuietFrom       *string         `json:"quiet_from"`
	QuietTo         *string         `json:"quiet_to"`
	Notify          map[string]bool `json:"notify"`
	CapturePackages []string        `json:"capture_packages"`
	NearbyEnabled   bool            `json:"nearby_enabled"`
	TrackMode       string          `json:"track_mode"`
}

// DefaultUserPreferences는 저장한 적이 없는 설정의 값이다.
func DefaultUserPreferences() UserPreferences {
	return UserPreferences{Locale: "ko", Theme: "system", Notify: map[string]bool{}, CapturePackages: []string{}, TrackMode: "off"}
}

type UserSettings struct {
	UserPreferences
	Version int `json:"version"`
}

type UserSettingsPatchInput struct {
	Version         int
	Locale          *string
	Theme           *string
	HideAmounts     *bool
	LedgerLock      *bool
	QuietFrom       PatchField[string]
	QuietTo         PatchField[string]
	Notify          *map[string]bool
	CapturePackages *[]string
	NearbyEnabled   *bool
	TrackMode       *string
}

type NearbyCardQuery struct {
	Point   domain.Point
	At      time.Time
	RadiusM float64
}
