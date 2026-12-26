package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"billboard-backent/api/internal/auth"
	"billboard-backent/api/internal/config"
	"billboard-backent/api/internal/httpapi"
	"billboard-backent/api/internal/store"
)

func main() {
	cfg := config.Load()

	var authStore store.AuthStore
	if cfg.DatabaseURL != "" {
		pg, err := store.NewPostgresStore(context.Background(), cfg.DatabaseURL)
		if err != nil {
			log.Fatalf("connect database: %v", err)
		}
		authStore = pg
		log.Println("connected to PostgreSQL (Supabase / standalone)")
	} else if cfg.DevMemoryDB {
		authStore = store.NewMemoryStore()
		log.Println("running with in-memory DEV store (set DATABASE_URL for Supabase Postgres)")
	} else {
		log.Fatal("DATABASE_URL is required when DEV_MEMORY_DB=false")
	}
	defer authStore.Close()

	tokens := auth.NewTokenManager(cfg.JWTSecret, cfg.AccessTokenTTL, cfg.RefreshTokenTTL)
	google := auth.NewGoogleVerifier(cfg.GoogleClientID, cfg.DevAllowMockGoogle)
	router := httpapi.NewRouter(cfg, authStore, tokens, google)

	srv := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      router,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		log.Printf("billboard-api listening on :%s (mock_google=%v)", cfg.Port, cfg.DevAllowMockGoogle)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	log.Println("billboard-api stopped cleanly")
}
