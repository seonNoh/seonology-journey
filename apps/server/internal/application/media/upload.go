package media

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	mediafile "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// PlaybackLocation은 재생본을 완료할 때 확인한 촬영 위치의 유무이다. 공유 화면에는 LocationNone인 재생본만 보낸다.
type PlaybackLocation string

const (
	LocationNone    PlaybackLocation = "none"
	LocationPresent PlaybackLocation = "present"
	// LocationUnknown은 동영상의 구조를 읽지 못해 위치가 없다고 확인하지 못한 경우이다.
	LocationUnknown PlaybackLocation = "unknown"
)

// UploadExtra는 UploadMetadata와 함께 media_uploads.metadata에 저장하는 서버의 기록이다.
type UploadExtra struct {
	// OriginalSkipped는 원본을 보내지 않기로 한 동영상이다.
	OriginalSkipped bool `json:"original_skipped,omitempty"`
	// RequestedMediaID는 처리에 실패한 같은 사진이 있어 그 번호로 바꿔 받을 때, 요청에 적혀 있던 번호이다.
	RequestedMediaID *domain.ID `json:"requested_media_id,omitempty"`
	// CompletingAt은 완료를 시작한 시각이다. completeLease가 지나면 멈춘 것으로 보고 다른 요청이 이어 간다.
	CompletingAt     *time.Time       `json:"completing_at,omitempty"`
	PlaybackLocation PlaybackLocation `json:"playback_location,omitempty"`
}

type UploadRecord struct {
	Upload
	Extra UploadExtra
}

// sameFile은 같은 번호로 다시 온 요청이 같은 파일인지 확인한다. 촬영 정보와 OriginalSkipped는 바뀔 수 있다.
func (r UploadRecord) sameFile(in UploadInput) bool {
	requested := r.MediaID
	if r.Extra.RequestedMediaID != nil {
		requested = *r.Extra.RequestedMediaID
	}
	sameTrip := r.TripID == nil && in.TripID == nil || r.TripID != nil && in.TripID != nil && *r.TripID == *in.TripID
	return (in.MediaID == requested || in.MediaID == r.MediaID) && sameTrip && r.Role == in.Role && r.MIMEType == in.MIMEType &&
		r.ByteSize == in.ByteSize && r.SHA256Hex == in.SHA256Hex
}

// active는 아직 보내거나 완료하는 중인 업로드이다.
func (r UploadRecord) active(now time.Time) bool {
	return (r.Status == UploadOpen || r.Status == UploadCompleting) && now.Before(r.ExpiresAt)
}

// UploadStore의 함수는 LockMedia를 부른 트랜잭션 안에서 쓴다. GetUpload만 밖에서도 부른다.
type UploadStore interface {
	// LockMedia는 트랜잭션이 끝날 때까지 같은 사진의 업로드를 차례로 처리하게 한다. 사진이 아직 없어도 된다.
	LockMedia(ctx context.Context, id domain.ID) error
	HasTrip(ctx context.Context, id domain.ID) (bool, error)

	GetUpload(ctx context.Context, id domain.ID) (UploadRecord, error)
	FindUpload(ctx context.Context, mediaID domain.ID, role UploadRole) (UploadRecord, error)
	// SaveUpload는 같은 번호가 있으면 덮어쓴다.
	SaveUpload(ctx context.Context, record UploadRecord) error
	DeleteUpload(ctx context.Context, id domain.ID) error

	// GetItem과 FindSameItem은 휴지통의 사진도 반환한다. FindSameItem은 휴지통에 없는 사진을 먼저 고른다.
	GetItem(ctx context.Context, id domain.ID) (domain.MediaItem, error)
	FindSameItem(ctx context.Context, tripID *domain.ID, sha256Hex string) (domain.MediaItem, error)
	// CreateItem은 같은 여행에 같은 파일이 있으면 저장하지 않고 false를 반환한다.
	CreateItem(ctx context.Context, item domain.MediaItem) (bool, error)
	RestoreItem(ctx context.Context, id domain.ID) error
	SetOriginalState(ctx context.Context, id domain.ID, state domain.OriginalState) error
	// StoreOriginal은 이미 있는 사진에 원본을 등록한다. 비어 있는 촬영 정보만 채운다.
	StoreOriginal(ctx context.Context, item domain.MediaItem) error
	HasVariant(ctx context.Context, id domain.ID, kind domain.VariantKind) (bool, error)
	// SaveVariant는 파생 파일을 등록하고 사진의 버전을 올린다.
	SaveVariant(ctx context.Context, id domain.ID, variant domain.MediaVariant) error
}

