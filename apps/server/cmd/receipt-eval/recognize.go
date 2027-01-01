package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/ai"
	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/receipt"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	evalOwner       = "receipt-eval"
	recognizeTries  = 3 // 운영의 작업처럼 연결 오류이면 다시 실행한다
	maxBrokenInARow = 3

	failUnavailable = "MODEL_UNAVAILABLE"
	failNoReceipt   = "NO_RECEIPT"
)

// outcome은 표본 하나의 인식 결과이다. failure가 있으면 document는 비어 있다.
type outcome struct {
	document receipt.ParsedDocument
	failure  string
	usage    receipts.UsageLog
	elapsed  time.Duration // 파일을 받은 뒤부터 결과를 저장할 때까지
}

type evaluator struct {
	root       *os.Root
	recognizer receipts.Recognizer
	retryDelay time.Duration
}

// all은 처리 시간이 서로 영향을 주지 않도록 한 장씩 인식한다. 중간에 멈추면 그때까지의 점수와 오류를 함께 반환한다.
func (e evaluator) all(ctx context.Context, samples []sample, progress io.Writer) ([]score, error) {
	scores := make([]score, 0, len(samples))
	broken := 0
	for i, item := range samples {
		result, err := e.recognize(ctx, item)
		if ctx.Err() != nil {
			return scores, fmt.Errorf("%d장에서 중단되었습니다: %w", len(scores), ctx.Err())
		}
		status := shared.Status(err)
		if status == 401 || status == 403 {
			return scores, fmt.Errorf("LiteLLM이 키를 거절했습니다: HTTP %d", status)
		}
		if err != nil {
			if broken++; broken == maxBrokenInARow {
				return scores[:len(scores)-broken+1], fmt.Errorf("%d장 연속으로 인식하지 못했습니다: %w (HTTP %d)", broken, err, status)
			}
			result.failure = failUnavailable
		} else {
			broken = 0
		}
		scored := newScore(item, result)
		scores = append(scores, scored)
		_, _ = fmt.Fprintf(progress, "[%d/%d] %s %dms %s\n", i+1, len(samples), item.ID, scored.ElapsedMS, strings.Join(scored.Errors, ","))
	}
	return scores, nil
}

func (e evaluator) recognize(ctx context.Context, item sample) (outcome, error) {
	store := &memory{root: e.root}
	scan, err := newScan(e.root, item)
	if err != nil {
		return outcome{}, err
	}
	store.scan = scan
	service := &receipts.Service{Tx: store, Jobs: store, Repo: store, Ledger: books{}, Merchants: books{}, Storage: store,
		Recognizer: e.recognizer, Log: slog.New(slog.DiscardHandler)}
	payload, err := json.Marshal(receipts.ParsePayload{ScanID: scan.ID, Version: scan.Version})
	if err != nil {
		return outcome{}, err
	}
	owner := evalOwner
	job := domain.OutboxJob{Payload: payload, OwnerSub: &owner}

	started := time.Now()
	for try := 1; ; try++ {
		err = service.JobHandlers()[receipts.ParseJob](ctx, job)
		if status := shared.Status(err); err == nil || try == recognizeTries || status == 401 || status == 403 {
			break
		}
		select {
		case <-time.After(e.retryDelay):
		case <-ctx.Done():
			return outcome{}, ctx.Err()
		}
	}
	result := outcome{usage: store.scan.Usage, elapsed: time.Since(started)}
	if err != nil {
		return result, err
	}
	switch {
	case store.scan.FailureCode != nil:
		result.failure = *store.scan.FailureCode
	case store.scan.State != receipts.ScanDone: // PDF를 10분 뒤로 미룬 경우
		result.failure = failUnavailable
	default:
		if err := json.Unmarshal(store.scan.RawResult, &result.document); err != nil {
			return result, err
		}
		if len(result.document.Receipts) == 0 {
			result.failure = failNoReceipt
		}
	}
	return result, nil
}

// newScan에는 촬영 시각을 넣지 않는다. 정답의 날짜를 넣으면 모델에 답을 알려 주게 된다.
func newScan(root *os.Root, item sample) (receipts.Scan, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return receipts.Scan{}, err
	}
	scan := receipts.Scan{ID: domain.ID(id), OwnerSub: evalOwner, Visibility: ledger.VisibilityShared, State: receipts.ScanQueued, Version: 1}
	if name := timezones[item.Country]; name != "" {
		scan.CapturedTZ = &name
	}
	for i, name := range item.Images {
		data, err := root.ReadFile(name)
		if err != nil {
			return receipts.Scan{}, err
		}
		sum := sha256.Sum256(data)
		scan.Files = append(scan.Files, receipts.ScanFile{Page: i + 1, R2Key: name,
			MIMEType: mimeTypes[strings.ToLower(path.Ext(name))], ByteSize: int64(len(data)), SHA256Hex: hex.EncodeToString(sum[:])})
	}
	return scan, nil
}

