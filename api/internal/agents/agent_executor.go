package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"time"

	"billboard-backent/api/internal/bells"
	"billboard-backent/api/internal/notifications"
	"billboard-backent/api/internal/platform/counters"
	"billboard-backent/api/internal/social"
	statuscomments "billboard-backent/api/internal/status/comments"
	statusmodel "billboard-backent/api/internal/status/model"
	"billboard-backent/api/internal/user/profile"
)

type ExecutorDeps struct {
	Store    AgentStore
	LLM      LLMGenerator
	Statuses statusmodel.StatusStore
	Comments statuscomments.CommentStore
	Erlang   *bells.ErlangBellClient
	Social   social.SocialStore
	Notifs   notifications.NotificationStore
	Counters *counters.CounterFlusher
	Users    profile.UserStore
}

type Executor struct {
	deps ExecutorDeps
}

func NewExecutor(deps ExecutorDeps) *Executor {
	return &Executor{deps: deps}
}

func (e *Executor) ExecuteJob(ctx context.Context, cfg AgentConfig, job AgentJob) string {
	persona, err := e.deps.Store.GetPersona(ctx, job.ActorID)
	if err != nil {
		_ = e.deps.Store.CompleteJob(ctx, job.ID, JobFailed, "persona not found")
		return JobFailed
	}

	var outcome string
	var execErr error

	switch job.JobType {
	case JobPostStatus:
		outcome, execErr = e.executePostStatus(ctx, persona, job)
	case JobCommentStatus:
		outcome, execErr = e.executeCommentStatus(ctx, cfg, persona, job)
	case JobReplyComment:
		outcome, execErr = e.executeReplyComment(ctx, cfg, persona, job)
	case JobBotBell, JobReplyBell:
		outcome, execErr = e.executeBellAction(ctx, cfg, persona, job)
	case JobReactView:
		outcome, execErr = e.executeReactView(ctx, persona, job)
	case JobFollowCreator:
		outcome, execErr = e.executeFollowCreator(ctx, persona, job)
	default:
		outcome = JobSkipped
		execErr = fmt.Errorf("unknown job type %s", job.JobType)
	}

	if outcome == "" {
		if execErr != nil {
			outcome = JobFailed
		} else {
			outcome = JobDone
		}
	}
	errMsg := ""
	if execErr != nil {
		errMsg = execErr.Error()
	}
	_ = e.deps.Store.CompleteJob(ctx, job.ID, outcome, errMsg)
	if outcome == JobDone {
		_ = e.deps.Store.TouchPersonaAction(ctx, persona.UserID)
	}
	return outcome
}

func (e *Executor) generateLLMText(ctx context.Context, persona AgentPersona, userPrompt string, maxTokens int) (string, string, error) {
	if e.deps.LLM == nil {
		return "", JobSkipped, ErrLLMNotConfigured
	}
	if cfgCheck, ok := e.deps.LLM.(interface{ IsConfigured() bool }); ok && !cfgCheck.IsConfigured() {
		return "", JobSkipped, ErrLLMNotConfigured
	}
	allowed, err := e.deps.Store.ReserveLLMBudget(ctx)
	if err != nil {
		return "", JobFailed, err
	}
	if !allowed {
		return "", JobSkipped, errors.New("daily llm budget reached")
	}
	text, err := e.deps.LLM.GenerateText(ctx, buildPersonaSystemPrompt(persona), userPrompt, maxTokens)
	if err != nil {
		return "", JobFailed, err
	}
	if strings.TrimSpace(text) == "" {
		return "", JobSkipped, errors.New("empty llm output")
	}
	return text, "", nil
}

