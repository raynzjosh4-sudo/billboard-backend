package links

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var ErrBlockedURL = errors.New("blocked non-public or invalid URL")

// IsPublicIP rejects loopback, RFC1918 private, link-local/metadata, CGNAT, ULA, and multicast IPs.
func IsPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		// Block cloud metadata link-local (169.254.0.0/16) and shared CGNAT (100.64.0.0/10)
		if v4[0] == 169 && v4[1] == 254 {
			return false
		}
		if v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
			return false
		}
		if v4[0] == 0 {
			return false
		}
	}
	return true
}

// ValidatePublicTarget verifies an http/https URL resolves strictly to public IP addresses.
func ValidatePublicTarget(ctx context.Context, rawURL string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("%w: parse error", ErrBlockedURL)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if (scheme != "http" && scheme != "https") || parsed.Hostname() == "" {
		return nil, fmt.Errorf("%w: unsupported scheme or missing host", ErrBlockedURL)
	}
	if _, err := lookupAndVerifyPublicIPs(ctx, parsed.Hostname()); err != nil {
		return nil, err
	}
	return parsed, nil
}

func lookupAndVerifyPublicIPs(ctx context.Context, host string) ([]net.IP, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return nil, ErrBlockedURL
	}
	if literal := net.ParseIP(host); literal != nil {
		if !IsPublicIP(literal) {
			return nil, fmt.Errorf("%w: private ip", ErrBlockedURL)
		}
		return []net.IP{literal}, nil
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(addrs) == 0 {
		return nil, fmt.Errorf("%w: dns lookup failed", ErrBlockedURL)
	}
	ips := make([]net.IP, 0, len(addrs))
	for _, a := range addrs {
		if !IsPublicIP(a.IP) {
			return nil, fmt.Errorf("%w: resolved to non-public ip", ErrBlockedURL)
		}
		ips = append(ips, a.IP)
	}
	return ips, nil
}

// NewSafeHTTPClient builds an HTTP client whose dialer & redirect checker enforce public IPs at connect time.
func NewSafeHTTPClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: 3 * time.Second}
	transport := &http.Transport{
		ForceAttemptHTTP2:   true,
		TLSHandshakeTimeout: 4 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, ErrBlockedURL
			}
			ips, err := lookupAndVerifyPublicIPs(ctx, host)
			if err != nil {
				return nil, err
			}
			var lastErr error
			for _, ip := range ips {
				conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if dialErr == nil {
					return conn, nil
				}
				lastErr = dialErr
			}
			if lastErr == nil {
				lastErr = ErrBlockedURL
			}
			return nil, lastErr
		},
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= MaxRedirects {
				return errors.New("too many redirects")
			}
			if _, err := ValidatePublicTarget(req.Context(), req.URL.String()); err != nil {
				return err
			}
			return nil
		},
	}
}
