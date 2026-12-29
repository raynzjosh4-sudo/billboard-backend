package agents

import (
	"context"
	"math/rand"
	"time"

	"github.com/google/uuid"
)

var eatLocation = time.FixedZone("EAT", 3*3600)

// Planner selects active non-retired agents due for a turn and queues jittered future jobs.
type Planner struct {
	store AgentStore
}

func NewPlanner(store AgentStore) *Planner {
	return &Planner{store: store}
}

func (p *Planner) PlanDueActivities(ctx context.Context, cfg AgentConfig) (int, error) {
	if !cfg.SimulationEnabled {
		return 0, nil
	}
	pending, err := p.store.CountPendingJobsByType(ctx)
	if err != nil {
		return 0, err
	}

	now := time.Now().UTC()
	eatHour := now.In(eatLocation).Hour()
	planned := 0

	if pending[JobPostStatus] < 12 {
		n, _ := p.planCreatorPosts(ctx, now, eatHour)
		planned += n
	}
	if pending[JobCommentStatus]+pending[JobBotBell] < 24 {
		n, _ := p.planChatterInteractions(ctx, now, eatHour)
		planned += n
	}
	if pending[JobReactView]+pending[JobFollowCreator] < 32 {
		n, _ := p.planQuietEngagement(ctx, now, eatHour)
		planned += n
	}
	return planned, nil
}

func (p *Planner) planCreatorPosts(ctx context.Context, now time.Time, eatHour int) (int, error) {
	agents, err := p.store.PickDueAgentsForPlanning(ctx, TierCreator, eatHour, 10*time.Hour, 4)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, a := range agents {
		delay := jitterDuration(45*time.Second, 11*time.Minute)
		if err := p.store.EnqueueJob(ctx, EnqueueJobInput{
			JobType:  JobPostStatus,
			ActorID:  a.UserID,
			RunAfter: now.Add(delay),
		}); err == nil {
			count++
		}
	}
	return count, nil
}

func (p *Planner) planChatterInteractions(ctx context.Context, now time.Time, eatHour int) (int, error) {
	agents, err := p.store.PickDueAgentsForPlanning(ctx, TierChatter, eatHour, 90*time.Minute, 6)
	if err != nil {
		return 0, err
	}
	count := 0
	for i, a := range agents {
		threadID := uuid.NewString()
		delay := jitterDuration(30*time.Second, 7*time.Minute)

		if i%4 == 3 {
			peer, _ := p.store.PickPeerCreator(ctx, a.UserID, a.Topics, true)
			if peer != nil {
				if err := p.store.EnqueueJob(ctx, EnqueueJobInput{
					JobType:      JobBotBell,
					ActorID:      a.UserID,
					TargetUserID: &peer.UserID,
					ThreadID:     &threadID,
					Depth:        0,
					RunAfter:     now.Add(delay),
				}); err == nil {
					count++
					continue
				}
			}
		}

		target, _ := p.store.PickRecentActiveStatusTarget(ctx, a.UserID, a.Topics)
		if target == nil {
			continue
		}
		if err := p.store.EnqueueJob(ctx, EnqueueJobInput{
			JobType:        JobCommentStatus,
			ActorID:        a.UserID,
			TargetUserID:   &target.AuthorID,
			TargetStatusID: &target.StatusID,
			ThreadID:       &threadID,
			Depth:          0,
			RunAfter:       now.Add(delay),
		}); err == nil {
			count++
		}
	}
	return count, nil
}

func (p *Planner) planQuietEngagement(ctx context.Context, now time.Time, eatHour int) (int, error) {
	agents, err := p.store.PickDueAgentsForPlanning(ctx, TierQuiet, eatHour, 4*time.Hour, 8)
	if err != nil {
		return 0, err
	}
	count := 0
	for i, a := range agents {
		delay := jitterDuration(15*time.Second, 5*time.Minute)
		if i%7 == 6 {
			peer, _ := p.store.PickPeerCreator(ctx, a.UserID, a.Topics, false)
			if peer != nil {
				if err := p.store.EnqueueJob(ctx, EnqueueJobInput{
					JobType:      JobFollowCreator,
					ActorID:      a.UserID,
					TargetUserID: &peer.UserID,
					RunAfter:     now.Add(delay),
				}); err == nil {
					count++
					continue
				}
			}
		}

		target, _ := p.store.PickRecentActiveStatusTarget(ctx, a.UserID, a.Topics)
		if target == nil {
			continue
		}
		if err := p.store.EnqueueJob(ctx, EnqueueJobInput{
			JobType:        JobReactView,
			ActorID:        a.UserID,
			TargetUserID:   &target.AuthorID,
			TargetStatusID: &target.StatusID,
			RunAfter:       now.Add(delay),
		}); err == nil {
			count++
		}
	}
	return count, nil
}

func jitterDuration(minDelay, maxDelay time.Duration) time.Duration {
	if maxDelay <= minDelay {
		return minDelay
	}
	span := int64(maxDelay - minDelay)
	return minDelay + time.Duration(rand.Int63n(span))
}
