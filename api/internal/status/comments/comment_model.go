package statuscomments

import (
	"context"
	"errors"
	"time"
)

var (
	ErrForbidden         = errors.New("comment action forbidden")
	ErrEditWindowExpired = errors.New("comment edit window expired")
)

const EditWindow = 15 * time.Minute

type Comment struct {
	ID              string    `json:"id"`
	StatusID        string    `json:"status_id"`
	AuthorID        string    `json:"author_id"`
	AuthorUsername  string    `json:"author_username"`
	AuthorName      string    `json:"author_name"`
	AuthorAvatarURL string    `json:"author_avatar_url"`
	ParentCommentID string    `json:"parent_comment_id"`
	RootCommentID   string    `json:"root_comment_id"`
	ReplyToName     string    `json:"reply_to_name"`
	ReplyToBody     string    `json:"reply_to_body"`
	Body            string    `json:"body"`
	LikesCount      int       `json:"likes_count"`
	IsLiked         bool      `json:"is_liked"`
	IsCreator       bool      `json:"is_creator"`
	IsPinned        bool      `json:"is_pinned"`
	LikedByCreator  bool      `json:"liked_by_creator"`
	IsEdited        bool      `json:"is_edited"`
	CreatedAt       time.Time `json:"created_at"`
}

type CommentStore interface {
	ListComments(ctx context.Context, viewerID, statusID, sortBy string, limit, offset int) ([]Comment, int, error)
	CreateComment(ctx context.Context, authorID, statusID, parentCommentID, body string) (Comment, int, error)
	EditComment(ctx context.Context, authorID, commentID, newBody string) (Comment, error)
	SetCommentLiked(ctx context.Context, userID, commentID string, like bool) (int, bool, error)
	SetCommentPinned(ctx context.Context, requesterID, commentID string, pin bool) error
	DeleteComment(ctx context.Context, requesterID, commentID string) (int, error)
	ReportComment(ctx context.Context, reporterID, commentID, reason string) error
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}