func (e *Executor) executePostStatus(ctx context.Context, persona AgentPersona, job AgentJob) (string, error) {
	if e.deps.Statuses == nil {
		return JobSkipped, errors.New("status store missing")
	}
	var asset *AgentMediaAsset
	if rand.Intn(100) < 35 {
		asset, _ = e.deps.Store.PickRandomMediaAsset(ctx, persona.Topics)
	}
	hint := ""
	if asset != nil {
		hint = asset.CaptionHint
	}
	caption, skipState, err := e.generateLLMText(ctx, persona, buildPostStatusPrompt(persona, hint), 95)
	if err != nil {
		return skipState, err
	}

	kind := statusmodel.KindText
	mediaURL, thumbURL, domColor := "", "", pickStatusBgColor(persona.SlotOrder)
	w, h := 0, 0
	if asset != nil && asset.MediaURL != "" {
		kind = statusmodel.KindPhoto
		mediaURL = asset.MediaURL
		thumbURL = asset.ThumbURL
		if asset.DominantColor != "" {
			domColor = asset.DominantColor
		}
		w, h = asset.MediaWidth, asset.MediaHeight
	}

	metaBytes, _ := json.Marshal(map[string]any{
		"bg_color":   domColor,
		"font_index": persona.SlotOrder % 4,
	})
	created, wasDup, err := e.deps.Statuses.CreateStatus(ctx, statusmodel.CreateStatusInput{
		UserID:          persona.UserID,
		Kind:            kind,
		Caption:         caption,
		MediaURL:        mediaURL,
		ThumbURL:        thumbURL,
		ProcessingState: statusmodel.ProcessingReady,
		DominantColor:   domColor,
		MediaWidth:      w,
		MediaHeight:     h,
		Audience:        statusmodel.AudiencePublic,
		LocationLabel:   persona.LocationLabel,
		MetaJSON:        metaBytes,
		MediaItemsJSON:  json.RawMessage(`[]`),
		IdempotencyKey:  "agent-job-" + job.ID,
		ExpiresAt:       time.Now().UTC().Add(statusmodel.StatusTTL),
	})
	if err != nil {
		return JobFailed, err
	}
	if !wasDup {
		e.deps.Counters.AddUserActiveStatuses(persona.UserID, 1)
		if mirror, ok := e.deps.Store.(interface{ RegisterStatus(StatusTargetCandidate) }); ok {
			topic := ""
			if len(persona.Topics) > 0 {
				topic = persona.Topics[0]
			}
			mirror.RegisterStatus(StatusTargetCandidate{
				StatusID: created.ID, AuthorID: persona.UserID, AuthorName: persona.DisplayName,
				AuthorIsBot: true, Kind: created.Kind, Caption: created.Caption, Topic: topic,
			})
		}
	}
	return JobDone, nil
}

