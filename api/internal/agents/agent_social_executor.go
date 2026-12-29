package agents

import (
	"context"
	"errors"
	"math/rand"
	"strings"
	"time"

	"billboard-backent/api/internal/bells"
	"billboard-backent/api/internal/notifications"
)

func (e *Executor) executeBellAction(ctx context.Context, cfg AgentConfig, persona AgentPersona, job AgentJob) (string, error) {
	if e.deps.Erlang == nil || e.deps.Users == nil {
		return JobSkipped, errors.New("bell dependencies missing")
	}

	recipientID := ""
	if job.TargetUserID != nil {
		recipientID = *job.TargetUserID
	}
	if recipientID == "" && job.JobType == JobBotBell {
		if peer, _ := e.deps.Store.PickPeerCreator(ctx, persona.UserID, persona.Topics, true); peer != nil {
			recipientID = peer.UserID
		}
	}
	if recipientID == "" || recipientID == persona.UserID {
		return JobSkipped, errors.New("missing bell recipient")
	}

	recipient, err := e.deps.Users.GetUserByID(ctx, recipientID)
	if err != nil {
		return JobSkipped, err
	}

	recipientName := strings.TrimSpace(recipient.DisplayName)
	if recipientName == "" {
		recipientName = recipient.Username
	}
	note, skipState, err := e.generateLLMText(ctx, persona, buildBellPrompt(recipientName, job.SeedNote, job.JobType == JobReplyBell), 70)
	if err != nil {
		return skipState, err
	}

	payload := map[string]any{
		"sender_id":            persona.UserID,
		"recipient_id":         recipient.ID,
		"sender_name":          persona.DisplayName,
		"sender_handle":        "@" + persona.Username,
		"sender_avatar_url":    persona.AvatarURL,
		"recipient_name":       recipientName,
		"recipient_handle":     "@" + recipient.Username,
		"recipient_avatar_url": recipient.AvatarURL,
		"kind":                 bells.KindPing,
		"target_id":            "PING",
		"payload_value":        "",
		"note":                 note,
	}

	var bellID string
	if job.JobType == JobReplyBell && job.TargetBellID != "" {
		_, child, rErr := e.deps.Erlang.ReplyBell(ctx, job.TargetBellID, payload)
		if rErr != nil {
			if errors.Is(rErr, bells.ErrRealtimeDown) {
				return JobSkipped, rErr
			}
			return JobFailed, rErr
		}
		bellID = child.ID
	} else {
		created, cErr := e.deps.Erlang.CreateBell(ctx, payload)
		if cErr != nil {
			if errors.Is(cErr, bells.ErrRealtimeDown) {
				return JobSkipped, cErr
			}
			return JobFailed, cErr
		}
		bellID = created.ID
	}

	e.emitNotif(ctx, recipient.ID, persona.UserID, "bell", "", "", bellID, persona.DisplayName, note, "")

	if recipient.IsAgent && job.Depth < cfg.MaxBotThreadDepth && rand.Intn(100) < 45 {
		_ = e.deps.Store.EnqueueJob(ctx, EnqueueJobInput{
			JobType:      JobReplyBell,
			ActorID:      recipient.ID,
			TargetUserID: &persona.UserID,
			TargetBellID: bellID,
			SeedNote:     note,
			ThreadID:     job.ThreadID,
			Depth:        job.Depth + 1,
			RunAfter:     time.Now().UTC().Add(jitterDuration(45*time.Second, 8*time.Minute)),
		})
	}
	return JobDone, nil
}

func (e *Executor) executeReactView(ctx context.Context, persona AgentPersona, job AgentJob) (string, error) {
	statusID := ""
	if job.TargetStatusID != nil {
		statusID = *job.TargetStatusID
	}
	if statusID == "" {
		if target, _ := e.deps.Store.PickRecentActiveStatusTarget(ctx, persona.UserID, persona.Topics); target != nil {
			statusID = target.StatusID
		}
	}
	if statusID == "" {
		return JobSkipped, errors.New("no status to react")
	}

	emoji := pickReactionEmoji(persona.SlotOrder, statusID)
	ownerID, createdReaction, err := e.deps.Store.RecordAgentViewAndReact(ctx, persona.UserID, statusID, emoji)
	if err != nil {
		return JobFailed, err
	}
	if createdReaction && ownerID != "" && ownerID != persona.UserID {
		e.emitNotif(ctx, ownerID, persona.UserID, "status_reaction", statusID, "", "", persona.DisplayName, "reacted "+emoji+" to your status", emoji)
	}
	return JobDone, nil
}

func (e *Executor) executeFollowCreator(ctx context.Context, persona AgentPersona, job AgentJob) (string, error) {
	if e.deps.Social == nil {
		return JobSkipped, errors.New("social store missing")
	}
	targetID := ""
	if job.TargetUserID != nil {
		targetID = *job.TargetUserID
	}
	if targetID == "" {
		if peer, _ := e.deps.Store.PickPeerCreator(ctx, persona.UserID, persona.Topics, false); peer != nil {
			targetID = peer.UserID
		}
	}
	if targetID == "" || targetID == persona.UserID {
		return JobSkipped, errors.New("no creator target to follow")
	}
	already, err := e.deps.Social.IsFollowing(ctx, persona.UserID, targetID)
	if err != nil {
		return JobFailed, err
	}
	if already {
		return JobSkipped, nil
	}
	if err := e.deps.Social.FollowUser(ctx, persona.UserID, targetID); err != nil {
		return JobFailed, err
	}
	e.emitNotif(ctx, targetID, persona.UserID, "follow", "", "", "", persona.DisplayName, "started following you", "")
	return JobDone, nil
}

func (e *Executor) emitNotif(ctx context.Context, recipientID, actorID, notifType, statusID, commentID, bellID, title, body, emoji string) {
	if e.deps.Notifs == nil || recipientID == "" || recipientID == actorID {
		return
	}
	_ = e.deps.Notifs.EmitNotification(ctx, notifications.EmitInput{
		RecipientID: recipientID,
		ActorID:     actorID,
		Type:        notifType,
		StatusID:    statusID,
		CommentID:   commentID,
		BellID:      bellID,
		Title:       title,
		Body:        body,
		Emoji:       emoji,
	})
}
