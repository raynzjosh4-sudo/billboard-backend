package links

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestIsPublicIP_BlocksInternalMetadataAndLoopback(t *testing.T) {
	blocked := []string{
		"127.0.0.1",
		"::1",
		"10.0.0.15",
		"172.16.0.5",
		"192.168.1.42",
		"169.254.169.254",
		"100.64.0.1",
		"fd00::1",
		"0.0.0.0",
	}
	for _, s := range blocked {
		if IsPublicIP(net.ParseIP(s)) {
			t.Fatalf("expected IP %s to be blocked", s)
		}
	}
	allowed := []string{"8.8.8.8", "1.1.1.1", "2606:4700:4700::1111"}
	for _, s := range allowed {
		if !IsPublicIP(net.ParseIP(s)) {
			t.Fatalf("expected IP %s to be allowed", s)
		}
	}
}

func TestValidatePublicTarget_BlocksLocalhostAndNonHTTP(t *testing.T) {
	ctx := context.Background()
	for _, bad := range []string{
		"http://127.0.0.1/secret",
		"http://169.254.169.254/latest/meta-data",
		"ftp://example.com/file.pdf",
		"file:///etc/passwd",
		"javascript:alert(1)",
	} {
		if _, err := ValidatePublicTarget(ctx, bad); err == nil {
			t.Fatalf("expected error for blocked URL %s", bad)
		}
	}
}

func TestExtractPreview_ParsesOpenGraphRelativeImagesHeadWindowAndPDF(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/article":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!doctype html><html><head>
				<meta property="og:site_name" content="AlphaBlog">
				<meta property="og:title" content="Uganda Creator Economy 2026">
				<meta property="og:description" content="How creators earn directly via Bells.">
				<meta property="og:image" content="/assets/cover.webp">
				<link rel="canonical" href="/canonical/article">
			</head><body>` + strings.Repeat("<p>padding</p>", 100) + `</body></html>`))
		case "/spa":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!doctype html><html><head>
				<script type="application/ld+json">{"headline":"SPA Headline","description":"From JSON-LD","image":"/thumb.png"}</script>
			</head><body></body></html>`))
		case "/doc.pdf":
			w.Header().Set("Content-Type", "application/pdf")
			w.Header().Set("Content-Length", "204800")
			_, _ = w.Write([]byte("%PDF-1.7 mock body"))
		case "/huge":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<html><head><title>First 300KB Title</title></head><body>` +
				strings.Repeat("A", MaxHTMLBytes+4096) +
				`<meta property="og:title" content="Should Be Beyond Window"></body></html>`))
		}
	}))
	defer srv.Close()

	res, err := ExtractPreview(context.Background(), srv.Client(), srv.URL+"/article")
	if err != nil {
		t.Fatalf("ExtractPreview article error: %v", err)
	}
	if res.Title != "Uganda Creator Economy 2026" || res.SiteName != "AlphaBlog" {
		t.Fatalf("unexpected article metadata: %+v", res)
	}
	if res.ImageURL != srv.URL+"/assets/cover.webp" {
		t.Fatalf("expected resolved relative image URL, got %q", res.ImageURL)
	}
	if res.URL != srv.URL+"/canonical/article" {
		t.Fatalf("expected resolved canonical URL, got %q", res.URL)
	}

	spa, err := ExtractPreview(context.Background(), srv.Client(), srv.URL+"/spa")
	if err != nil || spa.Title != "SPA Headline" || spa.ImageURL != srv.URL+"/thumb.png" {
		t.Fatalf("unexpected SPA JSON-LD extraction: %+v err=%v", spa, err)
	}

	pdf, err := ExtractPreview(context.Background(), srv.Client(), srv.URL+"/doc.pdf")
	if err != nil || pdf.CardType != "pdf" || !strings.Contains(pdf.Description, "200 KB") {
		t.Fatalf("unexpected PDF card: %+v err=%v", pdf, err)
	}

	huge, err := ExtractPreview(context.Background(), srv.Client(), srv.URL+"/huge")
	if err != nil || huge.Title != "First 300KB Title" {
		t.Fatalf("expected 300KB window cap to use head title, got %+v err=%v", huge, err)
	}

	// Verify cache round-trip
	store := NewMemoryPreviewCacheStore()
	_ = store.SaveCachedPreview(context.Background(), srv.URL+"/article", res, time.Hour)
	cached, ok, err := store.GetCachedPreview(context.Background(), srv.URL+"/article")
	if err != nil || !ok || !cached.Cached || cached.Title != res.Title {
		t.Fatalf("cache round-trip failed: ok=%v err=%v cached=%+v", ok, err, cached)
	}
}

func TestExtractPreview_SupportsNestedMusicJSONNameMetaAndWhatsAppUA(t *testing.T) {
	var seenUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenUA = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html><head>
			<link rel="icon" href="/favicon.ico">
			<meta name="og:image" content="https://cdn.creamchart.com/artwork/chart-cover.webp">
			<script id="__NEXT_DATA__" type="application/json">{"props":{"pageProps":{"track":{"title":"Kampala Top 50","artwork":{"url":"https://cdn.creamchart.com/fallback.png"}}}}}</script>
		</head><body></body></html>`))
	}))
	defer srv.Close()

	res, err := ExtractPreview(context.Background(), srv.Client(), srv.URL+"/charts")
	if err != nil {
		t.Fatalf("ExtractPreview error: %v", err)
	}
	if !strings.Contains(seenUA, "WhatsApp/") {
		t.Fatalf("expected WhatsApp User-Agent, got %q", seenUA)
	}
	if res.ImageURL != "https://cdn.creamchart.com/artwork/chart-cover.webp" {
		t.Fatalf("expected name=og:image cover URL, got %q", res.ImageURL)
	}
	if res.Version != CurrentPreviewVersion {
		t.Fatalf("expected Version=%d, got %d", CurrentPreviewVersion, res.Version)
	}
}

func TestServePreview_RefreshesStaleExtractorVersion(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html><head>
			<meta property="og:title" content="Fresh Crimchart Track">
			<meta property="og:image" content="https://cdn.crimchart.com/tracks/cover.jpg">
		</head></html>`))
	}))
	defer srv.Close()

	store := NewMemoryPreviewCacheStore()
	targetURL := srv.URL + "/post/123"
	_ = store.SaveCachedPreview(context.Background(), targetURL, PreviewResult{
		Version: 0,
		URL:     targetURL,
		Title:   "Old Generic Shell",
	}, time.Hour)

	handler := NewLinkPreviewHandler(store, srv.Client())
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/links/preview", nil)
	handler.servePreview(rec, req, targetURL)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
	}
	var got PreviewResult
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.Title != "Fresh Crimchart Track" || got.Version != CurrentPreviewVersion || got.ImageURL != "https://cdn.crimchart.com/tracks/cover.jpg" {
		t.Fatalf("expected stale version 0 cache to refresh, got %+v", got)
	}
}
