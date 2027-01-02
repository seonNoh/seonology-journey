package application

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// 예약 작업의 종류. schedules의 이름과 같다.
const (
	SystemCleanupJob = "system.cleanup"
	FXFetchJob       = "fx.fetch"
)

const (
	// originalsKey는 NAS의 사본을 대조하는 CronJob이 읽는 원본 목록이다.
	originalsKey   = "backup/originals.tsv"
	expiredBatch   = 100
	deleteKeyBatch = 50
	fxDays         = 7
)

// OriginalFile은 R2에 있는 원본 하나이다.
type OriginalFile struct {
	Key       string
	SHA256Hex string
	ByteSize  int64
	MediaID   domain.ID
}

// mediaAbortJob은 만료된 조각 전송을 취소한다. payload는 MultipartUpload의 목록이다.
// 3.7.0 서버가 읽지 못하는 내용이므로 media.delete_objects에 넣지 않는다.
const mediaAbortJob = "media.abort_uploads"

// MultipartUpload는 저장소에 조각이 남은 전송이다.
type MultipartUpload struct {
	Key      string `json:"key"`
	UploadID string `json:"upload_id"`
}

// ExpiredMultiparts는 만료된 조각 전송을 내준다. postgres.System이 구현한다.
type ExpiredMultiparts interface {
	// TakeExpiredMultiparts는 만료된 업로드에서 전송 번호를 떼어 반환한다. 전송 번호가 없어진 행은 TakeExpiredFiles가 지운다.
	TakeExpiredMultiparts(ctx context.Context, at time.Time, limit int) ([]MultipartUpload, error)
}

// FXRate는 고시일 하루의 환율이다. Rate는 Base 1단위의 Quote 금액이며 자릿수를 잃지 않게 받은 문자열을 그대로 둔다.
type FXRate struct {
	Date   time.Time
	Base   string
	Quote  string
	Source string
	Rate   string
}

// FXProvider는 엔 기준 환율을 받는다.
type FXProvider interface {
	// Rates는 from부터 오늘까지의 환율을 반환한다. from이 휴일이면 직전 고시일의 값도 들어 있다.
	Rates(ctx context.Context, from time.Time) ([]FXRate, error)
}

// SystemStore는 정리와 환율 작업이 쓰는 저장소이다.
type SystemStore interface {
	// PurgeRows는 파일이 딸리지 않은 만료 자료를 지우고 표마다 지운 수를 반환한다.
	PurgeRows(ctx context.Context, at time.Time) (map[string]int64, error)
	// PurgeTrips는 휴지통에서 30일이 지난 여행을 지우고, 지운 수와 휴지통으로 옮긴 중복 사진을 반환한다.
	PurgeTrips(ctx context.Context, at time.Time) (removed int, duplicates []domain.ID, err error)
	// TakeExpiredFiles는 파일이 딸린 만료 자료를 지우고, 지운 행 수와 R2에서 지울 키를 반환한다.
	TakeExpiredFiles(ctx context.Context, at time.Time, limit int) (rows int, keys []string, err error)
	ListOriginals(ctx context.Context) ([]OriginalFile, error)
	// FirstUnconvertedExpense는 새 가계부로 옮기지 못한 지출의 가장 이른 날짜이다. 없으면 nil이다.
	FirstUnconvertedExpense(ctx context.Context) (*time.Time, error)
	SaveRates(ctx context.Context, rates []FXRate) error
	BackfillExpenses(ctx context.Context) (int, error)
}

// SystemJobs는 사용자 요청 없이 예약으로만 실행하는 작업이다.
type SystemJobs struct {
	Store   SystemStore
	Tx      ports.TxManager
	Jobs    kit.JobQueue
	Storage ports.StoragePort
	FX      FXProvider
	Log     *slog.Logger
	// ObserveProvider는 외부 서비스 호출의 결과를 받는다. nil이면 기록하지 않는다.
	ObserveProvider func(provider, outcome string)
}

// SystemJobHandlers는 작업 종류별 처리 함수이다.
func (j SystemJobs) SystemJobHandlers() map[string]func(context.Context, domain.OutboxJob) error {
	return map[string]func(context.Context, domain.OutboxJob) error{
		SystemCleanupJob: j.cleanup,
		FXFetchJob:       j.fetchRates,
	}
}