const (
	// completeLease 동안은 다른 완료 요청을 거절한다. 그 뒤에 겹쳐 실행되어도 한 번만 저장된다.
	completeLease   = time.Minute
	completeTimeout = 6 * time.Minute
	// closedRetention은 취소한 업로드의 행을 남기는 기간이다. 발급한 주소가 모두 만료된 뒤에 system.cleanup이 행과 파일을 지운다.
	closedRetention = PartURLTTL + 5*time.Minute
	maxUploadText   = 1024
	uploadDeleteJob = "media.delete_objects"
)

// Uploads는 /uploads를 처리한다. 저장소는 항상 트랜잭션 밖에서 부른다.
type Uploads struct {
	Tx      ports.TxManager
	Store   UploadStore
	Jobs    kit.JobQueue
	Storage ports.MediaStoragePort
	Details DetailReader
	// MIMETypes는 JOURNEY_UPLOAD_MIME_TYPES이다. 비어 있으면 모두 거절하고, 사진과 동영상이 아닌 형식은 들어 있어도 거절한다.
	MIMETypes map[string]bool
	// VideoLimit은 JOURNEY_MAX_MEDIA_BYTES이다.
	VideoLimit int64
	Log        *slog.Logger
	// Now가 nil이면 time.Now이다.
	Now func() time.Time
}

var _ UploadUseCases = (*Uploads)(nil)

func (s *Uploads) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Uploads) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

func uploadInvalid(reason string) error { return fmt.Errorf("%w: %s", domain.ErrValidation, reason) }

func (s *Uploads) checkInput(in *UploadInput) error {
	format := mediafile.Format(in.MIMEType)
	if !in.ID.Valid() || !in.MediaID.Valid() || in.TripID != nil && !in.TripID.Valid() || !in.Role.Valid() {
		return uploadInvalid("업로드 번호와 종류")
	}
	if format.Kind() == "" || !s.MIMETypes[in.MIMEType] {
		return uploadInvalid("파일 형식")
	}
	if err := mediafile.CheckSize(format, in.ByteSize, s.VideoLimit); err != nil {
		return uploadInvalid(err.Error())
	}
	switch in.Role {
	case RolePlayback, RolePreview, RoleMotion:
		if format != mediafile.MP4 {
			return uploadInvalid("재생본의 형식")
		}
	case RolePoster:
		if format != mediafile.JPEG && format != mediafile.WebP {
			return uploadInvalid("포스터의 형식")
		}
	}
	if in.OriginalSkipped && (in.Role != RoleOriginal || format.Kind() != mediafile.Video) {
		return uploadInvalid("original_skipped는 동영상의 원본에만 쓴다")
	}
	if hash, err := hex.DecodeString(in.SHA256Hex); err != nil || len(hash) != 32 || strings.ToLower(in.SHA256Hex) != in.SHA256Hex {
		return uploadInvalid("SHA-256")
	}
	return checkUploadMetadata(&in.Metadata)
}

func checkUploadMetadata(m *UploadMetadata) error {
	for _, text := range []*string{m.OriginalName, m.CameraMakeModel} {
		if text != nil && (len(*text) > maxUploadText || strings.ContainsRune(*text, 0)) {
			return uploadInvalid("글자 값")
		}
	}
	for _, size := range []*int{m.WidthPx, m.HeightPx} {
		if size != nil && (*size < 1 || *size > math.MaxInt32) {
			return uploadInvalid("크기")
		}
	}
	if m.DurationMs != nil && (*m.DurationMs < 0 || *m.DurationMs > math.MaxInt32) {
		return uploadInvalid("길이")
	}
	if m.Location != nil && !m.Location.Valid() {
		return uploadInvalid("위치")
	}
	if m.FaceScore != nil && !(*m.FaceScore >= 0 && *m.FaceScore <= 1) { // NaN도 거절한다.
		return uploadInvalid("얼굴 점수")
	}
	// 기기가 서버에 없는 시간대 이름을 보내도 올릴 수 있어야 한다. 시간대는 media.process가 위치와 여행으로 다시 정한다.
	if m.TakenTZ != nil {
		if _, ok := mediafile.Zone(*m.TakenTZ); !ok {
			m.TakenTZ = nil
		}
	}
	return nil
}

