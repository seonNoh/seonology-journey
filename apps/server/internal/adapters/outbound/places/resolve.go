package places

import (
	"context"
	"crypto/tls"
	"errors"
	"html"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

const (
	linkTimeout      = 10 * time.Second
	linkMaxBody      = 1 << 20
	linkMaxHeader    = 64 << 10
	linkMaxRedirects = 3
	linkNameLimit    = 200

	googleMapsHost = "www.google.com"
	naverMapHost   = "map.naver.com"
	kakaoPlaceHost = "place.map.kakao.com"
	kakaoMapHost   = "map.kakao.com" // 접속하지 않는다. 이동할 주소에 적힌 이름과 번호만 읽는다
)

// linkHosts에만 접속한다. 하위 도메인은 포함하지 않는다.
var linkHosts = []string{"maps.app.goo.gl", "goo.gl", googleMapsHost, "naver.me", naverMapHost, "kko.to", kakaoPlaceHost}

var errBlockedAddress = errors.New("blocked address")

// LinkResolver는 지도의 짧은 주소를 푼다. 사용자가 보낸 주소에 접속하므로 공용 HTTP 클라이언트를 쓰지 않는다.
type LinkResolver struct {
	client *http.Client
	// allow는 실제로 연결할 IP를 확인한다. 이름을 푼 뒤에 확인하므로 DNS가 바뀌어도 내부 주소에 연결하지 않는다.
	allow func(netip.Addr) bool
	// route는 시험에서만 바꾼다. 접속할 주소를 시험 서버로 돌린다.
	route func(address string) string
}

var _ app.LinkResolver = (*LinkResolver)(nil)

func NewLinkResolver() *LinkResolver { return newLinkResolver(nil) }

func newLinkResolver(trust *tls.Config) *LinkResolver {
	r := &LinkResolver{allow: publicAddress, route: func(address string) string { return address }}
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		target, err := netip.ParseAddrPort(address)
		if err != nil || !r.allow(target.Addr()) {
			return errBlockedAddress
		}
		return nil
	}}
	r.client = &http.Client{
		Transport: &http.Transport{
			Proxy: nil, // 환경 변수의 프록시를 쓰면 프록시의 IP만 확인하게 된다
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				return dialer.DialContext(ctx, network, r.route(address))
			},
			TLSClientConfig: trust, TLSHandshakeTimeout: 5 * time.Second, ForceAttemptHTTP2: true, DisableKeepAlives: true,
			MaxResponseHeaderBytes: linkMaxHeader,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return r
}

// blockedPrefixes는 net/netip의 분류에 없는 특수 용도 주소이다. IANA의 특수 용도 주소 목록을 따른다.
var blockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("::/96"), netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("100::/64"), netip.MustParsePrefix("2001::/23"), netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("3fff::/20"), netip.MustParsePrefix("fec0::/10"),
}

func publicAddress(ip netip.Addr) bool {
	if ip.Is4In6() || ip.Zone() != "" || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	return !slices.ContainsFunc(blockedPrefixes, func(prefix netip.Prefix) bool { return prefix.Contains(ip) })
}

func linkURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !allowedLink(parsed) {
		return nil, domain.ErrValidation
	}
	return parsed, nil
}

func allowedLink(link *url.URL) bool {
	return secureLink(link) && slices.Contains(linkHosts, strings.ToLower(link.Hostname())) &&
		(!strings.EqualFold(link.Hostname(), googleMapsHost) || link.Path == "/maps" || strings.HasPrefix(link.Path, "/maps/"))
}

func secureLink(link *url.URL) bool {
	return link.Scheme == "https" && link.User == nil && link.Opaque == "" && (link.Port() == "" || link.Port() == "443")
}

