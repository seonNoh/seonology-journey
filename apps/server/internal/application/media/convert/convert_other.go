//go:build !linux

package convert

import (
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// New는 libvips를 연결하지 않은 환경에서 domain.ErrProviderUnavailable을 반환한다. 서버는 리눅스에서만 실행한다.
func New() (media.Converter, error) { return nil, domain.ErrProviderUnavailable }
