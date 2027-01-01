package main

import (
	"context"
	"os"

	"billboard-backent/api/internal/agents"
	emailauth "billboard-backent/api/internal/auth/email"
	"billboard-backent/api/internal/auth/google"
	phoneauth "billboard-backent/api/internal/auth/phone"
	"billboard-backent/api/internal/auth/session"
	"billboard-backent/api/internal/links"
	"billboard-backent/api/internal/notifications"
	"billboard-backent/api/internal/platform/config"
	"billboard-backent/api/internal/platform/counters"
	"billboard-backent/api/internal/platform/db"
	platformemail "billboard-backent/api/internal/platform/email"
	"billboard-backent/api/internal/platform/logger"
	"billboard-backent/api/internal/platform/sms"
	"billboard-backent/api/internal/platform/storage"
	"billboard-backent/api/internal/server"
	"billboard-backent/api/internal/social"
	statusactivity "billboard-backent/api/internal/status/activity"
	statuscomments "billboard-backent/api/internal/status/comments"
	statusfeed "billboard-backent/api/internal/status/feed"
	statusinteractions "billboard-backent/api/internal/status/interactions"
	statusmodel "billboard-backent/api/internal/status/model"
	"billboard-backent/api/internal/user/profile"
	"billboard-backent/api/internal/user/deletion"
	"billboard-backent/api/internal/webcontent"
)

