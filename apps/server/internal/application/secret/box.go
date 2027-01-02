// Package secret은 결제 알림, 명세서, 메일의 원문을 암호화하고 교통카드 번호처럼 되돌릴 필요가 없는 값을 해시로 바꾼다.
//
// 키는 JOURNEY_LEDGER_ENC_KEY 하나이며, 암호화에만 그대로 쓴다. 해시의 키는 용도마다 HKDF로 따로 만든다.
// 키가 없는 서버도 시작한다. 그때 Box는 모든 호출에 domain.ErrProviderUnavailable을 반환하고 HTTP는 503으로 답한다.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

const (
	keySize    = 32
	keyIDBytes = 8
	infoPrefix = "journey.ledger."
)

// ErrUnreadable은 암호문을 열 수 없는 경우이다. 키를 잃었거나, 내용을 고쳤거나, 다른 행의 암호문이다.
var ErrUnreadable = errors.New("암호문을 열 수 없습니다")

// Purpose는 해시의 용도이다. 같은 값도 용도가 다르면 해시가 달라서 표끼리 맞춰 볼 수 없다.
type Purpose string

const (
	TransitCard Purpose = "transit-card" // 교통카드의 IDm
	MailMessage Purpose = "mail-message" // 메일의 Message-ID
	MailAddress Purpose = "mail-address" // 메일의 수신 주소
)

// Sealed는 DB의 raw_enc와 raw_key_id이다. Data는 nonce와 암호문을 이은 값이다.
type Sealed struct {
	Data  []byte
	KeyID string
}

// Cipher는 한 행의 원문을 암호화한다. table과 id가 추가 인증 자료라서 다른 표나 다른 행으로 옮긴 암호문은 열리지 않는다.
type Cipher interface {
	Seal(table string, id domain.ID, plain []byte) (Sealed, error)
	Open(table string, id domain.ID, sealed Sealed) ([]byte, error)
}

// Hasher는 비밀 키로 해시를 만든다.
type Hasher interface {
	// Hash는 지금 키로 만든 해시이다. 새로 저장할 때 쓴다.
	Hash(purpose Purpose, parts ...[]byte) ([]byte, error)
	// Hashes는 지금 키와 이전 키로 만든 해시이다. 키를 바꾼 뒤에도 먼저 저장한 중복을 찾을 때 쓴다.
	Hashes(purpose Purpose, parts ...[]byte) ([][]byte, error)
}

type ring struct {
	id   string
	key  []byte
	aead cipher.AEAD
}

// Box는 Cipher와 Hasher를 구현한다. nil이나 빈 Box는 키가 없는 서버이다.
type Box struct{ rings []ring }

var (
	_ Cipher = (*Box)(nil)
	_ Hasher = (*Box)(nil)
)

// ParseKey는 base64로 적은 32바이트 키를 읽는다. 오류에는 값을 넣지 않는다.
func ParseKey(raw string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(key) != keySize {
		return nil, errors.New("base64로 적은 32바이트 키가 아닙니다")
	}
	return key, nil
}

// New는 지금 키와 이전 키로 Box를 만든다. previous는 읽을 때만 쓰며 비울 수 있다. current가 비어 있으면 키가 없는 Box이다.
func New(current, previous []byte) (*Box, error) {
	box := new(Box)
	if len(current) == 0 {
		if len(previous) > 0 {
			return nil, errors.New("이전 키만 있고 지금 키가 없습니다")
		}
		return box, nil
	}
	for _, key := range [][]byte{current, previous} {
		if len(key) == 0 {
			continue
		}
		if len(key) != keySize {
			return nil, errors.New("암호화 키의 길이가 32바이트가 아닙니다")
		}
		block, err := aes.NewCipher(key)
		if err != nil {
			return nil, err
		}
		aead, err := cipher.NewGCM(block)
		if err != nil {
			return nil, err
		}
		id, err := derive(key, "key-id", keyIDBytes)
		if err != nil {
			return nil, err
		}
		box.rings = append(box.rings, ring{id: hex.EncodeToString(id), key: key, aead: aead})
	}
	return box, nil
}

