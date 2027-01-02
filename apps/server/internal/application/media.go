package application

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	mediajobs "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const signedURLTTL = 15 * time.Minute

// uploadRetention은 서명 주소를 발급한 뒤 확인하지 않은 업로드를 남겨 두는 기간이다.
const uploadRetention = 3 * 24 * time.Hour

// unknownSHA256은 해시를 받지 않는 포스터의 기록에 쓴다. media_uploads.sha256_hex는 비울 수 없다.
var unknownSHA256 = strings.Repeat("0", sha256.Size*2)

// MediaAnalysisJob은 사진 AI 분석 작업 유형이다. ui-embed가 한 번에 1장만 계산하므로 작업 처리기에서 1건씩 처리한다.
const MediaAnalysisJob = "media.analyze"
const mediaDeleteJob = mediajobs.DeleteObjectsJob
const quickTimeMIME = "video/quicktime"

func mediaExtension(mediaType domain.MediaType, mime string) string {
	switch mediaType {
	case domain.MediaPhoto:
		switch mime {
		case "image/jpeg":
			return "jpg"
		case "image/png":
			return "png"
		}
	case domain.MediaVideo:
		switch mime {
		case "video/mp4":
			return "mp4"
		case "video/webm":
			return "webm"
		case quickTimeMIME:
			return "mov"
		}
	case domain.MediaVoucher:
		switch mime {
		case "image/jpeg":
			return "jpg"
		case "image/png":
			return "png"
		case "application/pdf":
			return "pdf"
		}
	}
	return ""
}

func matchesUploadMIME(header []byte, mime string) bool {
	if mime != quickTimeMIME {
		return http.DetectContentType(header) == mime
	}
	// Go's MIME sniffer does not recognize the QuickTime file type box.
	if len(header) < 20 || string(header[4:8]) != "ftyp" {
		return false
	}
	boxSize := int64(binary.BigEndian.Uint32(header[:4]))
	if boxSize < 20 || boxSize%4 != 0 || boxSize > int64(len(header)) {
		return false
	}
	for offset := 16; offset < int(boxSize); offset += 4 {
		if string(header[offset:offset+4]) == "qt  " {
			return true
		}
	}
	return false
}

func (s *Service) validateUpload(in ports.MediaUploadInput) (string, error) {
	ext := mediaExtension(in.MediaType, in.MIMEType)
	if ext == "" || !s.UploadMIME[in.MIMEType] || in.ByteSize < 1 || in.ByteSize > s.UploadLimit ||
		len(in.SHA256Hex) != 64 || strings.ToLower(in.SHA256Hex) != in.SHA256Hex {
		return "", domain.ErrValidation
	}
	if _, err := hex.DecodeString(in.SHA256Hex); err != nil {
		return "", domain.ErrValidation
	}
	return ext, nil
}

// MediaStore는 사진 저장소의 나머지 함수이다. postgres.Media가 구현한다.
type MediaStore interface {
	// Restore는 휴지통의 사진을 되살린다. 휴지통에 없으면 domain.ErrNotFound이다.
	Restore(ctx context.Context, id domain.ID) (domain.MediaItem, error)
	// SaveMetadata는 촬영 정보를 저장한다. Update는 촬영 정보를 바꾸지 않는다.
	SaveMetadata(ctx context.Context, item domain.MediaItem) error
	// ObjectInUse는 저장소의 파일을 쓰는 사진이나 진행 중인 업로드가 있는지 확인한다.
	ObjectInUse(ctx context.Context, key string) (bool, error)
}

func (s *Service) mediaStore() (MediaStore, error) {
	store, ok := s.Media.(MediaStore)
	if !ok {
		return nil, errors.New("media repository does not support trash and metadata")
	}
	return store, nil
}

