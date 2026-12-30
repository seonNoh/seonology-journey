// Package syncer는 기기가 자기 사본을 서버와 맞추는 데 쓰는 변경 목록과 변경 신호를 제공한다.
//
// 변경 순번과 journey_sync 알림은 DB 트리거가 커밋 직전에 만든다. 이 패키지는 읽기만 한다.
package syncer

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// Entity는 sync_changes.entity에 기록되는 항목 종류이다.
type Entity string

const (
	Trip              Entity = "trip"
	TripDay           Entity = "trip_day"
	PlanCard          Entity = "plan_card"
	Checklist         Entity = "checklist"
	ChecklistTemplate Entity = "checklist_template"
	Media             Entity = "media"
	UserSettings      Entity = "user_settings"
	Notification      Entity = "notification"
)

// entities는 읽기 함수가 있는 항목 종류이며 처음 받기의 순서이다.
// 처음 받기의 커서가 이 목록의 번호를 담으므로 새 종류는 끝에만 추가한다.
var entities = []Entity{Trip, TripDay, PlanCard, Checklist, ChecklistTemplate, Media, UserSettings, Notification}

// Entities는 읽기 함수가 있는 항목 종류를 처음 받기의 순서대로 반환한다.
func Entities() []Entity { return slices.Clone(entities) }

const (
	// MaxLimit은 한 쪽의 최대 건수이며 기본값이다.
	MaxLimit = 500

	// FromStart와 FromNow는 커서가 없는 요청의 시작 위치이다.
	FromStart = "start"
	FromNow   = "now"

	signedURLTTL = 15 * time.Minute
)

// Key는 항목 하나를 가리킨다. user_settings의 ID는 UUID가 아닌 사용자 식별자이다.
type Key struct {
	Entity Entity
	ID     string
}

// Item은 항목의 현재 행이다. Data의 형식은 다음과 같다.
//
//	trip domain.Trip, trip_day domain.TripDay, plan_card domain.PlanCard, checklist domain.Checklist,
//	checklist_template Template, media ports.MediaView, user_settings Settings, notification Notice
type Item struct {
	Version int
	Data    any
}

// Template은 준비물 틀이다.
type Template struct {
	ID      domain.ID
	Name    string
	Items   []TemplateItem
	Season  *string
	Version int
}

// TemplateItem은 준비물 틀의 항목이다. 저장할 때의 묶음 이름은 group이다.
type TemplateItem struct {
	Group domain.ChecklistGroup `json:"group"`
	Title string                `json:"title"`
}

// Settings는 저장된 사용자 설정이다. Values에는 사용자가 바꾼 칸만 있을 수 있다.
type Settings struct {
	Values  json.RawMessage
	Version int
}

// Notice는 알림함의 알림이다.
type Notice struct {
	ID        domain.ID
	Kind      string
	Params    map[string]string
	Link      *string
	CreatedAt time.Time
	ReadAt    *time.Time
	Version   int
}

// Op는 기기가 할 일이다.
type Op string

const (
	Upsert Op = "upsert"
	Delete Op = "delete"
)

// Change는 기기에 보내는 변경 하나이다. Delete에는 Data가 없다.
type Change struct {
	Key
	Op      Op
	Version *int
	Data    any
}

// Page는 변경 한 쪽과 다음 요청의 커서이다.
type Page struct {
	Changes    []Change
	NextCursor string
	HasMore    bool
}

// Head는 보관 중인 순번의 범위이다. 변경이 하나도 남지 않았으면 First는 Last+1이다.
type Head struct {
	First int64
	Last  int64
}

// expired는 seq 뒤의 변경이 지워졌거나 seq가 이 DB에서 나온 순번이 아니면 true이다.
// seq가 First-1이면 First부터 모두 남아 있으므로 이어서 받을 수 있다.
// DB를 백업에서 되돌리면 기기의 커서가 Last보다 커지는데, 그대로 두면 다시 매긴 순번의 변경을 받지 못한다.
func (h Head) expired(seq int64) bool { return seq < h.First-1 || seq > h.Last }

// LogEntry는 sync_changes의 한 줄이다.
type LogEntry struct {
	Key
	Seq     int64
	Version *int
}

// LogPage는 순번 순서로 읽은 한 쪽이다. 같은 항목은 이 쪽의 마지막 줄만 있다.
type LogPage struct {
	Head    Head
	Entries []LogEntry
	// LastSeq는 같은 항목을 합치기 전에 읽은 마지막 순번이다. 읽은 줄이 없으면 0이다.
	LastSeq int64
	HasMore bool
}

