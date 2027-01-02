package postgres

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	pgmedia "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// Schedules는 예약 작업의 시각을 관리한다.
type Schedules struct{ *Store }

type dueSchedule struct {
	name, cron, timezone string
	slot, now            time.Time
}

func scanSchedule(row scanner) (dueSchedule, error) {
	var s dueSchedule
	err := row.Scan(&s.name, &s.cron, &s.timezone, &s.slot, &s.now)
	return s, databaseError(err)
}

// AlignInitialSchedules는 한 번도 실행하지 않았는데 이미 때가 된 예약을 다음 시각으로 옮긴다.
func (r Schedules) AlignInitialSchedules(ctx context.Context, next func(cron, timezone string, after time.Time) (time.Time, error)) error {
	var invalid []error
	err := r.WithinTx(ctx, func(ctx context.Context) error {
		due, err := collect(ctx, r.db(ctx), scanSchedule, `SELECT name,cron,timezone,next_run_at,now() FROM schedules
			WHERE last_run_at IS NULL AND next_run_at<=now() ORDER BY name FOR UPDATE`)
		if err != nil {
			return err
		}
		for _, s := range due {
			at, err := next(s.cron, s.timezone, s.now)
			if err != nil {
				invalid = append(invalid, fmt.Errorf("%s: %w", s.name, err))
				continue
			}
			if err := execute(ctx, r.db(ctx), "UPDATE schedules SET next_run_at=$2 WHERE name=$1", s.name, at); err != nil {
				return err
			}
		}
		return nil
	})
	return errors.Join(err, errors.Join(invalid...))
}

