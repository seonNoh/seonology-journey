package http

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func publicRequest(peer string, forwarded ...string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/public/shares/token", nil)
	r.RemoteAddr = peer
	for _, value := range forwarded {
		r.Header.Add("X-Forwarded-For", value)
	}
	return r
}

func TestClientAddress(t *testing.T) {
	const peer = "10.42.0.7:51000"
	for name, sample := range map[string]struct {
		forwarded []string
		want      string
	}{
		"헤더 없음":                  {nil, "10.42.0.7"},
		"직접 접속":                  {[]string{"203.0.113.9"}, "203.0.113.9"},
		"직접 접속, 꾸민 앞의 값":         {[]string{"198.51.100.1, 203.0.113.9"}, "203.0.113.9"},
		"직접 접속, 꾸민 Cloudflare":   {[]string{"198.51.100.1, 104.16.0.1, 203.0.113.9"}, "203.0.113.9"},
		"Cloudflare 경유":          {[]string{"203.0.113.9, 172.68.1.2"}, "203.0.113.9"},
		"Cloudflare 경유, 꾸민 앞의 값": {[]string{"198.51.100.1, 192.0.2.1, 203.0.113.9, 172.68.1.2"}, "203.0.113.9"},
		"헤더가 여러 줄":               {[]string{"198.51.100.1", "203.0.113.9", "172.68.1.2"}, "203.0.113.9"},
		"Cloudflare IPv6":        {[]string{"2001:db8::1, 2606:4700::1"}, "2001:db8::1"},
		"IPv4를 담은 IPv6":          {[]string{"203.0.113.9, ::ffff:172.68.1.2"}, "203.0.113.9"},
		"Cloudflare만 있음":         {[]string{"172.68.1.2"}, "172.68.1.2"},
		"앞의 값이 주소가 아님":           {[]string{"unknown, 172.68.1.2"}, "172.68.1.2"},
		"마지막 값이 주소가 아님":          {[]string{"198.51.100.1, unknown"}, "10.42.0.7"},
	} {
		if got := clientAddress(publicRequest(peer, sample.forwarded...)); got.String() != sample.want {
			t.Errorf("%s: %s, want %s", name, got, sample.want)
		}
	}
	if len(cloudflareNetworks) != 22 {
		t.Errorf("대역 %d개", len(cloudflareNetworks))
	}
}

func TestPublicLimiter(t *testing.T) {
	now := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	limits := NewPublicLimiter()
	limits.now = func() time.Time { return now }
	count := func(allow func(*http.Request) bool, request func(int) *http.Request) (allowed int) {
		for i := range 100 {
			if allow(request(i)) {
				allowed++
			}
		}
		return allowed
	}
	// 맨 앞의 값을 바꿔도 같은 사람으로 센다.
	spoofed := func(visitor string) func(int) *http.Request {
		return func(i int) *http.Request {
			return publicRequest("10.42.0.7:1", fmt.Sprintf("198.51.100.%d, %s, 172.68.1.2", i, visitor))
		}
	}
	if n := count(limits.AllowView, spoofed("203.0.113.9")); n != 30 {
		t.Errorf("조회 %d번 허용", n)
	}
	if n := count(limits.AllowArchive, spoofed("203.0.113.9")); n != 5 {
		t.Errorf("zip %d번 허용", n)
	}
	if n := count(limits.AllowView, spoofed("203.0.113.10")); n != 30 {
		t.Errorf("다른 사람의 조회 %d번 허용", n)
	}
	now = now.Add(2 * time.Second)
	if n := count(limits.AllowView, spoofed("203.0.113.9")); n != 1 {
		t.Errorf("2초 뒤 %d번 허용", n)
	}

	guess := spoofed("203.0.113.11")
	misses := 0
	for i := range 100 {
		if limits.AllowView(guess(i)) {
			limits.Miss(guess(i))
			misses++
		}
	}
	if misses != 5 || limits.AllowArchive(guess(0)) {
		t.Errorf("없는 토큰 %d번 허용", misses)
	}
	if n := count(limits.AllowView, func(i int) *http.Request { return publicRequest("10.42.0.7:1", fmt.Sprintf("2001:db8:1:2::%x", i+1)) }); n != 30 {
		t.Errorf("같은 /64에서 %d번 허용", n)
	}
}

func TestPublicLimiterForgetsIdleClients(t *testing.T) {
	now := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	limits := NewPublicLimiter()
	limits.now = func() time.Time { return now }
	for i := range maxPublicClients + 500 {
		limits.AllowView(publicRequest("10.42.0.7:1", fmt.Sprintf("10.%d.%d.%d", i>>16, i>>8&255, i&255)))
	}
	if n := len(limits.clients); n > maxPublicClients+1 {
		t.Errorf("주소 %d개를 기억", n)
	}
	now = now.Add(publicIdle)
	limits.AllowView(publicRequest("10.42.0.7:1", "203.0.113.9"))
	if n := len(limits.clients); n != 1 {
		t.Errorf("정리한 뒤 %d개", n)
	}
}
