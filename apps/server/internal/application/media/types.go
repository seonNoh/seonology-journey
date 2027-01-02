package media

import (
	"image"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	mediafile "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// UploadRole은 올리는 파일의 종류이다. original이 아닌 값은 domain.VariantKind와 같은 이름을 쓴다.
type UploadRole string

const (
	RoleOriginal UploadRole = "original"
	RolePlayback UploadRole = "playback"
	RolePoster   UploadRole = "poster"
	RolePreview  UploadRole = "preview"
	RoleMotion   UploadRole = "motion"
)

func (r UploadRole) Valid() bool {
	switch r {
	case RoleOriginal, RolePlayback, RolePoster, RolePreview, RoleMotion:
		return true
	default:
		return false
	}
}

// Variant는 original이면 false이다.
func (r UploadRole) Variant() (domain.VariantKind, bool) {
	return domain.VariantKind(r), r.Valid() && r != RoleOriginal
}

type UploadStatus string

const (
	UploadOpen       UploadStatus = "open"
	UploadCompleting UploadStatus = "completing"
	UploadDone       UploadStatus = "done"
	UploadAborted    UploadStatus = "aborted"
)

// UploadMetadata는 올리는 기기가 읽은 촬영 정보이다. media_uploads.metadata에 그대로 저장한다.
type UploadMetadata struct {
	OriginalName    *string       `json:"original_name,omitempty"`
	TakenAt         *time.Time    `json:"taken_at,omitempty"`
	TakenTZ         *string       `json:"taken_tz,omitempty"`
	Location        *domain.Point `json:"location,omitempty"`
	WidthPx         *int          `json:"width_px,omitempty"`
	HeightPx        *int          `json:"height_px,omitempty"`
	DurationMs      *int          `json:"duration_ms,omitempty"`
	IsMotionPhoto   bool          `json:"is_motion_photo,omitempty"`
	CameraMakeModel *string       `json:"camera_make_model,omitempty"`
	// FaceScore는 0부터 1까지이며 얼굴이 없으면 nil이다.
	FaceScore *float64 `json:"face_score,omitempty"`
}

type UploadInput struct {
	ID        domain.ID
	MediaID   domain.ID
	Role      UploadRole
	TripID    *domain.ID
	MIMEType  string
	ByteSize  int64
	SHA256Hex string
	// OriginalSkipped이면 주소를 발급하지 않고 원본 정보만 등록한다. RoleOriginal인 동영상에만 쓸 수 있다.
	OriginalSkipped bool
	Metadata        UploadMetadata
}

// Upload는 media_uploads의 한 행이다.
type Upload struct {
	ID        domain.ID
	MediaID   domain.ID
	Role      UploadRole
	TripID    *domain.ID
	R2Key     string
	MIMEType  string
	ByteSize  int64
	SHA256Hex string
	// R2UploadID와 PartSize는 여러 조각으로 올릴 때만 있다.
	R2UploadID *string
	PartSize   *int
	Metadata   UploadMetadata
	Status     UploadStatus
	CreatedBy  string
	CreatedAt  time.Time
	ExpiresAt  time.Time
}

// PartCount는 전송할 조각 수이다. 주소 하나로 보내는 파일은 1이다.
func (u Upload) PartCount() int {
	if u.PartSize == nil || *u.PartSize < 1 {
		return 1
	}
	size := int64(*u.PartSize)
	return int((u.ByteSize + size - 1) / size)
}

// PartBytes는 number번째 조각의 크기이다. 마지막 조각만 작을 수 있고, 없는 번호이면 0이다.
func (u Upload) PartBytes(number int) int64 {
	count := u.PartCount()
	switch {
	case number < 1 || number > count:
		return 0
	case count == 1:
		return u.ByteSize
	case number == count:
		return u.ByteSize - int64(count-1)*int64(*u.PartSize)
	}
	return int64(*u.PartSize)
}

// UploadView는 POST와 GET /uploads의 응답이다.
type UploadView struct {
	Upload
	Parts []ports.ObjectPart
	// Target은 조각 없이 한 번에 보낼 때의 주소이다.
	Target *ports.SignedURL
	// ExistingMediaID가 있으면 같은 파일이 이미 있으므로 보내지 않는다.
	ExistingMediaID *domain.ID
}

type PartTarget struct {
	Number int
	Target ports.SignedURL
}

// Detail은 사진 하나의 상세이다. TransactionIDs에는 조회하는 사람이 볼 수 있는 거래만 넣는다.
type Detail struct {
	ports.MediaView
	TransactionIDs []domain.ID
	// BurstIDs는 같은 묶음의 사진이며 자기 자신을 포함한다. 묶음이 없으면 비어 있다.
	BurstIDs []domain.ID
	// BackedUpAt은 원본이 NAS에 복사된 시각이다. 확인하지 못했으면 nil이다.
	BackedUpAt *time.Time
	ScenesMs   []int
}

// DateCount는 촬영지 날짜별 사진 수이다.
type DateCount struct {
	Date  domain.Date
	Count int
}

type BatchAction string

const (
	BatchTrash      BatchAction = "trash"
	BatchRestore    BatchAction = "restore"
	BatchFavorite   BatchAction = "favorite"
	BatchUnfavorite BatchAction = "unfavorite"
	BatchSetTrip    BatchAction = "set_trip"
	BatchSetVisit   BatchAction = "set_visit"
	BatchSetPrimary BatchAction = "set_primary"
)

type VersionedID struct {
	ID      domain.ID
	Version int
}

type BatchInput struct {
	Action BatchAction
	Items  []VersionedID
	// TripID와 VisitID가 nil이면 set_trip과 set_visit은 연결을 끊는다.
	TripID  *domain.ID
	VisitID *domain.ID
}

type ConflictReason string

const (
	ConflictVersion   ConflictReason = "version"
	ConflictDuplicate ConflictReason = "duplicate" // 옮길 여행에 같은 파일이 있다
)

type BatchConflict struct {
	VersionedID
	Reason ConflictReason
}

type BatchResult struct {
	Succeeded []domain.ID
	Conflicts []BatchConflict
	Missing   []domain.ID
}

// ClusterQuery의 경계는 WGS 84 경도와 위도이다.
type ClusterQuery struct {
	West, South, East, North float64
	Zoom                     int
	TripID                   *domain.ID
	From, To                 *domain.Date
}

// Cluster는 지도의 한 칸이다. 대표 사진의 썸네일이 아직 없으면 ThumbURL이 nil이다.
type Cluster struct {
	Center   domain.Point
	Count    int
	MediaID  domain.ID
	ThumbURL *string
}

type CleanupKind string

const (
	CleanupBurst      CleanupKind = "burst"
	CleanupDuplicate  CleanupKind = "duplicate"
	CleanupBlurry     CleanupKind = "blurry"
	CleanupLargeVideo CleanupKind = "large_video"
)

// CleanupGroup은 정리할 사진 묶음이다. KeepIDs에는 대표, 사용자가 고른 대표, 즐겨찾기가 들어간다.
type CleanupGroup struct {
	Kind    CleanupKind
	Items   []ports.MediaView
	KeepIDs []domain.ID
	// ByteSize는 KeepIDs를 뺀 사진의 합계 크기이다.
	ByteSize int64
}

// Album의 MediaIDs는 앨범 순서이며 휴지통의 사진은 빠진다. 앨범에서 지운 것은 아니므로 되살리면 다시 나온다.
type Album struct {
	ID           domain.ID
	Title        string
	TripID       *domain.ID
	CoverMediaID *domain.ID
	// CoverKey는 정한 표지의 sm이고, 정한 표지가 없으면 첫 사진의 sm이다.
	CoverKey  *string
	CoverURL  *string
	MediaIDs  []domain.ID
	CreatedBy string
	Version   int
	UpdatedAt time.Time
}

type AlbumInput struct {
	ID       domain.ID
	Title    string
	TripID   *domain.ID
	MediaIDs []domain.ID
}

type AlbumPatch struct {
	Version      int
	Title        *string
	CoverMediaID ports.PatchField[domain.ID]
}

// AlbumItems는 Remove, Add, Order의 순서로 적용한다.
type AlbumItems struct {
	Version int
	Add     []domain.ID
	Remove  []domain.ID
	// Order가 있으면 앨범의 모든 사진을 이 순서로 놓는다.
	Order []domain.ID
}

// Track은 이동 경로 한 구간이다. Polyline은 Google Encoded Polyline이며 소수점 다섯째 자리까지이다.
type Track struct {
	ID        domain.ID
	TripID    domain.ID
	DayID     *domain.ID
	UserSub   string
	Mode      string
	StartedAt time.Time
	EndedAt   time.Time
	Polyline  string
	DistanceM int
	Version   int
}

type TrackInput struct {
	ID        domain.ID
	Mode      string
	StartedAt time.Time
	EndedAt   time.Time
	Polyline  string
	DistanceM int
}

// SearchHit은 문장 검색의 결과이다. MatchMs는 동영상에서 가장 가까운 장면의 시각이다.
type SearchHit struct {
	MediaID domain.ID
	MatchMs *int
}

// Image는 저장할 파일로 만든 사진이다.
type Image struct {
	Data     []byte
	MIMEType string
	WidthPx  int
	HeightPx int
}

// Thumbnails는 원본 하나를 한 번 읽어 만든 결과이다.
type Thumbnails struct {
	// WidthPx와 HeightPx는 바로 세운 원본의 크기이다.
	WidthPx  int
	HeightPx int
	Small    Image
	Large    Image
	// Gray는 Small과 같은 크기의 밝기 이미지이다. mediafile.DHash와 mediafile.Sharpness에 쓴다.
	Gray *image.Gray
	// EXIF는 원본의 TIFF 블록이다. 앞의 "Exif\0\0"은 뺀다. 없으면 nil이다.
	EXIF []byte
}

// BurstPhoto는 연속 사진을 묶을 때 쓰는 값으로 바꾼다. 촬영 시각이 없으면 false이다.
func BurstPhoto(item domain.MediaItem) (mediafile.BurstPhoto, bool) {
	if item.TakenAt == nil {
		return mediafile.BurstPhoto{}, false
	}
	photo := mediafile.BurstPhoto{ID: item.ID.String(), TakenAt: *item.TakenAt, Location: (*mediafile.Point)(item.Geom),
		Sharpness: float(item.Sharpness), AIScore: float(item.AIScore), FaceScore: float(item.FaceScore),
		Locked: item.PrimaryLocked, Favorite: item.IsFavorite}
	if item.Embedding != nil {
		photo.Embedding = item.Embedding[:]
	}
	return photo, true
}

func float(value *float32) *float64 {
	if value == nil {
		return nil
	}
	wide := float64(*value)
	return &wide
}
