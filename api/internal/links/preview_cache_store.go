package links

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type PreviewCacheStore interface {
	GetCachedPreview(ctx context.Context, normalizedURL string) (PreviewResult, bool, error)
	SaveCachedPreview(ctx context.Context, normalizedURL string, result PreviewResult, ttl time.Duration) error
}

type cachedEntry struct {
	result    PreviewResult
	expiresAt time.Time
}

type MemoryPreviewCacheStore struct {
	mu    sync.RWMutex
	items map[string]cachedEntry
}

func NewMemoryPreviewCacheStore() *MemoryPreviewCacheStore {
	return &MemoryPreviewCacheStore{items: make(map[string]cachedEntry)}
}

func (m *MemoryPreviewCacheStore) GetCachedPreview(_ context.Context, normalizedURL string) (PreviewResult, bool, error) {
	m.mu.RLock()
	ent, ok := m.items[normalizedURL]
	m.mu.RUnlock()
	if !ok || time.Now().After(ent.expiresAt) {
		return PreviewResult{}, false, nil
	}
	res := ent.result
	res.Cached = true
	return res, true, nil
}

func (m *MemoryPreviewCacheStore) SaveCachedPreview(_ context.Context, normalizedURL string, result PreviewResult, ttl time.Duration) error {
	m.mu.Lock()
	if len(m.items) > 4000 {
		m.items = make(map[string]cachedEntry)
	}
	m.items[normalizedURL] = cachedEntry{result: result, expiresAt: time.Now().Add(ttl)}
	m.mu.Unlock()
	return nil
}

type PostgresPreviewCacheStore struct {
	pool *pgxpool.Pool
}

func NewPostgresPreviewCacheStore(pool *pgxpool.Pool) *PostgresPreviewCacheStore {
	return &PostgresPreviewCacheStore{pool: pool}
}

func (p *PostgresPreviewCacheStore) EnsureSchema(ctx context.Context) error {
	_, err := p.pool.Exec(ctx, `
		create table if not exists public.link_previews (
			normalized_url text primary key,
			payload_json jsonb not null,
			fetched_at timestamptz not null default now(),
			expires_at timestamptz not null
		);
		create index if not exists idx_link_previews_expires on public.link_previews (expires_at);
	`)
	return err
}

func (p *PostgresPreviewCacheStore) GetCachedPreview(ctx context.Context, normalizedURL string) (PreviewResult, bool, error) {
	var raw []byte
	err := p.pool.QueryRow(ctx, `
		select payload_json
		from public.link_previews
		where normalized_url = $1 and expires_at > now()
	`, normalizedURL).Scan(&raw)
	if err != nil {
		return PreviewResult{}, false, nil
	}
	var res PreviewResult
	if jsonErr := json.Unmarshal(raw, &res); jsonErr != nil {
		return PreviewResult{}, false, nil
	}
	res.Cached = true
	return res, true, nil
}

func (p *PostgresPreviewCacheStore) SaveCachedPreview(ctx context.Context, normalizedURL string, result PreviewResult, ttl time.Duration) error {
	payload, err := json.Marshal(result)
	if err != nil {
		return err
	}
	_, err = p.pool.Exec(ctx, `
		insert into public.link_previews (normalized_url, payload_json, fetched_at, expires_at)
		values ($1, $2::jsonb, now(), $3)
		on conflict (normalized_url) do update set
			payload_json = excluded.payload_json,
			fetched_at = now(),
			expires_at = excluded.expires_at
	`, normalizedURL, string(payload), time.Now().Add(ttl))
	return err
}
