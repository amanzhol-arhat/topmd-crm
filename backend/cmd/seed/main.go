package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
	"github.com/TopMDHealth/topmd-crm/backend/internal/seed"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	databaseURL := envOrDefault("DATABASE_URL", "postgres://topmd:topmd@localhost:5433/topmd_crm?sslmode=disable")
	demoPassword := envOrDefault("SEED_DEMO_PASSWORD", seed.DefaultDemoPassword)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		logger.Error("failed to connect to postgres", "err", err)
		os.Exit(1)
	}
	defer pool.Close()

	tx, err := pool.Begin(ctx)
	if err != nil {
		logger.Error("failed to begin seed transaction", "err", err)
		os.Exit(1)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	queries := sqlc.New(tx)
	summary, err := seed.Seed(ctx, queries, seed.Options{
		DemoPassword: demoPassword,
		Now:          time.Now().UTC(),
	})
	if err != nil {
		logger.Error("seed failed", "err", err)
		os.Exit(1)
	}

	if err := tx.Commit(ctx); err != nil {
		logger.Error("failed to commit seed transaction", "err", err)
		os.Exit(1)
	}

	logger.Info("demo data seeded successfully",
		"organizations", summary.Organizations,
		"users", summary.Users,
		"projects", summary.Projects,
		"contacts", summary.Contacts,
		"leads", summary.Leads,
		"lead_events", summary.LeadEvents,
		"dialogs", summary.Dialogs,
		"messages", summary.Messages,
		"tasks", summary.Tasks,
	)
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
