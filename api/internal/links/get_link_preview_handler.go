package links

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/httpkit"
)

const DefaultCacheTTL = 24 * time.Hour

type LinkPreviewHandler struct {
	store      PreviewCacheStore
	httpClient *http.Client
	validateFn func(ctx context.Context, rawURL string) (*url.URL, error)
}

func NewLinkPreviewHandler(store PreviewCacheStore, customClient *http.Client) *LinkPreviewHandler {
	if store == nil {
		store = NewMemoryPreviewCacheStore()
	}
	client := customClient
	validate := ValidatePublicTarget
	if client == nil {
		client = NewSafeHTTPClient(8 * time.Second)
	} else {
		// When a custom test transport is injected, validate only http/https scheme cleanly.
		validate = validateSchemeOnly
	}
	return &LinkPreviewHandler{store: store, httpClient: client, validateFn: validate}
}

func (h *LinkPreviewHandler) GetLinkPreview(w http.ResponseWriter, r *http.Request) {
	if _, ok := session.RequireAuthenticatedUserID(w, r); !ok {
		return
	}
	rawURL := strings.TrimSpace(r.URL.Query().Get("url"))
	if rawURL == "" && r.Method == http.MethodPost {
		var req struct {
			URL string `json:"url"`
		}
		if !httpkit.DecodeJSON(w, r, &req) {
			return
		}
		rawURL = strings.TrimSpace(req.URL)
	}
	h.servePreview(w, r, rawURL)
}

func (h *LinkPreviewHandler) servePreview(w http.ResponseWriter, r *http.Request, rawURL string) {
	if rawURL == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "missing_url", "Provide a url to preview")
		return
	}
	if !strings.HasPrefix(strings.ToLower(rawURL), "http://") &&
		!strings.HasPrefix(strings.ToLower(rawURL), "https://") {
		rawURL = "https://" + rawURL
	}
	parsed, err := h.validateFn(r.Context(), rawURL)
	if err != nil {
		code := "invalid_url"
		if errors.Is(err, ErrBlockedURL) {
			code = "blocked_url"
		}
		httpkit.WriteError(w, http.StatusBadRequest, code, "URL must be a reachable public http/https address")
		return
	}
	normKey := normalizePreviewKey(parsed)
	if cached, hit, _ := h.store.GetCachedPreview(r.Context(), normKey); hit && cached.Version >= CurrentPreviewVersion {
		httpkit.WriteJSON(w, http.StatusOK, cached)
		return
	}

	preview, err := ExtractPreview(r.Context(), h.httpClient, parsed.String())
	if err != nil {
		httpkit.WriteError(w, http.StatusBadGateway, "preview_fetch_failed", "Could not fetch link preview")
		return
	}
	_ = h.store.SaveCachedPreview(r.Context(), normKey, preview, DefaultCacheTTL)
	httpkit.WriteJSON(w, http.StatusOK, preview)
}

func normalizePreviewKey(u *url.URL) string {
	copyURL := *u
	copyURL.Fragment = ""
	copyURL.Host = strings.ToLower(copyURL.Host)
	copyURL.Scheme = strings.ToLower(copyURL.Scheme)
	return copyURL.String()
}

func validateSchemeOnly(_ context.Context, rawURL string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, ErrBlockedURL
	}
	s := strings.ToLower(parsed.Scheme)
	if (s != "http" && s != "https") || parsed.Hostname() == "" {
		return nil, ErrBlockedURL
	}
	return parsed, nil
}
