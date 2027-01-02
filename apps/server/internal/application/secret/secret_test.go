package secret

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func key(fill byte) []byte { return bytes.Repeat([]byte{fill}, keySize) }

func rowID() domain.ID { return domain.ID(uuid.Must(uuid.NewV7())) }

func box(t *testing.T, current, previous []byte) *Box {
	t.Helper()
	made, err := New(current, previous)
	if err != nil {
		t.Fatal(err)
	}
	return made
}

func TestSealBindsRowAndTable(t *testing.T) {
	b, id, plain := box(t, key(1), nil), rowID(), []byte("원문")
	sealed, err := b.Seal("ledger_captures", id, plain)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed.Data, plain) || len(sealed.KeyID) != 2*keyIDBytes {
		t.Fatalf("암호문 %d바이트, 키 번호 %q", len(sealed.Data), sealed.KeyID)
	}
	if got, err := b.Open("ledger_captures", id, sealed); err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("복호화 %v", err)
	}
	again, err := b.Seal("ledger_captures", id, plain)
	if err != nil || bytes.Equal(again.Data, sealed.Data) {
		t.Fatalf("같은 nonce를 다시 썼다: %v", err)
	}
	broken := bytes.Clone(sealed.Data)
	broken[len(broken)-1] ^= 1
	for name, open := range map[string]func() ([]byte, error){
		"다른 행":     func() ([]byte, error) { return b.Open("ledger_captures", rowID(), sealed) },
		"다른 표":     func() ([]byte, error) { return b.Open("mail_messages", id, sealed) },
		"고친 내용":    func() ([]byte, error) { return b.Open("ledger_captures", id, Sealed{broken, sealed.KeyID}) },
		"짧은 내용":    func() ([]byte, error) { return b.Open("ledger_captures", id, Sealed{sealed.Data[:5], sealed.KeyID}) },
		"모르는 키":    func() ([]byte, error) { return box(t, key(2), nil).Open("ledger_captures", id, sealed) },
		"키 번호만 바꿈": func() ([]byte, error) { return b.Open("ledger_captures", id, Sealed{sealed.Data, "00"}) },
	} {
		if plain, err := open(); !errors.Is(err, ErrUnreadable) || plain != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, bad := range []func() (Sealed, error){
		func() (Sealed, error) { return b.Seal("", id, plain) },
		func() (Sealed, error) { return b.Seal("ledger_captures", domain.ID{}, plain) },
	} {
		if _, err := bad(); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("행을 모르는 암호화: %v", err)
		}
	}
}

func TestPreviousKey(t *testing.T) {
	id, old, rotated := rowID(), box(t, key(1), nil), box(t, key(2), key(1))
	sealed, err := old.Seal("ledger_imports", id, []byte("원문"))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := rotated.Open("ledger_imports", id, sealed); err != nil || string(got) != "원문" {
		t.Fatalf("이전 키로 복호화: %v", err)
	}
	fresh, err := rotated.Seal("ledger_imports", id, []byte("원문"))
	if err != nil || fresh.KeyID == sealed.KeyID {
		t.Fatalf("새 키로 암호화하지 않았다: %v", err)
	}
	if _, err := old.Open("ledger_imports", id, fresh); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("이전 키로 새 암호문이 열렸다: %v", err)
	}

	before, err := old.Hash(TransitCard, []byte("카드"))
	if err != nil {
		t.Fatal(err)
	}
	both, err := rotated.Hashes(TransitCard, []byte("카드"))
	if err != nil || len(both) != 2 || !bytes.Equal(both[1], before) || bytes.Equal(both[0], before) {
		t.Fatalf("키를 바꾼 뒤의 해시 %d개, %v", len(both), err)
	}
}

func TestHashSeparatesPurposeAndParts(t *testing.T) {
	b := box(t, key(1), nil)
	hash := func(purpose Purpose, parts ...string) string {
		t.Helper()
		values := make([][]byte, len(parts))
		for i, part := range parts {
			values[i] = []byte(part)
		}
		sum, err := b.Hash(purpose, values...)
		if err != nil || len(sum) != 32 {
			t.Fatalf("해시 %d바이트, %v", len(sum), err)
		}
		return string(sum)
	}
	first, again := hash(TransitCard, "a", "b"), hash(TransitCard, "a", "b")
	if first != again {
		t.Error("같은 값의 해시가 다르다")
	}
	if hash(TransitCard, "a") == hash(MailMessage, "a") {
		t.Error("용도가 다른데 해시가 같다")
	}
	if hash(TransitCard, "ab", "c") == hash(TransitCard, "a", "bc") || bytes.Equal(Digest("ab", "c"), Digest("a", "bc")) {
		t.Error("나눈 자리가 다른데 해시가 같다")
	}
	if !bytes.Equal(Digest("a", "b"), Digest("a", "b")) || len(Digest()) != 32 {
		t.Error("키 없는 해시가 일정하지 않다")
	}
}

func TestMissingKey(t *testing.T) {
	var none *Box
	for name, b := range map[string]*Box{"nil": none, "빈 키": box(t, nil, nil)} {
		if b.Ready() {
			t.Errorf("%s: 준비된 상태이다", name)
		}
		_, seal := b.Seal("ledger_captures", rowID(), []byte("원문"))
		_, open := b.Open("ledger_captures", rowID(), Sealed{})
		_, hash := b.Hash(TransitCard, []byte("카드"))
		_, hashes := b.Hashes(TransitCard, []byte("카드"))
		for _, err := range []error{seal, open, hash, hashes} {
			if !errors.Is(err, domain.ErrProviderUnavailable) {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
	if _, err := New(nil, key(1)); err == nil {
		t.Error("이전 키만 있는 설정을 받았다")
	}
	if _, err := New(key(1)[:16], nil); err == nil {
		t.Error("짧은 키를 받았다")
	}
}

func TestParseKey(t *testing.T) {
	good := base64.StdEncoding.EncodeToString(key(7))
	if got, err := ParseKey(good); err != nil || !bytes.Equal(got, key(7)) {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "abc", good + "\n\n!", base64.StdEncoding.EncodeToString(key(7)[:31])} {
		if _, err := ParseKey(bad); err == nil || bad != "" && strings.Contains(err.Error(), bad) {
			t.Errorf("잘못된 키 %d자: %v", len(bad), err)
		}
	}
}

func TestTextNeverLeaks(t *testing.T) {
	const raw = "4980-0000 카드 원문"
	type nested struct {
		Shown  Text
		hidden Text
	}
	text := NewText(raw)
	value := nested{text, text}
	if value.hidden.Reveal() != raw || text.Empty() || !NewText("").Empty() || (Text{}).Reveal() != "" {
		t.Fatal("원문을 꺼내지 못한다")
	}
	encoded, err := json.Marshal(map[string]any{"text": text, "nested": value, "key": map[Text]int{text: 1}})
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	for _, handler := range []slog.Handler{slog.NewJSONHandler(&logs, nil), slog.NewTextHandler(&logs, nil)} {
		slog.New(handler).Info("수집", "text", text, "nested", value, "pointer", &value, "sealed", Sealed{Data: []byte(raw)})
	}
	printed := fmt.Sprintf("%v %+v %#v %s %q %v", text, value, value, text, text, &value)
	for name, output := range map[string]string{"JSON": string(encoded), "로그": logs.String(), "fmt": printed} {
		if strings.Contains(output, "4980") || strings.Contains(output, "원문") {
			t.Errorf("%s에 원문이 남았다: %s", name, output)
		}
	}
}
