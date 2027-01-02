package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	mediafile "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	// DeleteObjectsJob은 저장소의 파일을 지운다. payload는 키의 목록이다. 지우기 직전에 쓰는 곳이 없는지 다시 확인한다.
	DeleteObjectsJob = "media.delete_objects"

	// ProcessTimeout과 VerifyTimeout은 작업의 제한 시간이다. 두 작업 모두 파드에서 한 번에 하나만 실행한다.
	ProcessTimeout = 100 * time.Second
	VerifyTimeout  = 30 * time.Minute

	// replacedRetention은 바꾼 썸네일을 지울 때까지의 시간이다. 이미 나간 주소는 최대 VariantURLTTL 동안 쓰인다.
	replacedRetention = 2 * VariantURLTTL
	maxPosterBytes    = 50 << 20
)

// errMismatch는 저장소의 파일이 등록한 SHA-256이나 크기와 다른 경우이다.
var errMismatch = errors.New("stored object differs from its record")

// ProcessSource는 처리할 사진과 시간대를 정할 때 쓰는 값이다.
type ProcessSource struct {
	Item     domain.MediaItem
	TripZone *string
	UserZone string
	Variants []domain.MediaVariant
}

// ProcessStore는 사진 처리의 저장소이다. 휴지통의 사진도 처리해야 되살린 뒤에 바로 쓸 수 있으므로 모두 읽는다.
type ProcessStore interface {
	ProcessSource(ctx context.Context, id domain.ID) (ProcessSource, error)
	// FindTrip은 on이 기간에 든 여행이 하나뿐이고 그 여행의 카드가 at에서 50km 안에 있을 때만 반환한다.
	// 그 여행에 같은 파일이 이미 있으면 nil이다.
	FindTrip(ctx context.Context, on domain.Date, at domain.Point, sha256Hex string) (*domain.ID, error)
	// LockItem은 여행과 사진을 차례로 잠그고 사진을 다시 읽는다. tripID가 nil이면 사진만 잠근다.
	LockItem(ctx context.Context, id domain.ID, tripID *domain.ID) (domain.MediaItem, error)
	TripDay(ctx context.Context, tripID domain.ID, on domain.Date) (*domain.ID, error)
	// SaveMetadata는 촬영 정보와 연결을 저장하고 버전을 올린다. 읽은 뒤에 바뀐 사진이면 domain.VersionConflictError이다.
	SaveMetadata(ctx context.Context, item domain.MediaItem) error
	SaveVariants(ctx context.Context, id domain.ID, variants []domain.MediaVariant) error
	// MarkFailed는 등록한 파일이 그대로일 때만 processing_status를 failed로 바꾼다.
	MarkFailed(ctx context.Context, item domain.MediaItem) error
}

// CardMatcher는 촬영 시각과 위치로 일정 카드를 찾는다. 없으면 domain.ErrNotFound이다.
type CardMatcher interface {
	MatchPhoto(ctx context.Context, tripID domain.ID, at time.Time, location *domain.Point) (domain.ID, error)
}

// AreaFinder는 좌표의 시·군·구를 찾는다. 경계에서 500m까지 포함하며 없으면 nil이다.
type AreaFinder interface {
	AreaAt(ctx context.Context, at domain.Point) (*places.Area, error)
}

// Processor는 올라온 파일을 확인하고 썸네일과 촬영 정보를 저장한다.
type Processor struct {
	Tx        ports.TxManager
	Jobs      kit.JobQueue
	Store     ProcessStore
	Cards     CardMatcher
	Areas     AreaFinder
	Storage   ports.MediaStoragePort
	Converter Converter
	Log       *slog.Logger
	// TempDir을 비우면 os.TempDir이다.
	TempDir string
	// ObserveProvider는 저장소 호출의 결과를 받는다. nil이면 기록하지 않는다.
	ObserveProvider func(provider, outcome string)
}

var _ JobHandlers = (*Processor)(nil)

func (p *Processor) JobHandlers() map[string]func(context.Context, domain.OutboxJob) error {
	return map[string]func(context.Context, domain.OutboxJob) error{ProcessJob: p.process, VerifyJob: p.verify}
}

// processed는 트랜잭션 밖에서 만든 결과이다.
type processed struct {
	capture    Capture
	thumbnails *Thumbnails
	variants   []domain.MediaVariant
	width      int
	height     int
	durationMs int
}

