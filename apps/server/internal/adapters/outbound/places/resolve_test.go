package places

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// linkServer는 허용한 호스트의 접속을 모두 시험 서버로 돌린다. 인증서의 이름은 시험 서버의 것으로 확인한다.
func linkServer(t *testing.T, handler http.HandlerFunc) (*LinkResolver, *[]string) {
	t.Helper()
	var seen []string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Host+r.URL.Path)
		if r.Header.Get("Cookie") != "" || r.Header.Get("Referer") != "" {
			t.Error("쿠키나 앞 주소를 보냄")
		}
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	pool := x509.NewCertPool()
	pool.AddCert(server.Certificate())
	resolver := newLinkResolver(&tls.Config{RootCAs: pool, ServerName: "example.com"})
	resolver.allow = func(netip.Addr) bool { return true }
	resolver.route = func(string) string { return server.Listener.Addr().String() }
	return resolver, &seen
}

func redirectTo(target string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "a", Value: "b"})
		w.Header().Set("Location", target)
		w.WriteHeader(http.StatusFound)
	}
}

func TestLinkRejectsURL(t *testing.T) {
	resolver, seen := linkServer(t, func(http.ResponseWriter, *http.Request) {})
	for _, link := range []string{
		"http://maps.app.goo.gl/a", "https://maps.app.goo.gl:8443/a", "https://user@maps.app.goo.gl/a", "https://user:pw@naver.me/a", "https://evil.maps.app.goo.gl/a",
		"https://maps.app.goo.gl.evil.invalid/a", "https://maps.app.goo.gl./a", "https://map.kakao.com/?itemId=1", "https://google.com/maps", "https://www.google.com/url?q=x",
		"https://www.google.com/mapsevil", "https://127.0.0.1/", "https://[::1]/", "file:///etc/passwd", "//naver.me/a", "naver.me/a", "", "https://", "https:naver.me/a", "https://naver.me\\@evil.invalid/",
	} {
		if _, err := resolver.ResolveLink(t.Context(), link); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%q: %v", link, err)
		}
	}
	if len(*seen) != 0 {
		t.Fatalf("거절할 주소에 접속함: %v", *seen)
	}
	for _, host := range linkHosts {
		path := "/a"
		if host == googleMapsHost {
			path = "/maps"
		}
		if _, err := linkURL("https://" + strings.ToUpper(host) + ":443" + path); err != nil {
			t.Errorf("%s: %v", host, err)
		}
	}
	if len(linkHosts) != 7 {
		t.Fatal(linkHosts)
	}
}

func TestLinkBlocksPrivateAddress(t *testing.T) {
	for _, address := range []string{
		"127.0.0.1", "10.0.0.1", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "100.127.255.255", "0.0.0.0", "224.0.0.1", "255.255.255.255", "198.18.0.1", "192.0.2.1",
		"::1", "::", "fe80::1", "fe80::1%en0", "fc00::1", "fd12::1", "ff02::1", "::ffff:127.0.0.1", "::ffff:10.0.0.1", "::ffff:8.8.8.8", "::7f00:1", "64:ff9b::a00:1", "2002:a00:1::", "2001:db8::1",
	} {
		if publicAddress(netip.MustParseAddr(address)) {
			t.Errorf("%s를 허용함", address)
		}
	}
	for _, address := range []string{"8.8.8.8", "142.250.206.238", "100.63.255.255", "100.128.0.1", "2404:6800:4004:80a::200e"} {
		if !publicAddress(netip.MustParseAddr(address)) {
			t.Errorf("%s를 막음", address)
		}
	}
}

// 검사를 바꾸지 않은 기본값은 이름이 내부 주소로 풀려도 연결하지 않는다.
func TestLinkDefaultDialerBlocksLoopback(t *testing.T) {
	resolver, seen := linkServer(t, func(http.ResponseWriter, *http.Request) {})
	resolver.allow = NewLinkResolver().allow
	if _, err := resolver.ResolveLink(t.Context(), "https://naver.me/a"); !errors.Is(err, domain.ErrValidation) || len(*seen) != 0 {
		t.Fatalf("%v %v", err, *seen)
	}
	transport := NewLinkResolver().client.Transport.(*http.Transport)
	if transport.Proxy != nil || NewLinkResolver().client.Jar != nil || transport.TLSClientConfig != nil {
		t.Fatal("프록시, 쿠키, 인증서 설정")
	}
}