// existingMedia는 같은 여행에 등록한 같은 파일이다. 휴지통에 있으면 되살린다.
func (s *Service) existingMedia(ctx context.Context, tripID domain.ID, hash string) (domain.MediaItem, error) {
	item, err := s.Media.GetByTripSHA256(ctx, tripID, hash)
	if err != nil || item.DeletedAt == nil {
		return item, err
	}
	store, err := s.mediaStore()
	if err != nil {
		return item, err
	}
	var restored domain.MediaItem
	err = s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if restored, err = store.Restore(ctx, item.ID); err != nil {
			return err
		}
		return mediajobs.EnqueueRestored(ctx, s.Kit.Jobs, restored, now())
	})
	if errors.Is(err, domain.ErrNotFound) { // 그사이 다른 요청이 되살렸거나 완전히 지워졌다.
		return s.Media.GetByTripSHA256(ctx, tripID, hash)
	}
	return restored, err
}

func mediaPrefix(tripID, id domain.ID) string { return "trips/" + tripID.String() + "/" + id.String() }

func (s *Service) PresignMediaUpload(ctx context.Context, sub string, tripID domain.ID, in ports.PresignMediaInput) (ports.MediaPresignResult, error) {
	var result ports.MediaPresignResult
	ext, err := s.validateUpload(in.MediaUploadInput)
	if err != nil {
		return result, err
	}
	if in.Poster != nil {
		if in.MediaType != domain.MediaVideo {
			return result, domain.ErrValidation
		}
		if err := validatePoster(*in.Poster); err != nil {
			return result, err
		}
	}
	if _, err := s.Trips.Get(ctx, tripID); err != nil {
		return result, err
	}
	existing, err := s.existingMedia(ctx, tripID, in.SHA256Hex)
	if err == nil {
		view, err := s.mediaView(ctx, existing)
		result.Media = &view
		return result, err
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return result, err
	}
	id, err := newID()
	if err != nil {
		return result, err
	}
	prefix := mediaPrefix(tripID, id)
	key := prefix + "/original." + ext
	var metadata map[string]string
	if in.MediaType == domain.MediaVideo {
		mode := posterOmitted
		if in.Poster != nil {
			mode = posterRequired
		}
		metadata = map[string]string{posterModeMetadata: mode}
	}
	url, err := providerCall(ctx, s, "storage", func(ctx context.Context) (ports.SignedURL, error) {
		return s.Storage.PresignUpload(ctx, ports.ObjectUpload{Key: key, MIMEType: in.MIMEType, ByteSize: in.ByteSize,
			SHA256Hex: in.SHA256Hex, TTL: signedURLTTL, Metadata: metadata})
	})
	if err != nil {
		return result, err
	}
	expires := now().Add(uploadRetention)
	records := []ports.MediaUpload{{MediaID: id, TripID: tripID, Role: "original", ObjectKey: key, MIMEType: in.MIMEType,
		ByteSize: in.ByteSize, SHA256Hex: in.SHA256Hex, CreatedBy: sub, ExpiresAt: expires}}
	upload := ports.PresignedMedia{MediaID: id, PresignedObject: ports.PresignedObject{ObjectKey: key, SignedURL: url}}
	if in.Poster != nil {
		poster, err := s.presignVideoPoster(ctx, prefix, *in.Poster)
		if err != nil {
			return result, err
		}
		upload.Poster = &poster
		records = append(records, ports.MediaUpload{MediaID: id, TripID: tripID, Role: "poster", ObjectKey: poster.ObjectKey, MIMEType: in.Poster.MIMEType,
			ByteSize: in.Poster.ByteSize, SHA256Hex: unknownSHA256, CreatedBy: sub, ExpiresAt: expires})
	}
	for i := range records {
		if records[i].ID, err = newID(); err != nil {
			return result, err
		}
	}
	if err := s.Media.CreateUploads(ctx, records); err != nil {
		return result, err
	}
	result.Upload = &upload
	return result, nil
}