func main() {
	cfg, err := config.LoadEnvConfig()
	if err != nil {
		log := logger.NewStructuredLogger(false)
		log.Error("config_invalid", "error", err.Error())
		os.Exit(1)
	}
	log := logger.NewStructuredLogger(cfg.IsProduction())

	var (
		userStore    profile.UserStore
		sessionStore session.SessionStore
		statusStore  statusmodel.StatusStore
		socialStore  social.SocialStore
		feedStore    statusfeed.FeedStore
		commentStore     statuscomments.CommentStore
		activityStore    statusactivity.ActivityStore
		interactionStore statusinteractions.InteractionStore
		notifStore       notifications.NotificationStore
		linkStore     links.PreviewCacheStore
		agentStore      agents.AgentStore
		webContentStore webcontent.WebContentStore
		deletionStore   deletion.AccountDeletionStore
		otpStore        emailauth.EmailOTPStore
		phoneOTPs    phoneauth.PhoneOTPStore
		flusher      *counters.CounterFlusher
		pingDB       func(ctx context.Context) error
		closeDB      func()
	)

	if cfg.DatabaseURL != "" {
		pool, err := db.OpenPostgresPool(context.Background(), cfg.DatabaseURL)
		if err != nil {
			log.Error("database_connect_failed", "error", err.Error())
			os.Exit(1)
		}
		pgSocial := social.NewPostgresSocialStore(pool)
		pgFeed := statusfeed.NewPostgresFeedStore(pool)
		pgStatus := statusmodel.NewPostgresStatusStore(pool)
		pgComments := statuscomments.NewPostgresCommentStore(pool)
		if err := pgComments.EnsureCommentsSchema(context.Background()); err != nil {
			log.Error("comments_schema_init_failed", "error", err.Error())
			os.Exit(1)
		}
		pgNotifs := notifications.NewPostgresNotificationStore(pool)
		if err := pgNotifs.EnsureNotificationsSchema(context.Background()); err != nil {
			log.Error("notifications_schema_init_failed", "error", err.Error())
			os.Exit(1)
		}
		pgLinks := links.NewPostgresPreviewCacheStore(pool)
		if err := pgLinks.EnsureSchema(context.Background()); err != nil {
			log.Error("link_previews_schema_init_failed", "error", err.Error())
			os.Exit(1)
		}
		pgFeed.SetNotificationsStore(pgNotifs)
		pgComments.SetNotificationsStore(pgNotifs)
		pgActivity := statusactivity.NewPostgresActivityStore(pool)
		pgInteractions := statusinteractions.NewPostgresInteractionStore(pool)
		if err := pgInteractions.EnsureSchema(context.Background()); err != nil {
			log.Error("interactions_schema_init_failed", "error", err.Error())
			os.Exit(1)
		}
		flusher = counters.NewCounterFlusher(counters.NewPostgresCounterWriter(pool), log, counters.DefaultFlushInterval)
		pgSocial.SetCounterFlusher(flusher)
		pgFeed.SetCounterFlusher(flusher)
		pgStatus.SetCounterFlusher(flusher)
		pgComments.SetCounterFlusher(flusher)

		pgUsers := profile.NewPostgresUserStore(pool)
		if err := pgUsers.EnsureSettingsSchema(context.Background()); err != nil {
			log.Error("user_settings_schema_init_failed", "error", err.Error())
			os.Exit(1)
		}
		pgAgents := agents.NewPostgresAgentStore(pool)
		if err := pgAgents.EnsureAgentsSchema(context.Background()); err != nil {
			log.Error("agents_schema_init_failed", "error", err.Error())
			os.Exit(1)
		}
		pgWebContent := webcontent.NewPostgresWebContentStore(pool)
		if err := pgWebContent.EnsureSchemaAndSeed(context.Background()); err != nil {
			log.Error("web_content_schema_init_failed", "error", err.Error())
			os.Exit(1)
		}
		pgDeletions := deletion.NewPostgresAccountDeletionStore(pool)
		if err := pgDeletions.EnsureSchema(context.Background()); err != nil {
			log.Error("account_deletion_schema_init_failed", "error", err.Error())
			os.Exit(1)
		}
		userStore = pgUsers
		sessionStore = session.NewPostgresSessionStore(pool)
		statusStore = pgStatus
		socialStore = pgSocial
		feedStore = pgFeed
		commentStore = pgComments
		activityStore = pgActivity
		interactionStore = pgInteractions
		notifStore = pgNotifs
		linkStore = pgLinks
		agentStore = pgAgents
		webContentStore = pgWebContent
		deletionStore = pgDeletions
		otpStore = emailauth.NewPostgresEmailOTPStore(pool)
		phoneOTPs = phoneauth.NewPostgresPhoneOTPStore(pool)
		pingDB = pool.Ping
		closeDB = pool.Close
		log.Info("database_connected", "mode", "postgres")
	} else {
		userStore = profile.NewMemoryUserStore()
		sessionStore = session.NewMemorySessionStore()
		statusStore = statusmodel.NewMemoryStatusStore()
		socialStore = social.NewMemorySocialStore()
		feedStore = statusfeed.NewMemoryFeedStore()
		commentStore = statuscomments.NewMemoryCommentStore()
		activityStore = statusactivity.NewMemoryActivityStore()
		interactionStore = statusinteractions.NewMemoryInteractionStore()
		notifStore = notifications.NewMemoryNotificationStore()
		linkStore = links.NewMemoryPreviewCacheStore()
		agentStore = agents.NewMemoryAgentStore()
		webContentStore = webcontent.NewMemoryWebContentStore()
		deletionStore = deletion.NewMemoryAccountDeletionStore()
		otpStore = emailauth.NewMemoryEmailOTPStore()
		phoneOTPs = phoneauth.NewMemoryPhoneOTPStore()
		closeDB = func() {}
		log.Warn("database_memory_mode", "note", "set DATABASE_URL for Supabase Postgres")
	}
	defer closeDB()

	tokens := session.NewJWTTokenManager(cfg.JWTSecret, cfg.AccessTokenTTL, cfg.RefreshTokenTTL)
	googleVerifier := google.NewGoogleTokenVerifier(cfg.GoogleClientID, cfg.DevAllowMockGoogle)

	var r2Presigner *storage.R2Presigner
	if cfg.HasR2Storage() {
		r2Presigner = storage.NewR2Presigner(
			cfg.R2AccountID,
			cfg.R2AccessKeyID,
			cfg.R2SecretAccessKey,
			cfg.R2Bucket,
			cfg.R2PublicBaseURL,
		)
		log.Info("storage_configured", "provider", "cloudflare_r2", "bucket", cfg.R2Bucket)
	} else {
		log.Warn("storage_not_configured", "note", "set R2_* env vars to enable avatar uploads")
	}

	var emailSender platformemail.EmailSender
	if cfg.HasResendEmail() {
		emailSender = platformemail.NewResendEmailClient(cfg.ResendAPIKey, cfg.ResendFromEmail)
		log.Info("email_configured", "provider", "resend")
	} else {
		log.Warn("email_not_configured", "note", "set RESEND_API_KEY and RESEND_FROM_EMAIL to send emails")
	}

	var smsSender sms.SMSSender
	if cfg.HasAfricasTalkingSMS() {
		smsSender = sms.NewAfricasTalkingSMSClient(cfg.ATAPIKey, cfg.ATUsername, cfg.ATSenderID, cfg.ATEnv)
		log.Info("sms_configured", "provider", "africastalking", "env", cfg.ATEnv)
	} else {
		log.Warn("sms_not_configured", "note", "set AFRICASTALKING_API_KEY and AFRICASTALKING_USERNAME")
	}

	router := server.BuildHTTPRouter(server.RouterDependencies{
		Config:         cfg,
		Logger:         log,
		Users:          userStore,
		Sessions:       sessionStore,
		Statuses:       statusStore,
		Social:         socialStore,
		Feed:           feedStore,
		Comments:       commentStore,
		Activity:       activityStore,
		Interactions:   interactionStore,
		Notifications:  notifStore,
		Links:          linkStore,
		AgentStore:     agentStore,
		WebContent:     webContentStore,
		Deletions:      deletionStore,
		EmailOTPs:      otpStore,
		PhoneOTPs:      phoneOTPs,
		Tokens:         tokens,
		GoogleVerifier: googleVerifier,
		EmailSender:    emailSender,
		SMSSender:      smsSender,
		R2Presigner:    r2Presigner,
		CounterFlusher: flusher,
		PingDatabase:   pingDB,
	})

	err = server.RunWithGracefulShutdown(":"+cfg.Port, router, log)
	if flusher != nil {
		flusher.Close()
	}
	if err != nil {
		log.Error("server_failed", "error", err.Error())
		os.Exit(1)
	}
}
