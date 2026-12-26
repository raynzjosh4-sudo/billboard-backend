package httpapi

import (
	"net/http"

	"billboard-backent/api/internal/auth"
	"billboard-backent/api/internal/config"
	"billboard-backent/api/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

func NewRouter(cfg config.Config, s store.AuthStore, tokens *auth.TokenManager, google *auth.GoogleVerifier) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Logger)

	dbMode := "postgres"
	if cfg.DevMemoryDB && cfg.DatabaseURL == "" {
		dbMode = "memory"
	}

	r.Get("/health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"status":             "ok",
			"service":            "billboard-api",
			"db_mode":            dbMode,
			"google_configured":  cfg.GoogleClientID != "",
			"mock_google_active": cfg.DevAllowMockGoogle,
		})
	})

	authHandler := NewAuthHandler(s, google, tokens)
	profileHandler := NewProfileHandler(s)

	r.Route("/v1", func(v1 chi.Router) {
		v1.Route("/auth", func(ar chi.Router) {
			ar.Post("/google", authHandler.GoogleSignIn)
			ar.Post("/refresh", authHandler.Refresh)
			ar.Post("/logout", authHandler.Logout)
		})

		v1.Group(func(protected chi.Router) {
			protected.Use(RequireAuth(tokens))
			protected.Get("/me", authHandler.Me)
			protected.Patch("/me/country", profileHandler.UpdateCountry)
			protected.Patch("/me/display-name", profileHandler.UpdateDisplayName)
			protected.Patch("/me/username", profileHandler.UpdateUsername)
			protected.Patch("/me/bio", profileHandler.UpdateBio)
			protected.Patch("/me/location", profileHandler.UpdateLocation)
			protected.Patch("/me/avatar", profileHandler.UpdateAvatar)
		})
	})

	return r
}
