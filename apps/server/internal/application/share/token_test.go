package share

import (
	"bytes"
	"crypto/sha256"
	"regexp"
	"strings"
	"testing"
)

func TestNewToken(t *testing.T) {
	shape := regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	seen := make(map[string]bool)
	for range 1000 {
		token, hash := NewToken()
		if !shape.MatchString(token) || seen[token] {
			t.Fatalf("잘못되었거나 겹치는 토큰이다: %d자", len(token))
		}
		seen[token] = true
		sum := sha256.Sum256([]byte(token))
		if found, ok := HashToken(token); !ok || !bytes.Equal(found, hash) || !bytes.Equal(hash, sum[:]) {
			t.Fatal("저장한 값으로 토큰을 찾을 수 없다")
		}
	}
}

func TestHashTokenRejectsOtherShapes(t *testing.T) {
	valid := strings.Repeat("A", 43)
	if _, ok := HashToken(valid); !ok {
		t.Fatal("올바른 토큰을 거절했다")
	}
	for name, token := range map[string]string{
		"빈 값": "", "짧은 값": valid[:42], "긴 값": valid + "A", "채움 문자": valid[:42] + "=", "다른 문자": valid[:42] + "/",
		"줄바꿈": valid[:42] + "\n", "남는 비트": valid[:42] + "B",
	} {
		if hash, ok := HashToken(token); ok || hash != nil {
			t.Errorf("%s: 거절하지 않았다", name)
		}
	}
}
