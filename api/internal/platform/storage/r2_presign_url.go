package storage

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// PresignedUpload describes a short-lived direct-to-R2 PUT upload URL.
type PresignedUpload struct {
	UploadURL   string    `json:"upload_url"`
	PublicURL   string    `json:"avatar_url"`
	ObjectKey   string    `json:"object_key"`
	ContentType string    `json:"content_type"`
	ExpiresAt   time.Time `json:"expires_at"`
}

// R2Presigner signs AWS SigV4 presigned PUT URLs for Cloudflare R2 using pure stdlib.
type R2Presigner struct {
	accountID     string
	accessKeyID   string
	secretKey     string
	bucket        string
	publicBaseURL string
}

func NewR2Presigner(accountID, accessKeyID, secretKey, bucket, publicBaseURL string) *R2Presigner {
	return &R2Presigner{
		accountID:     strings.TrimSpace(accountID),
		accessKeyID:   strings.TrimSpace(accessKeyID),
		secretKey:     strings.TrimSpace(secretKey),
		bucket:        strings.TrimSpace(bucket),
		publicBaseURL: strings.TrimRight(strings.TrimSpace(publicBaseURL), "/"),
	}
}

func (p *R2Presigner) PresignPutObject(objectKey, contentType string, ttl time.Duration) (PresignedUpload, error) {
	if ttl <= 0 || ttl > time.Hour {
		ttl = 5 * time.Minute
	}
	cleanKey := strings.TrimLeft(objectKey, "/")
	if cleanKey == "" {
		return PresignedUpload{}, fmt.Errorf("object key is required")
	}

	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	region := "auto"
	service := "s3"
	host := fmt.Sprintf("%s.r2.cloudflarestorage.com", p.accountID)
	canonicalURI := fmt.Sprintf("/%s/%s", p.bucket, encodeS3Path(cleanKey))
	credentialScope := fmt.Sprintf("%s/%s/%s/aws4_request", dateStamp, region, service)

	query := url.Values{}
	query.Set("X-Amz-Algorithm", "AWS4-HMAC-SHA256")
	query.Set("X-Amz-Credential", fmt.Sprintf("%s/%s", p.accessKeyID, credentialScope))
	query.Set("X-Amz-Date", amzDate)
	query.Set("X-Amz-Expires", fmt.Sprintf("%d", int(ttl.Seconds())))
	query.Set("X-Amz-SignedHeaders", "host")
	canonicalQuery := encodeSortedQuery(query)

	canonicalHeaders := fmt.Sprintf("host:%s\n", host)
	canonicalRequest := strings.Join([]string{
		"PUT",
		canonicalURI,
		canonicalQuery,
		canonicalHeaders,
		"host",
		"UNSIGNED-PAYLOAD",
	}, "\n")

	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		credentialScope,
		sha256Hex(canonicalRequest),
	}, "\n")

	signingKey := deriveSigningKey(p.secretKey, dateStamp, region, service)
	signature := hex.EncodeToString(hmacSHA256(signingKey, stringToSign))

	uploadURL := fmt.Sprintf("https://%s%s?%s&X-Amz-Signature=%s", host, canonicalURI, canonicalQuery, signature)
	publicURL := fmt.Sprintf("%s/%s", p.publicBaseURL, cleanKey)

	return PresignedUpload{
		UploadURL:   uploadURL,
		PublicURL:   publicURL,
		ObjectKey:   cleanKey,
		ContentType: contentType,
		ExpiresAt:   now.Add(ttl),
	}, nil
}

func encodeS3Path(path string) string {
	parts := strings.Split(path, "/")
	for i, part := range parts {
		parts[i] = strings.ReplaceAll(url.QueryEscape(part), "+", "%20")
	}
	return strings.Join(parts, "/")
}

func encodeSortedQuery(v url.Values) string {
	return strings.ReplaceAll(v.Encode(), "+", "%20")
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}

func deriveSigningKey(secret, dateStamp, region, service string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+secret), dateStamp)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, service)
	return hmacSHA256(kService, "aws4_request")
}
