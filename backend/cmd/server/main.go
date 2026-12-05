package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TopMDHealth/topmd-crm/backend/internal/adapters"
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
	staticDir := os.Getenv("STATIC_DIR")

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var pgChecker service.PostgresHealthChecker
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		logger.Error("failed to initialize postgres pool", "err", err)
	} else {
		defer pool.Close()
		pgChecker = sqlc.New(pool)
	}

	var vkChecker service.ValkeyHealthChecker
	valkeyClient, err := adapters.NewValkeyClient(valkeyURL)
	if err != nil {
		logger.Error("failed to initialize valkey client", "err", err)
	} else {
		defer valkeyClient.Close()
		vkChecker = valkeyClient
	}

	healthSvc := service.NewHealthService(pgChecker, vkChecker, source)
	router := httpapi.NewRouter(httpapi.RouterOptions{
		Health:    healthSvc,
		StaticDir: staticDir,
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