func (e *Executor) executeCommentStatus(ctx context.Context, cfg AgentConfig, persona AgentPersona, job AgentJob) (string, error) {
	if e.deps.Comments == nil {
		return JobSkipped, errors.New("comment store missing")
	}
	var target *StatusTargetCandidate
	if job.TargetStatusID != nil && *job.TargetStatusID != "" {
		st, err := e.deps.Statuses.GetStatusByID(ctx, *job.TargetStatusID)
		if err == nil {
			authorName := "creator"
			authorBot, _ := e.deps.Store.IsAgentUser(ctx, st.UserID)
			if e.deps.Users != nil {
				if u, uErr := e.deps.Users.GetUserByID(ctx, st.UserID); uErr == nil && u.DisplayName != "" {
					authorName = u.DisplayName
				}
			}
			target = &StatusTargetCandidate{
				StatusID: st.ID, AuthorID: st.UserID, AuthorName: authorName,
				AuthorIsBot: authorBot, Kind: st.Kind, Caption: st.Caption,
			}
		}
	}
	if target == nil {
		target, _ = e.deps.Store.PickRecentActiveStatusTarget(ctx, persona.UserID, persona.Topics)
	}
	if target == nil {
		return JobSkipped, errors.New("no active status target")
	}

	body, skipState, err := e.generateLLMText(ctx, persona, buildCommentStatusPrompt(*target), 75)
	if err != nil {
		return skipState, err
	}
	comment, _, err := e.deps.Comments.CreateComment(ctx, persona.UserID, target.StatusID, "", body)
	if err != nil {
		return JobFailed, err
	}
	_, _, _ = e.deps.Store.RecordAgentViewAndReact(ctx, persona.UserID, target.StatusID, "")
	if mirror, ok := e.deps.Store.(interface{ RegisterComment(CommentTargetCandidate) }); ok {
		mirror.RegisterComment(CommentTargetCandidate{
			CommentID: comment.ID, StatusID: target.StatusID, AuthorID: persona.UserID,
			AuthorName: persona.DisplayName, Body: body, StatusTitle: target.Caption,
		})
	}
	e.emitNotif(ctx, target.AuthorID, persona.UserID, "comment", target.StatusID, comment.ID, "", persona.DisplayName, body, "")

	if target.AuthorIsBot && job.Depth < cfg.MaxBotThreadDepth && rand.Intn(100) < 45 {
		_ = e.deps.Store.EnqueueJob(ctx, EnqueueJobInput{
			JobType:         JobReplyComment,
			ActorID:         target.AuthorID,
			TargetUserID:    &persona.UserID,
			TargetStatusID:  &target.StatusID,
			TargetCommentID: &comment.ID,
			SeedNote:        body,
			ThreadID:        job.ThreadID,
			Depth:           job.Depth + 1,
			RunAfter:        time.Now().UTC().Add(jitterDuration(45*time.Second, 6*time.Minute)),
		})
	}
	return JobDone, nil
}

func (e *Executor) executeReplyComment(ctx context.Context, cfg AgentConfig, persona AgentPersona, job AgentJob) (string, error) {
	if e.deps.Comments == nil || job.TargetStatusID == nil || *job.TargetStatusID == "" {
		return JobSkipped, errors.New("missing reply status target")
	}
	statusID := *job.TargetStatusID
	parentID := ""
	if job.TargetCommentID != nil {
		parentID = *job.TargetCommentID
	}
	senderName := "someone"
	if job.TargetUserID != nil && e.deps.Users != nil {
		if u, err := e.deps.Users.GetUserByID(ctx, *job.TargetUserID); err == nil && u.DisplayName != "" {
			senderName = u.DisplayName
		}
	}
	statusCap := ""
	if e.deps.Statuses != nil {
		if st, err := e.deps.Statuses.GetStatusByID(ctx, statusID); err == nil {
			statusCap = st.Caption
		}
	}

	replyBody, skipState, err := e.generateLLMText(ctx, persona, buildReplyCommentPrompt(senderName, job.SeedNote, statusCap), 75)
	if err != nil {
		return skipState, err
	}
	created, _, err := e.deps.Comments.CreateComment(ctx, persona.UserID, statusID, parentID, replyBody)
	if err != nil {
		return JobFailed, err
	}
	if job.TargetUserID != nil {
		e.emitNotif(ctx, *job.TargetUserID, persona.UserID, "comment_reply", statusID, created.ID, "", persona.DisplayName, replyBody, "")
		if targetIsBot, _ := e.deps.Store.IsAgentUser(ctx, *job.TargetUserID); targetIsBot && job.Depth < cfg.MaxBotThreadDepth && rand.Intn(100) < 35 {
			_ = e.deps.Store.EnqueueJob(ctx, EnqueueJobInput{
				JobType:         JobReplyComment,
				ActorID:         *job.TargetUserID,
				TargetUserID:    &persona.UserID,
				TargetStatusID:  &statusID,
				TargetCommentID: &created.ID,
				SeedNote:        replyBody,
				ThreadID:        job.ThreadID,
				Depth:           job.Depth + 1,
				RunAfter:        time.Now().UTC().Add(jitterDuration(50*time.Second, 7*time.Minute)),
			})
		}
	}
	return JobDone, nil
}
