package application

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const calendarSyncJob = "calendar.sync_card"

type calendarJob struct {
	CardID   domain.ID
	Remove   bool
	Mappings []domain.CalendarEventMapping
	UserSub  string
}

func connectionView(c domain.CalendarConnection) ports.CalendarConnectionView {
	return ports.CalendarConnectionView{GoogleEmail: c.GoogleEmail, TargetCalendarID: c.TargetCalendarID, SyncEnabled: c.SyncEnabled, UpdatedAt: c.UpdatedAt}
}

func (s *Service) calendarCipher() (cipher.AEAD, error) {
	if len(s.CalendarEncryptionKey) != 32 {
		return nil, domain.ErrProviderUnavailable
	}
	block, err := aes.NewCipher(s.CalendarEncryptionKey)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (s *Service) ConnectGoogleCalendar(ctx context.Context, sub string, in ports.CalendarConnectInput) (ports.CalendarConnectionView, error) {
	var result ports.CalendarConnectionView
	if in.Code == "" || in.State == "" || (in.RedirectURI != "" && in.RedirectURI != s.CalendarRedirectURI) {
		return result, domain.ErrValidation
	}
	aead, err := s.calendarCipher()
	if err != nil {
		return result, err
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	email, token, err := s.OAuth.Exchange(ctx, sub, in)
	if err := s.recordProvider("calendar.oauth", err); err != nil {
		return result, providerError(err)
	}
	if email == "" || token == "" {
		return result, domain.ErrProviderUnavailable
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return result, err
	}
	value := domain.CalendarConnection{UserSub: sub, GoogleEmail: email, TargetCalendarID: "primary", SyncEnabled: true, UpdatedAt: now(),
		EncryptedToken: aead.Seal(nonce, nonce, []byte(token), []byte(sub))}
	err = s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.CalendarJobs.LockCalendarTransitions(ctx); err != nil {
			return err
		}
		previous, err := s.CalendarConnections.Get(ctx, sub)
		if err == nil {
			if previous.TransitionID != nil || previous.GoogleEmail != value.GoogleEmail {
				return domain.ErrValidation
			}
			value.TargetCalendarID, value.SyncEnabled = previous.TargetCalendarID, previous.SyncEnabled
		} else if !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		return s.CalendarConnections.Upsert(ctx, value)
	})
	return connectionView(value), err
}

func (s *Service) PatchGoogleCalendar(ctx context.Context, sub string, in ports.CalendarPatchInput) (ports.CalendarConnectionView, error) {
	var result ports.CalendarConnectionView
	if in.TargetCalendarID == nil && in.SyncEnabled == nil ||
		(in.TargetCalendarID != nil && strings.TrimSpace(*in.TargetCalendarID) == "") {
		return result, domain.ErrValidation
	}
	// 캘린더 목록은 Google에서 읽으므로 트랜잭션을 열기 전에 확인하고, 연결이 그대로인지 잠근 뒤에 다시 본다.
	checked, err := s.CalendarConnections.Get(ctx, sub)
	if err != nil {
		return result, err
	}
	if checked.TransitionID != nil {
		return result, domain.ErrValidation
	}
	if in.TargetCalendarID != nil && *in.TargetCalendarID != "primary" {
		if err := s.requireWritableCalendar(ctx, sub, *in.TargetCalendarID); err != nil {
			return result, err
		}
	}
	var value domain.CalendarConnection
	err = s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.CalendarJobs.LockCalendarTransitions(ctx); err != nil {
			return err
		}
		previous, err := s.CalendarConnections.Get(ctx, sub)
		if err != nil {
			return err
		}
		if previous.TransitionID != nil || previous.GoogleEmail != checked.GoogleEmail {
			return domain.ErrValidation
		}
		value, err = s.CalendarJobs.UpdateCalendarSettings(ctx, sub, in, now())
		if err != nil || calendarID(previous) == calendarID(value) {
			return err
		}
		return s.queueCalendarTransition(ctx, previous, value, false)
	})
	return connectionView(value), err
}

// maxCalendarListPages는 대상 캘린더 확인 시 조회하는 캘린더 목록 페이지 수의 상한이다.
const maxCalendarListPages = 20

