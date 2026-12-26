package logger

import (
	"log/slog"
	"os"
)

// NewStructuredLogger returns a JSON slog logger for production observability.
// Callers must never pass secrets, tokens, passwords, OTP codes, or raw PII.
func NewStructuredLogger(isProduction bool) *slog.Logger {
	level := slog.LevelInfo
	if !isProduction {
		level = slog.LevelDebug
	}
	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})
	return slog.New(handler)
}
