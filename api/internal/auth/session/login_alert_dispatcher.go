package session

import (
	"context"
	"net/http"
	"strings"
	"time"

	platformemail "billboard-backent/api/internal/platform/email"
	"billboard-backent/api/internal/user/profile"
)

func ExtractDeviceName(bodyName string, r *http.Request) string {
	clean := strings.TrimSpace(bodyName)
	if clean == "" {
		clean = strings.TrimSpace(r.Header.Get("X-Device-Name"))
	}
	if len(clean) > 120 {
		clean = clean[:120]
	}
	return clean
}

func ExtractClientIP(r *http.Request) string {
	if fwd := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); fwd != "" {
		if idx := strings.IndexByte(fwd, ','); idx > 0 {
			fwd = strings.TrimSpace(fwd[:idx])
		}
		if len(fwd) <= 64 {
			return fwd
		}
	}
	if realIP := strings.TrimSpace(r.Header.Get("X-Real-IP")); realIP != "" && len(realIP) <= 64 {
		return realIP
	}
	addr := strings.TrimSpace(r.RemoteAddr)
	if idx := strings.LastIndex(addr, ":"); idx > 0 {
		addr = addr[:idx]
	}
	return addr
}

func DispatchLoginAlertAsync(
	sender platformemail.EmailSender,
	emitInApp func(ctx context.Context, userID, title, body string) error,
	user profile.User,
	isNew bool,
	methodLabel string,
	deviceName string,
	ipAddress string,
) {
	if isNew || !user.LoginAlertsEnabled {
		return
	}
	now := time.Now().UTC()
	devLabel := strings.TrimSpace(deviceName)
	if devLabel == "" {
		devLabel = "Android device"
	}

	if sender != nil && strings.TrimSpace(user.Email) != "" {
		go func(emailAddr, name string) {
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			msg := platformemail.BuildLoginAlertEmail(emailAddr, name, methodLabel, devLabel, ipAddress, now)
			_ = sender.SendEmail(ctx, msg)
		}(user.Email, user.DisplayName)
	}

	if emitInApp != nil && strings.TrimSpace(user.ID) != "" {
		go func(uid string) {
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			_ = emitInApp(
				ctx,
				uid,
				"New login detected",
				"Signed in via "+methodLabel+" on "+devLabel,
			)
		}(user.ID)
	}
}
