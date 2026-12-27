package statusprocessing

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// VideoTranscodeDispatcher sends async HMAC-signed transcode jobs to the scale-to-zero
// Cloud Run FFmpeg worker. When WorkerURL is empty (Day-1 Render dev mode), IsEnabled()
// returns false and statuses immediately play from their uploaded MP4 media_url.
type VideoTranscodeDispatcher struct {
	workerURL      string
	signingSecret  string
	callbackOrigin string
	logger         *slog.Logger
	httpClient     *http.Client
}

type TranscodeJobPayload struct {
	StatusID    string `json:"status_id"`
	UserID      string `json:"user_id"`
	SourceKey   string `json:"source_key"`
	ThumbKey    string `json:"thumb_key"`
	CallbackURL string `json:"callback_url"`
}

func NewVideoTranscodeDispatcher(workerURL, signingSecret, callbackOrigin string, logger *slog.Logger) *VideoTranscodeDispatcher {
	return &VideoTranscodeDispatcher{
		workerURL:      strings.TrimRight(strings.TrimSpace(workerURL), "/"),
		signingSecret:  strings.TrimSpace(signingSecret),
		callbackOrigin: strings.TrimRight(strings.TrimSpace(callbackOrigin), "/"),
		logger:         logger,
		httpClient:     &http.Client{Timeout: 8 * time.Second},
	}
}

func (d *VideoTranscodeDispatcher) IsEnabled() bool {
	return d != nil && d.workerURL != "" && d.signingSecret != ""
}

func (d *VideoTranscodeDispatcher) DispatchAsync(statusID, userID, sourceKey, thumbKey string) {
	if !d.IsEnabled() || statusID == "" || sourceKey == "" {
		return
	}
	callbackURL := ""
	if d.callbackOrigin != "" {
		callbackURL = d.callbackOrigin + "/internal/statuses/" + statusID + "/ready"
	}
	payload := TranscodeJobPayload{
		StatusID:    statusID,
		UserID:      userID,
		SourceKey:   sourceKey,
		ThumbKey:    thumbKey,
		CallbackURL: callbackURL,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return
	}
	sig := ComputeHMACSignature(d.signingSecret, body)

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, d.workerURL+"/transcode", bytes.NewReader(body))
		if reqErr != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Billboard-Signature", sig)
		resp, doErr := d.httpClient.Do(req)
		if doErr != nil {
			if d.logger != nil {
				d.logger.Warn("video_worker_dispatch_failed", "status_id", statusID, "error", doErr.Error())
			}
			return
		}
		_ = resp.Body.Close()
		if resp.StatusCode >= 300 && d.logger != nil {
			d.logger.Warn("video_worker_dispatch_rejected", "status_id", statusID, "http_status", resp.StatusCode)
		}
	}()
}

func ComputeHMACSignature(secret string, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}

func VerifyHMACSignature(secret string, payload []byte, providedHex string) bool {
	if secret == "" || providedHex == "" {
		return false
	}
	expectedHex := ComputeHMACSignature(secret, payload)
	expected, err1 := hex.DecodeString(expectedHex)
	provided, err2 := hex.DecodeString(strings.TrimSpace(providedHex))
	if err1 != nil || err2 != nil {
		return false
	}
	return hmac.Equal(expected, provided)
}