// process는 상태로 대상을 거르지 않는다. 4단계까지의 사진은 처리하지 않았어도 ready이다.
func (p *Processor) process(ctx context.Context, job domain.OutboxJob) error {
	source, err := p.source(ctx, job)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	item := source.Item
	var result processed
	switch item.MediaType {
	case domain.MediaPhoto:
		if item.OriginalState != domain.OriginalStored {
			return nil // 원본을 마치면 다시 등록된다.
		}
		result, err = p.photo(ctx, item)
	case domain.MediaVideo:
		result, err = p.video(ctx, source)
	default:
		return nil
	}
	if err != nil {
		return p.failure(ctx, job, item, err)
	}
	if result.thumbnails != nil {
		if result.variants, err = p.storeThumbnails(ctx, item.ID, *result.thumbnails); err != nil {
			return p.failure(ctx, job, item, err)
		}
	}
	return p.save(ctx, job, source, result)
}

func (p *Processor) source(ctx context.Context, job domain.OutboxJob) (ProcessSource, error) {
	var id domain.ID
	if err := json.Unmarshal(job.Payload, &id); err != nil {
		return ProcessSource{}, domain.ErrValidation
	}
	return p.Store.ProcessSource(ctx, id)
}

// failure는 다시 실행해도 같은 결과인 오류이면 사진을 failed로 바꾸고 작업을 끝낸다.
// 저장소의 일시적인 오류는 다시 시도하고, 시도를 다 쓴 새 사진만 failed로 바꾼다.
func (p *Processor) failure(ctx context.Context, job domain.OutboxJob, item domain.MediaItem, err error) error {
	permanent := errors.Is(err, errMismatch) || errors.Is(err, domain.ErrValidation)
	// 파드가 종료되어 취소된 작업은 다른 파드가 이어받는다.
	canceled := errors.Is(ctx.Err(), context.Canceled)
	exhausted := !canceled && job.Attempts >= job.MaxAttempts && item.MediaType == domain.MediaPhoto &&
		item.ProcessingStatus == domain.ProcessingPending
	if !permanent && !exhausted {
		return err
	}
	// 제한 시간이 지나 실패했어도 결과는 저장한다.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if saveErr := p.Store.MarkFailed(ctx, item); saveErr != nil {
		return errors.Join(err, saveErr)
	}
	if !permanent {
		return err
	}
	p.Log.Warn("media processing rejected the file", "media_id", item.ID.String(), "mismatch", errors.Is(err, errMismatch))
	return nil
}

func (p *Processor) photo(ctx context.Context, item domain.MediaItem) (processed, error) {
	file, err := p.download(ctx, item.R2OriginalKey, item.ByteSize)
	if err != nil {
		return processed{}, err
	}
	defer file.remove()
	if file.size != item.ByteSize || file.sha256Hex != item.SHA256Hex {
		return processed{}, errMismatch
	}
	if !mediafile.Matches(file.head, item.MIMEType) {
		return processed{}, domain.ErrValidation
	}
	thumbnails, err := p.Converter.Thumbnails(ctx, file.path, mediafile.Detect(file.head))
	if err != nil {
		return processed{}, err
	}
	block := thumbnails.EXIF
	if block == nil {
		block = EXIFBlock(file.head)
	}
	return processed{capture: ReadEXIF(block), thumbnails: &thumbnails, width: thumbnails.WidthPx, height: thumbnails.HeightPx}, nil
}

// video는 원본을 내려받지 않는다. SHA-256은 media.verify가 대조한다.
func (p *Processor) video(ctx context.Context, source ProcessSource) (processed, error) {
	var result processed
	item := source.Item
	format := mediafile.Format(item.MIMEType)
	if item.OriginalState == domain.OriginalStored && (format == mediafile.MP4 || format == mediafile.QuickTime) {
		info, err := mediafile.ReadVideo(ObjectReader{Context: ctx, Storage: p.Storage, Key: item.R2OriginalKey}, item.ByteSize)
		if err != nil && !errors.Is(err, mediafile.ErrVideo) {
			return result, p.observe(err)
		}
		if err != nil {
			p.Log.Warn("video metadata is unreadable", "media_id", item.ID.String())
		}
		result.capture, result.width, result.height = videoCapture(info), info.Width, info.Height
		result.durationMs = int(info.Duration / time.Millisecond)
		// 시차가 없는 값은 촬영을 끝낸 시각이거나 현지 시각을 잘못 적은 값일 수 있으므로 휴대폰이 보낸 시각을 먼저 쓴다.
		if item.TakenAt != nil && result.capture.Offset == nil {
			result.capture.TakenAt = nil
		}
	}
	index := slices.IndexFunc(source.Variants, func(v domain.MediaVariant) bool { return v.Kind == domain.VariantPoster })
	if index < 0 {
		return result, nil
	}
	file, err := p.download(ctx, source.Variants[index].R2Key, maxPosterBytes)
	if err != nil {
		return result, err
	}
	defer file.remove()
	thumbnails, err := p.Converter.Thumbnails(ctx, file.path, mediafile.Detect(file.head))
	if errors.Is(err, domain.ErrValidation) { // 포스터를 읽지 못해도 동영상은 쓸 수 있다.
		p.Log.Warn("video poster is unreadable", "media_id", item.ID.String())
		return result, nil
	}
	if err != nil {
		return result, err
	}
	result.thumbnails = &thumbnails
	return result, nil
}