// requireWritableCalendar는 호출자 본인의 Google 캘린더 목록에 calendarID가 있고
// 쓰기 권한(owner·writer)이 있는지 확인한다. 다른 사용자의 캘린더 ID를 대상으로 저장하면
// 동기화 중복 제거가 그 사용자의 동기화를 건너뛰게 되므로 저장 전에 막는다.
func (s *Service) requireWritableCalendar(ctx context.Context, sub, calendarID string) error {
	page := ports.PageRequest{}
	for range maxCalendarListPages {
		list, err := s.ListGoogleCalendars(ctx, sub, page)
		if err != nil {
			return err
		}
		for _, entry := range list.Items {
			if entry.ID != calendarID {
				continue
			}
			if entry.AccessRole != nil && (*entry.AccessRole == "owner" || *entry.AccessRole == "writer") {
				return nil
			}
			return fmt.Errorf("%w: calendar is not writable", domain.ErrForbidden)
		}
		if list.NextCursor == nil || *list.NextCursor == "" {
			break
		}
		page.Cursor = list.NextCursor
	}
	return fmt.Errorf("%w: calendar is not in the caller's calendar list", domain.ErrValidation)
}

func (s *Service) calendarCredentials(c domain.CalendarConnection) (ports.CalendarCredentials, error) {
	aead, err := s.calendarCipher()
	if err != nil {
		return ports.CalendarCredentials{}, err
	}
	if len(c.EncryptedToken) < aead.NonceSize() {
		return ports.CalendarCredentials{}, domain.ErrProviderUnavailable
	}
	nonce, encrypted := c.EncryptedToken[:aead.NonceSize()], c.EncryptedToken[aead.NonceSize():]
	data, err := aead.Open(nil, nonce, encrypted, []byte(c.UserSub))
	if err != nil {
		return ports.CalendarCredentials{}, domain.ErrProviderUnavailable
	}
	return ports.CalendarCredentials{RefreshToken: string(data)}, nil
}

func (s *Service) ListGoogleCalendars(ctx context.Context, sub string, page ports.PageRequest) (ports.Page[domain.CalendarListEntry], error) {
	var result ports.Page[domain.CalendarListEntry]
	c, err := s.CalendarConnections.Get(ctx, sub)
	if err != nil {
		return result, err
	}
	credentials, err := s.calendarCredentials(c)
	if err != nil {
		return result, err
	}
	result, err = providerCall(ctx, s, "calendar", func(ctx context.Context) (ports.Page[domain.CalendarListEntry], error) {
		return s.Calendar.ListCalendars(ctx, credentials, page)
	})
	return result, providerError(err)
}

func (s *Service) SyncTripCalendar(ctx context.Context, sub string, tripID domain.ID) error {
	c, err := s.CalendarConnections.Get(ctx, sub)
	if err != nil {
		return err
	}
	if !c.SyncEnabled {
		return domain.ErrValidation
	}
	return s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.TripLocker.LockTrip(ctx, tripID); err != nil {
			return err
		}
		query := ports.CardListQuery{}
		for {
			page, err := s.Cards.List(ctx, tripID, query)
			if err != nil {
				return err
			}
			for _, card := range page.Items {
				if card.CalendarSyncOn && card.StartAt != nil {
					if err := s.enqueue(ctx, &tripID, calendarSyncJob, nil, calendarJob{CardID: card.ID, UserSub: sub}); err != nil {
						return err
					}
				}
			}
			if page.NextCursor == nil {
				return nil
			}
			query.Cursor = page.NextCursor
		}
	})
}

func (s *Service) DisconnectGoogleCalendar(ctx context.Context, sub string) error {
	return s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.CalendarJobs.LockCalendarTransitions(ctx); err != nil {
			return err
		}
		connection, err := s.CalendarConnections.Get(ctx, sub)
		if err != nil {
			return err
		}
		if connection.TransitionID != nil {
			if !connection.SyncEnabled {
				return nil
			}
			return domain.ErrValidation
		}
		next := connection
		next.SyncEnabled, next.UpdatedAt = false, now()
		return s.queueCalendarTransition(ctx, connection, next, true)
	})
}

func (s *Service) queueCalendar(ctx context.Context, card domain.PlanCard, remove bool) error {
	if !remove && (!card.CalendarSyncOn || card.StartAt == nil) {
		return nil
	}
	job := calendarJob{CardID: card.ID, Remove: remove}
	if remove {
		if err := s.CalendarJobs.LockCalendarCard(ctx, card.ID); err != nil {
			return err
		}
	}
	key := fmt.Sprintf("calendar:%s:%d:%t", card.ID, card.Version, remove)
	return s.enqueue(ctx, &card.TripID, calendarSyncJob, &key, job)
}

func calendarID(c domain.CalendarConnection) string {
	if c.TargetCalendarID == "primary" {
		return c.GoogleEmail
	}
	return c.TargetCalendarID
}

// calendarStep은 Google에 보낼 요청 하나이다. 트랜잭션 안에서 계획하고 트랜잭션 밖에서 보낸 뒤,
// 저장할 때 계획한 상태가 그대로인지 다시 확인한다.
type calendarStep struct {
	connection domain.CalendarConnection
	target     string
	// mapping은 이미 등록한 일정이다. 삭제할 때는 반드시 있다.
	mapping *domain.CalendarEventMapping
	// card는 등록할 카드이다. 삭제할 때는 비어 있다.
	card domain.PlanCard
}