func TestLinkRedirects(t *testing.T) {
	place := "https://www.google.com/maps/place/%E3%82%B9%E3%83%BC%E3%83%97+%E3%82%AB%E3%83%AC%E3%83%BC/@1.5,2.5,17z/data=!3m1!4b1!4m6!3m5!1sChIJabcdefghijklmnop_-1!8m2!3d43.0556!4d141.3535!16s"
	resolver, seen := linkServer(t, redirectTo(place))
	got, err := resolver.ResolveLink(t.Context(), "https://maps.app.goo.gl/a")
	if err != nil || *got.Name != "スープ カレー" || *got.GooglePlaceID != "ChIJabcdefghijklmnop_-1" || *got.At != (domain.Point{Lat: 43.0556, Lng: 141.3535}) {
		t.Fatalf("%+v %v", got, err)
	}
	if !slices.Equal(*seen, []string{"maps.app.goo.gl/a"}) {
		t.Fatalf("주소만 읽으면 되는데 접속함: %v", *seen)
	}

	for name, target := range map[string]string{
		"다른 호스트": "https://evil.invalid/", "내부 주소": "https://169.254.169.254/latest", "http": "http://naver.me/b", "다른 포트": "https://naver.me:22/b",
		"사용자 정보": "https://a@naver.me/b", "Google의 다른 기능": "https://www.google.com/url?q=https://evil.invalid", "스킴": "file:///etc/passwd",
	} {
		resolver, seen := linkServer(t, redirectTo(target))
		if _, err := resolver.ResolveLink(t.Context(), "https://naver.me/a"); !errors.Is(err, domain.ErrValidation) || len(*seen) != 1 {
			t.Errorf("%s: %v %v", name, err, *seen)
		}
	}

	// 주소의 형식이 깨졌으면 Go의 HTTP 클라이언트가 먼저 오류로 처리한다.
	resolver, seen = linkServer(t, redirectTo("https://naver.me/%zz"))
	if _, err := resolver.ResolveLink(t.Context(), "https://naver.me/a"); !errors.Is(err, domain.ErrProviderUnavailable) || len(*seen) != 1 {
		t.Fatalf("%v %v", err, *seen)
	}

	// 이동은 3번까지이므로 접속은 4번에서 멈춘다.
	resolver, seen = linkServer(t, redirectTo("/next"))
	if _, err := resolver.ResolveLink(t.Context(), "https://naver.me/a"); !errors.Is(err, domain.ErrValidation) || len(*seen) != 4 {
		t.Fatalf("%v %v", err, *seen)
	}
}

