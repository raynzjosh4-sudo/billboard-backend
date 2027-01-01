package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"billboard-backent/api/internal/platform/config"
	"billboard-backent/api/internal/platform/db"
	"billboard-backent/api/internal/webcontent"
)

func main() {
	cfg, err := config.LoadEnvConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "load config: %v\n", err)
		os.Exit(1)
	}
	if cfg.DatabaseURL == "" {
		fmt.Fprintln(os.Stderr, "DATABASE_URL is required to seed web content into Supabase")
		os.Exit(1)
	}

	seed, err := webcontent.DefaultSeed()
	if err != nil {
		fmt.Fprintf(os.Stderr, "load embedded seed: %v\n", err)
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	pool, err := db.OpenPostgresPool(ctx, cfg.DatabaseURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "connect postgres: %v\n", err)
		os.Exit(1)
	}
	defer pool.Close()

	store := webcontent.NewPostgresWebContentStore(pool)
	if err := store.EnsureSchemaAndSeed(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "ensure schema: %v\n", err)
		os.Exit(1)
	}
	affected, err := store.UpsertSeedContent(ctx, seed)
	if err != nil {
		fmt.Fprintf(os.Stderr, "upsert content: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf(
		"Seeded Supabase web content (%d rows affected): %d categories, %d help articles, %d legal documents, %d site pages.\n",
		affected, len(seed.Categories), len(seed.HelpArticles), len(seed.LegalDocuments), len(seed.SitePages),
	)
}