func (s *Service) ConfirmMediaUpload(ctx context.Context, sub string, tripID domain.ID, in ports.ConfirmMediaInput) (ports.MediaView, error) {
	defer s.measure("total")()
	var result ports.MediaView
	ext, err := s.validateUpload(in.MediaUploadInput)
	if err != nil {
		return result, err
	}
	if !tripID.Valid() || !in.MediaID.Valid() {
		return result, domain.ErrValidation
	}
	prefix := mediaPrefix(tripID, in.MediaID)
	key := prefix + "/original." + ext
	if in.ObjectKey != key {
		return result, domain.ErrValidation
	}
	isVideo := in.MediaType == domain.MediaVideo
	poster := posterKey(prefix)
	hasPoster := in.PosterObjectKey != nil
	if hasPoster && (!isVideo || *in.PosterObjectKey != poster) {
		return result, domain.ErrValidation
	}
	trip, err := s.Trips.Get(ctx, tripID)
	if err != nil {
		return result, err
	}
	existing, err := s.existingMedia(ctx, tripID, in.SHA256Hex)
	if err == nil && (!isVideo || existing.ID == in.MediaID) {
		if isVideo && hasPoster != (existing.R2ThumbSMKey != nil || existing.R2ThumbLGKey != nil) {
			return result, domain.ErrValidation
		}
		return s.mediaView(ctx, existing)
	}
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return result, err
	}

	media := domain.MediaItem{ID: in.MediaID, TripID: &tripID, UploaderSub: sub, MediaType: in.MediaType, R2OriginalKey: key,
		SHA256Hex: in.SHA256Hex, MIMEType: in.MIMEType, ByteSize: in.ByteSize, AIStatus: domain.AIDone,
		IsGroupPrimary: true, Version: 1, CreatedAt: now()}
	// 차례를 기다린 시간이 아래 제한 시간에 들어가지 않도록 먼저 기다린다.
	release, err := s.acquireConfirm(ctx)
	if err != nil {
		return result, err
	}
	defer release()
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	finish := s.measure("range_read")
	original, err := s.Storage.GetObjectContent(ctx, key, &ports.ByteRange{Start: 0, End: min(in.ByteSize, photoHeaderBytes-1)}, photoHeaderBytes)
	finish()
	if err := s.recordProvider("storage", err); err != nil {
		return result, providerError(err)
	}
	// Video uploads issued before poster mode was stored always required a poster.
	if hasPoster != (isVideo && original.Metadata[posterModeMetadata] != posterOmitted) {
		return result, domain.ErrValidation
	}
	header := original.Bytes
	if len(header) == 0 || !matchesUploadMIME(header, in.MIMEType) {
		return result, domain.ErrValidation
	}
	orientation := 1
	if in.MediaType == domain.MediaPhoto {
		location, err := time.LoadLocation(trip.Timezone)
		if err != nil {
			return result, err
		}
		finish := s.measure("exif")
		orientation = extractPhotoMetadata(&media, header, location)
		finish()
		finish = s.measure("matching_query")
		err = s.assignPhoto(ctx, trip, location, &media)
		finish()
		if err != nil {
			return result, err
		}
	}

	data := header
	if int64(len(data)) < in.ByteSize {
		finish := s.measure("range_read")
		rest, err := s.Storage.GetObjectBytes(ctx, key, &ports.ByteRange{Start: int64(len(data)), End: in.ByteSize})
		finish()
		if err := s.recordProvider("storage", err); err != nil {
			return result, providerError(err)
		}
		data = append(data, rest...)
	}
	hash := sha256.Sum256(data)
	if int64(len(data)) != in.ByteSize || hex.EncodeToString(hash[:]) != in.SHA256Hex {
		return result, domain.ErrValidation
	}
	var source image.Image
	if in.MediaType == domain.MediaPhoto {
		finish := s.measure("decode")
		source, err = decodePhoto(data)
		finish()
		if err != nil {
			return result, err
		}
		w, h := source.Bounds().Dx(), source.Bounds().Dy()
		media.WidthPx, media.HeightPx = &w, &h
		media.AIStatus = domain.AIPending
	} else if hasPoster {
		source, err = s.readVideoPoster(ctx, poster)
		if errors.Is(err, domain.ErrNotFound) {
			// A concurrent confirmation may already have committed and deleted the poster.
			existing, lookupErr := s.Media.GetByTripSHA256(ctx, tripID, in.SHA256Hex)
			if lookupErr == nil && existing.ID == in.MediaID {
				return s.mediaView(ctx, existing)
			}
			if lookupErr != nil && !errors.Is(lookupErr, domain.ErrNotFound) {
				return result, lookupErr
			}
			return result, domain.ErrValidation
		}
		if err != nil {
			return result, err
		}
	}
	sm, lg := prefix+"/thumb-400.webp", prefix+"/thumb-1600.webp"
	if source != nil {
		media.R2ThumbSMKey, media.R2ThumbLGKey = &sm, &lg
	}

	if source != nil {
		if err := s.storeThumbnails(ctx, source, orientation, sm, lg); err != nil {
			return result, err
		}
	}
	view, err := s.mediaView(ctx, media)
	if err != nil {
		return result, err
	}
	isDuplicate := false
	err = s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.TripLocker.LockTrip(ctx, tripID); err != nil {
			return err
		}
		existing, err := s.existingMedia(ctx, tripID, in.SHA256Hex)
		if err == nil {
			// 쓰지 않게 된 원본과 포스터는 업로드 기록이 만료될 때 정리된다. 썸네일은 기록이 없으므로 여기에서 등록한다.
			if source != nil && existing.ID != media.ID {
				key := "delete-thumbs:" + media.ID.String()
				if err := s.enqueue(ctx, &tripID, mediaDeleteJob, &key, []string{sm, lg}); err != nil {
					return err
				}
			}
			media = existing
			isDuplicate = true
			return nil
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		if hasPoster {
			if err := s.enqueuePosterDeletion(ctx, tripID, media.ID, poster); err != nil {
				return err
			}
		}
		if err := s.Media.Create(ctx, media); err != nil {
			return err
		}
		if err := s.Media.CompleteUploads(ctx, media.ID); err != nil {
			return err
		}
		if media.MediaType == domain.MediaPhoto {
			key := mediaJobKey(MediaAnalysisJob, media.ID)
			if err := s.enqueue(ctx, &tripID, MediaAnalysisJob, &key, media.ID); err != nil {
				return err
			}
		}
		if media.MediaType != domain.MediaVoucher { // 지역, 비교용 해시, 새 썸네일은 작업이 채운다.
			if _, err := s.Kit.Jobs.EnqueueJob(ctx, mediajobs.NewProcessJob(media.ID, media.ID, &tripID, sub)); err != nil {
				return err
			}
		}
		return s.mediaEvent(ctx, view)
	})
	if err != nil {
		return result, err
	}
	if isDuplicate {
		return s.mediaView(ctx, media)
	}
	return view, nil
}