// storeThumbnails는 저장소의 주소가 바뀌지 않도록 항상 같은 키에 쓴다.
func (p *Processor) storeThumbnails(ctx context.Context, id domain.ID, thumbnails Thumbnails) ([]domain.MediaVariant, error) {
	variants := make([]domain.MediaVariant, 0, 2)
	for _, file := range []struct {
		kind  domain.VariantKind
		image Image
	}{{domain.VariantSmall, thumbnails.Small}, {domain.VariantLarge, thumbnails.Large}} {
		key := VariantKey(id, file.kind, mediafile.WebP)
		if err := p.observe(p.Storage.PutObject(ctx, key, file.image.MIMEType, bytes.NewReader(file.image.Data))); err != nil {
			return nil, err
		}
		width, height := file.image.WidthPx, file.image.HeightPx
		variants = append(variants, domain.MediaVariant{Kind: file.kind, R2Key: key, MIMEType: file.image.MIMEType,
			ByteSize: int64(len(file.image.Data)), WidthPx: &width, HeightPx: &height})
	}
	return variants, nil
}

func (p *Processor) save(ctx context.Context, job domain.OutboxJob, source ProcessSource, result processed) error {
	area := ""
	var areaCode *string
	at := result.capture.Location
	if at == nil {
		at = source.Item.Geom
	}
	if at != nil {
		found, err := p.Areas.AreaAt(ctx, *at)
		if err != nil {
			return err
		}
		if found != nil {
			area, areaCode = areaZone(found.CountryCode), &found.Code
		}
	}
	return p.Tx.WithinTx(ctx, func(ctx context.Context) error {
		zones := make([]string, 0, 3)
		if source.TripZone != nil {
			zones = append(zones, *source.TripZone)
		}
		if source.Item.TakenTZ != nil { // 휴대폰이 보낸 시간대
			zones = append(zones, *source.Item.TakenTZ)
		}
		zones = append(zones, source.UserZone)
		dated := source.Item
		result.capture.Apply(&dated, area, zones...)

		tripID := source.Item.TripID
		// 이미 처리한 사진에 여행이 없으면 사용자가 뺀 것일 수 있으므로 다시 넣지 않는다.
		if tripID == nil && source.Item.ProcessingStatus != domain.ProcessingReady && dated.TakenOn != nil && dated.Geom != nil {
			var err error
			if tripID, err = p.Store.FindTrip(ctx, *dated.TakenOn, *dated.Geom, source.Item.SHA256Hex); err != nil {
				return err
			}
		}
		item, err := p.Store.LockItem(ctx, source.Item.ID, tripID)
		if errors.Is(err, domain.ErrNotFound) { // 처리하는 동안 완전히 지워졌다.
			return p.deleteLater(ctx, source.Item, variantKeys(result.variants), time.Time{})
		}
		if err != nil {
			return err
		}
		if !sameID(item.TripID, source.Item.TripID) {
			return domain.ErrJobPending // 그사이 여행을 바꾸었다. 새 여행의 시간대와 날짜로 다시 계산한다.
		}
		item.TripID = tripID
		result.capture.Apply(&item, area, zones...)
		item.AreaCode = areaCode
		if err := p.link(ctx, &item); err != nil {
			return err
		}
		replaced := result.apply(&item, source.Variants)
		if item.MediaType == domain.MediaPhoto || item.ProcessingStatus != domain.ProcessingFailed {
			item.ProcessingStatus = domain.ProcessingReady // 동영상의 failed는 media.verify가 정한 값이다.
		}
		if err := p.Store.SaveMetadata(ctx, item); err != nil {
			return err
		}
		if err := p.Store.SaveVariants(ctx, item.ID, result.variants); err != nil {
			return err
		}
		if err := p.deleteLater(ctx, item, replaced, time.Now().Add(replacedRetention)); err != nil {
			return err
		}
		if item.MediaType == domain.MediaPhoto && item.TakenAt != nil && item.Geom != nil {
			if _, err := p.Jobs.EnqueueJob(ctx, places.NewVisitClusterJob(item.UploaderSub, *item.TakenAt, time.Now())); err != nil {
				return err
			}
		}
		_, err = p.Jobs.EnqueueJob(ctx, NewAnalyzeJob(item.ID, job.ID, item.TripID, &item.UploaderSub))
		return err
	})
}

