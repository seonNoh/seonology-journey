package application

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const mediaExtractExifJob = "media.extract_exif"

func (s *Service) runExtractExif(ctx context.Context, job domain.OutboxJob) error {
	var id domain.ID
	if err := json.Unmarshal(job.Payload, &id); err != nil {
		return domain.ErrValidation
	}
	item, err := s.Media.Get(ctx, id)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil || item.TripID == nil || item.MediaType != domain.MediaPhoto {
		return err
	}
	var header []byte
	if end := exifRangeEnd(item, s.UploadLimit); end >= 0 {
		header, err = s.Storage.GetObjectBytes(ctx, item.R2OriginalKey, &ports.ByteRange{Start: 0, End: end})
		if err := s.recordProvider("storage", err); err != nil {
			return err
		}
	}
	return s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		tripID := *item.TripID
		if err := s.TripLocker.LockTrip(ctx, tripID); err != nil {
			return err
		}
		latest, err := s.Media.Get(ctx, id)
		if errors.Is(err, domain.ErrNotFound) {
			return nil
		}
		if err != nil || latest.TripID == nil || *latest.TripID != tripID {
			return err
		}
		trip, err := s.Trips.Get(ctx, tripID)
		if err != nil {
			return err
		}
		location, err := time.LoadLocation(trip.Timezone)
		if err != nil {
			return err
		}
		extractPhotoMetadata(&latest, header, location)
		if err := s.assignPhoto(ctx, trip, location, &latest); err != nil {
			return err
		}
		store, err := s.mediaStore()
		if err != nil {
			return err
		}
		if err := store.SaveMetadata(ctx, latest); err != nil {
			return err
		}
		if latest.TakenAt != nil && latest.Geom != nil {
			if _, err := s.Kit.Jobs.EnqueueJob(ctx, places.NewVisitClusterJob(latest.UploaderSub, *latest.TakenAt, now())); err != nil {
				return err
			}
		}
		key := mediaJobKey(MediaAnalysisJob, id)
		return s.enqueue(ctx, &tripID, MediaAnalysisJob, &key, id)
	})
}

func exifRangeEnd(item domain.MediaItem, limit int64) int64 {
	switch item.MIMEType {
	case "image/jpeg":
		return min(item.ByteSize, photoHeaderBytes) - 1
	case "image/png", "image/webp":
		return min(item.ByteSize, limit) - 1
	default:
		return -1
	}
}