// EnqueueDueSchedules는 때가 된 예약을 잡아 작업을 등록하고 다음 시각을 저장한다. 다른 파드가 잡은 예약은 건너뛴다.
// 오래 멈췄다가 다시 시작해도 밀린 횟수만큼 실행하지 않고 한 번만 등록한다.
func (r Schedules) EnqueueDueSchedules(ctx context.Context, jobTypes []string, next func(cron, timezone string, after time.Time) (time.Time, error)) ([]string, error) {
	var enqueued []string
	var invalid []error
	err := r.WithinTx(ctx, func(ctx context.Context) error {
		due, err := collect(ctx, r.db(ctx), scanSchedule, `SELECT name,cron,timezone,next_run_at,now() FROM schedules
			WHERE enabled AND next_run_at<=now() ORDER BY name FOR UPDATE SKIP LOCKED`)
		if err != nil {
			return err
		}
		for _, s := range due {
			at, err := next(s.cron, s.timezone, s.now)
			if err != nil {
				invalid = append(invalid, fmt.Errorf("%s: %w", s.name, err))
				continue
			}
			if slices.Contains(jobTypes, s.name) {
				slot := s.slot.UTC().Format(time.RFC3339)
				added, err := kit.Jobs{Source: r.Store}.EnqueueJob(ctx, app.Job{Type: s.name,
					DedupKey: "schedule:" + s.name + ":" + slot, Payload: map[string]string{"scheduled_at": slot}})
				if err != nil {
					return err
				}
				if added {
					enqueued = append(enqueued, s.name)
				}
			}
			if err := execute(ctx, r.db(ctx), "UPDATE schedules SET last_run_at=now(),next_run_at=$2 WHERE name=$1", s.name, at); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		enqueued = nil
	}
	return enqueued, errors.Join(err, errors.Join(invalid...))
}

// System은 보관 기간이 지난 자료의 정리와 환율 저장에 쓰는 SQL이다.
type System struct{ *Store }

var (
	_ application.SystemStore       = System{}
	_ application.ExpiredMultiparts = System{}
)

// 한 번에 지우는 행 수. 트랜잭션을 짧게 유지하여 저장 요청이 잠금을 기다리지 않게 한다.
const purgeBatch = 1000

// 파일이 딸리지 않은 자료의 보관 기간. $1은 현재 시각이다.
var retentions = []struct{ table, expired string }{
	{"idempotency_keys", "created_at<$1::timestamptz-interval '14 days'"},
	{"outbox_jobs", "status='done' AND updated_at<$1::timestamptz-interval '7 days'"},
	{"plan_cards", "deleted_at<$1::timestamptz-interval '30 days'"},
	{"checklists", "deleted_at<$1::timestamptz-interval '30 days'"},
	{"receipts", "deleted_at<$1::timestamptz-interval '30 days'"},     // 스캔을 남기고 영수증만 지운 경우. 스캔은 TakeExpiredFiles가 지운다
	{"place_visits", "deleted_at<$1::timestamptz-interval '30 days'"}, // 평가와 메뉴도 함께 지워진다
	{"wish_places", "deleted_at<$1::timestamptz-interval '30 days'"},
	{"location_points", "recorded_at<$1::timestamptz-interval '30 days'"},
	{"notifications", "read_at<$1::timestamptz-interval '90 days'"},
	{"recommendations", "computed_at<$1::timestamptz-interval '90 days'"},
	{"area_weather", "on_date<($1::timestamptz-interval '400 days')::date"},
	{"budget_forecasts", "on_date<($1::timestamptz-interval '60 days')::date"},
	{"ledger_imports", "state='previewed' AND raw_expires_at<$1"}, // 확정하지 않은 명세서
}

// PurgeRows는 보관 기간이 지난 행을 지우고 표마다 지운 수를 반환한다. 한 표가 실패해도 나머지를 계속한다.
func (r System) PurgeRows(ctx context.Context, at time.Time) (map[string]int64, error) {
	removed := map[string]int64{}
	var failed []error
	for _, rule := range retentions {
		sql := "DELETE FROM " + rule.table + " WHERE ctid=ANY(ARRAY(SELECT ctid FROM " + rule.table +
			" WHERE " + rule.expired + " LIMIT $2)) AND " + rule.expired
		err := r.batches(func() (int64, error) {
			tag, err := r.db(ctx).Exec(ctx, sql, at, purgeBatch)
			removed[rule.table] += tag.RowsAffected()
			return tag.RowsAffected(), databaseError(err)
		})
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", rule.table, err))
		}
	}
	err := r.batches(func() (int64, error) {
		count, err := r.purgeChanges(ctx, at)
		removed["sync_changes"] += count
		return count, err
	})
	if err != nil {
		failed = append(failed, fmt.Errorf("sync_changes: %w", err))
	}
	err = r.batches(func() (int64, error) {
		count, err := r.purgeTransactions(ctx, at)
		removed["ledger_transactions"] += count
		return count, err
	})
	if err != nil {
		failed = append(failed, fmt.Errorf("ledger_transactions: %w", err))
	}
	// 결제 알림, 명세서, 메일의 원문만 비우고 읽은 결과는 남긴다. 결제와 메일의 기한은 거래를 확정할 때 정해진다.
	for _, raw := range []struct{ table, columns string }{
		{"ledger_captures", "raw_enc=NULL,raw_key_id=NULL"},
		{"ledger_imports", "raw_enc=NULL,raw_key_id=NULL,updated_at=now()"},
		{"mail_messages", "raw_enc=NULL,raw_key_id=NULL,subject_enc=NULL,updated_at=now()"},
	} {
		tag, err := r.db(ctx).Exec(ctx, "UPDATE "+raw.table+" SET "+raw.columns+" WHERE raw_enc IS NOT NULL AND raw_expires_at<$1", at)
		removed[raw.table+".raw_enc"] = tag.RowsAffected()
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", raw.table, databaseError(err)))
		}
	}
	return removed, errors.Join(failed...)
}

func (System) batches(run func() (int64, error)) error {
	for {
		if count, err := run(); err != nil || count < purgeBatch {
			return err
		}
	}
}

// purgeTransactions는 휴지통에서 30일이 지난 거래를 지운다.
//
// 옛 지출에서 옮긴 거래는 expenses의 행도 같은 트랜잭션에서 지운다. 남기면 다음 fx.fetch가 옮기지 않은 지출로 보고 거래를 다시 만든다.
// 지우는 거래를 환불한 거래는 연결만 끊고 남긴다. 정산한 뒤에 지운 거래는 다음 정산이 차액을 돌려줄 때까지 남긴다.
func (r System) purgeTransactions(ctx context.Context, at time.Time) (int64, error) {
	var count int64
	err := r.WithinTx(ctx, func(ctx context.Context) error {
		ids, err := collect(ctx, r.db(ctx), scanID, `SELECT t.id FROM ledger_transactions t
			WHERE t.deleted_at<$1::timestamptz-interval '30 days' AND NOT (t.visible_to IS NULL
				AND EXISTS (SELECT 1 FROM ledger_shares h WHERE h.transaction_id=t.id AND h.settled_minor_jpy<>0))
			ORDER BY t.id LIMIT $2 FOR UPDATE SKIP LOCKED`, at, purgeBatch)
		if err != nil || len(ids) == 0 {
			return err
		}
		for _, sql := range []string{
			`UPDATE ledger_transactions SET refund_of=NULL,version=version+1,updated_at=now()
				WHERE refund_of=ANY($1::uuid[]) AND id<>ALL($1::uuid[])`,
			`DELETE FROM expenses e USING ledger_transactions t WHERE t.id=ANY($1::uuid[]) AND e.id=t.legacy_expense_id`,
			`DELETE FROM ledger_transactions WHERE id=ANY($1::uuid[])`,
		} {
			if err := execute(ctx, r.db(ctx), sql, ids); err != nil {
				return err
			}
		}
		count = int64(len(ids))
		return nil
	})
	return count, err
}