// Repository는 변경 순번과 항목의 현재 행을 읽는다. 모든 조회는 userSub가 볼 수 있는 행만 반환한다.
type Repository interface {
	Head(ctx context.Context) (Head, error)
	// Log는 after보다 큰 순번을 limit줄까지 읽는다. Head는 같은 스냅샷의 값이다.
	Log(ctx context.Context, userSub string, after int64, limit int) (LogPage, error)
	// Keys는 Head를 먼저 읽고, order의 순서대로 살아 있는 항목의 키를 limit개까지 읽는다.
	// 첫 종류는 afterID보다 큰 키부터 읽으며 afterID가 비어 있으면 처음부터 읽는다.
	Keys(ctx context.Context, userSub string, order []Entity, afterID string, limit int) (Head, []Key, error)
	// Items는 현재 행을 읽는다. 없거나, 휴지통에 있거나, 볼 수 없는 항목은 결과에 없다.
	Items(ctx context.Context, userSub string, keys []Key) (map[Key]Item, error)
}

// Signer는 사진의 조회 주소를 만든다.
type Signer interface {
	PresignDownload(ctx context.Context, key string, ttl time.Duration) (ports.SignedURL, error)
}

// Service는 변경 목록을 만들고 연결이 끊긴 휴대폰에 보낼 신호를 등록한다.
type Service struct {
	Repository Repository
	// Storage가 nil이면 사진의 주소를 비워 보낸다.
	Storage Signer

	// Phones, Jobs, Sender는 휴대폰 신호에 쓴다. 하나라도 nil이면 신호를 등록하지 않는다.
	Phones PhoneRepository
	Jobs   kit.JobQueue
	Sender PushSender

	now          func() time.Time
	queuedWindow atomic.Int64
}

// LastSeq는 마지막 변경 순번이다.
func (s *Service) LastSeq(ctx context.Context) (int64, error) {
	head, err := s.Repository.Head(ctx)
	return head.Last, err
}

// ListChanges는 cursor 뒤의 변경을 반환한다. limit이 nil이면 MaxLimit이다.
//
// cursor가 비어 있으면 from을 본다. FromNow는 현재 커서만, FromStart와 빈 값은 전체 자료를 처음부터 보낸다.
// 보관 기간이 지난 커서에는 domain.ErrCursorExpired를 반환한다.
func (s *Service) ListChanges(ctx context.Context, userSub, cursor, from string, limit *int) (Page, error) {
	size := MaxLimit
	if limit != nil {
		size = *limit
	}
	if userSub == "" || size < 1 || size > MaxLimit {
		return Page{}, fmt.Errorf("%w: 쪽 크기", domain.ErrValidation)
	}
	if from != "" && from != FromStart && from != FromNow {
		return Page{}, fmt.Errorf("%w: from", domain.ErrValidation)
	}
	if cursor != "" {
		position, err := decodeCursor(cursor)
		if err != nil {
			return Page{}, err
		}
		if position.Mode == modeSeq {
			return s.changesAfter(ctx, userSub, position.Seq, size)
		}
		return s.initial(ctx, userSub, &position, size)
	}
	if from == FromNow {
		head, err := s.Repository.Head(ctx)
		if err != nil {
			return Page{}, err
		}
		return Page{Changes: []Change{}, NextCursor: position{Mode: modeSeq, Seq: head.Last}.encode()}, nil
	}
	return s.initial(ctx, userSub, nil, size)
}

