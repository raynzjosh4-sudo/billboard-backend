package httpkit

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

// DefaultMaxJSONBytes caps incoming JSON request bodies to prevent memory abuse.
const DefaultMaxJSONBytes int64 = 64 << 10 // 64 KiB

// DecodeJSON strictly decodes a single JSON object into dst and writes a proper
// 400 or 413 error response if the payload is oversized, malformed, or has unknown fields.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if r.Body == nil {
		WriteError(w, http.StatusBadRequest, "bad_request", "Request body is required")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, DefaultMaxJSONBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			WriteError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "Request body exceeds maximum allowed size")
			return false
		}
		WriteError(w, http.StatusBadRequest, "bad_request", "Invalid JSON body")
		return false
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		WriteError(w, http.StatusBadRequest, "bad_request", "Request body must contain a single JSON object")
		return false
	}
	return true
}
