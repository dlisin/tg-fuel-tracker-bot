package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/dlisin/tg-fuel-tracker-bot/internal/config"
)

type entry struct {
	value     []byte
	expiresAt time.Time
}

func (e entry) expired(now time.Time) bool {
	return !now.Before(e.expiresAt)
}

type MemoryCache struct {
	logger  *slog.Logger
	mu      sync.Mutex
	entries map[string]entry
	ttl     time.Duration
	now     func() time.Time
}

func New(logger *slog.Logger, cfg config.CacheConfig) *MemoryCache {
	return &MemoryCache{
		logger: logger.With(
			slog.String("component", "MemoryCache"),
		),
		entries: make(map[string]entry),
		ttl:     cfg.TTL,
		now:     time.Now,
	}
}

func (c *MemoryCache) Get(ctx context.Context, key string, target any) (bool, error) {
	logger := c.logger.With(
		slog.String("operation", "Get"),
		slog.String("key", key),
	)

	c.mu.Lock()
	defer c.mu.Unlock()

	entry, ok := c.entries[key]
	if !ok {
		logger.DebugContext(ctx, "entry missing")
		return false, nil
	}

	if entry.expired(c.now()) {
		delete(c.entries, key)

		logger.DebugContext(ctx, "entry expired")

		return false, nil
	}

	value := slices.Clone(entry.value)
	logger.DebugContext(ctx, "entry found")

	if err := json.Unmarshal(value, target); err != nil {
		return false, fmt.Errorf("unable to unmarshal cached value: %w", err)
	}

	return true, nil
}

func (c *MemoryCache) Set(ctx context.Context, key string, value any) error {
	logger := c.logger.With(
		slog.String("operation", "Set"),
		slog.String("key", key),
	)

	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("unable to marshal cached value: %w", err)
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	c.entries[key] = entry{
		value:     slices.Clone(data),
		expiresAt: c.now().Add(c.ttl),
	}

	logger.DebugContext(ctx, "entry set")

	return nil
}

func (c *MemoryCache) Delete(ctx context.Context, key string) error {
	logger := c.logger.With(
		slog.String("operation", "Delete"),
		slog.String("key", key),
	)

	c.mu.Lock()
	defer c.mu.Unlock()

	delete(c.entries, key)
	logger.DebugContext(ctx, "entry deleted")

	return nil
}
