package server

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"time"

	emailauth "billboard-backent/api/internal/auth/email"
	"billboard-backent/api/internal/agents"
	"billboard-backent/api/internal/auth/google"
	phoneauth "billboard-backent/api/internal/auth/phone"
	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/bells"
	"billboard-backent/api/internal/contacts"
	"billboard-backent/api/internal/help"
	"billboard-backent/api/internal/links"
	"billboard-backent/api/internal/notifications"
	"billboard-backent/api/internal/platform/config"
	"billboard-backent/api/internal/platform/counters"
	platformemail "billboard-backent/api/internal/platform/email"
	"billboard-backent/api/internal/platform/httpkit"
	"billboard-backent/api/internal/platform/middleware"
	"billboard-backent/api/internal/platform/sms"
	"billboard-backent/api/internal/platform/storage"
	"billboard-backent/api/internal/social"
	statusactivity "billboard-backent/api/internal/status/activity"
	statuscomments "billboard-backent/api/internal/status/comments"
	statuscreate "billboard-backent/api/internal/status/create"
	statusdelete "billboard-backent/api/internal/status/delete"
	statusfeed "billboard-backent/api/internal/status/feed"
	statusinteractions "billboard-backent/api/internal/status/interactions"
	statuslist "billboard-backent/api/internal/status/list"
	statusmedia "billboard-backent/api/internal/status/media"
	statusmodel "billboard-backent/api/internal/status/model"
	statusprocessing "billboard-backent/api/internal/status/processing"
	"billboard-backent/api/internal/user/avatar"
	"billboard-backent/api/internal/user/bio"
	"billboard-backent/api/internal/user/country"
	"billboard-backent/api/internal/user/deletion"
	"billboard-backent/api/internal/user/displayname"
	"billboard-backent/api/internal/user/identities"
	"billboard-backent/api/internal/user/location"
	"billboard-backent/api/internal/user/profile"
	usersettings "billboard-backent/api/internal/user/settings"
	"billboard-backent/api/internal/user/username"
	"billboard-backent/api/internal/webcontent"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
)

type RouterDependencies struct {
	Config         config.Config
	Logger         *slog.Logger
	Users          profile.UserStore
	Sessions       session.SessionStore
	Statuses       statusmodel.StatusStore
	Social         social.SocialStore
	Feed           statusfeed.FeedStore
	Comments       statuscomments.CommentStore
	Activity       statusactivity.ActivityStore
	Interactions   statusinteractions.InteractionStore
	Notifications  notifications.NotificationStore
	Links          links.PreviewCacheStore
	LinkHTTPClient *http.Client
	AgentStore     agents.AgentStore
	WebContent     webcontent.WebContentStore
	Deletions      deletion.AccountDeletionStore
	AgentLLM       agents.LLMGenerator
	EmailOTPs      emailauth.EmailOTPStore
	PhoneOTPs      phoneauth.PhoneOTPStore
	Tokens         *session.JWTTokenManager
	GoogleVerifier *google.GoogleTokenVerifier
	EmailSender    platformemail.EmailSender
	SMSSender      sms.SMSSender
	R2Presigner    *storage.R2Presigner
	CounterFlusher *counters.CounterFlusher
	PingDatabase   func(ctx context.Context) error
}

