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
	store CommentStore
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
	body := strings.TrimSpace(req.Body)
	if body == "" {
		httpkit.WriteError(w, http.StatusBadRequest, "empty_comment", "Comment cannot be empty")
		return
	}
	if len([]rune(body)) > 500 {
		body = string([]rune(body)[:500])
	}
	parentID := strings.TrimSpace(req.ParentCommentID)
	comment, total, err := h.store.CreateComment(r.Context(), authorID, statusID, parentID, body)
	if errors.Is(err, db.ErrNotFound) {
		httpkit.WriteError(w, http.StatusNotFound, "status_not_found", "Status not found")
		return
	}
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not post comment")
		return
	}
	httpkit.WriteJSON(w, http.StatusCreated, map[string]any{
		"comment":     comment,
		"total_count": total,
	})
}

func (h *CommentHandler) LikeComment(w http.ResponseWriter, r *http.Request) {
	h.toggleLike(w, r, true)
}

func (h *CommentHandler) UnlikeComment(w http.ResponseWriter, r *http.Request) {
	h.toggleLike(w, r, false)
}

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
	count, err := h.store.SetCommentLiked(r.Context(), userID, commentID, like)
	if errors.Is(err, db.ErrNotFound) {
		httpkit.WriteError(w, http.StatusNotFound, "comment_not_found", "Comment not found")
		return
	}
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not update comment like")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"liked": like, "likes_count": count})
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
	err := h.store.DeleteComment(r.Context(), requesterID, commentID)
	if errors.Is(err, db.ErrNotFound) {
		httpkit.WriteError(w, http.StatusNotFound, "comment_not_found", "Comment not found")
		return
	}
	if err != nil {
		httpkit.WriteError(w, http.StatusInternalServerError, "db_error", "Could not delete comment")
		return
	}
	httpkit.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true})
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
