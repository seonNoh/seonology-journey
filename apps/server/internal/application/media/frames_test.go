package media

import (
	"bytes"
	"encoding/pem"
	"errors"
	"image/jpeg"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func TestFFmpegFrames(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg이 없다")
	}
	dir := t.TempDir()
	video := filepath.Join(dir, "playback.mp4")
	if out, err := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc=size=1280x720:rate=5:duration=25",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-movflags", "+faststart", video).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	files := http.FileServer(http.Dir(dir))
	plain := httptest.NewServer(files)
	defer plain.Close()
	secure := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, plain.URL+"/playback.mp4", http.StatusFound)
			return
		}
		files.ServeHTTP(w, r)
	}))
	secure.Config.ErrorLog = log.New(new(bytes.Buffer), "", 0)
	secure.StartTLS()
	defer secure.Close()
	ca := filepath.Join(dir, "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: secure.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	address, short := secure.URL+"/playback.mp4?X-Amz-Signature=secret", 9_000
	extractor := FFmpeg{CAFile: ca}

	for name, tc := range map[string]struct {
		duration *int
		want     []int
	}{"길이를 모름": {nil, []int{0, 10_000, 20_000}}, "10초보다 짧음": {&short, []int{0}}} {
		t.Run(name, func(t *testing.T) {
			frames, err := extractor.Frames(t.Context(), address, tc.duration)
			if err != nil {
				t.Fatal(err)
			}
			var times []int
			for _, frame := range frames {
				times = append(times, frame.Ms)
				if config, err := jpeg.DecodeConfig(bytes.NewReader(frame.Data)); err != nil || config.Width != 1024 || config.Height != 576 {
					t.Errorf("%dms의 장면 %+v %v", frame.Ms, config, err)
				}
			}
			if !slices.Equal(times, tc.want) {
				t.Errorf("장면 시각 %v, want %v", times, tc.want)
			}
			if len(frames) > 1 && bytes.Equal(frames[0].Data, frames[1].Data) {
				t.Error("서로 다른 시각의 장면이 같다")
			}
		})
	}
	t.Run("확인되지 않은 인증서", func(t *testing.T) {
		_, err := FFmpeg{}.Frames(t.Context(), address, nil)
		if !errors.Is(err, domain.ErrProviderUnavailable) || strings.Contains(err.Error(), "secret") {
			t.Errorf("오류 %v", err)
		}
	})
	t.Run("http로 이동", func(t *testing.T) {
		if _, err := extractor.Frames(t.Context(), secure.URL+"/redirect", nil); err == nil {
			t.Error("http 주소를 읽었다")
		}
	})
	t.Run("http 주소", func(t *testing.T) {
		if _, err := extractor.Frames(t.Context(), plain.URL+"/playback.mp4", nil); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("오류 %v", err)
		}
	})
}