// cleanup은 보관 기간이 지난 자료를 지우고 원본 목록을 저장한다. 여러 번 실행해도 결과가 같으며,
// 한 단계가 실패해도 나머지를 끝낸 뒤 오류를 반환하여 다시 실행하게 한다.
func (j SystemJobs) cleanup(ctx context.Context, _ domain.OutboxJob) error {
	at := now()
	files, fileErr := j.removeExpiredFiles(ctx, at)
	var tripErr error
	trips := 0
	// 여행을 지우면 업로드 기록도 함께 지워진다. 파일 삭제 작업을 등록하지 못했으면 여행을 남긴다.
	if fileErr == nil {
		var duplicates []domain.ID
		trips, duplicates, tripErr = j.Store.PurgeTrips(ctx, at)
		for _, id := range duplicates {
			j.Log.Warn("duplicate photo moved to trash before trip removal", "media_id", id.String())
		}
	}
	rows, rowErr := j.Store.PurgeRows(ctx, at)
	listErr := j.saveOriginals(ctx)
	j.Log.Info("system cleanup finished", "files", files, "trips", trips, "rows", rows)
	return errors.Join(fileErr, tripErr, rowErr, listErr)
}

// removeExpiredFiles는 만료된 행을 지우는 트랜잭션에서 파일 삭제 작업을 등록한다. 파일은 그 작업이 트랜잭션 밖에서 지운다.
func (j SystemJobs) removeExpiredFiles(ctx context.Context, at time.Time) (int, error) {
	total := 0
	for {
		rows := 0
		err := j.Tx.WithinTx(ctx, func(ctx context.Context) error {
			multiparts, err := j.abortMultiparts(ctx, at)
			if err != nil {
				return err
			}
			var keys []string
			if rows, keys, err = j.Store.TakeExpiredFiles(ctx, at, expiredBatch); err != nil {
				return err
			}
			for chunk := range slices.Chunk(keys, deleteKeyBatch) {
				if _, err := j.Jobs.EnqueueJob(ctx, kit.Job{Type: mediaDeleteJob, Payload: chunk}); err != nil {
					return err
				}
			}
			rows += multiparts
			return nil
		})
		if err != nil || rows == 0 {
			return total, err
		}
		total += rows
	}
}

// abortMultiparts는 조각 전송을 취소하는 작업을 등록하고 그 수를 반환한다. 행을 지우기 전에 불러야 전송 번호가 남아 있다.
func (j SystemJobs) abortMultiparts(ctx context.Context, at time.Time) (int, error) {
	store, ok := j.Store.(ExpiredMultiparts)
	if !ok {
		return 0, nil
	}
	uploads, err := store.TakeExpiredMultiparts(ctx, at, expiredBatch)
	if err != nil || len(uploads) == 0 {
		return 0, err
	}
	for chunk := range slices.Chunk(uploads, deleteKeyBatch) {
		if _, err := j.Jobs.EnqueueJob(ctx, kit.Job{Type: mediaAbortJob, Payload: chunk}); err != nil {
			return 0, err
		}
	}
	return len(uploads), nil
}

// saveOriginals는 원본의 키, SHA-256, 바이트 수, 사진 번호를 탭으로 구분해 저장한다.
// 대조하는 스크립트가 첫 칸을 키, 둘째 칸을 해시로 읽으므로 순서를 바꾸거나 제목 줄을 넣지 않는다.
func (j SystemJobs) saveOriginals(ctx context.Context) error {
	files, err := j.Store.ListOriginals(ctx)
	if err != nil {
		return err
	}
	var list bytes.Buffer
	for _, file := range files {
		_, _ = fmt.Fprintf(&list, "%s\t%s\t%d\t%s\n", file.Key, file.SHA256Hex, file.ByteSize, file.MediaID)
	}
	return j.observe("storage", j.Storage.PutObject(ctx, originalsKey, "text/tab-separated-values", bytes.NewReader(list.Bytes())))
}

// fetchRates는 최근 7일의 환율을 다시 저장하고, 환율이 없어 미룬 지출을 옮긴다.
// 미룬 지출이 더 오래되었으면 그날부터 받는다. 받지 못하면 저장된 환율을 그대로 두고 다시 시도한다.
func (j SystemJobs) fetchRates(ctx context.Context, _ domain.OutboxJob) error {
	from := now().AddDate(0, 0, -fxDays)
	first, err := j.Store.FirstUnconvertedExpense(ctx)
	if err != nil {
		return err
	}
	// 휴일의 지출은 직전 고시일의 환율을 쓰므로 며칠 앞부터 받는다.
	if first != nil && first.AddDate(0, 0, -fxDays).Before(from) {
		from = first.AddDate(0, 0, -fxDays)
	}
	rates, err := j.FX.Rates(ctx, from)
	if err := j.observe("fx", err); err != nil {
		return err
	}
	if err := j.Store.SaveRates(ctx, rates); err != nil {
		return err
	}
	moved, err := j.Store.BackfillExpenses(ctx)
	if err != nil {
		return err
	}
	j.Log.Info("exchange rates saved", "rates", len(rates), "from", from.Format(time.DateOnly), "expenses_moved", moved)
	return nil
}

func (j SystemJobs) observe(provider string, err error) error {
	if j.ObserveProvider != nil {
		outcome := "success"
		if err != nil {
			outcome = "error"
		}
		j.ObserveProvider(provider, outcome)
	}
	return err
}
