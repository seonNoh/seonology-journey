package share

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const maxTitleLength = 200

// Deps는 Service의 의존성이다.
type Deps struct {
	Tx        ports.TxManager
	Repo      Repository
	Storage   ports.MediaStoragePort
	Converter media.Converter
	// ShareBaseURL은 공유 화면의 주소이며 /로 끝난다. 뒤에 토큰을 붙인다.
	ShareBaseURL string
	// APIBaseURL은 API 서버의 공개 주소이다. 예: https://journey-api.seonology.com
	APIBaseURL string
	Log        *slog.Logger     // nil이면 slog.Default()
	Now        func() time.Time // nil이면 time.Now
}

type Service struct {
	Deps
	checks locationChecks
}

var (
	_ UseCases          = (*Service)(nil)
	_ media.JobHandlers = (*Service)(nil)
)

// NewService는 필수 의존성이 빠졌으면 오류를 반환한다.
func NewService(deps Deps) (*Service, error) {
	if deps.Tx == nil || deps.Repo == nil || deps.Storage == nil || deps.Converter == nil || deps.ShareBaseURL == "" || deps.APIBaseURL == "" {
		return nil, errors.New("share: 의존성 누락")
	}
	if deps.Log == nil {
		deps.Log = slog.Default()
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	return &Service{Deps: deps}, nil
}

// now는 PostgreSQL이 저장하는 마이크로초까지의 시각이다.
func (s *Service) now() time.Time { return s.Now().UTC().Truncate(time.Microsecond) }

// ListLinks는 두 사람이 만든 링크를 모두 반환한다. 여행과 앨범을 함께 쓰므로 상대가 만든 링크도 보고 중지할 수 있다.
func (s *Service) ListLinks(ctx context.Context, _ string, page ports.PageRequest) (ports.Page[Link], error) {
	return s.Repo.ListLinks(ctx, page)
}

func (s *Service) GetLink(ctx context.Context, _ string, id domain.ID) (Link, error) {
	return s.Repo.GetLink(ctx, id)
}

func (s *Service) RevokeLink(ctx context.Context, _ string, id domain.ID) error {
	return s.Repo.RevokeLink(ctx, id, s.now())
}

func (s *Service) CreateLink(ctx context.Context, userSub string, in LinkInput) (Link, error) {
	days := DefaultDays
	if in.ExpiresInDays != nil {
		days = *in.ExpiresInDays
	}
	title := strings.TrimSpace(in.Title)
	target := in.Kind == KindTrip && valid(in.TripID) && in.AlbumID == nil || in.Kind == KindAlbum && valid(in.AlbumID) && in.TripID == nil
	if !in.ID.Valid() || !target || title == "" || utf8.RuneCountInString(title) > maxTitleLength || days < 1 || days > MaxDays {
		return Link{}, fmt.Errorf("%w: 공유 링크", domain.ErrValidation)
	}
	token, hash := NewToken()
	now := s.now()
	link := Link{ID: in.ID, Kind: in.Kind, TripID: in.TripID, AlbumID: in.AlbumID, Title: title,
		IncludePlan:   in.IncludePlan && in.Kind == KindTrip, // 앨범에는 보여 줄 일정이 없다.
		AllowOriginal: in.AllowOriginal, CreatedBy: userSub, CreatedAt: now, ExpiresAt: now.Add(time.Duration(days) * 24 * time.Hour)}
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.Repo.CreateLink(ctx, link, hash); err != nil || !link.AllowOriginal {
			return err
		}
		targets, err := s.Repo.ListCopyTargets(ctx, link)
		if err != nil {
			return err
		}
		return s.enqueueCopies(ctx, link, targets)
	})
	if err != nil {
		return Link{}, err
	}
	url := s.ShareBaseURL + token
	link.URL = &url
	return link, nil
}

func valid(id *domain.ID) bool { return id != nil && id.Valid() }