// maxCalendarResends는 보내는 사이에 카드가 바뀌었을 때 이어서 다시 보내는 횟수이다.
const maxCalendarResends = 3

// synchronizeCard는 카드 하나를 연결된 캘린더에 맞춘다. 트랜잭션 밖에서 부른다.
func (s *Service) synchronizeCard(ctx context.Context, job calendarJob) error {
	var steps []calendarStep
	err := s.withinCalendarTx(ctx, job.CardID, func(ctx context.Context) error {
		var err error
		steps, err = s.planCard(ctx, job)
		return err
	})
	if err != nil {
		return err
	}
	for _, step := range steps {
		if job.Remove {
			err = s.removeCalendarEvent(ctx, step)
		} else {
			err = s.upsertCalendarEvent(ctx, step)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) withinCalendarTx(ctx context.Context, cardID domain.ID, run func(context.Context) error) error {
	return s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.CalendarJobs.LockCalendarSync(ctx); err != nil {
			return err
		}
		if err := s.CalendarJobs.LockCalendarCard(ctx, cardID); err != nil {
			return err
		}
		return run(ctx)
	})
}

// calendarCard는 캘린더에 있어야 하는 카드를 읽는다. 카드나 여행이 지워졌거나 동기화 대상이 아니면 false이다.
func (s *Service) calendarCard(ctx context.Context, id domain.ID) (domain.PlanCard, bool, error) {
	card, err := s.Cards.Get(ctx, id)
	if errors.Is(err, domain.ErrNotFound) {
		return card, false, nil
	}
	if err != nil {
		return card, false, err
	}
	// 휴지통으로 옮긴 여행의 카드는 행이 남아 있어도 캘린더에서 지운다.
	trip, err := s.Trips.GetIncludingDeleted(ctx, card.TripID)
	if errors.Is(err, domain.ErrNotFound) {
		return card, false, nil
	}
	return card, err == nil && trip.DeletedAt == nil && card.CalendarSyncOn && card.StartAt != nil, err
}

func (s *Service) planCard(ctx context.Context, job calendarJob) ([]calendarStep, error) {
	card, wanted, err := s.calendarCard(ctx, job.CardID)
	if err != nil || wanted == job.Remove {
		return nil, err
	}
	var connections []domain.CalendarConnection
	if job.Remove {
		mappings, err := s.CalendarMappings.ListByCard(ctx, job.CardID)
		if err != nil {
			return nil, err
		}
		if len(mappings) != 0 {
			job.Mappings = mappings
		}
		if len(job.Mappings) == 0 {
			return nil, nil
		}
		connections, err = s.CalendarJobs.ListCalendarConnections(ctx)
		if err != nil {
			return nil, err
		}
	} else if connections, err = s.CalendarConnections.ListEnabled(ctx); err != nil {
		return nil, err
	}
	var steps []calendarStep
	seen := make(map[string]bool)
	for _, c := range connections {
		target := calendarID(c)
		if job.UserSub != "" && job.UserSub != c.UserSub || seen[target] {
			continue
		}
		seen[target] = true
		if job.Remove {
			for _, mapping := range job.Mappings {
				if mapping.CalendarID != target {
					continue
				}
				if c.TransitionID != nil {
					return nil, domain.ErrJobPending
				}
				steps = append(steps, calendarStep{connection: c, target: target, mapping: &mapping})
			}
			continue
		}
		if c.TransitionID != nil {
			return nil, domain.ErrJobPending
		}
		step, err := s.planUpsert(ctx, card, c, job.UserSub != "")
		if err != nil {
			return nil, err
		}
		if step != nil {
			steps = append(steps, *step)
		}
	}
	return steps, nil
}

// planUpsert는 등록할 일정을 계획한다. 이미 이 버전을 보냈으면 nil이고, force이면 다시 보낸다.
func (s *Service) planUpsert(ctx context.Context, card domain.PlanCard, c domain.CalendarConnection, force bool) (*calendarStep, error) {
	step := &calendarStep{connection: c, target: calendarID(c), card: card}
	mapping, err := s.CalendarMappings.Get(ctx, card.ID, step.target)
	if errors.Is(err, domain.ErrNotFound) {
		return step, nil
	}
	if err != nil || !force && mapping.LastSyncedVer >= card.Version {
		return nil, err
	}
	step.mapping = &mapping
	return step, nil
}

