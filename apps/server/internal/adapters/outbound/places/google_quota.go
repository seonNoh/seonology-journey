package places

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// GoogleAPI는 하루 한도를 나눠 세는 Google API의 이름이다.
type GoogleAPI string

const (
	GoogleAutocomplete GoogleAPI = "autocomplete"
	GoogleText         GoogleAPI = "text"
	GoogleNearby       GoogleAPI = "nearby"
	GoogleDetails      GoogleAPI = "details"
	GooglePhotos       GoogleAPI = "photo"
	GoogleMatrix       GoogleAPI = "matrix"

	// googleSelect는 자동완성 선택이다. 한도 값은 자동완성과 같고 사용량은 따로 센다.
	googleSelect GoogleAPI = "select"
)

// GoogleDailyLimits는 API별 하루 한도이다. 없는 이름은 0이므로 호출하지 않는다.
type GoogleDailyLimits map[GoogleAPI]int

// ParseGoogleDailyLimits는 "autocomplete=300,text=150" 형식의 JOURNEY_GOOGLE_DAILY_LIMITS를 읽는다.
// 모르는 이름, 음수, 중복은 오류이다.
func ParseGoogleDailyLimits(raw string) (GoogleDailyLimits, error) {
	limits := GoogleDailyLimits{GoogleAutocomplete: 0, GoogleText: 0, GoogleNearby: 0, GoogleDetails: 0, GooglePhotos: 0, GoogleMatrix: 0}
	if strings.TrimSpace(raw) == "" {
		return limits, nil
	}
	seen := make(map[GoogleAPI]bool)
	for item := range strings.SplitSeq(raw, ",") {
		name, value, _ := strings.Cut(item, "=")
		api := GoogleAPI(strings.TrimSpace(name))
		if _, known := limits[api]; !known {
			return nil, fmt.Errorf("google daily limits: unknown API %q", api)
		}
		if seen[api] {
			return nil, fmt.Errorf("google daily limits: duplicate API %q", api)
		}
		seen[api] = true
		limit, err := strconv.ParseInt(strings.TrimSpace(value), 10, 32)
		if err != nil || limit < 0 {
			return nil, fmt.Errorf("google daily limits: invalid limit for %q", api)
		}
		limits[api] = int(limit)
	}
	return limits, nil
}

// GoogleBudget은 Google을 부르기 직전에 하루 한도를 차감한다. 호출이 실패해도 되돌리지 않는다.
type GoogleBudget struct {
	quota   ports.DailyQuota
	limits  GoogleDailyLimits
	pacific *time.Location
	now     func() time.Time
}

func NewGoogleBudget(quota ports.DailyQuota, limits GoogleDailyLimits) (*GoogleBudget, error) {
	if quota == nil {
		return nil, ErrNotConfigured
	}
	// Google의 하루 할당량은 태평양 시간 자정에 초기화된다.
	pacific, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		return nil, err
	}
	return &GoogleBudget{quota: quota, limits: limits, pacific: pacific, now: time.Now}, nil
}

// Take는 api의 오늘 사용량에 count를 더한다. 한도를 넘으면 ports.ErrQuotaExceeded를 반환한다.
func (b *GoogleBudget) Take(ctx context.Context, api GoogleAPI, count int) error {
	if b == nil {
		return nil
	}
	limit := b.limits[api]
	if api == googleSelect {
		limit = b.limits[GoogleAutocomplete]
	}
	return b.quota.TakeN(ctx, "google."+string(api), b.now().In(b.pacific).Format(time.DateOnly), count, limit)
}
