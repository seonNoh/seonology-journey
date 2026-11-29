package application

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type TripLocker interface {
	LockTrip(context.Context, domain.ID) error
}

type PhotoMatcher interface {
	MatchPhoto(context.Context, domain.ID, time.Time, *domain.Point) (domain.ID, error)
}

type BurstMatcher interface {
	BurstNeighbors(context.Context, domain.MediaItem) ([]domain.MediaItem, error)
}

type PresenceReader interface {
	Partner(domain.Username) domain.PartnerPresence
}

type CalendarJobs interface {
	LockCalendarTransitions(context.Context) error
	LockCalendarSync(context.Context) error
	ListCalendarConnections(context.Context) ([]domain.CalendarConnection, error)
	ListCalendarEvents(context.Context, string) ([]ports.CalendarTransitionEvent, error)
	CalendarTransitionPending(context.Context, domain.ID) (bool, error)
	LockCalendarCard(context.Context, domain.ID) error
	UpdateCalendarSettings(context.Context, string, ports.CalendarPatchInput, time.Time) (domain.CalendarConnection, error)
}

type CalendarOAuth interface {
	Authorize(context.Context, string) (string, error)
	// Exchange verifies state for the authenticated subject before exchanging the code.
	Exchange(context.Context, string, ports.CalendarConnectInput) (email, refreshToken string, err error)
}

type Repositories struct {
	Users               ports.UserRepository
	Trips               ports.TripRepository
	Days                ports.DayRepository
	Cards               ports.CardRepository
	Media               ports.MediaRepository
	Expenses            ports.ExpenseRepository
	Checklists          ports.ChecklistRepository
	CalendarConnections ports.CalendarConnectionRepository
	CalendarMappings    ports.CalendarMappingRepository
	CalendarJobs        CalendarJobs
	Cache               ports.ProviderCacheRepository
	Outbox              ports.OutboxRepository
	JobFailures         JobFailures
	PushDevices         ports.PushDeviceRepository
	Highlights          HighlightRepository
	Tx                  ports.TxManager
	TripLocker          TripLocker
	PhotoMatcher        PhotoMatcher
	BurstMatcher        BurstMatcher
}

type Providers struct {
	Transit   ports.TransitPort
	Lodging   ports.LodgingPort
	Places    ports.PlacesPort
	Parser    ports.DocumentParserPort
	Vision    ports.VisionPort
	Embedding ports.EmbeddingPort
	Curation  ports.BatchCurationPort
	Calendar  ports.CalendarPort
	OAuth     CalendarOAuth
	Storage   ports.StoragePort
	Events    ports.NotificationPort
	Push      ports.PushDelivery
}

type Config struct {
	UploadMIME            map[string]bool
	UploadLimit           int64
	CalendarRedirectURI   string
	CalendarEncryptionKey []byte
	ObserveProvider       func(provider, outcome string)
	ObserveConfirm        func(stage string, elapsed time.Duration)
}

type Service struct {
	Repositories
	Providers
	Config
	Presence PresenceReader
}

var (
	_ ports.MeUseCase        = (*Service)(nil)
	_ ports.TripUseCase      = (*Service)(nil)
	_ ports.DayUseCase       = (*Service)(nil)
	_ ports.CardUseCase      = (*Service)(nil)
	_ ports.ExpenseUseCase   = (*Service)(nil)
	_ ports.ChecklistUseCase = (*Service)(nil)
	_ ports.SearchUseCase    = (*Service)(nil)
	_ ports.ContextUseCase   = (*Service)(nil)
	_ ports.CalendarUseCase  = (*Service)(nil)
	_ ports.MediaUseCase     = (*Service)(nil)
)

func newID() (domain.ID, error) {
	value, err := uuid.NewV7()
	return domain.ID(value), err
}

func now() time.Time { return time.Now().UTC() }

func option[T any](v *T, fallback T) T {
	if v != nil {
		return *v
	}
	return fallback
}

func setOptional[T any](destination **T, field ports.PatchField[T]) {
	if field.Set {
		*destination = field.Value
	}
}

func checkVersion(actual, expected int) error {
	if expected < 1 {
		return domain.ErrValidation
	}
	if actual != expected {
		return domain.VersionConflictError{CurrentVersion: actual}
	}
	return nil
}

func (s *Service) GetMe(ctx context.Context, sub string) (ports.Me, error) {
	user, err := s.Users.Get(ctx, sub)
	if err != nil {
		return ports.Me{}, err
	}
	me := ports.Me{User: user}
	if s.Presence != nil {
		me.Partner = s.Presence.Partner(user.Username)
	}
	connection, err := s.CalendarConnections.Get(ctx, sub)
	if errors.Is(err, domain.ErrNotFound) {
		return me, nil
	}
	if err != nil {
		return me, err
	}
	view := connectionView(connection)
	me.CalendarConnection = &view
	return me, nil
}

func (s *Service) enqueue(ctx context.Context, trip *domain.ID, jobType string, key *string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	id, err := newID()
	if err != nil {
		return err
	}
	at := now()
	return s.Outbox.Enqueue(ctx, domain.OutboxJob{ID: id, TripID: trip, JobType: jobType, DedupKey: key, Payload: data,
		Status: domain.OutboxQueued, MaxAttempts: 6, NextRunAt: at, CreatedAt: at, UpdatedAt: at})
}

func (s *Service) broadcast(ctx context.Context, tripID domain.ID, kind domain.TripEventType, value domain.TripEventData) error {
	if s.Events == nil {
		return nil
	}
	return s.Events.BroadcastTripEvent(ctx, tripID, domain.TripEvent{Type: kind, Data: value, SentAt: now()})
}

func (s *Service) checkDay(ctx context.Context, tripID domain.ID, dayID *domain.ID) error {
	if dayID == nil {
		return nil
	}
	_, err := s.Days.Get(ctx, tripID, *dayID)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.ErrValidation
	}
	return err
}

func (s *Service) checkCard(ctx context.Context, tripID domain.ID, cardID *domain.ID) error {
	if cardID == nil {
		return nil
	}
	card, err := s.Cards.Get(ctx, *cardID)
	if errors.Is(err, domain.ErrNotFound) || (err == nil && card.TripID != tripID) {
		return domain.ErrValidation
	}
	return err
}

func (s *Service) checkMedia(ctx context.Context, tripID domain.ID, mediaID *domain.ID) error {
	if mediaID == nil {
		return nil
	}
	media, err := s.Media.Get(ctx, *mediaID)
	if errors.Is(err, domain.ErrNotFound) || (err == nil && (media.TripID == nil || *media.TripID != tripID)) {
		return domain.ErrValidation
	}
	return err
}

func wrapVersion[T any](value T, version int) ports.Versioned[T] {
	return ports.Versioned[T]{Value: value, Version: version}
}

func providerCall[T any](ctx context.Context, s *Service, provider string, run func(context.Context) (T, error)) (T, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	value, err := run(ctx)
	return value, s.recordProvider(provider, err)
}

func (s *Service) recordProvider(provider string, err error) error {
	outcome := "success"
	if err != nil {
		outcome = "error"
	}
	s.observe(provider, outcome)
	return err
}
