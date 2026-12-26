package config

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds runtime environment settings for the Billboard Go API.
type Config struct {
	Port               string
	Env                string
	DatabaseURL        string
	DevMemoryDB        bool
	GoogleClientID     string
	DevAllowMockGoogle bool
	JWTSecret          string
	AccessTokenTTL     time.Duration
	RefreshTokenTTL    time.Duration
	InternalSecret     string
	ErlangRealtimeURL  string
}

func Load() Config {
	loadDotEnv(".env", "../.env")
	env := envStr("ENV", "development")
	dbURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	devMemory := envBool("DEV_MEMORY_DB", dbURL == "")
	googleID := strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID"))
	allowMock := envBool("DEV_ALLOW_MOCK_GOOGLE", env == "development" && googleID == "")

	return Config{
		Port:               envStr("PORT", "8080"),
		Env:                env,
		DatabaseURL:        dbURL,
		DevMemoryDB:        devMemory,
		GoogleClientID:     googleID,
		DevAllowMockGoogle: allowMock,
		JWTSecret:          envStr("JWT_SECRET", "dev-only-secret-change-before-production-32chars"),
		AccessTokenTTL:     time.Duration(envInt("ACCESS_TOKEN_TTL_MINUTES", 60)) * time.Minute,
		RefreshTokenTTL:    time.Duration(envInt("REFRESH_TOKEN_TTL_DAYS", 30)) * 24 * time.Hour,
		InternalSecret:     envStr("INTERNAL_SECRET", "dev-internal-secret"),
		ErlangRealtimeURL:  envStr("ERLANG_REALTIME_URL", "http://localhost:8081"),
	}
}

func envStr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

func envBool(key string, fallback bool) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch v {
	case "true", "1", "yes":
		return true
	case "false", "0", "no":
		return false
	default:
		return fallback
	}
}

// loadDotEnv reads KEY=VALUE lines from the first existing file without overwriting OS env vars.
func loadDotEnv(paths ...string) {
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			key := strings.TrimSpace(k)
			val := strings.Trim(strings.TrimSpace(v), `"'`)
			if key != "" && os.Getenv(key) == "" {
				_ = os.Setenv(key, val)
			}
		}
		_ = f.Close()
		return
	}
}