// ResolveLink는 이동할 때마다 주소를 다시 확인한다. 오류에는 사용자가 보낸 주소를 넣지 않는다.
func (r *LinkResolver) ResolveLink(ctx context.Context, raw string) (app.ResolvedLink, error) {
	current, err := linkURL(raw)
	if err != nil {
		return app.ResolvedLink{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, linkTimeout)
	defer cancel()
	for redirects := 0; ; redirects++ {
		if found := readLink(current); found != (app.ResolvedLink{}) {
			return found, nil
		}
		location, title, err := r.fetch(ctx, current)
		if err != nil {
			return app.ResolvedLink{}, err
		}
		if location == nil {
			return app.ResolvedLink{Name: title}, nil
		}
		next := location
		if !allowedLink(next) {
			if !secureLink(next) || !strings.EqualFold(next.Hostname(), kakaoMapHost) {
				return app.ResolvedLink{}, domain.ErrValidation
			}
			// 카카오맵의 지도 화면으로는 이동하지 않는다. 이름이 없으면 장소 번호의 상세 화면을 읽는다.
			if name := linkName(next.Query().Get("q")); name != nil {
				return app.ResolvedLink{Name: name}, nil
			}
			id := kakaoPlaceID(next.Query().Get("itemId"))
			if id == "" {
				id = kakaoPlaceID(strings.TrimPrefix(next.Path, "/link/map/"))
			}
			if id == "" || strings.EqualFold(current.Hostname(), kakaoPlaceHost) {
				return app.ResolvedLink{}, nil // 이미 상세 화면이다. 번호만으로는 이름을 알 수 없다
			}
			next = &url.URL{Scheme: "https", Host: kakaoPlaceHost, Path: "/" + id}
		}
		if redirects == linkMaxRedirects {
			return app.ResolvedLink{}, domain.ErrValidation
		}
		current = next
	}
}

// fetch는 이동할 주소나 화면의 제목을 돌려준다. Google의 본문은 읽지 않는다.
func (r *LinkResolver) fetch(ctx context.Context, link *url.URL) (location *url.URL, title *string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link.String(), nil)
	if err != nil {
		return nil, nil, domain.ErrValidation
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	req.Header.Set("Accept-Language", "ko,ja;q=0.9")
	resp, err := r.client.Do(req)
	switch {
	case errors.Is(err, errBlockedAddress):
		return nil, nil, domain.ErrValidation
	case err != nil:
		return nil, nil, shared.TransportError(ctx)
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode >= 300 && resp.StatusCode < 400 && resp.Header.Get("Location") != "":
		next, err := link.Parse(resp.Header.Get("Location"))
		if err != nil {
			return nil, nil, domain.ErrValidation
		}
		return next, nil, nil
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
		return nil, nil, domain.ErrProviderUnavailable
	case resp.StatusCode != http.StatusOK:
		return nil, nil, domain.ErrValidation
	}
	if host := strings.ToLower(link.Hostname()); host != naverMapHost && host != kakaoPlaceHost {
		return nil, nil, nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, linkMaxBody))
	if err != nil {
		return nil, nil, shared.TransportError(ctx)
	}
	return nil, pageTitle(string(body)), nil
}