// initial은 전체 자료를 종류 순서대로 나눠 보낸다. at이 nil이면 첫 쪽이다.
//
// 첫 쪽에서 자료보다 먼저 읽은 순번을 마지막 쪽의 커서로 준다. 받는 동안 저장된 변경은 그 순번보다 뒤에 있으므로,
// 이미 지나간 항목이 바뀌었어도 다음 요청에서 다시 온다.
func (s *Service) initial(ctx context.Context, userSub string, at *position, limit int) (Page, error) {
	first, after := 0, ""
	if at != nil {
		first, after = at.EntityIndex, at.LastID
	}
	head, keys, err := s.Repository.Keys(ctx, userSub, entities[first:], after, limit+1)
	if err != nil {
		return Page{}, err
	}
	snapshot := head.Last
	if at != nil {
		snapshot = at.Seq
		if head.expired(snapshot) {
			return Page{}, domain.ErrCursorExpired
		}
	}
	page := Page{NextCursor: position{Mode: modeSeq, Seq: snapshot}.encode()}
	if len(keys) > limit {
		keys = keys[:limit]
		last := keys[limit-1]
		page.HasMore = true
		page.NextCursor = position{Mode: modeInitial, Seq: snapshot,
			EntityIndex: slices.Index(entities, last.Entity), LastID: last.ID}.encode()
	}
	items, err := s.items(ctx, userSub, keys)
	if err != nil {
		return Page{}, err
	}
	page.Changes = make([]Change, 0, len(keys))
	for _, key := range keys {
		// 키를 읽은 뒤에 지워진 항목은 기기에 보낸 적이 없고, 그 삭제는 snapshot 뒤의 변경으로 간다.
		if item, ok := items[key]; ok {
			page.Changes = append(page.Changes, Change{Key: key, Op: Upsert, Version: &item.Version, Data: item.Data})
		}
	}
	return page, nil
}

// changesAfter는 순번이 after보다 큰 변경을 보낸다. 본문은 기록 당시가 아니라 현재 행에서 읽는다.
func (s *Service) changesAfter(ctx context.Context, userSub string, after int64, limit int) (Page, error) {
	log, err := s.Repository.Log(ctx, userSub, after, limit)
	if err != nil {
		return Page{}, err
	}
	if log.Head.expired(after) {
		return Page{}, domain.ErrCursorExpired
	}
	// 읽을 줄이 더 없으면 같은 스냅샷의 마지막 순번까지 넘긴다. 뒤에 남은 것은 상대만 보는 변경이며,
	// 커서를 그 앞에 두면 상대의 변경만 이어지는 동안 보관 기간이 지나 처음부터 다시 받게 된다.
	next := log.Head.Last
	if log.HasMore {
		next = log.LastSeq
	}
	page := Page{HasMore: log.HasMore, NextCursor: position{Mode: modeSeq, Seq: next}.encode()}

	// 읽기 함수가 아직 없는 종류는 보내지 않는다. 커서는 원래 줄로 계산했으므로 그대로 넘어간다.
	entries := slices.DeleteFunc(log.Entries, func(entry LogEntry) bool { return !slices.Contains(entities, entry.Entity) })
	keys := make([]Key, 0, len(entries))
	for _, entry := range entries {
		keys = append(keys, entry.Key)
	}
	items, err := s.items(ctx, userSub, keys)
	if err != nil {
		return Page{}, err
	}
	page.Changes = make([]Change, 0, len(entries))
	for _, entry := range entries {
		change := Change{Key: entry.Key, Op: Delete, Version: entry.Version}
		if item, ok := items[entry.Key]; ok {
			change.Op, change.Version, change.Data = Upsert, &item.Version, item.Data
		}
		page.Changes = append(page.Changes, change)
	}
	return page, nil
}

func (s *Service) items(ctx context.Context, userSub string, keys []Key) (map[Key]Item, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	items, err := s.Repository.Items(ctx, userSub, keys)
	if err != nil {
		return nil, err
	}
	signer := s.Storage
	for _, key := range keys {
		item, ok := items[key]
		if !ok || key.Entity != Media {
			continue
		}
		media, ok := item.Data.(domain.MediaItem)
		if !ok {
			return nil, fmt.Errorf("media item has type %T", item.Data)
		}
		view := ports.MediaView{Versioned: ports.Versioned[domain.MediaItem]{Value: media, Version: media.Version}}
		if signer != nil && !sign(ctx, signer, &view) {
			signer = nil // 저장소를 쓸 수 없으면 나머지 사진에도 묻지 않는다.
		}
		item.Data = view
		items[key] = item
	}
	return items, nil
}

// sign은 사진의 조회 주소를 채운다. 주소는 선택 값이라 만들지 못해도 다른 변경까지 막지 않는다.
func sign(ctx context.Context, signer Signer, view *ports.MediaView) bool {
	for _, target := range []struct {
		key *string
		url **string
	}{
		{&view.Value.R2OriginalKey, &view.OriginalURL},
		{view.Value.R2ThumbSMKey, &view.ThumbSMURL},
		{view.Value.R2ThumbLGKey, &view.ThumbLGURL},
	} {
		if target.key == nil || *target.key == "" {
			continue
		}
		signed, err := signer.PresignDownload(ctx, *target.key, signedURLTTL)
		if err != nil {
			return false
		}
		*target.url = &signed.URL
	}
	return true
}
