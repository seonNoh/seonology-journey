package ai

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/mailimport"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func mailReader(t *testing.T, handler http.HandlerFunc) *LiteLLMMailReader {
	t.Helper()
	target := httptest.NewServer(handler)
	t.Cleanup(target.Close)
	reader, err := NewLiteLLMMailReader(LiteLLMConfig{HTTP: shared.HTTP{BaseURL: target.URL}, APIKey: "test"})
	if err != nil {
		t.Fatal(err)
	}
	return reader
}

func mailReply(t *testing.T, content, finish string) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{"choices": []any{map[string]any{"finish_reason": finish, "message": map[string]any{"content": content}}}})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestReadMail(t *testing.T) {
	calls := 0
	reader := mailReader(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("x-litellm-enable-message-redaction") != "true" {
			t.Error("LiteLLM의 본문 기록을 막지 않았습니다")
		}
		var body struct {
			Cache    map[string]bool `json:"cache"`
			Messages []struct{ Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !body.Cache["no-cache"] || !body.Cache["no-store"] {
			t.Errorf("캐시 설정 %v, %v", body.Cache, err)
		}
		if length := len([]rune(body.Messages[1].Content)); length > mailTextLimit+200 {
			t.Errorf("보낸 글자 %d개", length)
		}
		_, _ = io.WriteString(w, mailReply(t, `{"kind":"payment","payments":[{"kind":"payment","merchant":"시험 상점","amount":1200,"currency":"JPY","date":"2027-01-02",
			"time":"12:30","card_last4":"1234"}],"bookings":[{"cancelled":true,"category":"lodging","title":"시험 호텔","booking_ref":"AB1234","start_at":null,
			"end_at":null,"country":"JP","place_name":null,"place_name_local":null,"seat_info":null,"room_type":null,"cost_amount":null,"cost_currency":null}]}`, "stop"))
	})
	in := app.MailText{Subject: secret.NewText("제목"), Body: secret.NewText(strings.Repeat("가", mailTextLimit*2)), ReceivedAt: time.Now()}
	for range 2 { // 같은 글도 매번 새로 부른다
		got, err := reader.ReadMail(t.Context(), in)
		if err != nil || got.Kind != app.KindPayment || len(got.Payments) != 1 || got.Payments[0].Amount != "1200" || *got.Payments[0].Last4 != "1234" ||
			len(got.Bookings) != 1 || !got.Bookings[0].Cancelled || got.Bookings[0].Country != "JP" {
			t.Fatalf("읽은 값이 다릅니다: %v", err)
		}
	}
	if calls != 2 {
		t.Errorf("호출 %d번", calls)
	}
	if got, err := reader.ReadMail(t.Context(), app.MailText{}); err != nil || got.Kind != app.KindOther || calls != 2 {
		t.Errorf("빈 메일: %v", err)
	}
}

func TestReadMailErrors(t *testing.T) {
	in := app.MailText{Body: secret.NewText("본문")}
	for name, reply := range map[string]string{"잘림": mailReply(t, `{}`, "length"), "형식": mailReply(t, `{"kind":"other"}`, "stop"), "답 없음": `{"choices":[]}`} {
		reader := mailReader(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, reply) })
		if _, err := reader.ReadMail(t.Context(), in); !errors.Is(err, app.ErrUnreadable) {
			t.Errorf("%s: %v", name, err)
		}
	}
	reader := mailReader(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) })
	if _, err := reader.ReadMail(t.Context(), in); errors.Is(err, app.ErrUnreadable) || !errors.Is(err, domain.ErrProviderUnavailable) {
		t.Errorf("서버 오류: %v", err)
	}
}
