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
	PublicAPIBaseURL     string
	VideoWorkerURL       string
	VideoWorkerSecret    string
	ErlangRealtimeURL    string
	AgentLLMProvider     string
	AgentLLMAPIKey       string
	AgentLLMModel        string
	R2AccountID          string
	R2AccessKeyID        string
	R2SecretAccessKey    string
	R2Bucket             string
	R2PublicBaseURL      string
	ResendAPIKey         string
	ResendFromEmail      string
	DevAllowMockEmail    bool
	ATAPIKey             string
	ATUsername           string
	ATSenderID           string
	ATEnv                string
	DevAllowMockSMS      bool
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
		PublicAPIBaseURL:    strings.TrimRight(readEnvString("PUBLIC_API_BASE_URL", ""), "/"),
		VideoWorkerURL:      strings.TrimRight(readEnvString("VIDEO_WORKER_URL", ""), "/"),
		VideoWorkerSecret:   readEnvString("VIDEO_WORKER_SECRET", readEnvString("INTERNAL_SECRET", "dev-internal-secret")),
		ErlangRealtimeURL:   readEnvString("ERLANG_REALTIME_URL", "http://localhost:8081"),
		AgentLLMProvider:    readEnvString("AGENT_LLM_PROVIDER", ""),
		AgentLLMAPIKey:      resolveAgentLLMKey(),
		AgentLLMModel:       readEnvString("AGENT_LLM_MODEL", ""),
		R2AccountID:         readEnvString("R2_ACCOUNT_ID", ""),
		R2AccessKeyID:       readEnvString("R2_ACCESS_KEY_ID", ""),
		R2SecretAccessKey:   readEnvString("R2_SECRET_ACCESS_KEY", ""),
		R2Bucket:            readEnvString("R2_BUCKET", ""),
		R2PublicBaseURL:     strings.TrimRight(readEnvString("R2_PUBLIC_BASE_URL", ""), "/"),
		ResendAPIKey:        readEnvString("RESEND_API_KEY", ""),
		ResendFromEmail:     readEnvString("RESEND_FROM_EMAIL", ""),
		DevAllowMockEmail:   readEnvBool("DEV_ALLOW_MOCK_EMAIL", env != "production" && os.Getenv("RESEND_API_KEY") == ""),
		ATAPIKey:            readEnvString("AFRICASTALKING_API_KEY", ""),
		ATUsername:          readEnvString("AFRICASTALKING_USERNAME", ""),
		ATSenderID:          readEnvString("AFRICASTALKING_SENDER_ID", ""),
		ATEnv:               readEnvString("AFRICASTALKING_ENV", "sandbox"),
		DevAllowMockSMS:     readEnvBool("DEV_ALLOW_MOCK_SMS", env != "production" && os.Getenv("AFRICASTALKING_API_KEY") == ""),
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

func (c Config) HasR2Storage() bool {
	return c.R2AccountID != "" &&
		c.R2AccessKeyID != "" &&
		c.R2SecretAccessKey != "" &&
		c.R2Bucket != "" &&
		c.R2PublicBaseURL != ""
}

func (c Config) HasResendEmail() bool {
	return c.ResendAPIKey != "" && c.ResendFromEmail != ""
}

func (c Config) HasAfricasTalkingSMS() bool {
	return c.ATAPIKey != "" && c.ATUsername != ""
}

func (c Config) HasVideoWorker() bool {
	return c.VideoWorkerURL != "" && c.VideoWorkerSecret != ""
}

func (c Config) HasAgentLLM() bool {
	return c.AgentLLMAPIKey != ""
}

func resolveAgentLLMKey() string {
	for _, key := range []string{"AGENT_LLM_API_KEY", "GEMINI_API_KEY", "OPENAI_API_KEY"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
	}
	return ""
}

func validateConfig(cfg Config) error {
	if cfg.DatabaseURL == "" && !cfg.DevMemoryDB {
		return fmt.Errorf("DATABASE_URL is required when DEV_MEMORY_DB=false")
	}
	if cfg.IsProduction() {
		if cfg.DevAllowMockGoogle {
			return fmt.Errorf("DEV_ALLOW_MOCK_GOOGLE must be false in production")
		}
		if cfg.DevAllowMockEmail {
			return fmt.Errorf("DEV_ALLOW_MOCK_EMAIL must be false in production")
		}
		if cfg.DevAllowMockSMS {
			return fmt.Errorf("DEV_ALLOW_MOCK_SMS must be false in production")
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
