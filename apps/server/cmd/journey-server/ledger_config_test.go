package main

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

var stage6Env = []string{"JOURNEY_LEDGER_ENC_KEY", "JOURNEY_LEDGER_ENC_KEY_PREVIOUS", "JOURNEY_MAIL_JMAP_URL", "JOURNEY_MAIL_USERNAME",
	"JOURNEY_MAIL_PASSWORD", "JOURNEY_MAIL_ALLOWED_SENDERS", "JOURNEY_MAIL_AUTHSERV_ID", "JOURNEY_ESTAT_APP_ID", "JOURNEY_KOSIS_API_KEY"}

func TestLedgerConfigUnset(t *testing.T) {
	setRequired(t)
	for _, name := range stage6Env {
		t.Setenv(name, "")
	}
	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("값이 없을 때 시작하지 못함: %v", err)
	}
	if cfg.LedgerSecret.Ready() || cfg.Mail.Enabled() || cfg.EStatAppID != "" || cfg.KosisAPIKey != "" {
		t.Errorf("값이 없는데 켜진 기능이 있다")
	}
	if _, err := cfg.LedgerSecret.Seal("ledger_captures", domain.ID{}, []byte("x")); !errors.Is(err, domain.ErrProviderUnavailable) {
		t.Errorf("키 없는 암호화: %v", err)
	}
}

func TestLedgerConfigSet(t *testing.T) {
	setRequired(t)
	for name, value := range map[string]string{
		"JOURNEY_LEDGER_ENC_KEY":          base64.StdEncoding.EncodeToString(make([]byte, 32)),
		"JOURNEY_LEDGER_ENC_KEY_PREVIOUS": base64.StdEncoding.EncodeToString([]byte(strings.Repeat("a", 32))),
		"JOURNEY_MAIL_JMAP_URL":           "https://mail.example/.well-known/jmap",
		"JOURNEY_MAIL_USERNAME":           "box",
		"JOURNEY_MAIL_PASSWORD":           "password",
		"JOURNEY_MAIL_ALLOWED_SENDERS":    "One@Mail.example=one, two@mail.example = two",
		"JOURNEY_MAIL_AUTHSERV_ID":        "MX.mail.example",
		"JOURNEY_ESTAT_APP_ID":            "a",
		"JOURNEY_KOSIS_API_KEY":           "b",
	} {
		t.Setenv(name, value)
	}
	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.LedgerSecret.Ready() || !cfg.Mail.Enabled() || cfg.EStatAppID != "a" || cfg.KosisAPIKey != "b" || cfg.Mail.AuthservID != "mx.mail.example" {
		t.Errorf("설정한 값을 쓰지 않는다")
	}
	if len(cfg.Mail.Senders) != 2 || cfg.Mail.Senders["one@mail.example"] != "one" || cfg.Mail.Senders["two@mail.example"] != "two" {
		t.Errorf("보낸 사람 %v", cfg.Mail.Senders)
	}
	t.Run("비밀번호 없음", func(t *testing.T) {
		t.Setenv("JOURNEY_MAIL_PASSWORD", "")
		if cfg, err := loadConfig(); err != nil || cfg.Mail.Enabled() {
			t.Errorf("%v, %v", cfg.Mail.Enabled(), err)
		}
	})
	for name, values := range map[string][]string{
		"JOURNEY_LEDGER_ENC_KEY":          {"", "short", "AAAA"},
		"JOURNEY_LEDGER_ENC_KEY_PREVIOUS": {"short", "AAAA"},
		"JOURNEY_MAIL_JMAP_URL":           {"mail.example", "ftp://mail.example", "https://a:b@mail.example"},
		"JOURNEY_MAIL_ALLOWED_SENDERS":    {"one@mail.example", "one@mail.example=", "mail.example=one", "One <one@mail.example>=one", "one@mail.example=one,ONE@mail.example=two"},
		"JOURNEY_MAIL_AUTHSERV_ID":        {"mx.mail.example; dkim=pass"},
	} {
		for _, value := range values {
			t.Run(name+" "+value, func(t *testing.T) {
				t.Setenv(name, value)
				_, err := loadConfig()
				if err == nil || !strings.Contains(err.Error(), name) {
					t.Fatalf("잘못된 설정으로 시작합니다: %v", err)
				}
				if value != "" && strings.Contains(err.Error(), value) {
					t.Errorf("오류에 값이 있다: %v", err)
				}
			})
		}
	}
}
