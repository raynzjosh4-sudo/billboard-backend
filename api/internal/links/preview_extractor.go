package links

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

const (
	MaxHTMLBytes = 300 * 1024 // 300 KB head window matching WhatsApp preview extraction
	MaxRedirects = 5
	BotUserAgent = "BillboardLinkPreview/1.0 (+https://billboard.alphacloudes.com)"
)

type PreviewResult struct {
	URL         string `json:"url"`
	SiteName    string `json:"site_name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	ImageURL    string `json:"image_url,omitempty"`
	CardType    string `json:"card_type"`
	ContentType string `json:"content_type,omitempty"`
	Domain      string `json:"domain"`
	SizeBytes   int64  `json:"size_bytes,omitempty"`
	Cached      bool   `json:"cached,omitempty"`
}

func ExtractPreview(ctx context.Context, client *http.Client, rawURL string) (PreviewResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(rawURL), nil)
	if err != nil {
		return PreviewResult{}, err
	}
	req.Header.Set("User-Agent", BotUserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/pdf;q=0.9,image/*;q=0.8,*/*;q=0.5")

	resp, err := client.Do(req)
	if err != nil {
		return PreviewResult{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return PreviewResult{}, fmt.Errorf("upstream status %d", resp.StatusCode)
	}

	finalURL := resp.Request.URL
	if finalURL == nil {
		finalURL = req.URL
	}
	ct := strings.ToLower(strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0]))
	sizeBytes := parseContentLength(resp.Header.Get("Content-Length"))

	// Handle non-HTML resources cleanly without pulling multi-megabyte bodies.
	if ct != "" && ct != "text/html" && ct != "application/xhtml+xml" {
		return buildNonHTMLPreview(finalURL, ct, sizeBytes), nil
	}

	rawHead, err := io.ReadAll(io.LimitReader(resp.Body, MaxHTMLBytes))
	if err != nil {
		return PreviewResult{}, err
	}
	decodedReader, err := charset.NewReader(bytes.NewReader(rawHead), resp.Header.Get("Content-Type"))
	var doc *html.Node
	if err == nil && decodedReader != nil {
		doc, err = html.Parse(decodedReader)
	} else {
		doc, err = html.Parse(bytes.NewReader(rawHead))
	}
	if err != nil {
		return buildNonHTMLPreview(finalURL, "text/html", sizeBytes), nil
	}

	meta := collectMetaTags(doc)
	title := firstNonEmpty(meta.og["og:title"], meta.name["twitter:title"], meta.jsonTitle, meta.titleText)
	desc := firstNonEmpty(meta.og["og:description"], meta.name["twitter:description"], meta.name["description"], meta.jsonDesc)
	imgRaw := firstNonEmpty(meta.og["og:image"], meta.og["og:image:secure_url"], meta.name["twitter:image"], meta.name["twitter:image:src"], meta.jsonImage, meta.iconHref)
	canonical := firstNonEmpty(meta.og["og:url"], meta.canonicalHref, finalURL.String())
	siteName := firstNonEmpty(meta.og["og:site_name"], meta.name["application-name"], strings.TrimPrefix(strings.ToLower(finalURL.Hostname()), "www."))
	cardType := firstNonEmpty(meta.name["twitter:card"], meta.og["og:type"], "website")

	resolvedImg := resolveHTTPReference(finalURL, imgRaw)
	resolvedCanonical := resolveHTTPReference(finalURL, canonical)
	if resolvedCanonical == "" {
		resolvedCanonical = finalURL.String()
	}

	return PreviewResult{
		URL:         resolvedCanonical,
		SiteName:    truncateRunes(siteName, 80),
		Title:       truncateRunes(firstNonEmpty(title, siteName, finalURL.Hostname()), 180),
		Description: truncateRunes(desc, 280),
		ImageURL:    resolvedImg,
		CardType:    truncateRunes(cardType, 40),
		ContentType: firstNonEmpty(ct, "text/html"),
		Domain:      strings.TrimPrefix(strings.ToLower(finalURL.Hostname()), "www."),
		SizeBytes:   sizeBytes,
	}, nil
}

type parsedMeta struct {
	og            map[string]string
	name          map[string]string
	titleText     string
	canonicalHref string
	iconHref      string
	jsonTitle     string
	jsonDesc      string
	jsonImage     string
}

func collectMetaTags(root *html.Node) parsedMeta {
	out := parsedMeta{
		og:   make(map[string]string),
		name: make(map[string]string),
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch strings.ToLower(n.Data) {
			case "title":
				if out.titleText == "" && n.FirstChild != nil {
					out.titleText = strings.TrimSpace(extractNodeText(n))
				}
			case "meta":
				prop := strings.ToLower(getAttr(n, "property"))
				name := strings.ToLower(getAttr(n, "name"))
				content := strings.TrimSpace(getAttr(n, "content"))
				if content != "" {
					if prop != "" && out.og[prop] == "" {
						out.og[prop] = content
					}
					if name != "" && out.name[name] == "" {
						out.name[name] = content
					}
				}
			case "link":
				rel := strings.ToLower(getAttr(n, "rel"))
				href := strings.TrimSpace(getAttr(n, "href"))
				if href != "" {
					if strings.Contains(rel, "canonical") && out.canonicalHref == "" {
						out.canonicalHref = href
					} else if (strings.Contains(rel, "apple-touch-icon") || rel == "icon" || rel == "shortcut icon") && out.iconHref == "" {
						out.iconHref = href
					}
				}
			case "script":
				id := getAttr(n, "id")
				typ := strings.ToLower(getAttr(n, "type"))
				if (typ == "application/ld+json" || id == "__NEXT_DATA__") && n.FirstChild != nil {
					parseEmbeddedJSONMeta(strings.TrimSpace(extractNodeText(n)), &out)
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return out
}

func parseEmbeddedJSONMeta(raw string, out *parsedMeta) {
	if raw == "" || len(raw) > 96*1024 {
		return
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return
	}
	if out.jsonTitle == "" {
		out.jsonTitle = findJSONString(payload, "headline", "name", "title")
	}
	if out.jsonDesc == "" {
		out.jsonDesc = findJSONString(payload, "description")
	}
	if out.jsonImage == "" {
		out.jsonImage = findJSONString(payload, "image", "thumbnailUrl")
	}
}

func findJSONString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

func buildNonHTMLPreview(finalURL *url.URL, ct string, sizeBytes int64) PreviewResult {
	domain := strings.TrimPrefix(strings.ToLower(finalURL.Hostname()), "www.")
	fileName := path.Base(finalURL.Path)
	if fileName == "" || fileName == "/" || fileName == "." {
		fileName = domain
	}
	cardType := "document"
	var imgURL string
	switch {
	case strings.HasPrefix(ct, "image/"):
		cardType = "image"
		imgURL = finalURL.String()
	case strings.HasPrefix(ct, "video/"):
		cardType = "video"
	case strings.HasPrefix(ct, "audio/"):
		cardType = "audio"
	case ct == "application/pdf":
		cardType = "pdf"
	}
	desc := strings.ToUpper(strings.TrimPrefix(ct, "application/"))
	if sizeBytes > 0 {
		desc = fmt.Sprintf("%s · %s", desc, formatSize(sizeBytes))
	}
	return PreviewResult{
		URL:         finalURL.String(),
		SiteName:    domain,
		Title:       truncateRunes(fileName, 160),
		Description: desc,
		ImageURL:    imgURL,
		CardType:    cardType,
		ContentType: ct,
		Domain:      domain,
		SizeBytes:   sizeBytes,
	}
}

func resolveHTTPReference(base *url.URL, rawRef string) string {
	clean := strings.TrimSpace(rawRef)
	if clean == "" || base == nil {
		return ""
	}
	ref, err := url.Parse(clean)
	if err != nil {
		return ""
	}
	resolved := base.ResolveReference(ref)
	s := strings.ToLower(resolved.Scheme)
	if s != "http" && s != "https" {
		return ""
	}
	return resolved.String()
}

func getAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func extractNodeText(n *html.Node) string {
	var b strings.Builder
	var rec func(*html.Node)
	rec = func(cur *html.Node) {
		if cur.Type == html.TextNode {
			b.WriteString(cur.Data)
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			rec(c)
		}
	}
	rec(n)
	return b.String()
}

func parseContentLength(raw string) int64 {
	v, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || v < 0 {
		return 0
	}
	return v
}

func formatSize(b int64) string {
	if b >= 1024*1024 {
		return fmt.Sprintf("%.1f MB", float64(b)/(1024*1024))
	}
	if b >= 1024 {
		return fmt.Sprintf("%d KB", b/1024)
	}
	return fmt.Sprintf("%d B", b)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func truncateRunes(s string, max int) string {
	runes := []rune(strings.TrimSpace(s))
	if len(runes) <= max {
		return string(runes)
	}
	return strings.TrimSpace(string(runes[:max])) + "…"
}
