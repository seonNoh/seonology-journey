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
	var value domain.CalendarConnection
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.CalendarJobs.LockCalendarTransitions(ctx); err != nil {
			return err
		}
		previous, err := s.CalendarConnections.Get(ctx, sub)
		if err != nil {
			return err
		}
		if previous.TransitionID != nil {
			return domain.ErrValidation
		}
		if in.TargetCalendarID != nil && *in.TargetCalendarID != "primary" {
			if err := s.requireWritableCalendar(ctx, sub, *in.TargetCalendarID); err != nil {
				return err
			}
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

func (s *Service) synchronizeCard(ctx context.Context, job calendarJob) error {
	card, err := s.Cards.Get(ctx, job.CardID)
	missing := errors.Is(err, domain.ErrNotFound)
	if err != nil && !missing {
		return err
	}
	if missing && !job.Remove {
		return nil
	}
	if job.Remove && !missing && card.CalendarSyncOn && card.StartAt != nil {
		return nil
	}
	if !job.Remove && (!card.CalendarSyncOn || card.StartAt == nil) {
		return nil
	}
	var connections []domain.CalendarConnection
	if job.Remove {
		mappings, err := s.CalendarMappings.ListByCard(ctx, job.CardID)
		if err != nil {
			return err
		}
		if len(mappings) != 0 {
			job.Mappings = mappings
		}
		if len(job.Mappings) == 0 {
			return nil
		}
		connections, err = s.CalendarJobs.ListCalendarConnections(ctx)
		if err != nil {
			return err
		}
	} else {
		connections, err = s.CalendarConnections.ListEnabled(ctx)
		if err != nil {
			return err
		}
	}
	seen := make(map[string]bool)
	for _, c := range connections {
		if job.UserSub != "" && job.UserSub != c.UserSub {
			continue
		}
		target := calendarID(c)
		if seen[target] {
			continue
		}
		seen[target] = true
		if job.Remove {
			if c.TransitionID != nil {
				for _, mapping := range job.Mappings {
					if mapping.CalendarID == target {
						return domain.ErrJobPending
					}
				}
				continue
			}
			if err := s.removeCalendarEvent(ctx, job, c, target); err != nil {
				return err
			}
			continue
		}
		if c.TransitionID != nil {
			return domain.ErrJobPending
		}
		if err := s.upsertCalendarEvent(ctx, job, card, c, target); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) removeCalendarEvent(ctx context.Context, job calendarJob, c domain.CalendarConnection, target string) error {
	for _, mapping := range job.Mappings {
		if mapping.CalendarID != target {
			continue
		}
		credentials, err := s.calendarCredentials(c)
		if err != nil {
			return err
		}
		external := mapping
		external.CalendarID = c.TargetCalendarID
		external.ETag = nil
		err = s.recordProvider("calendar", s.Calendar.DeleteCardEvent(ctx, credentials, external))
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		err = s.CalendarMappings.Delete(ctx, job.CardID, target)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return err
		}
	}
	return nil
}

func (s *Service) upsertCalendarEvent(ctx context.Context, job calendarJob, card domain.PlanCard, c domain.CalendarConnection, target string) error {
	mapping, err := s.CalendarMappings.Get(ctx, job.CardID, target)
	var known *domain.CalendarEventMapping
	if err == nil {
		if job.UserSub == "" && mapping.LastSyncedVer >= card.Version {
			return nil
		}
		mapping.CalendarID = c.TargetCalendarID
		known = &mapping
	} else if !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	credentials, err := s.calendarCredentials(c)
	if err != nil {
		return err
	}
	result, err := s.Calendar.UpsertCardEvent(ctx, ports.CalendarEventRequest{Credentials: credentials, CalendarID: c.TargetCalendarID, Card: card, Mapping: known})
	if err := s.recordProvider("calendar", err); err != nil {
		return err
	}
	result.CardID, result.CalendarID, result.LastSyncedVer, result.LastSyncedAt = card.ID, target, card.Version, now()
	return s.CalendarMappings.Upsert(ctx, result)
}
