package server

import (
	"billboard-backent/api/internal/agents"
	"billboard-backent/api/internal/bells"
	"billboard-backent/api/internal/notifications"
	"billboard-backent/api/internal/social"
	statuscomments "billboard-backent/api/internal/status/comments"
	statusmodel "billboard-backent/api/internal/status/model"
)

func buildAgentSimulation(
	deps RouterDependencies,
	statuses statusmodel.StatusStore,
	comments statuscomments.CommentStore,
	erlangBells *bells.ErlangBellClient,
	socialStore social.SocialStore,
	notifStore notifications.NotificationStore,
) (*agents.AgentTickHandler, *agents.AgentHooks) {
	agentStore := deps.AgentStore
	if agentStore == nil {
		agentStore = agents.NewMemoryAgentStore()
	}
	llm := deps.AgentLLM
	if llm == nil {
		llm = agents.NewHTTPTextLLMClient(
			deps.Config.AgentLLMProvider,
			deps.Config.AgentLLMAPIKey,
			deps.Config.AgentLLMModel,
		)
	}
	executor := agents.NewExecutor(agents.ExecutorDeps{
		Store:    agentStore,
		LLM:      llm,
		Statuses: statuses,
		Comments: comments,
		Erlang:   erlangBells,
		Social:   socialStore,
		Notifs:   notifStore,
		Counters: deps.CounterFlusher,
		Users:    deps.Users,
	})
	tickHandler := agents.NewAgentTickHandler(agentStore, executor, deps.Config.InternalSecret)
	hooks := agents.NewAgentHooks(agentStore, statuses, deps.Logger)
	return tickHandler, hooks
}