func TestLinkPageTitle(t *testing.T) {
	page := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }
	}
	for body, want := range map[string]string{
		`<meta property="og:title" content="우진해장국 : 네이버">`: "우진해장국", `<meta content='A &amp; B' property='og:title'/>`: "A & B",
		`<meta property="og:title" content="네이버 지도">`: "", `<title>우진해장국</title>`: "", `<meta property="og:title" content="">`: "",
	} {
		resolver, _ := linkServer(t, page(body))
		got, err := resolver.ResolveLink(t.Context(), "https://map.naver.com/p/entry/place/1")
		if err != nil || (got.Name == nil) != (want == "") || got.Name != nil && *got.Name != want || got.At != nil {
			t.Errorf("%s: %+v %v", body, got, err)
		}
	}
	// 1MB 뒤의 내용은 읽지 않는다.
	resolver, _ := linkServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte(" "), linkMaxBody))
		_, _ = w.Write([]byte(`<meta property="og:title" content="뒤">`))
	})
	if got, err := resolver.ResolveLink(t.Context(), "https://map.naver.com/p/entry/place/1"); err != nil || got.Name != nil {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestLinkKakao(t *testing.T) {
	// 지도 화면에는 접속하지 않고 주소의 이름을 쓴다.
	resolver, seen := linkServer(t, redirectTo("https://map.kakao.com/?itemId=123&q="+url.QueryEscape("우진해장국")))
	if got, err := resolver.ResolveLink(t.Context(), "https://kko.to/a"); err != nil || *got.Name != "우진해장국" || len(*seen) != 1 {
		t.Fatalf("%+v %v %v", got, err, *seen)
	}
	// 이름이 없으면 번호의 상세 화면을 읽는다.
	resolver, seen = linkServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "kko.to" {
			redirectTo("https://map.kakao.com/?itemId=123")(w, r)
			return
		}
		_, _ = w.Write([]byte(`<meta property="og:title" content="우진해장국 | 카카오맵">`))
	})
	if got, err := resolver.ResolveLink(t.Context(), "https://kko.to/a"); err != nil || *got.Name != "우진해장국" || !slices.Equal(*seen, []string{"kko.to/a", "place.map.kakao.com/123"}) {
		t.Fatalf("%+v %v %v", got, err, *seen)
	}
	// 상세 화면이 지도 화면으로 보내면 되풀이하지 않는다.
	resolver, seen = linkServer(t, redirectTo("https://map.kakao.com/?itemId=123"))
	if got, err := resolver.ResolveLink(t.Context(), "https://place.map.kakao.com/123"); err != nil || got != (app.ResolvedLink{}) || len(*seen) != 1 {
		t.Fatalf("%+v %v %v", got, err, *seen)
	}
}

func TestLinkErrors(t *testing.T) {
	for status, want := range map[int]error{404: domain.ErrValidation, 429: domain.ErrProviderUnavailable, 503: domain.ErrProviderUnavailable} {
		resolver, _ := linkServer(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })
		if _, err := resolver.ResolveLink(t.Context(), "https://naver.me/SECRET"); !errors.Is(err, want) || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("%d: %v", status, err)
		}
	}
	resolver, _ := linkServer(t, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := resolver.ResolveLink(ctx, "https://naver.me/SECRET"); !errors.Is(err, domain.ErrProviderUnavailable) || strings.Contains(err.Error(), "SECRET") {
		t.Fatal(err)
	}
}

func TestReadGoogleLink(t *testing.T) {
	for link, want := range map[string]struct{ name, id, at string }{
		"https://www.google.com/maps?q=Cafe+A,+1-2-3+Chuo&ftid=0x1:0x2":                                       {name: "Cafe A"},
		"https://www.google.com/maps/search/?api=1&query=Cafe&query_place_id=ChIJabcdefghijklmnop":            {name: "Cafe", id: "ChIJabcdefghijklmnop"},
		"https://www.google.com/maps/place/?q=place_id:ChIJabcdefghijklmnop":                                  {id: "ChIJabcdefghijklmnop"},
		"https://www.google.com/maps?q=43.05,141.35":                                                          {at: "43.05,141.35"},
		"https://www.google.com/maps/search/43.05,+141.35":                                                    {at: "43.05,141.35"},
		"https://www.google.com/maps/place/Cafe/@43.05,141.35,17z":                                            {name: "Cafe"}, // 지도의 중심은 쓰지 않는다
		"https://www.google.com/maps/@43.05,141.35,17z":                                                       {},
		"https://www.google.com/maps/place/Cafe/data=!3d95.0!4d141.35":                                        {name: "Cafe"},
		"https://www.google.com/maps/place/Cafe/data=!4m2!3m1!1s0x5f0b29:0x1a2b!8m2!3d-43.05!4d-141.35?hl=ko": {name: "Cafe", at: "-43.05,-141.35"},
	} {
		parsed, err := linkURL(link)
		if err != nil {
			t.Fatal(link, err)
		}
		got := readGoogleLink(parsed)
		var at string
		if got.At != nil {
			at = fmt.Sprintf("%v,%v", got.At.Lat, got.At.Lng)
		}
		if linkValue(got.Name) != want.name || linkValue(got.GooglePlaceID) != want.id || at != want.at {
			t.Errorf("%s: %q %q %q", link, linkValue(got.Name), linkValue(got.GooglePlaceID), at)
		}
	}
}

func linkValue(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}
