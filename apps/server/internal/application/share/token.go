package share

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
)

const tokenBytes = 32

var tokenEncoding = base64.RawURLEncoding.Strict()

// NewToken은 256비트 난수의 base64url 43자와 저장할 SHA-256을 반환한다. 토큰은 저장하거나 로그에 남기지 않는다.
func NewToken() (token string, hash []byte) {
	var raw [tokenBytes]byte
	_, _ = rand.Read(raw[:]) // 오류를 반환하지 않는다.
	token = tokenEncoding.EncodeToString(raw[:])
	hash, _ = HashToken(token)
	return token, hash
}

// HashToken은 DB에서 찾을 SHA-256이다. NewToken이 만들 수 없는 값이면 false이다.
func HashToken(token string) ([]byte, bool) {
	if len(token) != tokenEncoding.EncodedLen(tokenBytes) {
		return nil, false
	}
	// DecodeString은 줄바꿈을 건너뛰므로 길이를 다시 확인한다.
	if raw, err := tokenEncoding.DecodeString(token); err != nil || len(raw) != tokenBytes {
		return nil, false
	}
	sum := sha256.Sum256([]byte(token))
	return sum[:], true
}
