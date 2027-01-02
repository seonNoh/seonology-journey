package convert

import (
	"sync"

	"github.com/davidbyttow/govips/v2/vips"
)

// Start는 libvips를 준비한다. 여러 번 불러도 처음 한 번만 실행하고 같은 결과를 반환한다.
func Start() error { return start() }

// 파드의 메모리 제한이 1GiB이므로 스레드를 하나만 쓰고 변환 결과를 캐시에 남기지 않는다.
// govips의 로그 설정은 전역 변수이고 이미지의 종료 처리가 읽으므로, 변환을 시작한 뒤에 다시 바꾸면 경합한다.
var start = sync.OnceValue(func() error {
	vips.LoggingSettings(nil, vips.LogLevelError)
	return vips.Startup(&vips.Config{ConcurrencyLevel: 1, CacheTrace: false, MaxCacheSize: 0, MaxCacheMem: 0, MaxCacheFiles: 0})
})