// purgeChanges는 90일이 지난 변경 순번을 앞에서부터 지우고 sync_head.first_seq를 남은 첫 순번으로 옮긴다.
// 늦게 커밋한 변경은 순번과 시각의 순서가 다를 수 있다. 가운데를 지우면 커서가 변경을 놓치므로 남길 순번보다 앞만 지운다.
func (r System) purgeChanges(ctx context.Context, at time.Time) (int64, error) {
	var count int64
	err := r.WithinTx(ctx, func(ctx context.Context) error {
		tag, err := r.db(ctx).Exec(ctx, `DELETE FROM sync_changes WHERE seq IN (
			SELECT seq FROM sync_changes WHERE seq<coalesce(
				(SELECT min(seq) FROM sync_changes WHERE changed_at>=$1::timestamptz-interval '90 days'), 9223372036854775807)
			ORDER BY seq LIMIT $2)`, at, purgeBatch)
		if count = tag.RowsAffected(); err != nil || count == 0 {
			return databaseError(err)
		}
		// 저장 요청도 커밋 직전에 이 줄을 잠그므로 마지막에 잡는다. 잠근 뒤 새 문장으로 읽어야 방금 커밋한 순번이 보인다.
		var head int16
		if err := r.db(ctx).QueryRow(ctx, "SELECT id FROM sync_head FOR UPDATE").Scan(&head); err != nil {
			return databaseError(err)
		}
		return execute(ctx, r.db(ctx), `UPDATE sync_head SET first_seq=coalesce((SELECT min(seq) FROM sync_changes),last_seq+1)`)
	})
	return count, err
}

// PurgeTrips는 휴지통에서 30일이 지난 여행을 하나씩 지우고, 지운 수와 휴지통으로 옮긴 중복 사진을 반환한다.
//
// 여행을 지우면 사진은 여행 없는 사진이 된다. 같은 파일의 여행 없는 사진이 이미 있으면 media_items_daily_sha_uidx에
// 걸려 여행을 지울 수 없으므로, 중복 사진을 먼저 휴지통으로 옮긴다. 같은 내용의 파일은 먼저 있던 사진에 남는다.
func (r System) PurgeTrips(ctx context.Context, at time.Time) (int, []domain.ID, error) {
	trips, err := collect(ctx, r.db(ctx), scanID, "SELECT id FROM trips WHERE deleted_at<$1::timestamptz-interval '30 days' ORDER BY deleted_at,id", at)
	if err != nil {
		return 0, nil, err
	}
	removed := 0
	var duplicates []domain.ID
	var failed []error
	for _, trip := range trips {
		var moved []domain.ID
		err := r.WithinTx(ctx, func(ctx context.Context) error {
			// 목록을 읽은 뒤에 되살린 여행은 남긴다.
			if _, err := scanID(r.db(ctx).QueryRow(ctx, `SELECT id FROM trips
				WHERE id=$1 AND deleted_at<$2::timestamptz-interval '30 days' FOR UPDATE`, trip, at)); err != nil {
				return err
			}
			var err error
			moved, err = collect(ctx, r.db(ctx), scanID, `UPDATE media_items m SET deleted_at=now(),updated_at=now(),version=version+1
				WHERE trip_id=$1 AND deleted_at IS NULL AND EXISTS (SELECT 1 FROM media_items kept
					WHERE kept.trip_id IS NULL AND kept.deleted_at IS NULL AND kept.sha256_hex=m.sha256_hex)
				RETURNING id`, trip)
			if err != nil {
				return err
			}
			return deleteRow(ctx, r.db(ctx), "DELETE FROM trips WHERE id=$1", trip)
		})
		switch {
		case err == nil:
			removed++
			duplicates = append(duplicates, moved...)
		case !errors.Is(err, domain.ErrNotFound):
			failed = append(failed, fmt.Errorf("trip %s: %w", trip, err))
		}
	}
	return removed, duplicates, errors.Join(failed...)
}

