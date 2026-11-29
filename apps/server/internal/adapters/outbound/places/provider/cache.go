package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type Cache struct {
	Repository ports.ProviderCacheRepository
	Now        func() time.Time
	Observe    func(provider, outcome string)
}

func (c Cache) Time() time.Time {
	if c.Now == nil {
		return time.Now()
	}
	return c.Now()
}

func Cached[T any](ctx context.Context, cache Cache, name, operation string, key any, ttl time.Duration, load func() (T, error)) (T, error) {
	if ttl <= 0 {
		return load()
	}
	return CachedUntil(ctx, cache, name, operation, key, func(_ T, now time.Time) time.Time { return now.Add(ttl) }, load)
}

func CachedUntil[T any](ctx context.Context, cache Cache, name, operation string, key any, expires func(T, time.Time) time.Time, load func() (T, error)) (T, error) {
	var result T
	if cache.Repository == nil {
		return load()
	}
	data, err := json.Marshal(key)
	if err != nil {
		return result, domain.ErrValidation
	}
	digest := sha256.Sum256(data)
	cacheKey := name + ":" + operation + ":" + hex.EncodeToString(digest[:])
	now := cache.Time()
	entry, err := cache.Repository.Get(ctx, cacheKey, now)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return result, err
	}
	if err == nil && now.Before(entry.ExpiresAt) && json.Unmarshal(entry.Payload, &result) == nil {
		if cache.Observe != nil {
			cache.Observe(name, "cache_hit")
		}
		return result, nil
	}
	if cache.Observe != nil {
		cache.Observe(name, "cache_miss")
	}
	result, err = load()
	if err != nil {
		return result, err
	}
	now = cache.Time()
	until := expires(result, now)
	if !now.Before(until) {
		return result, nil
	}
	payload, err := json.Marshal(result)
	if err != nil {
		return result, ErrUnavailable
	}
	err = cache.Repository.Upsert(ctx, domain.ProviderCache{CacheKey: cacheKey, Provider: name, Payload: payload, ExpiresAt: until})
	return result, err
}