func uploadKey(mediaID domain.ID, role UploadRole, format mediafile.Format) string {
	if kind, ok := role.Variant(); ok {
		return VariantKey(mediaID, kind, format)
	}
	return OriginalKey(mediaID, format)
}

func (s *Uploads) newRecord(userSub string, in UploadInput, now time.Time) UploadRecord {
	record := UploadRecord{Upload: Upload{ID: in.ID, MediaID: in.MediaID, Role: in.Role, TripID: in.TripID,
		R2Key:    uploadKey(in.MediaID, in.Role, mediafile.Format(in.MIMEType)),
		MIMEType: in.MIMEType, ByteSize: in.ByteSize, SHA256Hex: in.SHA256Hex, Metadata: in.Metadata, Status: UploadOpen,
		CreatedBy: userSub, CreatedAt: now, ExpiresAt: now.Add(UploadRetention)}}
	if in.OriginalSkipped {
		record.Extra.OriginalSkipped, record.Status = true, UploadDone
	} else if in.ByteSize > PartSize {
		size := PartSize
		record.PartSize = &size
	}
	return record
}

// staleMultipart는 더 쓰지 않아 저장소에서 취소할 조각 전송이다.
type staleMultipart struct{ key, uploadID string }

// uploadRegistration은 CreateUpload의 트랜잭션이 정한 결과이다.
type uploadRegistration struct {
	record UploadRecord
	// existing이 있으면 보낼 필요가 없다.
	existing *domain.ID
	stale    []staleMultipart
}

func (r *uploadRegistration) discard(record UploadRecord) {
	if record.R2UploadID != nil && record.Status != UploadDone {
		r.stale = append(r.stale, staleMultipart{record.R2Key, *record.R2UploadID})
	}
}

func (s *Uploads) CreateUpload(ctx context.Context, userSub string, in UploadInput) (UploadView, error) {
	if err := s.checkInput(&in); err != nil {
		return UploadView{}, err
	}
	var result uploadRegistration
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if in.TripID != nil {
			if found, err := s.Store.HasTrip(ctx, *in.TripID); err != nil {
				return err
			} else if !found {
				return uploadInvalid("여행")
			}
		}
		if err := s.Store.LockMedia(ctx, in.MediaID); err != nil {
			return err
		}
		var err error
		result, err = s.register(ctx, userSub, in)
		return err
	})
	if errors.Is(err, domain.ErrAlreadyExists) { // 다른 사진의 요청이 같은 번호를 동시에 썼다.
		err = domain.ErrConflict
	}
	if err != nil {
		return UploadView{}, err
	}
	s.abortStale(ctx, result.stale)
	if result.existing != nil {
		record := result.record
		record.MediaID, record.Status = *result.existing, UploadDone
		return UploadView{Upload: record.Upload, ExistingMediaID: result.existing}, nil
	}
	return s.open(ctx, result.record)
}

func (s *Uploads) register(ctx context.Context, userSub string, in UploadInput) (uploadRegistration, error) {
	now := s.now()
	result := uploadRegistration{record: s.newRecord(userSub, in, now)}
	current, err := s.Store.GetUpload(ctx, in.ID)
	repeated := err == nil
	switch {
	case repeated:
		if current.CreatedBy != userSub || !current.sameFile(in) {
			return result, domain.ErrConflict
		}
		if current.MediaID != in.MediaID {
			if err := s.Store.LockMedia(ctx, current.MediaID); err != nil {
				return result, err
			}
		}
		result.record.CreatedAt = current.CreatedAt
		result.record.assign(current.MediaID, in.MediaID)
	case !errors.Is(err, domain.ErrNotFound):
		return result, err
	}
	if in.Role == RoleOriginal {
		err = s.registerOriginal(ctx, in, repeated, &result)
	} else {
		err = s.registerVariant(ctx, &result)
	}
	if err != nil {
		return result, err
	}

	if !repeated {
		current, err = s.Store.FindUpload(ctx, result.record.MediaID, in.Role)
		if errors.Is(err, domain.ErrNotFound) {
			if result.existing != nil {
				return result, nil
			}
			return result, s.Store.SaveUpload(ctx, result.record)
		}
		if err != nil {
			return result, err
		}
		if result.existing != nil {
			return result, nil
		}
		if current.active(now) {
			return result, domain.ErrConflict // 다른 기기가 같은 파일을 보내는 중이다.
		}
		result.discard(current)
		if err := s.replace(ctx, current, result.record); err != nil {
			return result, err
		}
		return result, s.Store.SaveUpload(ctx, result.record)
	}

	if result.existing != nil {
		if current.Status != UploadDone { // 보내는 사이에 다른 기기가 같은 파일을 먼저 올렸다.
			result.discard(current)
			current.Status, current.ExpiresAt = UploadAborted, now.Add(closedRetention)
			return result, s.Store.SaveUpload(ctx, current)
		}
		return result, nil
	}
	if current.active(now) && !in.OriginalSkipped {
		current.Metadata = in.Metadata
		result.record = current
		return result, s.Store.SaveUpload(ctx, current)
	}
	result.discard(current)
	return result, s.Store.SaveUpload(ctx, result.record)
}

