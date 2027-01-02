package share

import (
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

type Kind string

const (
	KindTrip  Kind = "trip"
	KindAlbum Kind = "album"
)

// Link는 주인이 보는 공유 링크이다.
type Link struct {
	ID            domain.ID
	Kind          Kind
	TripID        *domain.ID
	AlbumID       *domain.ID
	Title         string
	IncludePlan   bool
	AllowOriginal bool
	CreatedBy     string
	CreatedAt     time.Time
	ExpiresAt     time.Time
	RevokedAt     *time.Time
	ViewCount     int
	// URL은 만든 직후의 응답에만 있다. 토큰을 저장하지 않으므로 다시 알려 줄 수 없다.
	URL *string
}

type LinkInput struct {
	ID            domain.ID
	Kind          Kind
	TripID        *domain.ID
	AlbumID       *domain.ID
	Title         string
	IncludePlan   bool
	AllowOriginal bool
	// ExpiresInDays가 nil이면 DefaultDays이다.
	ExpiresInDays *int
}

// PublicShare는 로그인하지 않은 사람이 보는 내용이다. 여기에 없는 값은 공유하지 않는다.
//
// 사진의 촬영 시각, 위치, 장소, 기기, 파일 이름, 설명, 태그, SHA-256, 올린 사람과 여행·날짜·카드·방문의 번호를 넣지 않는다.
// 새 값을 더하려면 공유해도 되는지 먼저 확인한다.
type PublicShare struct {
	Kind  Kind
	Title string
	Items []PublicItem
	// Days는 IncludePlan이고 첫 쪽일 때만 채운다.
	Days       []PublicDay
	NextCursor *string
}

// PublicItem의 주소는 URLTTL 동안만 유효하다.
type PublicItem struct {
	ID       domain.ID
	Kind     domain.MediaType
	ThumbURL string
	// ViewURL은 사진이면 lg, 동영상이면 위치가 없는 재생본이다.
	ViewURL string
	// OriginalURL은 AllowOriginal이고 위치를 뺀 JPEG이 준비되었을 때만 있다. 저장된 원본의 주소는 넣지 않는다.
	OriginalURL *string
	WidthPx     *int
	HeightPx    *int
	TakenOn     *domain.Date
}

// PublicDay의 Cards는 숙소 카드를 뺀 카드 제목이다. 하루 이야기와 메모는 넣지 않는다.
// 날짜에 붙인 이름은 지역 이름뿐이고 지역은 공유하지 않으므로 Title은 항상 nil이다.
type PublicDay struct {
	Date  domain.Date
	Title *string
	Cards []string
}

// DownloadInput은 TripID, AlbumID, MediaIDs 가운데 하나만 있어야 한다.
type DownloadInput struct {
	TripID   *domain.ID
	AlbumID  *domain.ID
	MediaIDs []domain.ID
}

type DownloadFile struct {
	URL       string
	FileName  string
	ItemCount int
	ByteSize  int64
	ExpiresAt time.Time
}

type DownloadResult struct {
	Files []DownloadFile
	// Skipped는 원본이 서버에 없어 뺀 사진과 동영상의 수이다.
	Skipped int
}

// Archive는 zip 파일 하나의 내용이다. 주소를 만들 때 exports.params에 저장한다.
type Archive struct {
	FileName string         `json:"file_name"`
	Entries  []ArchiveEntry `json:"entries"`
}

type ArchiveEntry struct {
	Key      string    `json:"key"`
	Name     string    `json:"name"`
	TakenAt  time.Time `json:"taken_at"`
	ByteSize int64     `json:"byte_size"`
}

// Asset은 링크로 볼 수 있는 사진이나 동영상의 파일이다. 저장소의 키에는 사진 번호와 등록 연도만 들어 있다.
type Asset struct {
	ID       domain.ID
	TripID   *domain.ID
	Kind     domain.MediaType
	SmallKey string
	LargeKey string
	// Playback은 동영상에만 있다. 위치가 없는지는 서비스가 확인한다.
	Playback *Playback
	// CopyKey는 위치를 뺀 JPEG이다. 아직 만들지 않았으면 nil이다.
	CopyKey  *string
	WidthPx  *int
	HeightPx *int
	TakenOn  *domain.Date
}

type Playback struct {
	Key       string
	ByteSize  int64
	CreatedAt time.Time
}

type CopyTarget struct {
	MediaID domain.ID
	TripID  *domain.ID
}

// Source는 공유용 사본을 만들 원본이다.
type Source struct {
	Key      string
	MIMEType string
	ByteSize int64
}

// Originals는 내려받을 원본이다. Title은 여행이나 앨범의 제목이며 사진을 골라 받으면 비어 있다.
type Originals struct {
	Title string
	Items []domain.MediaItem
}
