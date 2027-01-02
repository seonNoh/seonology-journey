package media

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	// BackupMarkerKey는 NAS 복사를 끝낸 작업이 쓰는 파일이다. 내용은 그 복사를 시작한 시각(RFC 3339) 한 줄이다.
	BackupMarkerKey = "backup/last_success"

	backupMarkerTTL     = 10 * time.Minute
	backupMarkerRetry   = time.Minute
	backupMarkerTimeout = 3 * time.Second
	backupMarkerBytes   = 64
)

var errBackupMarkerFuture = errors.New("backup marker is in the future")

// backupMarker는 마지막으로 성공한 복사의 시작 시각을 기억한다.
type backupMarker struct {
	mu      sync.Mutex
	started *time.Time
	next    time.Time
}

// backedUpAt은 복사를 시작하기 전에 저장과 대조를 마친 원본에만 그 시작 시각을 반환한다.
// 휴대폰은 이 값을 보고 원본을 지우므로 확실하지 않으면 nil이다.
func (l *Library) backedUpAt(ctx context.Context, verified *time.Time) *time.Time {
	if verified == nil {
		return nil
	}
	started := l.backupStarted(ctx)
	if started == nil || !verified.Before(*started) {
		return nil
	}
	return started
}

// backupStarted는 읽지 못하면 앞서 읽은 값을 쓴다. 오래된 값은 복사한 원본을 덜 표시할 뿐 잘못 표시하지 않는다.
func (l *Library) backupStarted(ctx context.Context) *time.Time {
	l.backup.mu.Lock()
	defer l.backup.mu.Unlock()
	now := l.Now()
	if now.Before(l.backup.next) {
		return l.backup.started
	}
	// 먼저 끊긴 요청이 다른 요청의 값까지 비우지 않게 한다.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), backupMarkerTimeout)
	defer cancel()
	raw, err := l.Storage.GetObjectBytes(ctx, BackupMarkerKey, &ports.ByteRange{Start: 0, End: backupMarkerBytes - 1})
	var started time.Time
	if err == nil {
		started, err = time.Parse(time.RFC3339, strings.TrimSpace(string(raw)))
	}
	// 복사를 끝낸 뒤에 시작 시각을 쓰므로 정상인 표식은 늘 과거이다. 그래서 시계 오차도 허용하지 않는다.
	if err == nil && started.After(now) {
		err = errBackupMarkerFuture
	}
	switch {
	case errors.Is(err, domain.ErrNotFound):
		l.backup.started, l.backup.next = nil, now.Add(backupMarkerTTL)
	case err != nil:
		l.backup.next = now.Add(backupMarkerRetry)
		l.Log.WarnContext(ctx, "backup marker unavailable", "error", err)
	default:
		l.backup.started, l.backup.next = &started, now.Add(backupMarkerTTL)
	}
	return l.backup.started
}
