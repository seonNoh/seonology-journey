// Package mailimport는 전달받은 메일에서 결제와 예약을 읽는다.
package mailimport

import "log/slog"

// Config는 메일을 받는 데 필요한 값이다. 하나라도 비어 있으면 메일을 읽지 않는다.
type Config struct {
	SessionURL string // JMAP 세션의 주소
	Username   string
	Password   string
	// Senders는 처리할 보낸 사람의 주소(소문자)와 그 메일의 주인인 사용자 이름이다.
	Senders map[string]string
	// AuthservID는 믿을 수 있는 Authentication-Results 머리글의 첫 값이다. 다른 서버가 적은 결과는 보지 않는다.
	AuthservID string
}

// Enabled는 값이 모두 있는지를 반환한다. 비밀값을 등록하기 전에도 서버는 시작해야 한다.
func (c Config) Enabled() bool {
	return c.SessionURL != "" && c.Username != "" && c.Password != "" && len(c.Senders) > 0 && c.AuthservID != ""
}

// LogValue는 계정, 비밀번호, 주소가 로그에 남지 않게 한다.
func (c Config) LogValue() slog.Value { return slog.BoolValue(c.Enabled()) }