func scanID(row scanner) (domain.ID, error) {
	var id domain.ID
	err := row.Scan(&id)
	return id, databaseError(err)
}

func scanKeys(row scanner) ([]string, error) {
	var keys []string
	err := row.Scan(&keys)
	return keys, databaseError(err)
}

// expiredUpload는 만료된 업로드의 조건이다. $1은 현재 시각이다.
// 합치는 중에 만료되면 그 요청이 끝날 때까지 한 시간을 더 기다린다. 합치는 요청은 길어도 몇 분 안에 끝난다.
const expiredUpload = `status<>'done' AND expires_at<$1::timestamptz-CASE WHEN status='completing' THEN interval '1 hour' ELSE interval '0' END`

func (r System) TakeExpiredMultiparts(ctx context.Context, at time.Time, limit int) ([]application.MultipartUpload, error) {
	return collect(ctx, r.db(ctx), func(row scanner) (application.MultipartUpload, error) {
		var upload application.MultipartUpload
		err := row.Scan(&upload.Key, &upload.UploadID)
		return upload, databaseError(err)
	}, `WITH expired AS (
			SELECT id,r2_key,r2_upload_id FROM media_uploads WHERE r2_upload_id IS NOT NULL AND `+expiredUpload+`
			ORDER BY expires_at LIMIT $2 FOR UPDATE SKIP LOCKED
		), detached AS (
			UPDATE media_uploads SET r2_upload_id=NULL,status='aborted' WHERE id IN (SELECT id FROM expired)
		)
		SELECT r2_key,r2_upload_id FROM expired`, at, limit)
}

// TakeExpiredFiles는 파일이 딸린 만료 자료를 종류마다 최대 limit행 지우고, 지운 행 수와 R2에서 지울 키를 반환한다.
// 같은 트랜잭션에서 파일 삭제 작업을 등록해야 파일이 남지 않는다.
func (r System) TakeExpiredFiles(ctx context.Context, at time.Time, limit int) (int, []string, error) {
	rows := 0
	var keys []string
	for _, sql := range []string{
		// 사진이 있어도 그 사진이 쓰지 않는 파일은 지운다. 재생본만 등록하고 원본을 끝내지 못한 동영상이 여기에 해당한다.
		// 배포 중에 3.3.0 서버가 확인한 업로드는 완료 기록이 없지만 사진이 원본으로 쓰고 있으므로 남는다.
		`WITH gone AS (
			DELETE FROM media_uploads WHERE id IN (
				SELECT id FROM media_uploads WHERE r2_upload_id IS NULL AND ` + expiredUpload + `
				ORDER BY expires_at LIMIT $2 FOR UPDATE SKIP LOCKED
			) RETURNING r2_key
		)
		SELECT CASE WHEN ` + pgmedia.ObjectReferenced("g.r2_key") + ` THEN '{}' ELSE ARRAY[g.r2_key] END FROM gone g`,
		`WITH gone AS (
			SELECT id,r2_original_key,r2_thumb_sm_key,r2_thumb_lg_key FROM media_items -- gitleaks:allow 열 이름
			WHERE deleted_at<$1::timestamptz-interval '30 days' ORDER BY deleted_at LIMIT $2 FOR UPDATE SKIP LOCKED
		), removed AS (
			DELETE FROM media_items WHERE id IN (SELECT id FROM gone)
		), uploads AS ( -- 남으면 같은 번호로 다시 올릴 수 없다.
			DELETE FROM media_uploads WHERE status='done' AND media_id IN (SELECT id FROM gone)
		)
		SELECT array_remove(ARRAY[g.r2_original_key,g.r2_thumb_sm_key,g.r2_thumb_lg_key]
			|| ARRAY(SELECT v.r2_key FROM media_variants v WHERE v.media_id=g.id), NULL) FROM gone g`,
		`WITH gone AS (
			DELETE FROM exports WHERE id IN (
				SELECT id FROM exports WHERE coalesce(expires_at,created_at+interval '7 days')<$1::timestamptz
				LIMIT $2 FOR UPDATE SKIP LOCKED
			) RETURNING r2_key
		)
		SELECT array_remove(ARRAY[r2_key], NULL) FROM gone`,
		// 휴지통의 스캔과 3일 안에 올리기를 마치지 못한 스캔이다. 영수증은 스캔과 함께 지워지므로 살아 있는 영수증이 있으면 남긴다.
		`WITH gone AS (
			SELECT s.id FROM receipt_scans s
			WHERE (s.deleted_at<$1::timestamptz-interval '30 days' OR (s.state='uploading' AND s.created_at<$1::timestamptz-interval '3 days'))
				AND NOT EXISTS (SELECT 1 FROM receipts p WHERE p.scan_id=s.id AND p.deleted_at IS NULL)
			ORDER BY s.created_at LIMIT $2 FOR UPDATE SKIP LOCKED
		), removed AS (
			DELETE FROM receipt_scans WHERE id IN (SELECT id FROM gone)
		)
		SELECT ARRAY(SELECT f.r2_key FROM receipt_files f WHERE f.scan_id=g.id) FROM gone g`,
	} {
		taken, err := collect(ctx, r.db(ctx), scanKeys, sql, at, limit)
		if err != nil {
			return 0, nil, err
		}
		rows += len(taken)
		keys = append(keys, slices.Concat(taken...)...)
	}
	slices.Sort(keys)
	return rows, slices.Compact(keys), nil
}