var (
	metaPattern    = regexp.MustCompile(`(?is)<meta\s[^>]*>`)
	titleProperty  = regexp.MustCompile(`(?i)\bproperty\s*=\s*["']og:title["']`)
	contentPattern = regexp.MustCompile(`(?is)\bcontent\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	titleSuffix    = regexp.MustCompile(`(?i)\s*[-:|]\s*(?:네이버\s*지도|네이버\s*플레이스|네이버|카카오\s*맵|naver\s*map|kakao\s*map)\s*$`)
	// mapTitles는 장소가 아니라 서비스의 이름이다.
	mapTitles = regexp.MustCompile(`(?i)^(?:네이버\s*지도|네이버\s*플레이스|네이버|카카오\s*맵|naver\s*map|kakao\s*map)$`)
)

func pageTitle(body string) *string {
	for _, tag := range metaPattern.FindAllString(body, -1) {
		if !titleProperty.MatchString(tag) {
			continue
		}
		if match := contentPattern.FindStringSubmatch(tag); match != nil {
			return linkName(titleSuffix.ReplaceAllString(strings.TrimSpace(html.UnescapeString(match[1]+match[2])), ""))
		}
	}
	return nil
}

// linkName은 서비스 이름이나 너무 긴 글을 버린다.
func linkName(value string) *string {
	value = strings.Join(strings.Fields(value), " ")
	if value == "" || !utf8.ValidString(value) || utf8.RuneCountInString(value) > linkNameLimit || strings.ContainsRune(value, 0) || mapTitles.MatchString(value) {
		return nil
	}
	return &value
}

var kakaoID = regexp.MustCompile(`^[0-9]{1,15}$`)

func kakaoPlaceID(value string) string {
	if !kakaoID.MatchString(value) {
		return ""
	}
	return value
}

// readLink는 접속하지 않고 주소에 적힌 값만 읽는다.
func readLink(link *url.URL) app.ResolvedLink {
	switch strings.ToLower(link.Hostname()) {
	case googleMapsHost:
		return readGoogleLink(link)
	case naverMapHost:
		return app.ResolvedLink{Name: naverName(link)}
	}
	return app.ResolvedLink{}
}

func naverName(link *url.URL) *string {
	parts := strings.Split(strings.Trim(link.EscapedPath(), "/"), "/")
	for i, part := range parts[:len(parts)-1] {
		if part == "search" {
			if name, err := url.PathUnescape(parts[i+1]); err == nil {
				return linkName(name)
			}
		}
	}
	return linkName(link.Query().Get("title"))
}

var (
	placeIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{20,255}$`)
	// 지도 화면의 중심(@위도,경도)은 장소의 위치가 아니므로 쓰지 않는다.
	placePoint  = regexp.MustCompile(`!3d(-?[0-9]{1,2}(?:\.[0-9]+)?)!4d(-?[0-9]{1,3}(?:\.[0-9]+)?)`)
	placeNumber = regexp.MustCompile(`!1s(ChIJ[A-Za-z0-9_-]{16,251})`)
	pointText   = regexp.MustCompile(`^\s*(?:loc:)?\s*(-?[0-9]{1,2}(?:\.[0-9]+)?)\s*,\s*(-?[0-9]{1,3}(?:\.[0-9]+)?)\s*$`)
)

func readGoogleLink(link *url.URL) app.ResolvedLink {
	var found app.ResolvedLink
	query := link.Query()
	prefixed, _ := strings.CutPrefix(query.Get("q"), "place_id:")
	if prefixed == query.Get("q") {
		prefixed = ""
	}
	for _, value := range []string{query.Get("query_place_id"), query.Get("place_id"), prefixed} {
		if found.GooglePlaceID == nil && placeIDPattern.MatchString(value) {
			found.GooglePlaceID = &value
		}
	}
	path := link.EscapedPath()
	if match := placeNumber.FindStringSubmatch(link.Path); match != nil && found.GooglePlaceID == nil {
		found.GooglePlaceID = &match[1]
	}
	if matches := placePoint.FindAllStringSubmatch(link.Path, -1); len(matches) > 0 {
		last := matches[len(matches)-1]
		found.At = linkPoint(last[1], last[2])
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	var text string
	for i, part := range parts[:len(parts)-1] {
		if part != "place" && part != "search" {
			continue
		}
		if value, err := url.QueryUnescape(parts[i+1]); err == nil && !strings.HasPrefix(value, "@") && !strings.HasPrefix(value, "data=") {
			text = value
		}
		break
	}
	for _, key := range []string{"query", "q"} {
		if value := query.Get(key); text == "" && !strings.HasPrefix(value, "place_id:") {
			// 휴대폰에서 공유한 주소는 「이름, 주소」이다.
			if text = value; !pointText.MatchString(value) {
				text, _, _ = strings.Cut(value, ", ")
			}
		}
	}
	if match := pointText.FindStringSubmatch(text); match != nil {
		if found.At == nil {
			found.At = linkPoint(match[1], match[2])
		}
		return found
	}
	found.Name = linkName(text)
	return found
}

func linkPoint(lat, lng string) *domain.Point {
	var point domain.Point
	var err error
	if point.Lat, err = strconv.ParseFloat(lat, 64); err != nil {
		return nil
	}
	if point.Lng, err = strconv.ParseFloat(lng, 64); err != nil || !point.Valid() || point == (domain.Point{}) {
		return nil
	}
	return &point
}
