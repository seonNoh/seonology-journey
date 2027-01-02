// Package share는 로그인하지 않은 사람에게 여행과 앨범을 보여 주는 링크와 원본 zip을 처리한다.
//
// 공유 응답은 이 패키지의 구조체로만 만든다. domain.MediaItem이나 gen.MediaItem을 그대로 보내지 않는다.
//
//   - 여행 공유: 예약표와 거래에 붙은 사진을 뺀다.
//   - 앨범 공유: 예약표를 뺀다. 거래에 붙은 사진은 사용자가 앨범에 넣은 것만 보인다.
//   - 동영상: 위치가 없는 재생본이 있을 때만 보인다. 볼 때마다 파일에서 확인하고 결과를 잠시 기억한다.
package share

import (
	"context"
	"io"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	DefaultDays = 14
	MaxDays     = 90
	// URLTTL은 공유 화면의 사진 주소가 유효한 시간이다. 서명 주소는 취소할 수 없으므로 짧게 두고 시각을 내림하지 않는다.
	URLTTL = 15 * time.Minute
	// ArchiveTTL은 zip 주소가 유효한 시간이다.
	ArchiveTTL = time.Hour
	// MaxArchiveBytes보다 크면 zip을 나눈다. 파일 하나가 더 크면 그 파일만 담는다.
	MaxArchiveBytes = 2 << 30
)

// LinkUseCases는 로그인한 사람의 /shares이다.
type LinkUseCases interface {
	ListLinks(ctx context.Context, userSub string, page ports.PageRequest) (ports.Page[Link], error)
	// CreateLink는 토큰을 한 번만 반환한다. HTTP에서는 kit.SkipStoreResponse로 토큰이 idempotency_keys에 남지 않게 한다.
	CreateLink(ctx context.Context, userSub string, in LinkInput) (Link, error)
	// GetLink의 URL은 nil이다.
	GetLink(ctx context.Context, userSub string, id domain.ID) (Link, error)
	RevokeLink(ctx context.Context, userSub string, id domain.ID) error
}

// PublicUseCases는 로그인 없이 부른다. 잘못된 형식, 없는 토큰, 기간이 지난 링크, 중지한 링크, 휴지통의 여행과 앨범은 모두 domain.ErrNotFound이다.
type PublicUseCases interface {
	// View는 첫 쪽을 볼 때만 조회 수를 올린다.
	View(ctx context.Context, token string, page ports.PageRequest) (PublicShare, error)
	OpenArchive(ctx context.Context, token string) (Archive, error)
	// WriteArchive는 저장소의 파일을 압축하지 않고 차례로 보낸다. 30초인 서버의 쓰기 제한은 HTTP 처리기가 해제한다.
	WriteArchive(ctx context.Context, w io.Writer, archive Archive) error
}

// Repository는 공유 링크와 zip의 저장소이다. postgres/share가 구현한다.
type Repository interface {
	// CreateLink는 대상이 없거나 휴지통에 있으면 domain.ErrValidation이다.
	CreateLink(ctx context.Context, link Link, tokenHash []byte) error
	ListLinks(ctx context.Context, page ports.PageRequest) (ports.Page[Link], error)
	GetLink(ctx context.Context, id domain.ID) (Link, error)
	// RevokeLink는 이미 중지한 링크이면 처음 중지한 시각을 유지한다.
	RevokeLink(ctx context.Context, id domain.ID, at time.Time) error
	// FindLink는 지금 볼 수 있는 링크만 찾는다. 만료, 중지, 휴지통은 모두 domain.ErrNotFound이다.
	FindLink(ctx context.Context, tokenHash []byte, at time.Time) (Link, error)
	CountView(ctx context.Context, id domain.ID) error

	// ListAssets는 링크로 볼 수 있는 사진과 동영상이다. 커서에는 사진 번호만 넣는다.
	ListAssets(ctx context.Context, link Link, page ports.PageRequest) (ports.Page[Asset], error)
	// ListDays는 숙소 카드를 뺀 날짜별 카드 제목이다.
	ListDays(ctx context.Context, tripID domain.ID) ([]PublicDay, error)

	// ListCopyTargets는 링크로 볼 수 있고 공유용 사본이 없는 사진이다.
	ListCopyTargets(ctx context.Context, link Link) ([]CopyTarget, error)
	// EnqueueCopies는 작업을 한 문장으로 등록한다. 같은 키의 작업이 있으면 건너뛴다.
	EnqueueCopies(ctx context.Context, jobs []kit.Job) error
	// CopySource는 사본을 만들 원본이다. 사진이 없거나 사본이 이미 있으면 domain.ErrNotFound이다.
	CopySource(ctx context.Context, mediaID domain.ID) (Source, error)
	// SaveCopy는 사진이 그사이 지워졌으면 domain.ErrNotFound이다.
	SaveCopy(ctx context.Context, mediaID domain.ID, copied domain.MediaVariant) error

	// ListOriginals는 촬영 시각 순서이다. 여행이나 앨범이 없거나 휴지통에 있으면 domain.ErrNotFound이다.
	ListOriginals(ctx context.Context, in DownloadInput) (Originals, error)
	CreateArchive(ctx context.Context, userSub string, tokenHash []byte, archive Archive, createdAt, expiresAt time.Time) error
	FindArchive(ctx context.Context, tokenHash []byte, at time.Time) (Archive, error)
}

// DownloadUseCases는 로그인한 사람의 /downloads이다.
type DownloadUseCases interface {
	CreateDownload(ctx context.Context, userSub string, in DownloadInput) (DownloadResult, error)
}

// UseCases는 *Service가 구현한다. 작업 share.copy도 같은 구조체의 JobHandlers가 처리한다.
type UseCases interface {
	LinkUseCases
	PublicUseCases
	DownloadUseCases
}
