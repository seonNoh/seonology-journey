package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

const (
	frameMIME = "image/jpeg"
	// frameStepMs 간격으로 처음부터 maxFrames장까지 뽑는다.
	frameStepMs = 10_000
	maxFrames   = 6
	frameLimit  = 15 * time.Second
	frameBytes  = 4 << 20
)

// Frame은 동영상의 한 장면을 담은 JPEG이다.
type Frame struct {
	Ms   int
	Data []byte
}

// FrameExtractor는 재생본에서 장면을 뽑는다. durationMs를 모르면 nil이다.
type FrameExtractor interface {
	Frames(ctx context.Context, url string, durationMs *int) ([]Frame, error)
}

// FFmpeg은 ffmpeg 프로그램으로 장면을 뽑는다. 파일을 모두 내려받지 않고 장면이 든 구간만 읽는다.
type FFmpeg struct {
	// Path를 비우면 PATH의 ffmpeg이다.
	Path string
	// CAFile은 주소의 인증서를 확인할 CA 파일이다. 비우면 시스템의 CA를 쓴다.
	CAFile string
}

var _ FrameExtractor = FFmpeg{}

func (f FFmpeg) Frames(ctx context.Context, url string, durationMs *int) ([]Frame, error) {
	if !strings.HasPrefix(url, "https://") {
		return nil, domain.ErrValidation
	}
	var frames []Frame
	for i := range maxFrames {
		ms := i * frameStepMs
		if durationMs != nil && ms > 0 && ms >= *durationMs {
			break
		}
		data, err := f.frame(ctx, url, ms)
		if err != nil {
			return nil, err
		}
		if len(data) == 0 && ms == 0 {
			return nil, fmt.Errorf("%w: ffmpeg returned no frame", domain.ErrProviderUnavailable)
		}
		if len(data) == 0 {
			break // 동영상이 끝났다.
		}
		frames = append(frames, Frame{Ms: ms, Data: data})
	}
	return frames, nil
}

func (f FFmpeg) frame(ctx context.Context, url string, ms int) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, frameLimit)
	defer cancel()
	path := f.Path
	if path == "" {
		path = "ffmpeg"
	}
	command := exec.CommandContext(ctx, path, f.arguments(url, ms)...)
	command.WaitDelay = time.Second
	output := &limitedBuffer{limit: frameBytes}
	command.Stdout = output
	// 표준 오류에는 서명한 주소가 나올 수 있으므로 읽지 않는다.
	if err := command.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("ffmpeg at %dms: %w", ms, ctx.Err())
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return nil, fmt.Errorf("%w: ffmpeg at %dms exited with %d", domain.ErrProviderUnavailable, ms, exit.ExitCode())
		}
		return nil, fmt.Errorf("run ffmpeg: %w", err)
	}
	return output.data.Bytes(), nil
}

// arguments는 https로만 읽게 한다. 화소 형식을 정하지 않으면 동영상의 끝을 지난 시각에서 빈 결과 대신 오류로 끝난다.
// 형식을 mov로 고정해 다른 주소를 여는 재생 목록으로 해석하지 못하게 한다.
func (f FFmpeg) arguments(url string, ms int) []string {
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "quiet", "-protocol_whitelist", "https,tls,tcp", "-tls_verify", "1"}
	if f.CAFile != "" {
		args = append(args, "-ca_file", f.CAFile)
	}
	return append(args, "-threads", "2", "-f", "mov", "-ss", strconv.FormatFloat(float64(ms)/1000, 'f', 3, 64), "-i", url,
		"-map", "0:v:0", "-frames:v", "1", "-vf", "scale=w='min(1024,iw)':h=-2", "-map_metadata", "-1", "-pix_fmt", "yuvj420p", "-c:v", "mjpeg", "-q:v", "3", "-f", "image2pipe", "pipe:1")
}

// limitedBuffer는 limit을 넘게 쓰면 오류를 반환해 프로그램을 끝낸다.
type limitedBuffer struct {
	data  bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.data.Len()+len(p) > b.limit {
		return 0, errors.New("frame is too large")
	}
	return b.data.Write(p)
}
