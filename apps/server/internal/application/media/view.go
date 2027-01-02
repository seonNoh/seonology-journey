package media

import (
	"context"
	"io"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	mediafile "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	// OriginalURLTTL은 원본과 공유 화면의 주소가 유효한 시간이다.
	OriginalURLTTL = 15 * time.Minute
	// VariantURLTTL은 파생 파일의 주소가 유효한 시간이다. 6시간 단위로 같은 주소를 쓰므로 실제로는 6~12시간 남는다.
	VariantURLTTL = 12 * time.Hour
)

// Signer는 조회 주소를 만든다. ports.MediaStoragePort가 구현한다.
type Signer interface {
	PresignObject(ctx context.Context, request ports.ObjectDownload) (ports.SignedURL, error)
}

// Sign은 로그인한 사람에게 보낼 사진의 주소를 채운다. 공유 화면은 application/share가 따로 만든다.
//
//   - 원본이 서버에 없으면 원본 주소를 비운다. 원본은 「YYYYMMDD_HHMMSS_원래이름」으로 저장된다.
//   - 공유용 사본은 결과에 넣지 않는다.
//   - sm과 lg가 variants에 없으면 4단계까지의 썸네일 열을 쓴다.
func Sign(ctx context.Context, signer Signer, item domain.MediaItem, variants []domain.MediaVariant) (ports.MediaView, error) {
	view := ports.MediaView{Versioned: ports.Versioned[domain.MediaItem]{Value: item, Version: item.Version}, Variants: []ports.MediaVariantView{}}
	if item.OriginalState != domain.OriginalPending && item.OriginalState != domain.OriginalSkipped {
		signed, err := signer.PresignObject(ctx, ports.ObjectDownload{Key: item.R2OriginalKey, TTL: OriginalURLTTL, FileName: FileName(item)})
		if err != nil {
			return view, err
		}
		view.OriginalURL = &signed.URL
	}
	sign := func(key string) (string, error) {
		signed, err := signer.PresignObject(ctx, ports.ObjectDownload{Key: key, TTL: VariantURLTTL, Stable: true})
		return signed.URL, err
	}
	for _, variant := range variants {
		if variant.Kind == domain.VariantShare {
			continue
		}
		url, err := sign(variant.R2Key)
		if err != nil {
			return view, err
		}
		view.Variants = append(view.Variants, ports.MediaVariantView{Kind: variant.Kind, URL: url, MIMEType: variant.MIMEType, ByteSize: variant.ByteSize,
			WidthPx: variant.WidthPx, HeightPx: variant.HeightPx})
		switch variant.Kind {
		case domain.VariantSmall:
			view.ThumbSMURL = &url
		case domain.VariantLarge:
			view.ThumbLGURL = &url
		}
	}
	for _, thumbnail := range []struct {
		key *string
		url **string
	}{{item.R2ThumbSMKey, &view.ThumbSMURL}, {item.R2ThumbLGKey, &view.ThumbLGURL}} {
		if *thumbnail.url != nil || thumbnail.key == nil {
			continue
		}
		url, err := sign(*thumbnail.key)
		if err != nil {
			return view, err
		}
		*thumbnail.url = &url
	}
	return view, nil
}

// FileName은 원본을 내려받을 때의 이름이다. 촬영 시각이 없으면 등록 시각을, 시간대를 모르면 일본 시각을 쓴다.
func FileName(item domain.MediaItem) string {
	zone := time.FixedZone("Asia/Tokyo", 9*60*60)
	if item.TakenTZ != nil {
		if found, ok := mediafile.Zone(*item.TakenTZ); ok {
			zone = found
		}
	}
	at, name := item.CreatedAt, ""
	if item.TakenAt != nil {
		at = *item.TakenAt
	}
	if item.OriginalName != nil {
		name = *item.OriginalName
	}
	return mediafile.DownloadName(name, at, zone, mediafile.Format(item.MIMEType))
}

// ObjectReader는 저장소의 파일을 구간별로 읽는 io.ReaderAt이다. mediafile.ReadVideo와 mediafile.HasLocation에 쓴다.
type ObjectReader struct {
	Context context.Context
	Storage ports.StoragePort
	Key     string
}

func (r ObjectReader) ReadAt(p []byte, offset int64) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	data, err := r.Storage.GetObjectBytes(r.Context, r.Key, &ports.ByteRange{Start: offset, End: offset + int64(len(p)) - 1})
	if err != nil {
		return 0, err
	}
	n := copy(p, data)
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}
