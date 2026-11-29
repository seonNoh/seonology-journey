package ai

import (
	"context"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const clipModel = "jinaai/jina-clip-v2"
const EmbeddingDimension = 1024

type Embedding [EmbeddingDimension]float32
type ImageURLSource interface {
	ImageURL(context.Context, ports.Document) (string, error)
}

type UIEmbedClipConfig struct {
	HTTP               shared.HTTP
	AllowedURLPrefixes []string
	ImageSource        ImageURLSource
	CacheTTL           time.Duration
}

func (cfg UIEmbedClipConfig) Validate() error {
	if !shared.HTTPURL(cfg.HTTP.BaseURL) || len(cfg.AllowedURLPrefixes) == 0 {
		return ErrNotConfigured
	}
	for _, prefix := range cfg.AllowedURLPrefixes {
		if !shared.HTTPURL(prefix) {
			return domain.ErrValidation
		}
	}
	return nil
}

type UIEmbedClipAdapter struct {
	cfg   UIEmbedClipConfig
	cache shared.Cache
}

func NewUIEmbedClipAdapter(cfg UIEmbedClipConfig, cache shared.Cache) (*UIEmbedClipAdapter, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if cfg.HTTP.Timeout <= 0 {
		cfg.HTTP.Timeout = 60 * time.Second
	}
	cfg.HTTP = cfg.HTTP.WithDefault("")
	cfg.AllowedURLPrefixes = append([]string(nil), cfg.AllowedURLPrefixes...)
	return &UIEmbedClipAdapter{cfg, cache}, nil
}

var _ ports.EmbeddingPort = (*UIEmbedClipAdapter)(nil)

func (a *UIEmbedClipAdapter) EmbedImage(ctx context.Context, image ports.Document) (domain.Embedding, error) {
	var out domain.Embedding
	if len(out) != EmbeddingDimension {
		return out, ErrNotConfigured
	}
	value, err := a.embedImage(ctx, image)
	if err == nil {
		copy(out[:], value[:])
	}
	return out, err
}

func (a *UIEmbedClipAdapter) embedImage(ctx context.Context, image ports.Document) (Embedding, error) {
	if a.cfg.ImageSource == nil {
		return Embedding{}, ErrNotConfigured
	}
	location, err := a.cfg.ImageSource.ImageURL(ctx, image)
	if err != nil {
		return Embedding{}, err
	}
	return a.EmbedImageURL(ctx, location)
}

func (a *UIEmbedClipAdapter) EmbedImageURL(ctx context.Context, location string) (Embedding, error) {
	if !a.allowed(location) {
		return Embedding{}, domain.ErrValidation
	}
	input := map[string]any{"images": []map[string]string{{"id": "image", "url": location}}}
	return a.embed(ctx, "image", location, input)
}
func (a *UIEmbedClipAdapter) EmbedText(ctx context.Context, text string) (domain.Embedding, error) {
	var out domain.Embedding
	if len(out) != EmbeddingDimension {
		return out, ErrNotConfigured
	}
	value, err := a.EmbedTextVector(ctx, text)
	if err == nil {
		copy(out[:], value[:])
	}
	return out, err
}

func (a *UIEmbedClipAdapter) EmbedTextVector(ctx context.Context, text string) (Embedding, error) {
	if strings.TrimSpace(text) == "" || !utf8.ValidString(text) || utf8.RuneCountInString(text) > 8000 {
		return Embedding{}, domain.ErrValidation
	}
	input := map[string]any{"slot": "img", "kind": "query", "texts": []string{text}}
	return a.embed(ctx, "text", text, input)
}

func (a *UIEmbedClipAdapter) embed(ctx context.Context, kind, key string, input any) (Embedding, error) {
	return shared.Cached(ctx, a.cache, "ui_embed", kind, clipModel+":"+key, a.cfg.CacheTTL, func() (Embedding, error) {
		var out struct {
			Model      string
			Dimensions int
			Embeddings [][]float32
			Errors     []struct{ ID string }
		}
		var vector Embedding
		err := a.cfg.HTTP.Request(ctx, http.MethodPost, "/embed/"+kind, nil, nil, input, &out)
		if err != nil {
			return vector, err
		}
		if out.Model != clipModel || out.Dimensions != EmbeddingDimension || len(out.Errors) != 0 ||
			len(out.Embeddings) != 1 || len(out.Embeddings[0]) != EmbeddingDimension {
			return vector, shared.ErrUnavailable
		}
		for i, v := range out.Embeddings[0] {
			if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
				return Embedding{}, shared.ErrUnavailable
			}
			vector[i] = v
		}
		return vector, nil
	})
}

func (a *UIEmbedClipAdapter) allowed(value string) bool {
	target, err := url.Parse(value)
	if err != nil || target.User != nil || target.Fragment != "" || target.Hostname() == "" {
		return false
	}
	if target.Scheme != "https" && target.Scheme != "http" {
		return false
	}
	for _, segment := range strings.Split(target.Path, "/") {
		if segment == "." || segment == ".." || strings.Contains(segment, "\\") {
			return false
		}
	}
	escaped := strings.ToLower(target.EscapedPath())
	if strings.Contains(escaped, "%2f") || strings.Contains(escaped, "%5c") || strings.Contains(escaped, "%25") {
		return false
	}
	for _, prefix := range a.cfg.AllowedURLPrefixes {
		if !strings.HasPrefix(value, prefix) {
			continue
		}
		base, err := url.Parse(prefix)
		if err != nil || base.Scheme != target.Scheme || !strings.EqualFold(base.Hostname(), target.Hostname()) || port(base) != port(target) {
			continue
		}
		root := strings.TrimRight(base.EscapedPath(), "/")
		if target.EscapedPath() == root || strings.HasPrefix(target.EscapedPath(), root+"/") {
			return true
		}
		if root == "" && target.EscapedPath() == "" {
			return true
		}
	}
	return false
}

func port(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	if u.Scheme == "https" {
		return strconv.Itoa(443)
	}
	return strconv.Itoa(80)
}