// acquireConfirm은 업로드 확인을 한 번에 1건만 실행하게 한다. 원본 전체를 메모리에 올리기 때문이다.
func (s *Service) acquireConfirm(ctx context.Context) (func(), error) {
	s.confirmOnce.Do(func() { s.confirmSem = make(chan struct{}, 1) })
	select {
	case s.confirmSem <- struct{}{}:
		return func() { <-s.confirmSem }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// mediaJobKey는 작업 종류가 달라도 겹치지 않는 "종류:번호" 형식의 키이다.
func mediaJobKey(kind string, id domain.ID) string { return kind + ":" + id.String() }

func (s *Service) measure(stage string) func() {
	start := time.Now()
	return func() {
		if s.ObserveConfirm != nil {
			s.ObserveConfirm(stage, time.Since(start))
		}
	}
}

// assignPhoto는 비어 있는 날짜와 카드만 채운다.
func (s *Service) assignPhoto(ctx context.Context, trip domain.Trip, location *time.Location, media *domain.MediaItem) error {
	if media.TakenAt == nil {
		return nil
	}
	if media.DayID == nil {
		date := domain.Date(media.TakenAt.In(location).Format(time.DateOnly))
		if media.TakenOn != nil {
			date = *media.TakenOn
		}
		days, err := s.Days.ListByTrip(ctx, trip.ID)
		if err != nil {
			return err
		}
		for _, day := range days {
			if day.TravelDate == date {
				media.DayID = &day.ID
				break
			}
		}
	}
	if media.CardID != nil {
		return nil
	}
	card, err := s.PhotoMatcher.MatchPhoto(ctx, trip.ID, *media.TakenAt, media.Geom)
	if err == nil {
		media.CardID = &card
	}
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	return err
}

func (s *Service) ListMedia(ctx context.Context, _ string, query ports.MediaListQuery) (ports.Page[ports.MediaView], error) {
	var result ports.Page[ports.MediaView]
	if (query.MediaType != nil && !query.MediaType.Valid()) || (query.Scene != nil && !query.Scene.Valid()) {
		return result, domain.ErrValidation
	}
	var embedding *domain.Embedding
	if query.Query != nil && strings.TrimSpace(*query.Query) != "" {
		value, err := providerCall(ctx, s, "embedding", func(ctx context.Context) (domain.Embedding, error) { return s.Embedding.EmbedText(ctx, *query.Query) })
		if err != nil {
			return result, err
		}
		embedding = &value
	}
	page, err := s.Media.List(ctx, query, embedding)
	if err != nil {
		return result, err
	}
	result.Items = make([]ports.MediaView, 0, len(page.Items))
	result.NextCursor = page.NextCursor
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	for _, item := range page.Items {
		view, err := s.mediaView(ctx, item)
		if err != nil {
			return result, err
		}
		result.Items = append(result.Items, view)
	}
	return result, nil
}

func (s *Service) mediaView(ctx context.Context, item domain.MediaItem) (ports.MediaView, error) {
	view := ports.MediaView{Versioned: wrapVersion(item, item.Version)}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	for _, pair := range []struct {
		key *string
		url **string
	}{
		{&item.R2OriginalKey, &view.OriginalURL}, {item.R2ThumbSMKey, &view.ThumbSMURL}, {item.R2ThumbLGKey, &view.ThumbLGURL},
	} {
		if pair.key == nil || pair.key == &item.R2OriginalKey &&
			(item.OriginalState == domain.OriginalPending || item.OriginalState == domain.OriginalSkipped) {
			continue
		}
		signed, err := s.Storage.PresignDownload(ctx, *pair.key, signedURLTTL)
		if err := s.recordProvider("storage", err); err != nil {
			return view, providerError(err)
		}
		*pair.url = &signed.URL
	}
	return view, nil
}

// GetMedia는 사진 하나를 현재 상태와 새 서명 주소로 읽는다.
func (s *Service) GetMedia(ctx context.Context, _ string, id domain.ID) (ports.MediaView, error) {
	item, err := s.Media.Get(ctx, id)
	if err != nil {
		return ports.MediaView{}, err
	}
	return s.mediaView(ctx, item)
}

func (s *Service) PatchMedia(ctx context.Context, _ string, id domain.ID, in ports.MediaPatchInput) (ports.MediaView, error) {
	var view ports.MediaView
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		item, err := s.Media.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := checkVersion(item.Version, in.Version); err != nil {
			return err
		}
		setOptional(&item.DayID, in.DayID)
		setOptional(&item.CardID, in.CardID)
		item.IsFavorite = option(in.IsFavorite, item.IsFavorite)
		if item.TripID == nil && (item.DayID != nil || item.CardID != nil) {
			return domain.ErrValidation
		}
		if item.TripID != nil {
			if err := s.checkDay(ctx, *item.TripID, item.DayID); err != nil {
				return err
			}
			if err := s.checkCard(ctx, *item.TripID, item.CardID); err != nil {
				return err
			}
		}
		if err := s.Media.Update(ctx, item); err != nil {
			return err
		}
		item.Version++
		view, err = s.mediaView(ctx, item)
		if err != nil {
			return err
		}
		return s.mediaEvent(ctx, view)
	})
	return view, err
}

