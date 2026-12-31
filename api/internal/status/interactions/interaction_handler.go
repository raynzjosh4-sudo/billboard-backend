package statusinteractions

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/notifications"
	"billboard-backent/api/internal/platform/db"
	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/social"
	statusmodel "billboard-backent/api/internal/status/model"
	"billboard-backent/api/internal/user/profile"
	"github.com/go-chi/chi/v5"
)

type InteractionHandler struct {
	store    InteractionStore
	statuses statusmodel.StatusStore
	social   social.SocialStore
	users    profile.UserStore
	notifs   notifications.NotificationStore
}

func NewInteractionHandler(
	store InteractionStore,
	statuses statusmodel.StatusStore,
	socialStore social.SocialStore,
	users profile.UserStore,
	notifs notifications.NotificationStore,
) *InteractionHandler {
	return &InteractionHandler{
		store:    store,
		statuses: statuses,
		social:   socialStore,
		users:    users,
		notifs:   notifs,
	}
}

func (h *InteractionHandler) VoteStatusPoll(w http.ResponseWriter, r *http.Request) {
	viewerID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	statusID := strings.TrimSpace(chi.URLParam(r, "statusID"))
	stickerID := strings.TrimSpace(chi.URLParam(r, "stickerID"))
	if statusID == "" || stickerID == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "missing_params", "statusID and stickerID are required")
		return
	}
	var req struct {
		OptionIndex int `json:"option_index"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}
	if req.OptionIndex < 0 || req.OptionIndex >= 12 {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_option", "option_index must be between 0 and 11")
		return
	}

	st, err := h.statuses.GetStatusByID(r.Context(), statusID)
	if errors.Is(err, db.ErrNotFound) || (err == nil && !st.ExpiresAt.After(time.Now().UTC())) {
		httpkit.WriteError(w, http.StatusNotFound, "status_not_found", "Status not found or expired")
		return
	}
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not load status")
		return
	}

	insp := InspectPollInMeta(st.MetaJSON, stickerID)
	optionCount := len(insp.OptionLabels)
	if insp.Found && optionCount > 0 && req.OptionIndex >= optionCount {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_option", "Selected poll option does not exist")
		return
	}
	effectiveStickerID := stickerID
	if insp.Found && insp.CanonicalID != "" {
		effectiveStickerID = insp.CanonicalID
	}

	audience := insp.Audience
	if audience == "" {
		audience = st.PollScope
	}
	if code, msg, allowed := h.checkPollEligibility(r.Context(), viewerID, st.UserID, audience); !allowed {
		httpkit.WriteError(w, http.StatusForbidden, code, msg)
		return
	}

	result, err := h.store.CastPollVote(r.Context(), st.ID, effectiveStickerID, viewerID, req.OptionIndex, optionCount)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not save vote")
		return
	}

	if h.notifs != nil && viewerID != st.UserID {
		optLabel := insp.OptionLabel(req.OptionIndex)
		_ = h.notifs.EmitNotification(r.Context(), notifications.EmitInput{
			RecipientID: st.UserID,
			ActorID:     viewerID,
			Type:        "poll_vote",
			StatusID:    st.ID,
			Body:        fmt.Sprintf("voted \"%s\" on your poll", truncateRunes(optLabel, 48)),
		})
	}
	httpkit.WriteJSON(w, http.StatusOK, result)
}

func (h *InteractionHandler) AnswerQuestion(w http.ResponseWriter, r *http.Request) {
	viewerID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	statusID := strings.TrimSpace(chi.URLParam(r, "statusID"))
	stickerID := strings.TrimSpace(chi.URLParam(r, "stickerID"))
	if statusID == "" || stickerID == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "missing_params", "statusID and stickerID are required")
		return
	}
	var req struct {
		Prompt string `json:"prompt"`
		Answer string `json:"answer"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}
	req.Prompt = truncateRunes(strings.TrimSpace(req.Prompt), 180)
	req.Answer = strings.TrimSpace(req.Answer)
	if req.Answer == "" || utf8.RuneCountInString(req.Answer) > 500 {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_answer", "Answer must be between 1 and 500 characters")
		return
	}

	st, err := h.statuses.GetStatusByID(r.Context(), statusID)
	if errors.Is(err, db.ErrNotFound) || (err == nil && !st.ExpiresAt.After(time.Now().UTC())) {
		httpkit.WriteError(w, http.StatusNotFound, "status_not_found", "Status not found or expired")
		return
	}
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not load status")
		return
	}

	effectiveStickerID := InspectQuestionCanonicalID(st.MetaJSON, stickerID)
	rec, err := h.store.SaveQuestionAnswer(r.Context(), st.ID, effectiveStickerID, viewerID, req.Prompt, req.Answer)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not save answer")
		return
	}

	if h.notifs != nil && viewerID != st.UserID {
		_ = h.notifs.EmitNotification(r.Context(), notifications.EmitInput{
			RecipientID: st.UserID,
			ActorID:     viewerID,
			Type:        "question_answer",
			StatusID:    st.ID,
			Body:        fmt.Sprintf("replied: %s", truncateRunes(req.Answer, 90)),
		})
	}
	httpkit.WriteJSON(w, http.StatusCreated, map[string]any{"answer": rec})
}

