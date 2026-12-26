package main

import (
	"context"
	"os"

	"billboard-backent/api/internal/auth/google"
	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/config"
	"billboard-backent/api/internal/platform/db"
	"billboard-backent/api/internal/platform/logger"
	"billboard-backent/api/internal/server"
	"billboard-backent/api/internal/user/profile"
)

func main() {
	cfg, err := config.LoadEnvConfig()
	if err != nil {
		log := logger.NewStructuredLogger(false)
		log.Error("config_invalid", "error", err.Error())
		os.Exit(1)
	}
	log := logger.NewStructuredLogger(cfg.IsProduction())

	var (
		userStore    profile.UserStore
		sessionStore session.SessionStore
		pingDB       func(ctx context.Context) error
		closeDB      func()
	)

	if cfg.DatabaseURL != "" {
		pool, err := db.OpenPostgresPool(context.Background(), cfg.DatabaseURL)
		if err != nil {
			log.Error("database_connect_failed", "error", err.Error())
			os.Exit(1)
		}
		userStore = profile.NewPostgresUserStore(pool)
		sessionStore = session.NewPostgresSessionStore(pool)
		pingDB = pool.Ping
		closeDB = pool.Close
		log.Info("database_connected", "mode", "postgres")
	} else {
		userStore = profile.NewMemoryUserStore()
		sessionStore = session.NewMemorySessionStore()
		closeDB = func() {}
		log.Warn("database_memory_mode", "note", "set DATABASE_URL for Supabase Postgres")
	}
	defer closeDB()

	tokens := session.NewJWTTokenManager(cfg.JWTSecret, cfg.AccessTokenTTL, cfg.RefreshTokenTTL)
	googleVerifier := google.NewGoogleTokenVerifier(cfg.GoogleClientID, cfg.DevAllowMockGoogle)

	router := server.BuildHTTPRouter(server.RouterDependencies{
		Config:         cfg,
		Logger:         log,
		Users:          userStore,
		Sessions:       sessionStore,
		Tokens:         tokens,
		GoogleVerifier: googleVerifier,
		PingDatabase:   pingDB,
	})

	if err := server.RunWithGracefulShutdown(":"+cfg.Port, router, log); err != nil {
		log.Error("server_failed", "error", err.Error())
		os.Exit(1)
	}
}