// removeCalendarEvent는 일정을 지우고 매핑을 지운다. 지우는 사이에 카드가 다시 동기화 대상이 되었으면 새로 등록하게 한다.
func (s *Service) removeCalendarEvent(ctx context.Context, step calendarStep) error {
	if err := s.deleteGoogleEvent(ctx, step.connection, *step.mapping); err != nil {
		return err
	}
	cardID := step.mapping.CardID
	return s.withinCalendarTx(ctx, cardID, func(ctx context.Context) error {
		if err := s.dropMapping(ctx, *step.mapping); err != nil {
			return err
		}
		card, wanted, err := s.calendarCard(ctx, cardID)
		if err != nil || !wanted {
			return err
		}
		return s.enqueue(ctx, &card.TripID, calendarSyncJob, nil, calendarJob{CardID: cardID})
	})
}

func (s *Service) deleteGoogleEvent(ctx context.Context, c domain.CalendarConnection, mapping domain.CalendarEventMapping) error {
	credentials, err := s.calendarCredentials(c)
	if err != nil {
		return err
	}
	mapping.CalendarID, mapping.ETag = c.TargetCalendarID, nil
	err = s.recordProvider("calendar", s.Calendar.DeleteCardEvent(ctx, credentials, mapping))
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	return err
}

// dropMapping은 지운 일정의 매핑만 지운다. 그사이 다른 일정으로 바뀌었으면 남긴다.
func (s *Service) dropMapping(ctx context.Context, deleted domain.CalendarEventMapping) error {
	current, err := s.CalendarMappings.Get(ctx, deleted.CardID, deleted.CalendarID)
	if err == nil && current.GoogleEventID == deleted.GoogleEventID {
		err = s.CalendarMappings.Delete(ctx, deleted.CardID, deleted.CalendarID)
	}
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	return err
}

func (s *Service) upsertCalendarEvent(ctx context.Context, step calendarStep) error {
	for range maxCalendarResends {
		credentials, err := s.calendarCredentials(step.connection)
		if err != nil {
			return err
		}
		request := ports.CalendarEventRequest{Credentials: credentials, CalendarID: step.connection.TargetCalendarID, Card: step.card}
		if step.mapping != nil {
			known := *step.mapping
			known.CalendarID = step.connection.TargetCalendarID
			request.Mapping = &known
		}
		result, err := s.Calendar.UpsertCardEvent(ctx, request)
		if err := s.recordProvider("calendar", err); err != nil {
			return err
		}
		result.CardID, result.CalendarID, result.LastSyncedVer, result.LastSyncedAt = step.card.ID, step.target, step.card.Version, now()
		saved, next, err := s.saveCalendarEvent(ctx, step, result)
		if err != nil {
			return err
		}
		if !saved {
			// 보내는 사이에 대상 캘린더가 바뀌거나 연결이 끊겼다. 보낸 일정을 지우고 새 연결 상태로 다시 계획한다.
			if err := s.deleteGoogleEvent(ctx, step.connection, result); err != nil {
				return err
			}
			return domain.ErrJobPending
		}
		if next == nil {
			return nil
		}
		step = *next
	}
	return domain.ErrJobPending
}

// saveCalendarEvent는 보낸 일정의 매핑을 저장한다. 연결이 바뀌었으면 저장하지 않고 false를 반환한다.
// 보내는 사이에 카드가 바뀌었으면 다시 보낼 요청을 함께 반환한다. 다른 처리기가 새 버전을 먼저 보낸 뒤
// 이 요청이 도착해 옛 내용으로 덮었을 수 있기 때문이다.
func (s *Service) saveCalendarEvent(ctx context.Context, step calendarStep, result domain.CalendarEventMapping) (saved bool, next *calendarStep, err error) {
	err = s.withinCalendarTx(ctx, step.card.ID, func(ctx context.Context) error {
		current, err := s.CalendarConnections.Get(ctx, step.connection.UserSub)
		if errors.Is(err, domain.ErrNotFound) {
			return nil
		}
		if err != nil || calendarID(current) != step.target || !sameID(current.TransitionID, step.connection.TransitionID) {
			return err
		}
		saved = true
		card, wanted, err := s.calendarCard(ctx, step.card.ID)
		if err != nil {
			return err
		}
		if !wanted {
			// 카드의 삭제 작업이 매핑이 없어 그냥 끝났을 수 있으므로 이 일정의 삭제를 다시 등록한다.
			return s.enqueue(ctx, &step.card.TripID, calendarSyncJob, nil,
				calendarJob{CardID: step.card.ID, Remove: true, Mappings: []domain.CalendarEventMapping{result}})
		}
		if err := s.CalendarMappings.Upsert(ctx, result); err != nil || card.Version == step.card.Version {
			return err
		}
		next, err = s.planUpsert(ctx, card, step.connection, true)
		if next != nil && next.mapping != nil {
			next.mapping.ETag = nil
		}
		return err
	})
	return saved, next, err
}

func sameID(a, b *domain.ID) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}
