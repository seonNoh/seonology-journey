package domain

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"time"
)

var (
	ErrNotFound        = errors.New("대상을 찾을 수 없습니다")
	ErrVersionConflict = errors.New("버전이 일치하지 않습니다")
	ErrUnauthorized    = errors.New("로그인이 필요합니다")
	ErrForbidden       = errors.New("접근 권한이 없습니다")
	ErrAlreadyExists   = errors.New("이미 존재하는 항목입니다")
	// ErrConflict는 같은 번호의 내용이 다르거나 다른 요청이 처리하는 중인 경우이다. 버전이 다르면 ErrVersionConflict를 쓴다.
	ErrConflict            = errors.New("다른 요청과 겹칩니다")
	ErrJobPending          = errors.New("job dependency pending")
	ErrProviderUnavailable = errors.New("공급자를 사용할 수 없습니다")
	ErrRateLimited         = errors.New("요청 한도를 초과했습니다")
	ErrValidation          = errors.New("값이 올바르지 않습니다")
	ErrIdempotencyMismatch = errors.New("같은 멱등 키로 다른 내용을 보냈습니다")
	ErrCursorExpired       = errors.New("보관 기간이 지난 커서입니다")
)

// VersionConflictError는 낙관적 잠금 검사에서 확인한 현재 버전을 담는다.
type VersionConflictError struct {
	CurrentVersion int
}

func (e VersionConflictError) Error() string {
	return fmt.Sprintf("%s (현재 버전 %d)", ErrVersionConflict, e.CurrentVersion)
}

func (e VersionConflictError) Unwrap() error {
	return ErrVersionConflict
}

// ID는 UUIDv7의 16바이트 값이다.
type ID [16]byte

// ParseID는 하이픈을 포함한 UUIDv7 문자열을 읽는다.
func ParseID(value string) (ID, error) {
	var id ID
	if err := id.UnmarshalText([]byte(value)); err != nil {
		return ID{}, err
	}
	return id, nil
}

// Valid는 UUIDv7 버전과 RFC 9562 변형 비트를 검사한다.
func (id ID) Valid() bool {
	return id[6]>>4 == 7 && id[8]>>6 == 2
}

func (id ID) String() string {
	value := hex.EncodeToString(id[:])
	return value[:8] + "-" + value[8:12] + "-" + value[12:16] + "-" + value[16:20] + "-" + value[20:]
}

func (id ID) MarshalText() ([]byte, error) {
	if !id.Valid() {
		return nil, fmt.Errorf("%w: UUIDv7", ErrValidation)
	}
	return []byte(id.String()), nil
}

func (id *ID) UnmarshalText(value []byte) error {
	if len(value) != 36 || value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' {
		return fmt.Errorf("%w: UUIDv7", ErrValidation)
	}

	var digits [32]byte
	copy(digits[:8], value[:8])
	copy(digits[8:12], value[9:13])
	copy(digits[12:16], value[14:18])
	copy(digits[16:20], value[19:23])
	copy(digits[20:], value[24:])

	var parsed ID
	if _, err := hex.Decode(parsed[:], digits[:]); err != nil || !parsed.Valid() {
		return fmt.Errorf("%w: UUIDv7", ErrValidation)
	}
	*id = parsed
	return nil
}

// Date는 시간대가 없는 YYYY-MM-DD 달력 날짜이다.
type Date string

func (d Date) Valid() bool {
	_, err := time.Parse(time.DateOnly, string(d))
	return err == nil
}

// Point는 WGS84 위도와 경도이다.
type Point struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

func (p Point) Valid() bool {
	return p.Lat >= -90 && p.Lat <= 90 && p.Lng >= -180 && p.Lng <= 180
}

// Amount는 정밀도 손실 없이 소수점 두 자리 금액을 100배 한 정수로 보관한다.
type Amount int64

func (a Amount) MarshalJSON() ([]byte, error) {
	return []byte(big.NewRat(int64(a), 100).FloatString(2)), nil
}

func (a *Amount) UnmarshalJSON(data []byte) error {
	if !json.Valid(data) {
		return fmt.Errorf("%w: 금액", ErrValidation)
	}
	amount, ok := new(big.Rat).SetString(string(bytes.TrimSpace(data)))
	if !ok {
		return fmt.Errorf("%w: 금액", ErrValidation)
	}
	amount.Mul(amount, big.NewRat(100, 1))
	if !amount.IsInt() || !amount.Num().IsInt64() {
		return fmt.Errorf("%w: 금액 범위 또는 소수점 자릿수", ErrValidation)
	}
	*a = Amount(amount.Num().Int64())
	return nil
}

// Embedding은 이미지 및 텍스트 검색에 쓰는 1024차원 벡터이다.
type Embedding [1024]float32
