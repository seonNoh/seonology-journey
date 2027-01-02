package main

import (
	"strings"
	"testing"
)

func TestMediaConfig(t *testing.T) {
	setRequired(t)
	for _, name := range []string{"JOURNEY_UPLOAD_MIME_TYPES", "JOURNEY_MAX_MEDIA_BYTES", "JOURNEY_MAX_UPLOAD_BYTES", "JOURNEY_SHARE_BASE_URL", "JOURNEY_API_BASE_URL"} {
		t.Setenv(name, "")
	}
	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MediaLimit != 4294967296 || cfg.UploadLimit != 50<<20 || cfg.ShareBaseURL != "https://journey.seonology.com/s/" ||
		cfg.APIBaseURL != "https://journey-api.seonology.com" {
		t.Errorf("기본값 %d, %d, %s, %s", cfg.MediaLimit, cfg.UploadLimit, cfg.ShareBaseURL, cfg.APIBaseURL)
	}
	for _, mime := range []string{"image/jpeg", "image/png", "image/webp", "image/heic", "image/heif", "image/avif", "video/mp4", "video/webm", "video/quicktime", "application/pdf"} {
		if !cfg.UploadMIME[mime] {
			t.Errorf("%s을 받지 않는다", mime)
		}
	}
	t.Setenv("JOURNEY_MAX_MEDIA_BYTES", "1048576")
	t.Setenv("JOURNEY_SHARE_BASE_URL", "http://localhost:5173/s/")
	t.Setenv("JOURNEY_API_BASE_URL", "http://localhost:8080/")
	if cfg, err = loadConfig(); err != nil || cfg.MediaLimit != 1<<20 || cfg.ShareBaseURL != "http://localhost:5173/s/" || cfg.APIBaseURL != "http://localhost:8080" {
		t.Errorf("설정한 값 %d, %s, %s, %v", cfg.MediaLimit, cfg.ShareBaseURL, cfg.APIBaseURL, err)
	}
	for name, values := range map[string][]string{
		"JOURNEY_MAX_MEDIA_BYTES": {"0", "-1", "4GiB", "4294967297"},
		"JOURNEY_SHARE_BASE_URL":  {"/s/", "https://journey.example/s", "ftp://journey.example/s/", "https://journey.example/s/?a=1", "https://a:b@journey.example/s/"},
		"JOURNEY_API_BASE_URL":    {"journey.example", "/api", "ftp://journey.example", "https://journey.example?a=1", "https://journey.example#a", "https://a:b@journey.example"},
	} {
		for _, value := range values {
			t.Run(name+" "+value, func(t *testing.T) {
				t.Setenv(name, value)
				if _, err := loadConfig(); err == nil || !strings.Contains(err.Error(), name) {
					t.Errorf("잘못된 설정으로 시작합니다: %v", err)
				}
			})
		}
	}
}
