package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	statusmodel "billboard-backent/api/internal/status/model"
	statusprocessing "billboard-backent/api/internal/status/processing"
)

func TestStatusCreateListIdempotencyAndDelete(t *testing.T) {
	srv := buildTestRouter(nil)
	alice := signInMockUser(t, srv, "mock:alice.status@billboard.app:Alice")
	bob := signInMockUser(t, srv, "mock:bob.status@billboard.app:Bob")

	// Unauthenticated create must fail with 401.
	unauth := httptest.NewRequest(http.MethodPost, "/v1/statuses", bytes.NewBufferString(`{"kind":"text","caption":"Hello"}`))
	unauthRec := httptest.NewRecorder()
	srv.ServeHTTP(unauthRec, unauth)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", unauthRec.Code)
	}

	// Empty text status rejected.
	emptyReq := httptest.NewRequest(http.MethodPost, "/v1/statuses", bytes.NewBufferString(`{"kind":"text","caption":"   "}`))
	emptyReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	emptyRec := httptest.NewRecorder()
	srv.ServeHTTP(emptyRec, emptyReq)
	if emptyRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty text status, got %d: %s", emptyRec.Code, emptyRec.Body.String())
	}

	// Foreign media URL blocked.
	foreignReq := httptest.NewRequest(http.MethodPost, "/v1/statuses",
		bytes.NewBufferString(`{"kind":"photo","media_url":"https://evil.example.com/a.webp"}`))
	foreignReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	foreignRec := httptest.NewRecorder()
	srv.ServeHTTP(foreignRec, foreignReq)
	if foreignRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for foreign media URL, got %d: %s", foreignRec.Code, foreignRec.Body.String())
	}

	// Valid text status with idempotency key.
	body := `{"kind":"text","caption":"Hello Billboard!","dominant_color":"#1877F2","audience":"public","idempotency_key":"idem-1","meta_json":{"bg_color":"#1877F2","font_index":1}}`
	createReq := httptest.NewRequest(http.MethodPost, "/v1/statuses", bytes.NewBufferString(body))
	createReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	createRec := httptest.NewRecorder()
	srv.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", createRec.Code, createRec.Body.String())
	}
	var firstResp struct {
		Status    statusmodel.Status `json:"status"`
		Duplicate bool               `json:"duplicate"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &firstResp)
	if firstResp.Duplicate || firstResp.Status.ID == "" || firstResp.Status.Caption != "Hello Billboard!" {
		t.Fatalf("unexpected create response: %+v", firstResp)
	}

	// Replaying the same idempotency key returns 200 with the exact same ID.
	dupReq := httptest.NewRequest(http.MethodPost, "/v1/statuses", bytes.NewBufferString(body))
	dupReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	dupRec := httptest.NewRecorder()
	srv.ServeHTTP(dupRec, dupReq)
	if dupRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on duplicate retry, got %d: %s", dupRec.Code, dupRec.Body.String())
	}
	var dupResp struct {
		Status    statusmodel.Status `json:"status"`
		Duplicate bool               `json:"duplicate"`
	}
	_ = json.Unmarshal(dupRec.Body.Bytes(), &dupResp)
	if !dupResp.Duplicate || dupResp.Status.ID != firstResp.Status.ID {
		t.Fatalf("expected duplicate returning original ID %s, got %+v", firstResp.Status.ID, dupResp)
	}

	// Per-account isolation: Alice sees 1 status, Bob sees 0.
	listReq := httptest.NewRequest(http.MethodGet, "/v1/me/statuses", nil)
	listReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	listRec := httptest.NewRecorder()
	srv.ServeHTTP(listRec, listReq)
	var aliceList struct {
		Statuses []statusmodel.Status `json:"statuses"`
	}
	_ = json.Unmarshal(listRec.Body.Bytes(), &aliceList)
	if len(aliceList.Statuses) != 1 {
		t.Fatalf("expected Alice to have 1 status, got %d", len(aliceList.Statuses))
	}

	bobListReq := httptest.NewRequest(http.MethodGet, "/v1/me/statuses", nil)
	bobListReq.Header.Set("Authorization", "Bearer "+bob.Tokens.AccessToken)
	bobListRec := httptest.NewRecorder()
	srv.ServeHTTP(bobListRec, bobListReq)
	var bobList struct {
		Statuses []statusmodel.Status `json:"statuses"`
	}
	_ = json.Unmarshal(bobListRec.Body.Bytes(), &bobList)
	if len(bobList.Statuses) != 0 {
		t.Fatalf("expected Bob to have 0 statuses, got %d", len(bobList.Statuses))
	}

	// Bob cannot delete Alice's status.
	bobDel := httptest.NewRequest(http.MethodDelete, "/v1/statuses/"+firstResp.Status.ID, nil)
	bobDel.Header.Set("Authorization", "Bearer "+bob.Tokens.AccessToken)
	bobDelRec := httptest.NewRecorder()
	srv.ServeHTTP(bobDelRec, bobDel)
	if bobDelRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when Bob tries to delete Alice's status, got %d", bobDelRec.Code)
	}

	// Alice deletes her own status.
	aliceDel := httptest.NewRequest(http.MethodDelete, "/v1/statuses/"+firstResp.Status.ID, nil)
	aliceDel.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	aliceDelRec := httptest.NewRecorder()
	srv.ServeHTTP(aliceDelRec, aliceDel)
	if aliceDelRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on owner delete, got %d: %s", aliceDelRec.Code, aliceDelRec.Body.String())
	}

	// Phase 2: 3-tier WebP status image presigned upload URL validation & ownership.
	imgUploadReq := httptest.NewRequest(http.MethodPost, "/v1/statuses/upload-url/image",
		bytes.NewBufferString(`{"content_type":"image/webp","thumb_bytes":18000,"medium_bytes":140000,"high_bytes":620000,"width":1080,"height":1920}`))
	imgUploadReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	imgUploadRec := httptest.NewRecorder()
	srv.ServeHTTP(imgUploadRec, imgUploadReq)
	if imgUploadRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on status image upload-url, got %d: %s", imgUploadRec.Code, imgUploadRec.Body.String())
	}
	var imgResp struct {
		MediaURL string `json:"media_url"`
		ThumbURL string `json:"thumb_url"`
	}
	_ = json.Unmarshal(imgUploadRec.Body.Bytes(), &imgResp)
	if imgResp.MediaURL == "" || imgResp.ThumbURL == "" {
		t.Fatalf("missing signed status image URLs: %+v", imgResp)
	}

	photoReq := httptest.NewRequest(http.MethodPost, "/v1/statuses",
		bytes.NewBufferString(`{"kind":"photo","caption":"Kampala sunset","media_url":"`+imgResp.MediaURL+`","thumb_url":"`+imgResp.ThumbURL+`","media_width":1080,"media_height":1920,"idempotency_key":"photo-1"}`))
	photoReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	photoRec := httptest.NewRecorder()
	srv.ServeHTTP(photoRec, photoReq)
	if photoRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on photo status create, got %d: %s", photoRec.Code, photoRec.Body.String())
	}

	// Phase 3: Voice / audio status presigned upload URL validation & status create.
	badAudioTypeReq := httptest.NewRequest(http.MethodPost, "/v1/statuses/upload-url/audio",
		bytes.NewBufferString(`{"content_type":"application/exe","size_bytes":10000,"duration_ms":5000}`))
	badAudioTypeReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	badAudioTypeRec := httptest.NewRecorder()
	srv.ServeHTTP(badAudioTypeRec, badAudioTypeReq)
	if badAudioTypeRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid audio content type, got %d: %s", badAudioTypeRec.Code, badAudioTypeRec.Body.String())
	}

	bigAudioReq := httptest.NewRequest(http.MethodPost, "/v1/statuses/upload-url/audio",
		bytes.NewBufferString(`{"content_type":"audio/mp4","size_bytes":15000000,"duration_ms":5000}`))
	bigAudioReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	bigAudioRec := httptest.NewRecorder()
	srv.ServeHTTP(bigAudioRec, bigAudioReq)
	if bigAudioRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for oversized audio, got %d: %s", bigAudioRec.Code, bigAudioRec.Body.String())
	}

	audioUploadReq := httptest.NewRequest(http.MethodPost, "/v1/statuses/upload-url/audio",
		bytes.NewBufferString(`{"content_type":"audio/m4a","size_bytes":92000,"duration_ms":12000}`))
	audioUploadReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	audioUploadRec := httptest.NewRecorder()
	srv.ServeHTTP(audioUploadRec, audioUploadReq)
	if audioUploadRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on status audio upload-url, got %d: %s", audioUploadRec.Code, audioUploadRec.Body.String())
	}
	var audioResp struct {
		AudioID     string `json:"audio_id"`
		ContentType string `json:"content_type"`
		UploadURL   string `json:"upload_url"`
		MediaURL    string `json:"media_url"`
	}
	_ = json.Unmarshal(audioUploadRec.Body.Bytes(), &audioResp)
	if audioResp.AudioID == "" || audioResp.UploadURL == "" || audioResp.MediaURL == "" || audioResp.ContentType != "audio/mp4" {
		t.Fatalf("unexpected audio upload-url response: %+v", audioResp)
	}

	voiceReq := httptest.NewRequest(http.MethodPost, "/v1/statuses",
		bytes.NewBufferString(`{"kind":"voice","media_url":"`+audioResp.MediaURL+`","duration_ms":12000,"dominant_color":"#64236C","idempotency_key":"voice-1","meta_json":{"bg_color":"#64236C","title":"Voice status","waveform_peaks":[0.2,0.5,0.8,0.4]}}`))
	voiceReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	voiceRec := httptest.NewRecorder()
	srv.ServeHTTP(voiceRec, voiceReq)
	if voiceRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on voice status create, got %d: %s", voiceRec.Code, voiceRec.Body.String())
	}
	var voiceCreated struct {
		Status statusmodel.Status `json:"status"`
	}
	_ = json.Unmarshal(voiceRec.Body.Bytes(), &voiceCreated)
	if voiceCreated.Status.Kind != statusmodel.KindVoice || voiceCreated.Status.DurationMs != 12000 {
		t.Fatalf("unexpected created voice status: %+v", voiceCreated.Status)
	}

	// Phase 4: Adaptive HLS video upload URL validation, create, and HMAC ready callback.
	badVidReq := httptest.NewRequest(http.MethodPost, "/v1/statuses/upload-url/video",
		bytes.NewBufferString(`{"content_type":"video/mp4","size_bytes":200000,"duration_ms":120000}`))
	badVidReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	badVidRec := httptest.NewRecorder()
	srv.ServeHTTP(badVidRec, badVidReq)
	if badVidRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for >90s video, got %d: %s", badVidRec.Code, badVidRec.Body.String())
	}

	vidUploadReq := httptest.NewRequest(http.MethodPost, "/v1/statuses/upload-url/video",
		bytes.NewBufferString(`{"content_type":"video/mp4","size_bytes":4200000,"thumb_bytes":42000,"duration_ms":14000,"width":720,"height":1280}`))
	vidUploadReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	vidUploadRec := httptest.NewRecorder()
	srv.ServeHTTP(vidUploadRec, vidUploadReq)
	if vidUploadRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on video upload-url, got %d: %s", vidUploadRec.Code, vidUploadRec.Body.String())
	}
	var vidResp struct {
		VideoID        string `json:"video_id"`
		UploadURL      string `json:"upload_url"`
		MediaURL       string `json:"media_url"`
		ThumbUploadURL string `json:"thumb_upload_url"`
		ThumbURL       string `json:"thumb_url"`
	}
	_ = json.Unmarshal(vidUploadRec.Body.Bytes(), &vidResp)
	if vidResp.VideoID == "" || vidResp.UploadURL == "" || vidResp.ThumbUploadURL == "" {
		t.Fatalf("missing video signed upload URLs: %+v", vidResp)
	}

	videoCreateReq := httptest.NewRequest(http.MethodPost, "/v1/statuses",
		bytes.NewBufferString(`{"kind":"video","caption":"Kampala skyline","media_url":"`+vidResp.MediaURL+`","thumb_url":"`+vidResp.ThumbURL+`","media_width":720,"media_height":1280,"duration_ms":14000,"idempotency_key":"video-1"}`))
	videoCreateReq.Header.Set("Authorization", "Bearer "+alice.Tokens.AccessToken)
	videoCreateRec := httptest.NewRecorder()
	srv.ServeHTTP(videoCreateRec, videoCreateReq)
	if videoCreateRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on video status create, got %d: %s", videoCreateRec.Code, videoCreateRec.Body.String())
	}
	var videoCreated struct {
		Status statusmodel.Status `json:"status"`
	}
	_ = json.Unmarshal(videoCreateRec.Body.Bytes(), &videoCreated)
	if videoCreated.Status.Kind != statusmodel.KindVideo || videoCreated.Status.ProcessingState != statusmodel.ProcessingReady {
		t.Fatalf("expected Day-1 dev fallback video to be immediately ready, got %+v", videoCreated.Status)
	}

	// Unsigned HMAC callback rejected with 401.
	cbPayload := []byte(`{"hls_url":"https://media.billboard.alphacloudes.com/statuses/demo/hls/master.m3u8","processing_state":"ready"}`)
	badCbReq := httptest.NewRequest(http.MethodPost, "/internal/statuses/"+videoCreated.Status.ID+"/ready", bytes.NewReader(cbPayload))
	badCbReq.Header.Set("X-Billboard-Signature", "deadbeef")
	badCbRec := httptest.NewRecorder()
	srv.ServeHTTP(badCbRec, badCbReq)
	if badCbRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad HMAC signature, got %d", badCbRec.Code)
	}

	// Valid HMAC callback updates hls_url.
	goodSig := statusprocessing.ComputeHMACSignature("test-internal-secret-32-characters-min", cbPayload)
	goodCbReq := httptest.NewRequest(http.MethodPost, "/internal/statuses/"+videoCreated.Status.ID+"/ready", bytes.NewReader(cbPayload))
	goodCbReq.Header.Set("X-Billboard-Signature", goodSig)
	goodCbRec := httptest.NewRecorder()
	srv.ServeHTTP(goodCbRec, goodCbReq)
	if goodCbRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on signed HLS ready callback, got %d: %s", goodCbRec.Code, goodCbRec.Body.String())
	}
	var updatedResp struct {
		Status statusmodel.Status `json:"status"`
	}
	_ = json.Unmarshal(goodCbRec.Body.Bytes(), &updatedResp)
	if updatedResp.Status.HLSURL != "https://media.billboard.alphacloudes.com/statuses/demo/hls/master.m3u8" {
		t.Fatalf("expected updated hls_url, got %+v", updatedResp.Status)
	}
}