func (s *Service) mediaEvent(ctx context.Context, view ports.MediaView) error {
	item := view.Value
	if item.TripID == nil {
		return nil
	}
	return s.broadcast(ctx, *item.TripID, domain.EventMediaUpdated, domain.MediaUpdated{MediaID: item.ID, CardID: item.CardID,
		ThumbSMURL: view.ThumbSMURL, AIStatus: item.AIStatus, AITags: item.AITags, BurstGroupID: item.BurstGroupID})
}

// DeleteMedia는 사진을 30일 휴지통으로 옮긴다. 파일은 system.cleanup이 30일 뒤에 지운다.
func (s *Service) DeleteMedia(ctx context.Context, _ string, id domain.ID) error {
	return s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		item, err := s.Media.Get(ctx, id)
		if err != nil {
			return err
		}
		if item.TripID != nil {
			if err := s.TripLocker.LockTrip(ctx, *item.TripID); err != nil {
				return err
			}
		}
		if err := s.Trips.ClearCover(ctx, id); err != nil {
			return err
		}
		return s.Media.Delete(ctx, id)
	})
}

// voucherTimeout은 1.15.1의 예약표 요청이 기다리는 시간이다.
const voucherTimeout = 8 * time.Second

// ParseTravelVoucher는 요청 안에서 예약표를 읽는다. 새 앱과 웹은 영수증 작업의 ParseBooking을 쓴다.
func (s *Service) ParseTravelVoucher(ctx context.Context, sub string, tripID domain.ID, document ports.Document) (domain.VoucherDraft, error) {
	return s.parseVoucher(ctx, sub, tripID, document, voucherTimeout)
}