// assign은 파일을 받을 사진 번호를 바꾼다.
func (r *UploadRecord) assign(mediaID, requested domain.ID) {
	if mediaID == requested {
		return
	}
	r.MediaID, r.R2Key, r.Extra.RequestedMediaID = mediaID, uploadKey(mediaID, r.Role, mediafile.Format(r.MIMEType)), &requested
}

// replace는 같은 사진, 같은 종류의 끝난 업로드를 새 번호로 바꾸려고 앞의 행을 지운다.
func (s *Uploads) replace(ctx context.Context, old, next UploadRecord) error {
	// 완료한 파일은 사진이 쓰고 있을 수 있다. 새 원본을 완료할 때 정리한다.
	if old.Status != UploadDone && old.R2Key != next.R2Key {
		if err := s.deleteLater(ctx, old.R2Key); err != nil {
			return err
		}
	}
	return s.Store.DeleteUpload(ctx, old.ID)
}

// enqueue는 작업을 반드시 등록한다. 같은 번호로 다시 올리면 앞 업로드의 작업 키가 7일 동안 남아 있으므로 새 번호를 쓴다.
func (s *Uploads) enqueue(ctx context.Context, cause domain.ID, job func(cause domain.ID) kit.Job) error {
	added, err := s.Jobs.EnqueueJob(ctx, job(cause))
	if err != nil || added {
		return err
	}
	again, err := uuid.NewV7()
	if err != nil {
		return err
	}
	_, err = s.Jobs.EnqueueJob(ctx, job(domain.ID(again)))
	return err
}

// deleteLater는 아무도 쓰지 않게 된 파일을 지우는 작업을 등록한다.
func (s *Uploads) deleteLater(ctx context.Context, key string) error {
	_, err := s.Jobs.EnqueueJob(ctx, kit.Job{Type: uploadDeleteJob, Payload: []string{key}})
	return err
}

func (s *Uploads) registerOriginal(ctx context.Context, in UploadInput, repeated bool, result *uploadRegistration) error {
	record := &result.record
	item, err := s.Store.GetItem(ctx, record.MediaID)
	if errors.Is(err, domain.ErrNotFound) {
		item, err = s.Store.FindSameItem(ctx, in.TripID, in.SHA256Hex)
		if errors.Is(err, domain.ErrNotFound) {
			return nil
		}
		if err == nil && item.ProcessingStatus == domain.ProcessingFailed {
			// 실패한 사진이 같은 파일의 자리를 차지하므로 그 번호로 다시 받는다.
			if err := s.Store.LockMedia(ctx, item.ID); err != nil {
				return err
			}
			record.assign(item.ID, in.MediaID)
		}
	}
	if err != nil {
		return err
	}
	failed := item.ProcessingStatus == domain.ProcessingFailed
	if !failed && item.SHA256Hex != in.SHA256Hex {
		return domain.ErrConflict
	}
	// 앞서 보내던 기기가 다시 부른 것은 되살릴 이유가 아니다. 그사이에 사용자가 지웠을 수 있다.
	if item.DeletedAt != nil && !repeated {
		if err := s.restore(ctx, item); err != nil {
			return err
		}
	}
	waiting := item.OriginalState == domain.OriginalPending || item.OriginalState == domain.OriginalSkipped
	if !failed && (item.ID != record.MediaID || !waiting) {
		result.existing = &item.ID
		return nil
	}
	state := domain.OriginalPending
	if in.OriginalSkipped {
		state = domain.OriginalSkipped
	}
	if waiting && item.OriginalState != state {
		return s.Store.SetOriginalState(ctx, item.ID, state)
	}
	return nil
}

