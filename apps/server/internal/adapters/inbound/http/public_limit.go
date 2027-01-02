package http

import (
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// 로그인 없이 받는 요청의 한도이다. 파드가 2개이고 요청을 나눠 받으므로 전체 한도의 절반이다.
const (
	publicViewsPerMinute    = 30
	publicArchivesPerMinute = 5
	publicMissesPerMinute   = 5 // 없는 토큰

	// 한도는 1분이면 모두 차므로 그보다 오래 쉰 주소는 지워도 결과가 같다.
	publicIdle       = 2 * time.Minute
	publicSweepEvery = time.Minute
	maxPublicClients = 50_000
)

// PublicLimiter는 주소별 요청 수를 파드의 메모리에서 센다. DB에 저장하면 공개 요청마다 쓰기가 생긴다.
type PublicLimiter struct {
	mu      sync.Mutex
	clients map[netip.Prefix]*publicClient
	sweptAt time.Time
	now     func() time.Time
}

type publicClient struct {
	views, archives, misses *rate.Limiter
	seenAt                  time.Time
}

func NewPublicLimiter() *PublicLimiter {
	return &PublicLimiter{clients: make(map[netip.Prefix]*publicClient), now: time.Now}
}

func perMinute(count int) *rate.Limiter {
	return rate.NewLimiter(rate.Every(time.Minute/time.Duration(count)), count)
}

// AllowView와 AllowArchive는 요청 한 번을 센다. 없는 토큰을 한도까지 보낸 주소는 둘 다 거절한다.
func (l *PublicLimiter) AllowView(r *http.Request) bool {
	return l.allow(r, func(c *publicClient) *rate.Limiter { return c.views })
}

func (l *PublicLimiter) AllowArchive(r *http.Request) bool {
	return l.allow(r, func(c *publicClient) *rate.Limiter { return c.archives })
}

func (l *PublicLimiter) allow(r *http.Request, pick func(*publicClient) *rate.Limiter) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	client := l.client(r, now)
	return client.misses.TokensAt(now) >= 1 && pick(client).AllowN(now, 1)
}

// Miss는 없는 토큰으로 요청했음을 기록한다.
func (l *PublicLimiter) Miss(r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.client(r, now).misses.AllowN(now, 1)
}

func (l *PublicLimiter) client(r *http.Request, now time.Time) *publicClient {
	if now.Sub(l.sweptAt) >= publicSweepEvery {
		for key, client := range l.clients {
			if now.Sub(client.seenAt) >= publicIdle {
				delete(l.clients, key)
			}
		}
		l.sweptAt = now
	}
	key := clientNetwork(r)
	client := l.clients[key]
	if client == nil && len(l.clients) >= maxPublicClients {
		key = netip.Prefix{} // 주소가 너무 많으면 새 주소는 한도 하나를 함께 쓴다.
		client = l.clients[key]
	}
	if client == nil {
		client = &publicClient{views: perMinute(publicViewsPerMinute), archives: perMinute(publicArchivesPerMinute), misses: perMinute(publicMissesPerMinute)}
		l.clients[key] = client
	}
	client.seenAt = now
	return client
}

// clientNetwork는 한도를 세는 단위이다. IPv6는 한 사람이 /64 전체를 쓰므로 묶어서 센다.
func clientNetwork(r *http.Request) netip.Prefix {
	address := clientAddress(r)
	bits := address.BitLen()
	if address.Is6() {
		bits = 64
	}
	prefix, err := address.Prefix(bits)
	if err != nil {
		return netip.Prefix{}
	}
	return prefix
}

// clientAddress는 요청한 사람의 주소이다. Traefik은 접속한 상대의 주소를 X-Forwarded-For의 끝에 붙이고, Cloudflare는 그 앞에 사용자의 주소를 붙인다.
// 더 앞의 값은 사용자가 마음대로 적을 수 있으므로 읽지 않는다.
func clientAddress(r *http.Request) netip.Addr {
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	last, ok := parseAddress(hops[len(hops)-1])
	if !ok {
		peer, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil {
			return netip.Addr{}
		}
		return peer.Addr().Unmap().WithZone("")
	}
	if len(hops) > 1 && isCloudflare(last) {
		if visitor, ok := parseAddress(hops[len(hops)-2]); ok {
			return visitor
		}
	}
	return last
}

func parseAddress(text string) (netip.Addr, bool) {
	address, err := netip.ParseAddr(strings.TrimSpace(text))
	return address.Unmap().WithZone(""), err == nil
}

func isCloudflare(address netip.Addr) bool {
	for _, network := range cloudflareNetworks {
		if network.Contains(address) {
			return true
		}
	}
	return false
}

// cloudflareNetworks는 https://www.cloudflare.com/ips/의 대역이며 Traefik의 forwardedHeaders.trustedIPs와 같다.
var cloudflareNetworks = []netip.Prefix{
	netip.MustParsePrefix("173.245.48.0/20"), netip.MustParsePrefix("103.21.244.0/22"), netip.MustParsePrefix("103.22.200.0/22"),
	netip.MustParsePrefix("103.31.4.0/22"), netip.MustParsePrefix("141.101.64.0/18"), netip.MustParsePrefix("108.162.192.0/18"),
	netip.MustParsePrefix("190.93.240.0/20"), netip.MustParsePrefix("188.114.96.0/20"), netip.MustParsePrefix("197.234.240.0/22"),
	netip.MustParsePrefix("198.41.128.0/17"), netip.MustParsePrefix("162.158.0.0/15"), netip.MustParsePrefix("104.16.0.0/13"),
	netip.MustParsePrefix("104.24.0.0/14"), netip.MustParsePrefix("172.64.0.0/13"), netip.MustParsePrefix("131.0.72.0/22"),
	netip.MustParsePrefix("2400:cb00::/32"), netip.MustParsePrefix("2606:4700::/32"), netip.MustParsePrefix("2803:f800::/32"),
	netip.MustParsePrefix("2405:b500::/32"), netip.MustParsePrefix("2405:8100::/32"), netip.MustParsePrefix("2a06:98c0::/29"),
	netip.MustParsePrefix("2c0f:f248::/32"),
}
