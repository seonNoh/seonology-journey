package secret

import "log/slog"

const hidden = "***"

// Text는 결제 알림, 메일, 명세서의 원문과 교통카드 번호처럼 로그와 응답에 남기면 안 되는 글이다.
// 값은 Reveal로만 꺼낸다. 로그, fmt, JSON에는 가린 값이 나오고 JSON에서 읽을 수는 없다.
// 포인터로 들고 있으므로, 다른 구조체의 비공개 칸에 넣어 %+v로 출력해도 주소만 나온다.
type Text struct{ value *string }

func NewText(value string) Text {
	if value == "" {
		return Text{}
	}
	return Text{&value}
}

// Reveal은 원문이다. 암호화하거나 모델에 보내는 곳에서만 부른다.
func (t Text) Reveal() string {
	if t.value == nil {
		return ""
	}
	return *t.value
}

func (t Text) Empty() bool { return t.value == nil }

func (Text) LogValue() slog.Value         { return slog.StringValue(hidden) }
func (Text) String() string               { return hidden }
func (Text) GoString() string             { return hidden }
func (Text) MarshalJSON() ([]byte, error) { return []byte(`"` + hidden + `"`), nil }
func (Text) MarshalText() ([]byte, error) { return []byte(hidden), nil }

// LogValue는 암호문도 로그에 남기지 않는다.
func (Sealed) LogValue() slog.Value { return slog.StringValue(hidden) }