var _ receipts.BookingParser = (*Service)(nil)

// ParseBooking은 receipt.parse 작업이 예약표로 판정한 파일을 읽는다. 제한 시간은 작업이 ctx로 정한다.
// tripID가 빈 값이면 여행을 아직 정하지 않은 예약표이다. 원본은 스캔에만 두고 MediaID를 비운다.
func (s *Service) ParseBooking(ctx context.Context, sub string, tripID domain.ID, file ports.Document) (domain.VoucherDraft, error) {
	return s.parseVoucher(ctx, sub, tripID, file, 0)
}

// parseVoucher는 예약표를 읽고 원본을 여행의 사진으로 저장한다. limit가 0이면 ctx의 제한 시간만 쓴다.
func (s *Service) parseVoucher(ctx context.Context, sub string, tripID domain.ID, document ports.Document, limit time.Duration) (domain.VoucherDraft, error) {
	var result domain.VoucherDraft
	inTrip := tripID != domain.ID{}
	if inTrip {
		if _, err := s.Trips.Get(ctx, tripID); err != nil {
			return result, err
		}
	}
	data, err := io.ReadAll(io.LimitReader(document.Body, s.UploadLimit+1))
	if err != nil {
		return result, domain.ErrValidation
	}
	hash := sha256.Sum256(data)
	in := ports.MediaUploadInput{MediaType: domain.MediaVoucher, SHA256Hex: hex.EncodeToString(hash[:]), MIMEType: document.MIMEType, ByteSize: int64(len(data))}
	ext, err := s.validateUpload(in)
	if err != nil || http.DetectContentType(data) != in.MIMEType {
		return result, domain.ErrValidation
	}
	if limit > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, limit)
		defer cancel()
	}
	result, err = s.Parser.ParseTravelVoucher(ctx, ports.Document{MIMEType: document.MIMEType, Body: bytes.NewReader(data)})
	if err := s.recordProvider("document_parser", err); err != nil {
		return result, providerError(err)
	}
	if result.Details == nil || result.Details.Category() != result.Category || result.Details.Validate() != nil {
		return result, domain.ErrProviderUnavailable
	}
	if !inTrip {
		return result, nil
	}
	result.MediaID, err = s.saveVoucher(ctx, sub, tripID, in, ext, data)
	return result, err
}