func (s *Uploads) restore(ctx context.Context, item domain.MediaItem) error {
	if err := s.Store.RestoreItem(ctx, item.ID); err != nil {
		return err
	}
	return EnqueueRestored(ctx, s.Jobs, item, s.now())
}

func (s *Uploads) registerVariant(ctx context.Context, result *uploadRegistration) error {
	record := &result.record
	item, err := s.Store.GetItem(ctx, record.MediaID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil // 원본 정보가 있는지는 완료할 때 확인한다.
	}
	if err != nil {
		return err
	}
	if !acceptsRole(item.MediaType, record.Role) {
		return uploadInvalid("사진의 종류와 맞지 않는 파일")
	}
	kind, _ := record.Role.Variant()
	if found, err := s.Store.HasVariant(ctx, item.ID, kind); err != nil {
		return err
	} else if found {
		result.existing = &item.ID
	}
	return nil
}

// acceptsRole은 모션 포토의 움직이는 부분은 사진에, 나머지 파생 파일은 동영상에만 붙게 한다.
func acceptsRole(mediaType domain.MediaType, role UploadRole) bool {
	if role == RoleMotion {
		return mediaType == domain.MediaPhoto
	}
	return mediaType == domain.MediaVideo
}

func (s *Uploads) abortStale(ctx context.Context, stale []staleMultipart) {
	for _, old := range stale {
		// 저장소가 7일 뒤에 스스로 지우므로 실패해도 요청을 거절하지 않는다.
		if err := s.Storage.AbortMultipart(ctx, old.key, old.uploadID); err != nil && !errors.Is(err, ports.ErrNoSuchUpload) {
			s.log().Warn("cancel replaced multipart upload", "error", err)
		}
	}
}

// open은 보낼 주소를 준비한다. 조각 전송을 두 요청이 동시에 만들면 먼저 저장한 쪽만 남긴다.
func (s *Uploads) open(ctx context.Context, record UploadRecord) (UploadView, error) {
	for range 3 {
		if record.Status != UploadOpen || record.PartSize == nil {
			return s.view(ctx, record)
		}
		if record.R2UploadID != nil {
			parts, err := s.Storage.ListParts(ctx, record.R2Key, *record.R2UploadID)
			if !errors.Is(err, ports.ErrNoSuchUpload) {
				return UploadView{Upload: record.Upload, Parts: parts}, err
			}
		}
		uploadID, err := s.Storage.CreateMultipart(ctx, record.R2Key, record.MIMEType)
		if err != nil {
			return UploadView{}, err
		}
		key, previous, attached := record.R2Key, record.R2UploadID, false
		record, err = s.change(ctx, record.ID, func(current *UploadRecord) bool {
			attached = current.Status == UploadOpen && current.PartSize != nil && current.R2Key == key && sameText(current.R2UploadID, previous)
			if attached {
				current.R2UploadID = &uploadID
			}
			return attached
		})
		if err != nil || !attached {
			s.abortStale(ctx, []staleMultipart{{key, uploadID}})
		}
		if err != nil {
			return UploadView{}, err
		}
		if attached {
			return UploadView{Upload: record.Upload}, nil
		}
	}
	return UploadView{}, domain.ErrConflict
}

func sameText(a, b *string) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// change는 업로드 한 행을 잠그고 바꾼다. edit이 false를 반환하면 저장하지 않는다. 결과는 마지막으로 읽거나 저장한 행이다.
func (s *Uploads) change(ctx context.Context, id domain.ID, edit func(*UploadRecord) bool) (UploadRecord, error) {
	var record UploadRecord
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		if record, err = s.locked(ctx, id); err != nil {
			return err
		}
		if !edit(&record) {
			return nil
		}
		return s.Store.SaveUpload(ctx, record)
	})
	return record, err
}

// locked는 사진을 잠근 뒤의 행이다.
func (s *Uploads) locked(ctx context.Context, id domain.ID) (UploadRecord, error) {
	record, err := s.Store.GetUpload(ctx, id)
	if err != nil {
		return record, err
	}
	if err := s.Store.LockMedia(ctx, record.MediaID); err != nil {
		return record, err
	}
	return s.Store.GetUpload(ctx, id)
}

