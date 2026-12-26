package storage

import (
	"context"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// DeleteObject removes a single object from Cloudflare R2 using pure stdlib AWS SigV4.
func (p *R2Presigner) DeleteObject(ctx context.Context, objectKey string) error {
	cleanKey := strings.TrimLeft(strings.TrimSpace(objectKey), "/")
	if cleanKey == "" {
		return nil
	}

	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	region := "auto"
	service := "s3"
	host := fmt.Sprintf("%s.r2.cloudflarestorage.com", p.accountID)
	canonicalURI := fmt.Sprintf("/%s/%s", p.bucket, encodeS3Path(cleanKey))
	credentialScope := fmt.Sprintf("%s/%s/%s/aws4_request", dateStamp, region, service)
	payloadHash := sha256Hex("")

	canonicalHeaders := fmt.Sprintf(
		"host:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n",
		host, payloadHash, amzDate,
	)
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonicalRequest := strings.Join([]string{
		http.MethodDelete,
		canonicalURI,
		"",
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")

	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		credentialScope,
		sha256Hex(canonicalRequest),
	}, "\n")

	signingKey := deriveSigningKey(p.secretKey, dateStamp, region, service)
	signature := hex.EncodeToString(hmacSHA256(signingKey, stringToSign))
	authHeader := fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		p.accessKeyID, credentialScope, signedHeaders, signature,
	)

	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, fmt.Sprintf("https://%s%s", host, canonicalURI), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Host", host)
	req.Header.Set("x-amz-content-sha256", payloadHash)
	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("Authorization", authHeader)

	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode != http.StatusNotFound {
		return fmt.Errorf("R2 delete failed (%d) for %s", resp.StatusCode, cleanKey)
	}
	return nil
}

// DeleteThreeTierImageVariants removes thumb, medium, and high files for a replaced image.
func (p *R2Presigner) DeleteThreeTierImageVariants(ctx context.Context, publicHighURL string) {
	key := p.ExtractObjectKey(publicHighURL)
	if key == "" {
		return
	}
	for _, suffix := range []string{"/high.webp", "/high.jpg", "/high.png"} {
		if strings.HasSuffix(key, suffix) {
			ext := strings.TrimPrefix(suffix, "/high")
			base := strings.TrimSuffix(key, suffix)
			for _, tier := range []string{"thumb", "medium", "high"} {
				_ = p.DeleteObject(ctx, base+"/"+tier+ext)
			}
			return
		}
	}
	_ = p.DeleteObject(ctx, key)
}

func (p *R2Presigner) ExtractObjectKey(publicURL string) string {
	clean := strings.TrimSpace(publicURL)
	if idx := strings.IndexByte(clean, '?'); idx >= 0 {
		clean = clean[:idx]
	}
	prefix := p.publicBaseURL + "/"
	if !strings.HasPrefix(clean, prefix) {
		return ""
	}
	return strings.TrimLeft(strings.TrimPrefix(clean, prefix), "/")
}

func (p *R2Presigner) PublicBaseURL() string {
	return p.publicBaseURL
}
