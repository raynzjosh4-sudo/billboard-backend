package config

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds validated runtime environment settings for the Billboard Go API.
type Config struct {
	Port                 string
	Env                  string
	DatabaseURL          string
	DevMemoryDB          bool
	GoogleClientID       string
	DevAllowMockGoogle   bool
	JWTSecret            string
	AccessTokenTTL       time.Duration
	RefreshTokenTTL      time.Duration
	InternalSecret       string
	ErlangRealtimeURL    string
	AllowedOrigins       []string
	RequestTimeout       time.Duration
	GlobalRatePerMinute  int
	AuthRatePerMinute    int
}

func LoadEnvConfig() (Config, error) {
	loadDotEnv(".env", "../.env")
	env := readEnvString("ENV", "development")
	dbURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	devMemory := readEnvBool("DEV_MEMORY_DB", dbURL == "")
	googleID := strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID"))
	allowMock := readEnvBool("DEV_ALLOW_MOCK_GOOGLE", env == "development" && googleID == "")
	jwtSecret := readEnvString("JWT_SECRET", "dev-only-secret-change-before-production-32chars")

	cfg := Config{
		Port:                readEnvString("PORT", "8080"),
		Env:                 env,
		DatabaseURL:         dbURL,
		DevMemoryDB:         devMemory,
		GoogleClientID:      googleID,
		DevAllowMockGoogle:  allowMock,
		JWTSecret:           jwtSecret,
		AccessTokenTTL:      time.Duration(readEnvInt("ACCESS_TOKEN_TTL_MINUTES", 60)) * time.Minute,
		RefreshTokenTTL:     time.Duration(readEnvInt("REFRESH_TOKEN_TTL_DAYS", 30)) * 24 * time.Hour,
		InternalSecret:      readEnvString("INTERNAL_SECRET", "dev-internal-secret"),
		ErlangRealtimeURL:   readEnvString("ERLANG_REALTIME_URL", "http://localhost:8081"),
		AllowedOrigins:      readEnvCSV("ALLOWED_ORIGINS"),
		RequestTimeout:      time.Duration(readEnvInt("REQUEST_TIMEOUT_SECONDS", 20)) * time.Second,
		GlobalRatePerMinute: readEnvInt("RATE_LIMIT_GLOBAL_PER_MIN", 180),
		AuthRatePerMinute:   readEnvInt("RATE_LIMIT_AUTH_PER_MIN", 30),
	}

	if err := validateConfig(cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) IsProduction() bool {
	return strings.EqualFold(c.Env, "production")
}

func validateConfig(cfg Config) error {
	if cfg.DatabaseURL == "" && !cfg.DevMemoryDB {
		return fmt.Errorf("DATABASE_URL is required when DEV_MEMORY_DB=false")
	}
	if cfg.IsProduction() {
		if cfg.DevAllowMockGoogle {
			return fmt.Errorf("DEV_ALLOW_MOCK_GOOGLE must be false in production")
		}
		if len(cfg.JWTSecret) < 32 || strings.HasPrefix(cfg.JWTSecret, "dev-only-") {
			return fmt.Errorf("JWT_SECRET must be a strong random string of at least 32 characters in production")
		}
	}
	return nil
}

func readEnvString(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func readEnvInt(key string, fallback int) int {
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

func readEnvBool(key string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "true", "1", "yes":
		return true
	case "false", "0", "no":
		return false
	default:
		return fallback
	}
}

func readEnvCSV(key string) []string {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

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