func derive(key []byte, purpose string, size int) ([]byte, error) {
	return hkdf.Key(sha256.New, key, nil, infoPrefix+purpose, size)
}

// Ready는 키가 있는지를 뜻한다. 원문이 든 요청은 저장하기 전에 확인한다.
func (b *Box) Ready() bool { return b != nil && len(b.rings) > 0 }

func (b *Box) check() error {
	if !b.Ready() {
		return fmt.Errorf("%w: 암호화 키 없음", domain.ErrProviderUnavailable)
	}
	return nil
}

func aad(table string, id domain.ID) []byte { return []byte(table + ":" + id.String()) }

func (b *Box) Seal(table string, id domain.ID, plain []byte) (Sealed, error) {
	if err := b.check(); err != nil {
		return Sealed{}, err
	}
	if table == "" || !id.Valid() {
		return Sealed{}, fmt.Errorf("%w: 암호화할 행", domain.ErrValidation)
	}
	current := b.rings[0]
	nonce := make([]byte, current.aead.NonceSize(), current.aead.NonceSize()+len(plain)+current.aead.Overhead())
	if _, err := rand.Read(nonce); err != nil {
		return Sealed{}, err
	}
	return Sealed{Data: current.aead.Seal(nonce, nonce, plain, aad(table, id)), KeyID: current.id}, nil
}

func (b *Box) Open(table string, id domain.ID, sealed Sealed) ([]byte, error) {
	if err := b.check(); err != nil {
		return nil, err
	}
	for _, ring := range b.rings {
		if ring.id != sealed.KeyID {
			continue
		}
		size := ring.aead.NonceSize()
		if len(sealed.Data) < size {
			return nil, ErrUnreadable
		}
		plain, err := ring.aead.Open(nil, sealed.Data[:size], sealed.Data[size:], aad(table, id))
		if err != nil {
			return nil, ErrUnreadable
		}
		return plain, nil
	}
	return nil, ErrUnreadable
}

func (b *Box) Hash(purpose Purpose, parts ...[]byte) ([]byte, error) {
	hashes, err := b.hashes(1, purpose, parts)
	if err != nil {
		return nil, err
	}
	return hashes[0], nil
}

func (b *Box) Hashes(purpose Purpose, parts ...[]byte) ([][]byte, error) {
	return b.hashes(2, purpose, parts)
}

func (b *Box) hashes(limit int, purpose Purpose, parts [][]byte) ([][]byte, error) {
	if err := b.check(); err != nil {
		return nil, err
	}
	var result [][]byte
	for _, ring := range b.rings[:min(limit, len(b.rings))] {
		key, err := derive(ring.key, "hmac."+string(purpose), keySize)
		if err != nil {
			return nil, err
		}
		mac := hmac.New(sha256.New, key)
		write(mac, parts)
		result = append(result, mac.Sum(nil))
	}
	return result, nil
}

// Digest는 키 없이 만든 SHA-256이다. 짐작할 수 있어도 되는 중복 키에 쓰며, 키를 바꾸거나 키가 없어도 값이 같다.
func Digest(parts ...string) []byte {
	sum := sha256.New()
	values := make([][]byte, len(parts))
	for i, part := range parts {
		values[i] = []byte(part)
	}
	write(sum, values)
	return sum.Sum(nil)
}

// write는 길이를 앞에 붙여 쓴다. 붙이지 않으면 나눈 자리가 다른 값들이 같은 해시가 된다.
func write(target interface{ Write([]byte) (int, error) }, parts [][]byte) {
	var size [8]byte
	for _, part := range parts {
		binary.BigEndian.PutUint64(size[:], uint64(len(part)))
		_, _ = target.Write(size[:])
		_, _ = target.Write(part)
	}
}