var timezones = map[string]string{"JP": "Asia/Tokyo", "KR": "Asia/Seoul"}

// recognizer는 모델 어댑터를 receipt.parse 작업에 연결한다.
type recognizer struct{ adapter *ai.ReceiptAdapter }

func (r recognizer) Recognize(ctx context.Context, in receipts.RecognizeInput) (receipts.Recognition, error) {
	answer, err := r.adapter.Recognize(ctx, ai.ReceiptRequest{Model: ai.ReceiptModel(in.Model), Effort: in.Effort, Pages: aiPages(in.Pages),
		Captured: in.Captured, Country: in.Country, Feedback: in.Feedback})
	for _, known := range []struct{ from, to error }{
		{ai.ErrReceiptTruncated, receipts.ErrTruncated}, {ai.ErrReceiptRefused, receipts.ErrRefused}, {ai.ErrReceiptFormat, receipts.ErrFormat},
	} {
		if errors.Is(err, known.from) {
			err = known.to
		}
	}
	return receipts.Recognition{Raw: answer.Raw, Usage: receipts.Usage(answer.Usage)}, err
}

func (r recognizer) ReceiptHasPDF(pages []receipts.Page) bool {
	return ai.ReceiptHasPDF(aiPages(pages))
}

func (r recognizer) ShouldFallback(err error, hasPDF bool) bool {
	return ai.ShouldFallback(err, hasPDF)
}

func aiPages(pages []receipts.Page) []ai.ReceiptPage {
	converted := make([]ai.ReceiptPage, len(pages))
	for i, page := range pages {
		converted[i] = ai.ReceiptPage(page)
	}
	return converted
}

// memory는 스캔 하나를 처리하는 저장소이다. receipt.parse가 부르지 않는 함수는 구현하지 않는다.
type memory struct {
	receipts.Repository
	root *os.Root
	scan receipts.Scan
}

func (m *memory) WithinTx(ctx context.Context, run func(context.Context) error) error {
	return run(ctx)
}

func (m *memory) EnqueueJob(context.Context, kit.Job) (bool, error) { return true, nil }

func (m *memory) LockScan(context.Context, string, domain.ID) (receipts.Scan, error) {
	return m.scan, nil
}

func (m *memory) SaveScan(_ context.Context, _ string, scan receipts.Scan, _ int) (receipts.Scan, error) {
	scan.Version, scan.Usage = scan.Version+1, m.scan.Usage
	m.scan = scan
	return scan, nil
}

func (m *memory) AddUsage(_ context.Context, _ string, _ domain.ID, calls ...receipts.Usage) error {
	usage, err := m.scan.Usage.Add(calls...)
	if err == nil {
		m.scan.Usage = usage
	}
	return err
}

func (m *memory) ReplaceReceipts(_ context.Context, _ string, _ domain.ID, saved []receipts.Receipt) ([]receipts.Receipt, error) {
	return saved, nil
}

// ReviewStats가 0이면 작업은 거래를 만들지 않는다. 자동 확정은 채점할 때 판정한다.
func (m *memory) ReviewStats(context.Context, string) (receipts.ReviewStats, error) {
	return receipts.ReviewStats{}, nil
}

func (m *memory) DuplicateCandidates(context.Context, string, receipts.DuplicateCandidate) ([]receipts.DuplicateCandidate, error) {
	return nil, nil
}

func (m *memory) PresignUpload(context.Context, ports.ObjectUpload) (ports.SignedURL, error) {
	return ports.SignedURL{}, errors.ErrUnsupported
}

func (m *memory) PresignDownload(context.Context, string, time.Duration) (ports.SignedURL, error) {
	return ports.SignedURL{}, errors.ErrUnsupported
}

func (m *memory) GetObjectContent(_ context.Context, key string, _ *ports.ByteRange, _ int64) (ports.ObjectContent, error) {
	data, err := m.root.ReadFile(key)
	return ports.ObjectContent{Bytes: data}, err
}

// books는 비어 있는 가계부이다.
type books struct{ receipts.Ledger }

func (books) ListAccounts(context.Context, string, ledger.AccountQuery) (ports.Page[ledger.Account], error) {
	return ports.Page[ledger.Account]{}, nil
}

func (books) Classify(context.Context, string, ledger.ClassifyInput) (ledger.Classification, error) {
	return ledger.Classification{}, nil
}

func (books) FindMerchants(context.Context, string, ledger.MerchantLookup) ([]ledger.Merchant, error) {
	return nil, nil
}

func (books) AddAlias(context.Context, string, domain.ID, string, ledger.AliasSource) error {
	return errors.ErrUnsupported
}