func BuildHTTPRouter(deps RouterDependencies) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.AttachRequestID)
	r.Use(chimw.Recoverer)
	r.Use(middleware.ApplySecurityHeaders(deps.Config.IsProduction()))
	r.Use(middleware.ApplyCORSPolicy(deps.Config.AllowedOrigins))
	r.Use(middleware.ApplyRequestTimeout(deps.Config.RequestTimeout))
	if deps.Logger != nil {
		r.Use(middleware.LogHTTPRequests(deps.Logger))
	}

	dbMode := "postgres"
	if deps.Config.DevMemoryDB && deps.Config.DatabaseURL == "" {
		dbMode = "memory"
	}

	// Liveness probe (fast, no DB dependency)
	r.Get("/health", func(w http.ResponseWriter, _ *http.Request) {
		httpkit.WriteJSON(w, http.StatusOK, map[string]any{
			"status":             "ok",
			"service":            "billboard-api",
			"db_mode":            dbMode,
			"google_configured":  deps.Config.GoogleClientID != "",
			"mock_google_active": deps.Config.DevAllowMockGoogle,
		})
	})

	helpHandler := help.NewHelpHandler(deps.WebContent)
	webContentHandler := webcontent.NewWebContentHandler(deps.WebContent)
	r.Get("/help", helpHandler.ServeIndex)
	r.Get("/help/{topic}", helpHandler.ServeTopic)

	// Readiness probe (verifies database connectivity)
	r.Get("/ready", func(w http.ResponseWriter, req *http.Request) {
		if deps.PingDatabase != nil {
			pingCtx, cancel := context.WithTimeout(req.Context(), 3*time.Second)
			defer cancel()
			if err := deps.PingDatabase(pingCtx); err != nil {
				httpkit.WriteError(w, http.StatusServiceUnavailable, "db_unavailable", "Database is not reachable")
				return
			}
		}
		httpkit.WriteJSON(w, http.StatusOK, map[string]any{
			"status":  "ready",
			"db_mode": dbMode,
		})
	})

	// Rate limiters
	globalLimiter := middleware.NewPerIPRateLimiter(deps.Config.GlobalRatePerMinute)
	authLimiter := middleware.NewPerIPRateLimiter(deps.Config.AuthRatePerMinute)

	// Handlers organized cleanly by domain
	googleSignIn := google.NewGoogleSignInHandler(deps.Users, deps.Sessions, deps.GoogleVerifier, deps.Tokens)
	sendEmailCode := emailauth.NewSendEmailCodeHandler(deps.EmailOTPs, deps.EmailSender, deps.Config.DevAllowMockEmail)
	verifyEmailCode := emailauth.NewVerifyEmailCodeHandler(deps.EmailOTPs, deps.Users, deps.Sessions, deps.Tokens, deps.EmailSender)
	sendPhoneCode := phoneauth.NewSendPhoneCodeHandler(deps.PhoneOTPs, deps.SMSSender, deps.Config.DevAllowMockSMS)
	verifyPhoneCode := phoneauth.NewVerifyPhoneCodeHandler(deps.PhoneOTPs, deps.Users, deps.Sessions, deps.Tokens)
	refreshSession := session.NewRefreshSessionHandler(deps.Sessions, deps.Users, deps.Tokens)
	logoutSession := session.NewLogoutSessionHandler(deps.Sessions)
	sessionMgmt := session.NewSessionManagementHandler(deps.Sessions)

	getMyProfile := profile.NewGetMyProfileHandler(deps.Users, session.RequireAuthenticatedUserID)
	updateCountry := country.NewUpdateCountryHandler(deps.Users)
	updateDisplayName := displayname.NewUpdateDisplayNameHandler(deps.Users)
	updateUsername := username.NewUpdateUsernameHandler(deps.Users)
	updateBio := bio.NewUpdateBioHandler(deps.Users)
	updateLocation := location.NewUpdateLocationHandler(deps.Users)
	updateAvatar := avatar.NewUpdateAvatarHandler(deps.Users, deps.R2Presigner)
	createAvatarUpload := avatar.NewCreateAvatarUploadHandler(deps.R2Presigner)
	linkIdentities := identities.NewLinkIdentitiesHandler(deps.Users, deps.GoogleVerifier, deps.EmailOTPs, deps.PhoneOTPs)
	statusStore := deps.Statuses
	if statusStore == nil {
		statusStore = statusmodel.NewMemoryStatusStore()
	}
	videoDispatcher := statusprocessing.NewVideoTranscodeDispatcher(
		deps.Config.VideoWorkerURL,
		deps.Config.VideoWorkerSecret,
		deps.Config.PublicAPIBaseURL,
		deps.Logger,
	)
	createStatus := statuscreate.NewCreateStatusHandler(statusStore, deps.R2Presigner, videoDispatcher)
	createStatusImageUpload := statusmedia.NewCreateStatusImageUploadHandler(deps.R2Presigner)
	createStatusVideoUpload := statusmedia.NewCreateStatusVideoUploadHandler(deps.R2Presigner)
	createStatusAudioUpload := statusmedia.NewCreateStatusAudioUploadHandler(deps.R2Presigner)
	markStatusReady := statusprocessing.NewMarkStatusReadyHandler(statusStore, deps.Config.VideoWorkerSecret)
	erlangBells := bells.NewErlangBellClient(deps.Config.ErlangRealtimeURL, deps.Config.InternalSecret)
	createBell := bells.NewCreateBellHandler(deps.Users, erlangBells)
	createBellMediaUpload := bells.NewCreateBellMediaUploadHandler(deps.R2Presigner)
	listBells := bells.NewListBellsHandler(erlangBells)
	respondBell := bells.NewRespondBellHandler(deps.Users, erlangBells)
	socialStore := deps.Social
	if socialStore == nil {
		socialStore = social.NewMemorySocialStore()
	}
	feedStore := deps.Feed
	if feedStore == nil {
		feedStore = statusfeed.NewMemoryFeedStore()
	}
	commentStore := deps.Comments
	if commentStore == nil {
		commentStore = statuscomments.NewMemoryCommentStore()
	}
	activityStore := deps.Activity
	if activityStore == nil {
		activityStore = statusactivity.NewMemoryActivityStore()
	}
	notifStore := deps.Notifications
	if notifStore == nil {
		notifStore = notifications.NewMemoryNotificationStore()
	}
	interactionStore := deps.Interactions
	if interactionStore == nil {
		interactionStore = statusinteractions.NewMemoryInteractionStore()
	}
	contactSync := contacts.NewContactSyncHandler(socialStore)
	socialActions := social.NewSocialActionHandler(socialStore, deps.Users)
	socialActions.SetNotificationsStore(notifStore)
	createBell.SetNotificationsStore(notifStore)
	statusFeed := statusfeed.NewStatusFeedHandler(feedStore, socialStore, deps.Users)
	statusFeed.SetStatusStore(statusStore)
	statusFeed.SetNotificationsStore(notifStore)
	commentHandler := statuscomments.NewCommentHandler(commentStore)
	activityHandler := statusactivity.NewActivityHandler(activityStore)
	interactionHandler := statusinteractions.NewInteractionHandler(interactionStore, statusStore, socialStore, deps.Users, notifStore)
	notifHandler := notifications.NewNotificationHandler(notifStore)
	linkPreviewHandler := links.NewLinkPreviewHandler(deps.Links, deps.LinkHTTPClient)
	googleSignIn.SetLoginAlerts(deps.EmailSender, notifStore)
	verifyEmailCode.SetNotificationsStore(notifStore)
	verifyPhoneCode.SetLoginAlerts(deps.EmailSender, notifStore)
	userSettings := usersettings.NewUserSettingsHandler(deps.Users, deps.Sessions, socialStore)
	accountDeletion := deletion.NewAccountDeletionHandler(
		deps.Users,
		deps.EmailOTPs,
		deps.Deletions,
		deps.EmailSender,
		deps.Config.DevAllowMockEmail,
	)
	listStatuses := statuslist.NewListStatusesHandler(statusStore)
	statusFeed.SetInteractionHydrator(func(ctx context.Context, viewerID string, groups []statusfeed.FeedAuthorGroup) {
		ptrs := make([]*statusmodel.Status, 0)
		for gi := range groups {
			for si := range groups[gi].Statuses {
				ptrs = append(ptrs, &groups[gi].Statuses[si].Status)
			}
		}
		_ = interactionStore.HydrateStatusMetas(ctx, viewerID, ptrs)
	})
	listStatuses.SetInteractionHydrator(func(ctx context.Context, viewerID string, list []statusmodel.Status) {
		ptrs := make([]*statusmodel.Status, len(list))
		for i := range list {
			ptrs[i] = &list[i]
		}
		_ = interactionStore.HydrateStatusMetas(ctx, viewerID, ptrs)
	})
	listStatuses.SetSavePolicyHydrator(func(ctx context.Context, viewerID, ownerID string, list []statusmodel.Status) {
		owner, err := deps.Users.GetUserByID(ctx, ownerID)
		saveAud := "everyone"
		allowSharing := true
		if err == nil {
			if owner.SaveAudience != "" {
				saveAud = owner.SaveAudience
			}
			allowSharing = owner.AllowSharing
		}
		var isFollowing, isCloseFriend, isExcluded bool
		if viewerID != ownerID && socialStore != nil {
			isFollowing, _ = socialStore.IsFollowing(ctx, viewerID, ownerID)
			excluded, friends, listErr := socialStore.GetAudienceLists(ctx, ownerID)
			if listErr == nil {
				isExcluded = slices.Contains(excluded, viewerID)
				isCloseFriend = slices.Contains(friends, viewerID)
			}
		}
		allowed := statusmodel.ComputeCanSave(ownerID, viewerID, saveAud, isFollowing, isCloseFriend, isExcluded)
		for i := range list {
			list[i].SaveAudience = saveAud
			list[i].CanSave = allowed
			list[i].AllowSharing = allowSharing
		}
	})
	listBells.SetPollTallyProvider(func(ctx context.Context, viewerID string, bellIDs []string) map[string][]bells.BellPollTally {
		raw, err := interactionStore.ListBellPollTallies(ctx, viewerID, bellIDs)
		if err != nil || len(raw) == 0 {
			return nil
		}
		out := make(map[string][]bells.BellPollTally, len(raw))
		for bid, list := range raw {
			converted := make([]bells.BellPollTally, 0, len(list))
			for _, t := range list {
				converted = append(converted, bells.BellPollTally{
					PollID:          t.PollID,
					Counts:          t.Counts,
					SelectedIndices: t.SelectedIndices,
				})
			}
			out[bid] = converted
		}
		return out
	})
	deleteStatus := statusdelete.NewDeleteStatusHandler(statusStore, erlangBells.ExpireStatusBellsAsync)
	agentTick, agentHooks := buildAgentSimulation(
		deps, statusStore, commentStore, erlangBells, socialStore, notifStore,
	)
	googleSignIn.SetOnNewRealUser(agentHooks.HandleRealUserOnboardedAsync)
	verifyEmailCode.SetOnNewRealUser(agentHooks.HandleRealUserOnboardedAsync)
	verifyPhoneCode.SetOnNewRealUser(agentHooks.HandleRealUserOnboardedAsync)
	commentHandler.SetOnCommentCreated(agentHooks.HandleCommentCreatedAsync)
	createBell.SetOnBellActivity(agentHooks.HandleBellActivityAsync)
	respondBell.SetOnBellActivity(agentHooks.HandleBellActivityAsync)
	createStatus.SetOnStatusCreated(func(uid, sid, caption string) {
		if deps.CounterFlusher != nil {
			deps.CounterFlusher.AddUserActiveStatuses(uid, 1)
		}
		agentHooks.HandleStatusCreatedAsync(uid, sid, caption)
	})
	if deps.CounterFlusher != nil {
		deleteStatus.SetOnOwnerCountDec(func(uid string) {
			deps.CounterFlusher.AddUserActiveStatuses(uid, -1)
		})
		createBell.SetOnStatusReply(func(sid string) {
			deps.CounterFlusher.AddStatusDelta(sid, counters.StatusDelta{Replies: 1})
		})
	}

	r.Post("/internal/statuses/{statusID}/ready", markStatusReady.MarkStatusHLSReady)
	r.Post("/internal/agents/tick", agentTick.HandleTick)

	r.Route("/v1", func(v1 chi.Router) {
		v1.Use(globalLimiter.LimitRequests)

		v1.Route("/public", func(pub chi.Router) {
			pub.Use(webcontent.ApplyPublicCORS)
			pub.Options("/*", func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			})
			pub.Get("/web-content", webContentHandler.HandleGetFullBundle)
			pub.Get("/help", webContentHandler.HandleListHelp)
			pub.Get("/help/{slug}", webContentHandler.HandleGetHelpArticle)
			pub.Get("/docs", webContentHandler.HandleListDocs)
			pub.Get("/docs/{slug}", webContentHandler.HandleGetDoc)
			pub.Group(func(delPub chi.Router) {
				delPub.Use(authLimiter.LimitRequests)
				delPub.Post("/account-deletion/send-code", accountDeletion.SendWebDeletionCode)
				delPub.Post("/account-deletion/confirm", accountDeletion.ConfirmWebDeletion)
				delPub.Post("/account-deletion/request", accountDeletion.SubmitManualRequest)
			})
		})

		v1.Route("/auth", func(ar chi.Router) {
			ar.Use(authLimiter.LimitRequests)
			ar.Post("/google", googleSignIn.SignInWithGoogle)
			ar.Post("/email/send-code", sendEmailCode.SendLoginCode)
			ar.Post("/email/recover", sendEmailCode.SendRecoveryCode)
			ar.Post("/email/verify-code", verifyEmailCode.VerifyEmailCode)
			ar.Post("/phone/send-code", sendPhoneCode.SendPhoneCode)
			ar.Post("/phone/verify-code", verifyPhoneCode.VerifyPhoneCode)
			ar.Post("/refresh", refreshSession.RotateSession)
			ar.Post("/logout", logoutSession.RevokeSession)
		})

		v1.Group(func(protected chi.Router) {
			protected.Use(session.RequireAccessToken(deps.Tokens))
			protected.Get("/me", getMyProfile.GetMyProfile)
			protected.Delete("/me", accountDeletion.DeleteAuthenticatedAccount)
			protected.Patch("/me/country", updateCountry.UpdateUserCountry)
			protected.Patch("/me/display-name", updateDisplayName.UpdateUserDisplayName)
			protected.Patch("/me/username", updateUsername.UpdateUserUsername)
			protected.Patch("/me/bio", updateBio.UpdateUserBio)
			protected.Patch("/me/location", updateLocation.UpdateUserLocation)
			protected.Patch("/me/avatar", updateAvatar.UpdateUserAvatar)
			protected.Post("/me/avatar/upload-url", createAvatarUpload.CreateAvatarUploadURL)
			protected.Patch("/me/privacy", userSettings.UpdatePrivacy)
			protected.Get("/me/privacy/audience-lists", userSettings.GetAudienceLists)
			protected.Put("/me/privacy/exclusions", userSettings.UpdateAudienceExclusions)
			protected.Put("/me/privacy/close-friends", userSettings.UpdateCloseFriends)
			protected.Patch("/me/security/login-alerts", userSettings.UpdateLoginAlerts)
			protected.Get("/me/account-data", userSettings.GetAccountData)
			protected.Post("/me/presence", userSettings.HeartbeatPresence)
			protected.Get("/me/sessions", sessionMgmt.ListMySessions)
			protected.Post("/me/sessions/revoke-others", sessionMgmt.RevokeOtherSessions)
			protected.Delete("/me/sessions/{sessionID}", sessionMgmt.RevokeSingleSession)
			protected.Post("/me/link/google", linkIdentities.LinkGoogle)
			protected.Post("/me/link/email/verify", linkIdentities.LinkEmailWithOTP)
			protected.Post("/me/link/phone/verify", linkIdentities.LinkPhoneWithOTP)
			protected.Post("/statuses", createStatus.CreateStatus)
			protected.Post("/statuses/upload-url/image", createStatusImageUpload.CreateStatusImageUploadURL)
			protected.Post("/statuses/upload-url/video", createStatusVideoUpload.CreateStatusVideoUploadURL)
			protected.Post("/statuses/upload-url/audio", createStatusAudioUpload.CreateStatusAudioUploadURL)
			protected.Get("/me/statuses", listStatuses.GetMyStatuses)
			protected.Get("/users/{userID}/statuses", listStatuses.GetUserStatuses)
			protected.Delete("/statuses/{statusID}", deleteStatus.DeleteStatus)
			protected.Post("/bells", createBell.CreateBell)
			protected.Post("/bells/media/upload", createBellMediaUpload.CreateBellMediaUploadURL)
			protected.Get("/me/bells", listBells.GetMyBells)
			protected.Get("/me/bells/unread-count", listBells.GetMyUnreadCount)
			protected.Post("/bells/{bellID}/accept", respondBell.AcceptBell)
			protected.Post("/bells/{bellID}/reply", respondBell.ReplyBell)
			protected.Post("/bells/{bellID}/vote", interactionHandler.VoteBellPoll)
			protected.Post("/contacts/sync", contactSync.SyncHashedContacts)
			protected.Get("/contacts/matches", contactSync.ListSyncedContacts)
			protected.Delete("/contacts", contactSync.ClearSyncedContacts)
			protected.Post("/users/{userID}/follow", socialActions.FollowUser)
			protected.Delete("/users/{userID}/follow", socialActions.UnfollowUser)
			protected.Post("/users/{userID}/block", socialActions.BlockUser)
			protected.Delete("/users/{userID}/block", socialActions.UnblockUser)
			protected.Post("/users/{userID}/mute", socialActions.MuteUser)
			protected.Delete("/users/{userID}/mute", socialActions.UnmuteUser)
			protected.Patch("/me/interests", socialActions.UpdateInterests)
			protected.Get("/users/discover", socialActions.DiscoverCreators)
			protected.Get("/users/by-username/{username}", socialActions.GetProfileByUsername)
			protected.Get("/users/{userID}/followers", socialActions.GetFollowers)
			protected.Get("/users/{userID}/following", socialActions.GetFollowing)
			protected.Get("/users/{userID}", socialActions.GetPublicProfile)
			protected.Get("/statuses/feed", statusFeed.GetUpdatesFeed)
			protected.Post("/statuses/{statusID}/signal", statusFeed.RecordStatusSignal)
			protected.Get("/statuses/{statusID}/comments", commentHandler.ListComments)
			protected.Post("/statuses/{statusID}/comments", commentHandler.CreateComment)
			protected.Patch("/comments/{commentID}", commentHandler.EditComment)
			protected.Post("/comments/{commentID}/like", commentHandler.LikeComment)
			protected.Delete("/comments/{commentID}/like", commentHandler.UnlikeComment)
			protected.Post("/comments/{commentID}/pin", commentHandler.PinComment)
			protected.Delete("/comments/{commentID}/pin", commentHandler.UnpinComment)
			protected.Delete("/comments/{commentID}", commentHandler.DeleteComment)
			protected.Post("/comments/{commentID}/report", commentHandler.ReportComment)
			protected.Get("/statuses/{statusID}/activity", activityHandler.GetStatusActivity)
			protected.Post("/statuses/{statusID}/polls/{stickerID}/vote", interactionHandler.VoteStatusPoll)
			protected.Post("/statuses/{statusID}/questions/{stickerID}/answer", interactionHandler.AnswerQuestion)
			protected.Get("/statuses/{statusID}/questions/{stickerID}/answers", interactionHandler.ListQuestionAnswers)
			protected.Get("/me/statuses/viewers", activityHandler.GetMyActiveViewers)
			protected.Get("/me/notifications", notifHandler.ListMyNotifications)
			protected.Get("/me/notifications/unread-count", notifHandler.GetUnreadCount)
			protected.Post("/me/notifications/read-all", notifHandler.MarkAllRead)
			protected.Post("/me/notifications/{notifID}/read", notifHandler.MarkRead)
			protected.Delete("/me/notifications", notifHandler.ClearAll)
			protected.Delete("/me/notifications/{notifID}", notifHandler.DeleteOne)
			protected.Get("/links/preview", linkPreviewHandler.GetLinkPreview)
			protected.Post("/links/preview", linkPreviewHandler.GetLinkPreview)
		})
	})

	return r
}