// view는 저장소의 상태를 바꾸지 않고 현재 상태를 읽는다.
func (s *Uploads) view(ctx context.Context, record UploadRecord) (UploadView, error) {
	view := UploadView{Upload: record.Upload}
	if record.Status != UploadOpen && record.Status != UploadCompleting {
		return view, nil
	}
	var err error
	if record.PartSize == nil {
		if record.Status == UploadOpen {
			view.Target, err = s.target(ctx, record)
		}
		return view, err
	}
	if record.R2UploadID != nil {
		view.Parts, err = s.Storage.ListParts(ctx, record.R2Key, *record.R2UploadID)
		if errors.Is(err, ports.ErrNoSuchUpload) { // 이미 합쳤거나 저장소가 지웠다.
			err = nil
		}
	}
	return view, err
}

func (s *Uploads) target(ctx context.Context, record UploadRecord) (*ports.SignedURL, error) {
	signed, err := s.Storage.PresignUpload(ctx, ports.ObjectUpload{Key: record.R2Key, MIMEType: record.MIMEType, ByteSize: record.ByteSize, TTL: PartURLTTL})
	if err != nil {
		return nil, err
	}
	return &signed, nil
}

// owned는 만든 사람의 업로드만 반환한다. 다른 사람의 번호는 없는 번호와 구분하지 않는다.
func (s *Uploads) owned(ctx context.Context, userSub string, id domain.ID) (UploadRecord, error) {
	record, err := s.Store.GetUpload(ctx, id)
	if err == nil && record.CreatedBy != userSub {
		err = domain.ErrNotFound
	}
	return record, err
}

func (s *Uploads) GetUpload(ctx context.Context, userSub string, id domain.ID) (UploadView, error) {
	record, err := s.owned(ctx, userSub, id)
	if err != nil {
		return UploadView{}, err
	}
	return s.view(ctx, record)
}

func (s *Uploads) SignParts(ctx context.Context, userSub string, id domain.ID, numbers []int) ([]PartTarget, error) {
	if len(numbers) < 1 || len(numbers) > MaxSignParts {
		return nil, uploadInvalid("조각 수")
	}
	record, err := s.owned(ctx, userSub, id)
	if err != nil {
		return nil, err
	}
	// 없는 번호로 답하면 휴대폰과 웹이 POST /uploads로 다시 연다.
	if record.Status != UploadOpen || !s.now().Before(record.ExpiresAt) || record.PartSize != nil && record.R2UploadID == nil {
		return nil, domain.ErrNotFound
	}
	seen := make(map[int]bool, len(numbers))
	for _, number := range numbers {
		if record.PartBytes(number) == 0 || seen[number] {
			return nil, uploadInvalid("조각 번호")
		}
		seen[number] = true
	}
	targets := make([]PartTarget, 0, len(numbers))
	for _, number := range numbers {
		var signed ports.SignedURL
		if record.PartSize == nil {
			single, err := s.target(ctx, record)
			if err != nil {
				return nil, err
			}
			signed = *single
		} else if signed, err = s.Storage.PresignPart(ctx, ports.PartUpload{Key: record.R2Key, UploadID: *record.R2UploadID, Number: number,
			ByteSize: record.PartBytes(number), TTL: PartURLTTL}); err != nil {
			return nil, err
		}
		targets = append(targets, PartTarget{Number: number, Target: signed})
	}
	return targets, nil
}

// AbortUpload는 이미 취소한 업로드이면 저장소의 취소만 다시 시도한다.
func (s *Uploads) AbortUpload(ctx context.Context, userSub string, id domain.ID) error {
	if _, err := s.owned(ctx, userSub, id); err != nil {
		return err
	}
	record, err := s.change(ctx, id, func(current *UploadRecord) bool {
		if current.Status != UploadOpen && current.Status != UploadCompleting {
			return false
		}
		current.Status, current.ExpiresAt = UploadAborted, s.now().Add(closedRetention)
		return true
	})
	if err != nil {
		return err
	}
	if record.Status == UploadDone {
		return domain.ErrNotFound
	}
	if record.R2UploadID == nil {
		return nil
	}
	if err := s.Storage.AbortMultipart(ctx, record.R2Key, *record.R2UploadID); !errors.Is(err, ports.ErrNoSuchUpload) {
		return err
	}
	return nil
}
