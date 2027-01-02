package receipts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// Ledger는 영수증이 쓰는 가계부 기능이다. *ledger.Service가 구현한다.
type Ledger interface {
	ledger.Writer
	ledger.Classifier
	GetTransaction(ctx context.Context, userSub string, id domain.ID) (ledger.Transaction, error)
	ListAccounts(ctx context.Context, userSub string, query ledger.AccountQuery) (ports.Page[ledger.Account], error)
	// PrepareRates는 그날의 환율이 없으면 외부에서 받아 저장한다. 트랜잭션을 열기 전에 부른다.
	PrepareRates(ctx context.Context, on domain.Date, currencies ...string) error
}

// Merchants는 가게를 찾고 별칭을 저장한다. ledger.MerchantRepo의 일부이다.
type Merchants interface {
	FindMerchants(ctx context.Context, userSub string, lookup ledger.MerchantLookup) ([]ledger.Merchant, error)
	AddAlias(ctx context.Context, userSub string, merchantID domain.ID, aliasNorm string, source ledger.AliasSource) error
}

// TripPeriod는 날짜 검사에 쓰는 여행 기간이다.
type TripPeriod struct {
	Start    domain.Date
	End      domain.Date
	Timezone string
}

type TripReader interface {
	TripPeriod(ctx context.Context, tripID domain.ID) (TripPeriod, error)
}

// Storage는 영수증 원본의 저장소이다. ports.StoragePort의 일부이다.
type Storage interface {
	PresignUpload(ctx context.Context, request ports.ObjectUpload) (ports.SignedURL, error)
	PresignDownload(ctx context.Context, key string, ttl time.Duration) (ports.SignedURL, error)
	GetObjectContent(ctx context.Context, key string, byteRange *ports.ByteRange, maxBytes int64) (ports.ObjectContent, error)
}

// Service는 UseCases와 receipt.parse 작업을 구현한다. 저장소는 모두 같은 DB를 가리켜야 한 트랜잭션으로 묶인다.
type Service struct {
	Tx         ports.TxManager
	Jobs       kit.JobQueue
	Repo       Repository
	Trips      TripReader
	Matches    MatchRepo
	Ledger     Ledger
	Merchants  Merchants
	Storage    Storage
	Recognizer Recognizer
	Bookings   BookingParser   // nil이면 예약표의 카드 초안을 만들지 않는다
	Notifier   ledger.Notifier // nil이면 자동 확정을 알리지 않는다
	Log        *slog.Logger    // nil이면 slog.Default()
	// Now는 시험에서만 바꾼다. nil이면 time.Now이다.
	Now func() time.Time
}

var _ UseCases = (*Service)(nil)

const signedURLTTL = 15 * time.Minute

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

func newID() (domain.ID, error) {
	id, err := uuid.NewV7()
	return domain.ID(id), err
}

// queueVisit은 영수증의 방문을 만들거나 정리하는 작업을 등록한다. 영수증을 바꾼 트랜잭션에서 부르며 version은 바꾼 뒤의 값이다.
func queueVisit(ctx context.Context, jobs kit.JobQueue, current Receipt) error {
	_, err := jobs.EnqueueJob(ctx, places.NewVisitReceiptJob(current.OwnerSub, current.ID, current.Version))
	return err
}

func invalid(field string) error { return fmt.Errorf("%w: %s", domain.ErrValidation, field) }

func pointer[T any](value T) *T { return &value }

func setPatch[T any](target **T, patch ports.PatchField[T]) {
	if patch.Set {
		*target = patch.Value
	}
}

func (s *Service) ListReceipts(ctx context.Context, userSub string, query ReceiptQuery) (ports.Page[Receipt], error) {
	for _, date := range []*domain.Date{query.From, query.To} {
		if date != nil && !date.Valid() {
			return ports.Page[Receipt]{}, invalid("날짜")
		}
	}
	page, err := s.Repo.Receipts(ctx, userSub, query)
	if err != nil {
		return ports.Page[Receipt]{}, err
	}
	for i := range page.Items {
		if err := s.sign(ctx, &page.Items[i]); err != nil {
			return ports.Page[Receipt]{}, err
		}
	}
	return page, nil
}

// GetReceipt는 확인할 영수증이면 같은 결제로 보이는 거래도 찾는다.
func (s *Service) GetReceipt(ctx context.Context, userSub string, id domain.ID) (Receipt, error) {
	found, err := s.Repo.Receipt(ctx, userSub, id)
	if err != nil {
		return Receipt{}, err
	}
	return s.present(ctx, userSub, found)
}

func (s *Service) present(ctx context.Context, userSub string, receipt Receipt) (Receipt, error) {
	if s.Matches != nil && receipt.TransactionID == nil && receipt.ReviewState == ReviewNeeded {
		matches, err := SuggestMatches(ctx, s.Matches, userSub, receipt)
		if err != nil {
			return Receipt{}, err
		}
		receipt.Suggested.Matches = matches
	}
	return receipt, s.sign(ctx, &receipt)
}

// sign은 저장소가 Images의 URL에 넣은 R2 키를 서명 주소로 바꾼다. 네트워크를 쓰지 않아 트랜잭션 안에서 불러도 된다.
func (s *Service) sign(ctx context.Context, receipt *Receipt) error {
	images := make([]PageImage, len(receipt.Images))
	for i, image := range receipt.Images {
		signed, err := s.Storage.PresignDownload(ctx, image.URL, signedURLTTL)
		if err != nil {
			return storageError(err)
		}
		image.URL = signed.URL
		images[i] = image
	}
	receipt.Images = images
	return nil
}

func storageError(err error) error {
	if err == nil || errors.Is(err, domain.ErrValidation) || errors.Is(err, domain.ErrNotFound) {
		return err
	}
	return fmt.Errorf("%w: %w", domain.ErrProviderUnavailable, err)
}
