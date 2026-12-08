package memory

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/dlisin/tg-fuel-tracker-bot/internal/config"
	"github.com/stretchr/testify/require"
)

type testValue struct {
	Name string `json:"name"`
}

func TestMemoryCache(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, time.December, 8, 12, 0, 0, 0, time.UTC)
	cache := New(
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		config.CacheConfig{TTL: time.Minute},
	)
	cache.now = func() time.Time { return now }

	var missing testValue
	found, err := cache.Get(ctx, "missing", &missing)
	require.NoError(t, err)
	require.False(t, found)

	original := &testValue{Name: "original"}
	require.NoError(t, cache.Set(ctx, "key", original))
	original.Name = "changed"

	var loaded testValue
	found, err = cache.Get(ctx, "key", &loaded)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "original", loaded.Name)

	loaded.Name = "changed again"
	var loadedAgain testValue
	found, err = cache.Get(ctx, "key", &loadedAgain)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "original", loadedAgain.Name)

	now = now.Add(time.Minute)
	found, err = cache.Get(ctx, "key", &loadedAgain)
	require.NoError(t, err)
	require.False(t, found)
}

func TestMemoryCacheDelete(t *testing.T) {
	ctx := context.Background()
	cache := New(
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		config.CacheConfig{TTL: time.Minute},
	)

	require.NoError(t, cache.Set(ctx, "key", testValue{Name: "value"}))
	require.NoError(t, cache.Delete(ctx, "key"))

	var value testValue
	found, err := cache.Get(ctx, "key", &value)
	require.NoError(t, err)
	require.False(t, found)
}
