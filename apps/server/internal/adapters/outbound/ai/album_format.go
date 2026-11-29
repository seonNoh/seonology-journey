package ai

import (
	"encoding/json"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type JourneyAlbumFormat struct{}

func (JourneyAlbumFormat) Params(request ports.AlbumCurationRequest) (map[string]any, error) {
	if len(request.Photos) > ports.AlbumCurationMaxPhotos {
		return nil, domain.ErrValidation
	}
	type photo struct {
		MediaID domain.ID `json:"media_id"`
		URL     string    `json:"url"`
	}
	photos := make([]photo, 0, len(request.Photos))
	for _, item := range request.Photos {
		photos = append(photos, photo{MediaID: item.MediaID, URL: item.URL})
	}
	return map[string]any{"trip_id": request.TripID, "photos": photos}, nil
}

func (JourneyAlbumFormat) Result(raw json.RawMessage, _ []json.RawMessage) (ports.AlbumCurationResult, error) {
	var result struct {
		Highlights []domain.ID `json:"highlight_media_ids"`
		Cover      *domain.ID  `json:"cover_media_id"`
		Failed     []domain.ID `json:"failed_media_ids"`
	}
	if err := json.Unmarshal(raw, &result); err != nil || result.Highlights == nil {
		return ports.AlbumCurationResult{}, domain.ErrProviderUnavailable
	}
	return ports.AlbumCurationResult{HighlightIDs: result.Highlights, CoverCandidate: result.Cover, FailedMediaIDs: result.Failed}, nil
}