func (h *InteractionHandler) ListQuestionAnswers(w http.ResponseWriter, r *http.Request) {
	viewerID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	statusID := strings.TrimSpace(chi.URLParam(r, "statusID"))
	stickerID := strings.TrimSpace(chi.URLParam(r, "stickerID"))
	if statusID == "" || stickerID == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "missing_params", "statusID and stickerID are required")
		return
	}
	st, err := h.statuses.GetStatusByID(r.Context(), statusID)
	if errors.Is(err, db.ErrNotFound) {
		httpkit.WriteError(w, http.StatusNotFound, "status_not_found", "Status not found")
		return
	}
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not load status")
		return
	}
	limit := parseBoundInt(r.URL.Query().Get("limit"), 30, 1, 100)
	offset := parseBoundInt(r.URL.Query().Get("offset"), 0, 0, 10000)

	answers, err := h.store.ListQuestionAnswers(r.Context(), st.ID, stickerID, viewerID, viewerID == st.UserID, limit, offset)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not load answers")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"answers": answers})
}

func (h *InteractionHandler) VoteBellPoll(w http.ResponseWriter, r *http.Request) {
	viewerID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	bellID := strings.TrimSpace(chi.URLParam(r, "bellID"))
	if bellID == "" || len(bellID) > 120 {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_bell_id", "Valid bell ID is required")
		return
	}
	var req struct {
		PollID      string `json:"poll_id"`
		OptionIndex int    `json:"option_index"`
		AllowMulti  bool   `json:"allow_multi"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}
	req.PollID = strings.TrimSpace(req.PollID)
	if req.PollID == "" || len(req.PollID) > 120 {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_poll_id", "Valid poll_id is required")
		return
	}
	if req.OptionIndex < 0 || req.OptionIndex >= 12 {
		httpkit.WriteError(w, http.StatusBadRequest, "invalid_option", "option_index must be between 0 and 11")
		return
	}

	tally, err := h.store.ToggleBellPollVote(r.Context(), bellID, req.PollID, viewerID, req.OptionIndex, req.AllowMulti)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not save Bell vote")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"bell_id": bellID,
		"tally":   tally,
	})
}

func (h *InteractionHandler) checkPollEligibility(
	ctx context.Context,
	viewerID, ownerID, rawAudience string,
) (code, msg string, ok bool) {
	if viewerID == ownerID {
		return "", "", true
	}
	aud := strings.ToLower(strings.TrimSpace(rawAudience))
	switch aud {
	case "", "everyone":
		return "", "", true
	case "followers", "my_followers":
		if h.social != nil {
			following, err := h.social.IsFollowing(ctx, viewerID, ownerID)
			if err == nil && !following {
				return "poll_restricted", "Follow this creator to vote on this poll.", false
			}
		}
	case "mutuals", "mutual_follows":
		if h.social != nil {
			a, errA := h.social.IsFollowing(ctx, viewerID, ownerID)
			b, errB := h.social.IsFollowing(ctx, ownerID, viewerID)
			if errA == nil && errB == nil && !(a && b) {
				return "poll_restricted", "Only mutual followers can vote on this poll.", false
			}
		}
	case "close_friends":
		if h.social != nil {
			_, friends, err := h.social.GetAudienceLists(ctx, ownerID)
			if err == nil && !slices.Contains(friends, viewerID) {
				return "poll_restricted", "Only close friends can vote on this poll.", false
			}
		}
	case "my_country":
		if h.users != nil {
			owner, errO := h.users.GetUserByID(ctx, ownerID)
			viewer, errV := h.users.GetUserByID(ctx, viewerID)
			if errO == nil && errV == nil && owner.CountryCode != "" && !strings.EqualFold(owner.CountryCode, viewer.CountryCode) {
				return "poll_restricted", "Only people in the creator's country can vote on this poll.", false
			}
		}
	case "my_city":
		if h.users != nil {
			owner, errO := h.users.GetUserByID(ctx, ownerID)
			viewer, errV := h.users.GetUserByID(ctx, viewerID)
			if errO == nil && errV == nil && owner.LocationLabel != "" {
				oLoc := strings.ToLower(strings.TrimSpace(owner.LocationLabel))
				vLoc := strings.ToLower(strings.TrimSpace(viewer.LocationLabel))
				if vLoc == "" || (!strings.Contains(oLoc, vLoc) && !strings.Contains(vLoc, oLoc)) {
					return "poll_restricted", "Only people near the creator's city can vote on this poll.", false
				}
			}
		}
	}
	return "", "", true
}

func truncateRunes(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen])
}

func parseBoundInt(raw string, fallback, minVal, maxVal int) int {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || v < minVal {
		return fallback
	}
	if v > maxVal {
		return maxVal
	}
	return v
}