// saveVoucher는 예약표 원본을 저장하고 사진 식별자를 반환한다. 같은 파일이 여행에 있으면 그 사진을 쓴다.
//
// 파일은 트랜잭션 밖에서 저장한다. 먼저 업로드로 기록하므로, 중간에 멈추거나 다른 요청이 먼저 저장해 쓰지 않게 된 파일은
// 기록이 만료될 때 정리된다.
func (s *Service) saveVoucher(ctx context.Context, sub string, tripID domain.ID, in ports.MediaUploadInput, ext string, data []byte) (domain.ID, error) {
	existing, err := s.existingMedia(ctx, tripID, in.SHA256Hex)
	if err == nil {
		return existing.ID, nil
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return domain.ID{}, err
	}
	id, err := newID()
	if err != nil {
		return id, err
	}
	uploadID, err := newID()
	if err != nil {
		return id, err
	}
	key := mediaPrefix(tripID, id) + "/original." + ext
	if err := s.Media.CreateUploads(ctx, []ports.MediaUpload{{ID: uploadID, MediaID: id, TripID: tripID, Role: "original", ObjectKey: key,
		MIMEType: in.MIMEType, ByteSize: in.ByteSize, SHA256Hex: in.SHA256Hex, CreatedBy: sub, ExpiresAt: now().Add(uploadRetention)}}); err != nil {
		return id, err
	}
	if err := s.recordProvider("storage", s.Storage.PutObject(ctx, key, in.MIMEType, bytes.NewReader(data))); err != nil {
		return id, providerError(err)
	}
	mediaID := id
	err = s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.TripLocker.LockTrip(ctx, tripID); err != nil {
			return err
		}
		existing, err := s.existingMedia(ctx, tripID, in.SHA256Hex)
		if err == nil {
			mediaID = existing.ID
			return nil
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		if err := s.Media.Create(ctx, domain.MediaItem{ID: id, TripID: &tripID, UploaderSub: sub, MediaType: domain.MediaVoucher, R2OriginalKey: key,
			SHA256Hex: in.SHA256Hex, MIMEType: in.MIMEType, ByteSize: in.ByteSize, AIStatus: domain.AIDone, IsGroupPrimary: true, Version: 1,
			CreatedAt: now()}); err != nil {
			return err
		}
		return s.Media.CompleteUploads(ctx, id)
	})
	return mediaID, err
}

func (s *Service) storeThumbnails(ctx context.Context, source image.Image, orientation int, small, large string) error {
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, thumbnail := range []struct {
		size int
		key  string
	}{{400, small}, {1600, large}} {
		wg.Go(func() {
			errs[i] = s.storeThumbnail(ctx, source, orientation, thumbnail.size, thumbnail.key)
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

func (s *Service) storeThumbnail(ctx context.Context, source image.Image, orientation, size int, key string) error {
	finish := s.measure("resize")
	img := resizePhoto(source, size, orientation)
	finish()
	if err := ctx.Err(); err != nil {
		return err
	}
	finish = s.measure("webp_encode")
	var data bytes.Buffer
	err := encodeThumbnail(&data, img)
	finish()
	if err != nil {
		return fmt.Errorf("encode thumbnail: %w", err)
	}
	defer s.measure("upload")()
	return providerError(s.recordProvider("storage", s.Storage.PutObject(ctx, key, "image/webp", &data)))
}