// ListOriginals는 R2에 원본이 있고 휴지통에 없는 사진과 동영상을 반환한다.
// SHA-256이 다르다고 확인한 원본을 넣으면 NAS의 사본을 대조할 때마다 실패하므로 뺀다.
func (r System) ListOriginals(ctx context.Context) ([]application.OriginalFile, error) {
	return collect(ctx, r.db(ctx), func(row scanner) (application.OriginalFile, error) {
		var f application.OriginalFile
		err := row.Scan(&f.Key, &f.SHA256Hex, &f.ByteSize, &f.MediaID)
		return f, databaseError(err)
	}, `SELECT r2_original_key,sha256_hex,byte_size,id FROM media_items
		WHERE deleted_at IS NULL AND original_state='stored' AND processing_status<>'failed' ORDER BY id`)
}

// FirstUnconvertedExpense는 새 가계부로 옮기지 못한 지출의 가장 이른 현지 날짜이다. 없으면 nil이다.
func (r System) FirstUnconvertedExpense(ctx context.Context) (*time.Time, error) {
	var first *time.Time
	err := r.db(ctx).QueryRow(ctx, `SELECT min((e.spent_at AT TIME ZONE t.timezone)::date) FROM expenses e JOIN trips t ON t.id=e.trip_id
		WHERE NOT EXISTS (SELECT 1 FROM ledger_transactions l WHERE l.legacy_expense_id=e.id)`).Scan(&first)
	return first, databaseError(err)
}

func (r System) SaveRates(ctx context.Context, rates []application.FXRate) error {
	dates := make([]time.Time, len(rates))
	bases, quotes, sources, values := make([]string, len(rates)), make([]string, len(rates)), make([]string, len(rates)), make([]string, len(rates))
	for i, rate := range rates {
		dates[i], bases[i], quotes[i], sources[i], values[i] = rate.Date, rate.Base, rate.Quote, rate.Source, rate.Rate
	}
	return execute(ctx, r.db(ctx), `INSERT INTO fx_rates (rate_date,base,quote,source,rate)
		SELECT DISTINCT ON (d,b,q,s) d,b,q,s,v::numeric FROM unnest($1::date[],$2::text[],$3::text[],$4::text[],$5::text[]) AS t(d,b,q,s,v)
		ON CONFLICT (base,quote,source,rate_date) DO UPDATE SET rate=excluded.rate,fetched_at=now()`, dates, bases, quotes, sources, values)
}

// BackfillExpenses는 환율이 없어 미룬 지출을 새 가계부로 옮기고 옮긴 수를 반환한다. 이미 옮긴 지출은 건너뛴다.
func (r System) BackfillExpenses(ctx context.Context) (int, error) {
	var moved int
	err := r.db(ctx).QueryRow(ctx, "SELECT journey_backfill_expenses()").Scan(&moved)
	return moved, databaseError(err)
}
