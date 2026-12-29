package statuscomments

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/platform/db"
	"billboard-backent/api/internal/platform/httpkit"
	"github.com/go-chi/chi/v5"
)

type CommentHandler struct {
	store            CommentStore
	onCommentCreated func(authorID, statusID, commentID, parentCommentID, body string)
}

func (h *CommentHandler) SetOnCommentCreated(fn func(authorID, statusID, commentID, parentCommentID, body string)) {
	h.onCommentCreated = fn
}

func NewCommentHandler(store CommentStore) *CommentHandler {
	return &CommentHandler{store: store}
}

func (h *CommentHandler) ListComments(w http.ResponseWriter, r *http.Request) {
	viewerID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	statusID := strings.TrimSpace(chi.URLParam(r, "statusID"))
	if statusID == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "missing_status_id", "Status ID is required")
		return
	}
	sortBy := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("sort")))
	if sortBy != "top" {
		sortBy = "newest"
	}
	limit := parseIntQuery(r, "limit", 20, 1, 50)
	offset := parseIntQuery(r, "offset", 0, 0, 10000)

	comments, total, err := h.store.ListComments(r.Context(), viewerID, statusID, sortBy, limit, offset)
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not load comments")
		return
	}
	nextOffset := offset + len(comments)
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"comments":    comments,
		"total_count": total,
		"has_more":    nextOffset < total,
		"next_offset": nextOffset,
	})
}

func (h *CommentHandler) CreateComment(w http.ResponseWriter, r *http.Request) {
	authorID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	statusID := strings.TrimSpace(chi.URLParam(r, "statusID"))
	if statusID == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "missing_status_id", "Status ID is required")
		return
	}
	var req struct {
		Body            string `json:"body"`
		ParentCommentID string `json:"parent_comment_id"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}
	body := truncateRunes(strings.TrimSpace(req.Body), 500)
	if body == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "empty_comment", "Comment cannot be empty")
		return
	}
	parentID := strings.TrimSpace(req.ParentCommentID)
	comment, total, err := h.store.CreateComment(r.Context(), authorID, statusID, parentID, body)
	if errors.Is(err, db.ErrNotFound) {
		httpkit.WriteError(w, http.StatusNotFound, "status_not_found", "Status or parent comment not found")
		return
	}
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not post comment")
		return
	}
	if h.onCommentCreated != nil {
		h.onCommentCreated(authorID, statusID, comment.ID, parentID, body)
	}
	httpkit.WriteJSON(w, http.StatusCreated, map[string]any{
		"comment":     comment,
		"total_count": total,
	})
}

func (h *CommentHandler) EditComment(w http.ResponseWriter, r *http.Request) {
	authorID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	commentID := strings.TrimSpace(chi.URLParam(r, "commentID"))
	if commentID == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "missing_comment_id", "Comment ID is required")
		return
	}
	var req struct {
		Body string `json:"body"`
	}
	if !httpkit.DecodeJSON(w, r, &req) {
		return
	}
	body := truncateRunes(strings.TrimSpace(req.Body), 500)
	if body == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "empty_comment", "Comment cannot be empty")
		return
	}
	comment, err := h.store.EditComment(r.Context(), authorID, commentID, body)
	switch {
	case errors.Is(err, db.ErrNotFound):
		httpkit.WriteError(w, http.StatusNotFound, "comment_not_found", "Comment not found")
	case errors.Is(err, ErrEditWindowExpired):
		httpkit.WriteError(w, http.StatusForbidden, "edit_window_expired", "Comments can only be edited within 15 minutes")
	case errors.Is(err, ErrForbidden):
		httpkit.WriteError(w, http.StatusForbidden, "forbidden", "You can only edit your own comments")
	case err != nil:
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not edit comment")
	default:
		httpkit.WriteJSON(w, http.StatusOK, map[string]any{"comment": comment})
	}
}

func (h *CommentHandler) LikeComment(w http.ResponseWriter, r *http.Request)   { h.toggleLike(w, r, true) }
func (h *CommentHandler) UnlikeComment(w http.ResponseWriter, r *http.Request) { h.toggleLike(w, r, false) }

func (h *CommentHandler) toggleLike(w http.ResponseWriter, r *http.Request, like bool) {
	userID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	commentID := strings.TrimSpace(chi.URLParam(r, "commentID"))
	if commentID == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "missing_comment_id", "Comment ID is required")
		return
	}
	count, likedByCreator, err := h.store.SetCommentLiked(r.Context(), userID, commentID, like)
	if errors.Is(err, db.ErrNotFound) {
		httpkit.WriteError(w, http.StatusNotFound, "comment_not_found", "Comment not found")
		return
	}
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not update comment like")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{
		"liked":            like,
		"likes_count":      count,
		"liked_by_creator": likedByCreator,
	})
}

func (h *CommentHandler) PinComment(w http.ResponseWriter, r *http.Request)   { h.togglePin(w, r, true) }
func (h *CommentHandler) UnpinComment(w http.ResponseWriter, r *http.Request) { h.togglePin(w, r, false) }

func (h *CommentHandler) togglePin(w http.ResponseWriter, r *http.Request, pin bool) {
	requesterID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	commentID := strings.TrimSpace(chi.URLParam(r, "commentID"))
	if commentID == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "missing_comment_id", "Comment ID is required")
		return
	}
	err := h.store.SetCommentPinned(r.Context(), requesterID, commentID, pin)
	switch {
	case errors.Is(err, db.ErrNotFound):
		httpkit.WriteError(w, http.StatusNotFound, "comment_not_found", "Comment not found")
	case errors.Is(err, ErrForbidden):
		httpkit.WriteError(w, http.StatusForbidden, "forbidden", "Only the status creator can pin top-level comments")
	case err != nil:
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not update pin state")
	default:
		httpkit.WriteJSON(w, http.StatusOK, map[string]any{"pinned": pin})
	}
}

func (h *CommentHandler) DeleteComment(w http.ResponseWriter, r *http.Request) {
	requesterID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	commentID := strings.TrimSpace(chi.URLParam(r, "commentID"))
	if commentID == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "missing_comment_id", "Comment ID is required")
		return
	}
	total, err := h.store.DeleteComment(r.Context(), requesterID, commentID)
	if errors.Is(err, db.ErrNotFound) {
		httpkit.WriteError(w, http.StatusNotFound, "comment_not_found", "Comment not found")
		return
	}
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not delete comment")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "total_count": total})
}

func (h *CommentHandler) ReportComment(w http.ResponseWriter, r *http.Request) {
	reporterID, ok := session.RequireAuthenticatedUserID(w, r)
	if !ok {
		return
	}
	commentID := strings.TrimSpace(chi.URLParam(r, "commentID"))
	if commentID == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "missing_comment_id", "Comment ID is required")
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if r.Body != nil && r.ContentLength > 0 {
		if !httpkit.DecodeJSON(w, r, &req) {
			return
		}
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		reason = "inappropriate"
	}
	err := h.store.ReportComment(r.Context(), reporterID, commentID, reason)
	if errors.Is(err, db.ErrNotFound) {
		httpkit.WriteError(w, http.StatusNotFound, "comment_not_found", "Comment not found")
		return
	}
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not report comment")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"reported": true})
}

func parseIntQuery(r *http.Request, key string, fallback, minVal, maxVal int) int {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	if v < minVal {
		return minVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}
