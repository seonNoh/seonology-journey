package application

import (
	"context"
	"image"
	"net/http"
	"strconv"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	maxPosterBytes     = 2 << 20
	posterByteSize     = "poster-byte-size"
	posterMIMEType     = "poster-mime-type"
	posterModeMetadata = "poster-mode"
	posterRequired     = "required"
	posterOmitted      = "omitted"
)

func validatePoster(poster ports.PosterUploadInput) error {
	if poster.ByteSize < 1 || poster.ByteSize > maxPosterBytes ||
		(poster.MIMEType != "image/jpeg" && poster.MIMEType != "image/webp") {
		return domain.ErrValidation
	}
	return nil
}

func posterKey(prefix string) string { return prefix + "/poster" }

func (s *Service) presignVideoPoster(ctx context.Context, prefix string, poster ports.PosterUploadInput) (ports.PresignedObject, error) {
	key := posterKey(prefix)
	signed, err := providerCall(ctx, s, "storage", func(ctx context.Context) (ports.SignedURL, error) {
		return s.Storage.PresignUpload(ctx, ports.ObjectUpload{
			Key: key, MIMEType: poster.MIMEType, ByteSize: poster.ByteSize, TTL: signedURLTTL,
			Metadata: map[string]string{posterByteSize: strconv.FormatInt(poster.ByteSize, 10), posterMIMEType: poster.MIMEType},
		})
	})
	return ports.PresignedObject{ObjectKey: key, SignedURL: signed}, err
}

func (s *Service) readVideoPoster(ctx context.Context, key string) (image.Image, error) {
	content, err := s.Storage.GetObjectContent(ctx, key, nil, maxPosterBytes)
	if err := s.recordProvider("storage", err); err != nil {
		return nil, providerError(err)
	}
	size, err := strconv.ParseInt(content.Metadata[posterByteSize], 10, 64)
	declared := ports.PosterUploadInput{MIMEType: content.Metadata[posterMIMEType], ByteSize: size}
	if err != nil || validatePoster(declared) != nil || int64(len(content.Bytes)) != declared.ByteSize ||
		content.MIMEType != declared.MIMEType || http.DetectContentType(content.Bytes) != declared.MIMEType {
		return nil, domain.ErrValidation
	}
	return decodePhoto(content.Bytes)
}

func (s *Service) enqueuePosterDeletion(ctx context.Context, tripID, mediaID domain.ID, key string) error {
	dedup := "delete-poster:" + mediaID.String()
	return s.enqueue(ctx, &tripID, mediaDeleteJob, &dedup, []string{key})
}