// link는 비어 있는 날짜와 카드만 채운다.
func (p *Processor) link(ctx context.Context, item *domain.MediaItem) error {
	if item.TripID == nil || item.TakenAt == nil {
		return nil
	}
	if item.DayID == nil {
		day, err := p.Store.TripDay(ctx, *item.TripID, *item.TakenOn)
		if err != nil {
			return err
		}
		item.DayID = day
	}
	if item.CardID == nil {
		card, err := p.Cards.MatchPhoto(ctx, *item.TripID, *item.TakenAt, item.Geom)
		if errors.Is(err, domain.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		item.CardID = &card
	}
	return nil
}

// apply는 변환 결과를 item에 채우고, 더는 쓰지 않는 썸네일의 키를 반환한다.
func (r processed) apply(item *domain.MediaItem, old []domain.MediaVariant) []string {
	if r.width > 0 && r.height > 0 {
		item.WidthPx, item.HeightPx = &r.width, &r.height
	}
	if r.durationMs > 0 {
		item.DurationMs = &r.durationMs
	}
	if r.thumbnails == nil {
		return nil
	}
	// 동영상의 포스터는 사진과 비교하지 않는다.
	if item.MediaType == domain.MediaPhoto && r.thumbnails.Gray != nil {
		hash, sharpness := mediafile.DHash(r.thumbnails.Gray), float32(mediafile.Sharpness(r.thumbnails.Gray))
		item.DHash, item.Sharpness = &hash, &sharpness
	}
	var replaced []string
	for _, key := range []*string{item.R2ThumbSMKey, item.R2ThumbLGKey} {
		if key != nil {
			replaced = append(replaced, *key)
		}
	}
	for _, variant := range old {
		if variant.Kind == domain.VariantSmall || variant.Kind == domain.VariantLarge {
			replaced = append(replaced, variant.R2Key)
		}
	}
	for _, variant := range r.variants {
		key := variant.R2Key
		switch variant.Kind {
		case domain.VariantSmall:
			item.R2ThumbSMKey = &key
		case domain.VariantLarge:
			item.R2ThumbLGKey = &key
		}
	}
	slices.Sort(replaced)
	kept := variantKeys(r.variants)
	return slices.DeleteFunc(slices.Compact(replaced), func(key string) bool { return slices.Contains(kept, key) })
}

func (p *Processor) deleteLater(ctx context.Context, item domain.MediaItem, keys []string, at time.Time) error {
	if len(keys) == 0 {
		return nil
	}
	_, err := p.Jobs.EnqueueJob(ctx, kit.Job{Type: DeleteObjectsJob, Payload: keys, RunAt: at})
	if err != nil {
		return fmt.Errorf("media %s: %w", item.ID, err)
	}
	return nil
}

func variantKeys(variants []domain.MediaVariant) []string {
	keys := make([]string, 0, len(variants))
	for _, variant := range variants {
		keys = append(keys, variant.R2Key)
	}
	return keys
}

func sameID(a, b *domain.ID) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// tempFile은 내려받은 파일이다. 다 쓰면 remove로 지운다.
type tempFile struct {
	path      string
	head      []byte
	size      int64
	sha256Hex string
}

func (f tempFile) remove() { _ = os.Remove(f.path) }

// download는 파일을 메모리에 올리지 않고 임시 파일에 쓰면서 SHA-256을 계산한다. limit보다 크면 limit+1바이트에서 멈춘다.
func (p *Processor) download(ctx context.Context, key string, limit int64) (result tempFile, err error) {
	body, err := p.Storage.OpenObject(ctx, key, nil)
	if p.observe(err) != nil {
		return result, err
	}
	defer func() { _ = body.Close() }()
	file, err := os.CreateTemp(p.TempDir, "journey-media-*")
	if err != nil {
		return result, err
	}
	result.path = file.Name()
	defer func() {
		if err = errors.Join(err, file.Close()); err != nil {
			result.remove()
		}
	}()
	hash := sha256.New()
	result.size, err = io.Copy(io.MultiWriter(file, hash), io.LimitReader(body, limit+1))
	if err != nil {
		return result, err
	}
	result.sha256Hex = hex.EncodeToString(hash.Sum(nil))
	// EXIF가 형식 판정에 필요한 앞부분보다 뒤에 있을 수 있다.
	result.head = make([]byte, min(result.size, exifHeaderBytes))
	_, err = file.ReadAt(result.head, 0)
	return result, err
}

// exifHeaderBytes는 JPEG의 촬영 정보가 들어 있는 앞부분의 크기이다.
const exifHeaderBytes = 128 << 10

func (p *Processor) observe(err error) error {
	if p.ObserveProvider != nil {
		outcome := "success"
		if err != nil {
			outcome = "error"
		}
		p.ObserveProvider("storage", outcome)
	}
	return err
}
