// Package providertest contains the shared fixtures for outbound adapter tests.
package providertest

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func Fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func Write(w http.ResponseWriter, data []byte) { _, _ = w.Write(data) }

type Repository struct {
	mu      sync.Mutex
	records map[string]domain.ProviderCache
}

func (r *Repository) Get(ctx context.Context, key string, now time.Time) (domain.ProviderCache, error) {
	if err := ctx.Err(); err != nil {
		return domain.ProviderCache{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out, ok := r.records[key]
	if !ok || !now.Before(out.ExpiresAt) {
		return domain.ProviderCache{}, domain.ErrNotFound
	}
	return out, nil
}

func (r *Repository) Upsert(ctx context.Context, entry domain.ProviderCache) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.records == nil {
		r.records = make(map[string]domain.ProviderCache)
	}
	r.records[entry.CacheKey] = entry
	return nil
}

func (r *Repository) Entries() []domain.ProviderCache {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]domain.ProviderCache, 0, len(r.records))
	for _, v := range r.records {
		out = append(out, v)
	}
	return out
}
