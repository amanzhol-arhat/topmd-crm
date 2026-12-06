package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TopMDHealth/topmd-crm/backend/internal/adapters"
	"github.com/TopMDHealth/topmd-crm/backend/internal/adapters/middlelayer"
	"github.com/TopMDHealth/topmd-crm/backend/internal/adapters/omnichannel"
	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
	httpapi "github.com/TopMDHealth/topmd-crm/backend/internal/http"
	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	port := envOrDefault("PORT", "8080")
	source := envOrDefault("CRM_SOURCE", "fixtures")
	databaseURL := envOrDefault("DATABASE_URL", "postgres://topmd:topmd@localhost:5433/topmd_crm?sslmode=disable")
	valkeyURL := envOrDefault("VALKEY_URL", "redis://localhost:6380/0")
	jwtSecret := os.Getenv("JWT_SECRET")
	if jwtSecret == "" {
		if source == "fixtures" {
			jwtSecret = "dev-fixtures-jwt-secret-change-me-in-production"
			logger.Warn("JWT_SECRET not set; using local fixtures fallback secret")
		} else {
			logger.Error("JWT_SECRET must be configured when CRM_SOURCE != fixtures")
			os.Exit(1)
		}
	}
	cookieSecure, _ := strconv.ParseBool(os.Getenv("COOKIE_SECURE"))
	staticDir := os.Getenv("STATIC_DIR")
	webhookSecret := os.Getenv("WEBHOOK_SECRET")
	if webhookSecret == "" {
		if source == "fixtures" {
			webhookSecret = "dev-fixtures-webhook-secret"
			logger.Warn("WEBHOOK_SECRET not set; using local fixtures fallback secret")
		} else {
			logger.Warn("WEBHOOK_SECRET not set; incoming webhooks will be rejected (fail-closed)")
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var (
		pgChecker service.PostgresHealthChecker
		queries   *sqlc.Queries
	)
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		logger.Error("failed to initialize postgres pool", "err", err)
	} else {
		defer pool.Close()
		queries = sqlc.New(pool)
		pgChecker = queries
	}

	var (
		vkChecker      service.ValkeyHealthChecker
		dedupStore     adapters.EventDedupStore
		realtimeBroker adapters.RealtimeBroker
	)
	valkeyClient, err := adapters.NewValkeyClient(valkeyURL)
	if err != nil {
		logger.Error("failed to initialize valkey client", "err", err)
		dedupStore = adapters.NewMemoryDedupStore()
		realtimeBroker = adapters.NewMemoryRealtimeBroker()
	} else {
		defer valkeyClient.Close()
		vkChecker = valkeyClient
		dedupStore = valkeyClient
		realtimeBroker = valkeyClient
	}

	// 1C adapters are resolved strictly per organization_id (fixtures per clinic, or
	// MIDDLEWARE_URL_<ORG>/SITE_API_KEY_<ORG>); misconfiguration fails startup.
	mlRegistry, err := middlelayer.NewRegistryFromEnv(source, os.Environ(), logger)
	if err != nil {
		logger.Error("failed to initialize topmd-middlelayer adapters", "err", err)
		os.Exit(1)
	}
	if orgs := mlRegistry.Organizations(); len(orgs) == 0 {
		logger.Warn("no 1C integrations configured; /api/1c/* and booking return 501 for every clinic", "mode", source)
	} else {
		logger.Info("initialized middlelayer adapters", "mode", source, "organizations", orgs)
	}

	omniClient, err := omnichannel.NewFromEnv(
		source,
		os.Getenv("OMNICHANNEL_URL"),
		os.Getenv("OMNICHANNEL_API_KEY"),
		logger,
	)
	if err != nil {
		logger.Error("failed to initialize omnichannel adapter", "err", err)
		os.Exit(1)
	}
	if _, ok := omniClient.(omnichannel.UnconfiguredClient); ok {
		logger.Warn("OMNICHANNEL_URL not configured; outbound dialog commands will return 501", "mode", source)
	} else {
		logger.Info("initialized omnichannel adapter", "mode", source)
	}

	healthSvc := service.NewHealthService(pgChecker, vkChecker, source)
	var (
		authSvc      *service.AuthService
		userSvc      *service.UserService
		contactSvc   *service.ContactService
		taskSvc      *service.TaskService
		projectSvc   *service.ProjectService
		analyticsSvc *service.AnalyticsService
		leadSvc      *service.LeadService
		bookingSvc   *service.BookingService
		dialogSvc    *service.DialogService
		realtimeSvc  *service.RealtimeService
		webhookSvc   *service.WebhookService
	)
	if queries != nil {
		realtimeSvc = service.NewRealtimeService(realtimeBroker, queries, logger)
		authSvc = service.NewAuthService(queries, jwtSecret, service.DefaultTokenTTL)
		userSvc = service.NewUserService(queries, service.NewPgxUserTxRunner(pool, queries), authSvc, logger)
		contactSvc = service.NewContactService(queries, logger)
		contactSvc.SetTxRunner(service.NewPgxContactTxRunner(pool, queries))
		taskSvc = service.NewTaskService(queries)
		projectSvc = service.NewProjectService(queries)
		analyticsSvc = service.NewAnalyticsService(queries)
		leadSvc = service.NewLeadService(queries, service.NewPgxLeadTxRunner(pool, queries), logger)
		leadSvc.SetPublisher(realtimeSvc)
		bookingSvc = service.NewBookingService(queries, service.NewPgxBookingTxRunner(pool, queries), mlRegistry, logger)
		bookingSvc.SetPublisher(realtimeSvc)
		dialogSvc = service.NewDialogService(queries, service.NewPgxDialogTxRunner(pool, queries), omniClient, realtimeSvc, logger)
		webhookSvc = service.NewWebhookService(queries, service.NewPgxWebhookTxRunner(pool, queries), dedupStore, realtimeSvc, source, logger)
	}

	router := httpapi.NewRouter(httpapi.RouterOptions{
		Health:        healthSvc,
		Auth:          authSvc,
		Users:         userSvc,
		Contacts:      contactSvc,
		Tasks:         taskSvc,
		Projects:      projectSvc,
		Analytics:     analyticsSvc,
		Leads:         leadSvc,
		Booking:       bookingSvc,
		Dialogs:       dialogSvc,
		Webhooks:      webhookSvc,
		Realtime:      realtimeSvc,
		WebhookSecret: webhookSecret,
		Source:        source,
		CookieSecure:  cookieSecure,
		StaticDir:     staticDir,
	})

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		logger.Info("starting topmd-crm server", "addr", srv.Addr, "source", source)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("http server error", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down server")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "err", err)
	}
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
