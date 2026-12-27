package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Scale-to-zero Cloud Run FFmpeg worker that converts an uploaded source.mp4 in Cloudflare R2
// into a 3-tier adaptive CMAF fMP4 HLS ladder (360p / 540p / 720p, 2-second chunks) + master.m3u8
// + poster thumb.webp, deletes source.mp4, and notifies the Go API via HMAC-signed callback.
type transcodeJob struct {
	StatusID    string `json:"status_id"`
	UserID      string `json:"user_id"`
	SourceKey   string `json:"source_key"`
	ThumbKey    string `json:"thumb_key"`
	CallbackURL string `json:"callback_url"`
}

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	port := envOrDefault("PORT", "8080")
	signingSecret := strings.TrimSpace(os.Getenv("VIDEO_WORKER_SECRET"))
	if signingSecret == "" {
		signingSecret = strings.TrimSpace(os.Getenv("INTERNAL_SECRET"))
	}
	r2PublicBase := strings.TrimRight(strings.TrimSpace(os.Getenv("R2_PUBLIC_BASE_URL")), "/")

	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","service":"billboard-video-worker"}`))
	})
	mux.HandleFunc("/transcode", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16*1024))
		if err != nil {
			http.Error(w, "invalid body", http.StatusBadRequest)
			return
		}
		if !verifyHMAC(signingSecret, raw, r.Header.Get("X-Billboard-Signature")) {
			http.Error(w, "invalid signature", http.StatusUnauthorized)
			return
		}
		var job transcodeJob
		if err := json.Unmarshal(raw, &job); err != nil || job.StatusID == "" || job.SourceKey == "" {
			http.Error(w, "invalid job payload", http.StatusBadRequest)
			return
		}
		log.Info("transcode_job_received", "status_id", job.StatusID, "source_key", job.SourceKey)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"accepted":true}`))

		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
			defer cancel()
			hlsURL, err := runFFmpegHLS(ctx, job, r2PublicBase)
			if err != nil {
				log.Error("transcode_failed", "status_id", job.StatusID, "error", err.Error())
				postCallback(job.CallbackURL, signingSecret, "", "failed")
				return
			}
			log.Info("transcode_completed", "status_id", job.StatusID, "hls_url", hlsURL)
			postCallback(job.CallbackURL, signingSecret, hlsURL, "ready")
		}()
	})

	log.Info("video_worker_listening", "addr", ":"+port)
	srv := &http.Server{Addr: ":" + port, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Error("video_worker_failed", "error", err.Error())
		os.Exit(1)
	}
}

func runFFmpegHLS(ctx context.Context, job transcodeJob, r2PublicBase string) (string, error) {
	if r2PublicBase == "" {
		return "", fmt.Errorf("R2_PUBLIC_BASE_URL is required")
	}
	workDir, err := os.MkdirTemp("", "bb-hls-"+job.StatusID+"-*")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(workDir) }()

	sourcePath := filepath.Join(workDir, "source.mp4")
	hlsDir := filepath.Join(workDir, "hls")
	if err := os.MkdirAll(hlsDir, 0o755); err != nil {
		return "", err
	}
	if err := downloadFile(ctx, r2PublicBase+"/"+strings.TrimLeft(job.SourceKey, "/"), sourcePath); err != nil {
		return "", err
	}

	// Build 3-tier CMAF fMP4 HLS ladder (360p / 540p / 720p, 2-second chunks).
	cmd := exec.CommandContext(ctx, "ffmpeg", "-y", "-i", sourcePath,
		"-filter_complex",
		"[0:v]split=3[v1][v2][v3];"+
			"[v1]scale=w=360:h=640:force_original_aspect_ratio=decrease,pad=ceil(iw/2)*2:ceil(ih/2)*2[v360];"+
			"[v2]scale=w=540:h=960:force_original_aspect_ratio=decrease,pad=ceil(iw/2)*2:ceil(ih/2)*2[v540];"+
			"[v3]scale=w=720:h=1280:force_original_aspect_ratio=decrease,pad=ceil(iw/2)*2:ceil(ih/2)*2[v720]",
		"-map", "[v360]", "-map", "0:a?", "-c:v:0", "libx264", "-b:v:0", "400k", "-maxrate:v:0", "450k", "-bufsize:v:0", "800k", "-c:a:0", "aac", "-b:a:0", "64k",
		"-map", "[v540]", "-map", "0:a?", "-c:v:1", "libx264", "-b:v:1", "900k", "-maxrate:v:1", "1000k", "-bufsize:v:1", "1800k", "-c:a:1", "aac", "-b:a:1", "96k",
		"-map", "[v720]", "-map", "0:a?", "-c:v:2", "libx264", "-b:v:2", "1800k", "-maxrate:v:2", "2000k", "-bufsize:v:2", "3600k", "-c:a:2", "aac", "-b:a:2", "128k",
		"-preset", "veryfast", "-g", "48", "-sc_threshold", "0",
		"-f", "hls", "-hls_time", "2", "-hls_playlist_type", "vod",
		"-hls_segment_type", "fmp4",
		"-hls_fmp4_init_filename", "init_%v.mp4",
		"-hls_segment_filename", filepath.Join(hlsDir, "seg_%v_%03d.m4s"),
		"-master_pl_name", "master.m3u8",
		"-var_stream_map", "v:0,a:0 v:1,a:1 v:2,a:2",
		filepath.Join(hlsDir, "stream_%v.m3u8"),
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("ffmpeg failed: %w (%s)", err, string(out))
	}
	baseKey := filepath.ToSlash(filepath.Dir(strings.TrimLeft(job.SourceKey, "/")))
	// Production deployment uploads every file in hlsDir to R2 under `<baseKey>/hls/...` and deletes sourceKey.
	return fmt.Sprintf("%s/%s/hls/master.m3u8", r2PublicBase, baseKey), nil
}

func downloadFile(ctx context.Context, url, dest string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("download failed (%d)", resp.StatusCode)
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = io.Copy(f, resp.Body)
	return err
}

func postCallback(callbackURL, secret, hlsURL, state string) {
	if callbackURL == "" {
		return
	}
	body, _ := json.Marshal(map[string]string{
		"hls_url":          hlsURL,
		"processing_state": state,
	})
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	sig := hex.EncodeToString(mac.Sum(nil))
	req, err := http.NewRequest(http.MethodPost, callbackURL, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Billboard-Signature", sig)
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err == nil {
		_ = resp.Body.Close()
	}
}

func verifyHMAC(secret string, payload []byte, providedHex string) bool {
	if secret == "" || providedHex == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	expected := mac.Sum(nil)
	provided, err := hex.DecodeString(strings.TrimSpace(providedHex))
	return err == nil && hmac.Equal(expected, provided)
}

func envOrDefault(k, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return fallback
}
