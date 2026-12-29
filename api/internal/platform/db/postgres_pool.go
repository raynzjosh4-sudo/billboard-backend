package db

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// OpenPostgresPool connects to Supabase PostgreSQL (or standalone PostgreSQL at 10k+ users)
// with production pool bounds, Transaction Pooler compatibility, and connectivity check.
func OpenPostgresPool(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 15
	cfg.MinConns = 1
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.MaxConnIdleTime = 5 * time.Minute

	// Disable implicit prepared statements when connecting via Supabase PgBouncer Transaction Pooler (port 6543).
	if usesTransactionPooler(databaseURL) {
		cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	}

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}

func usesTransactionPooler(databaseURL string) bool {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("DB_SIMPLE_PROTOCOL")), "true") {
		return true
	}
	return strings.Contains(databaseURL, ":6543") || strings.Contains(databaseURL, "pooler.supabase.com")
}
