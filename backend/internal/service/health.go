package service

import (
	"context"
	"time"
)

// PostgresHealthChecker executes a lightweight sqlc query against PostgreSQL.
type PostgresHealthChecker interface {
	HealthPing(ctx context.Context) (int32, error)
}

// ValkeyHealthChecker pings the Valkey instance.
type ValkeyHealthChecker interface {
	Ping(ctx context.Context) error
}

// DependencyStatus represents the health of a single backing service.
type DependencyStatus struct {
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

// HealthReport is returned by /healthz and /api/health.
type HealthReport struct {
	Status       string                      `json:"status"`
	Source       string                      `json:"source"`
	Timestamp    time.Time                   `json:"timestamp"`
	Dependencies map[string]DependencyStatus `json:"dependencies"`
}

// HealthService coordinates readiness/liveness checks across dependencies.
type HealthService struct {
	pg     PostgresHealthChecker
	valkey ValkeyHealthChecker
	source string
}

// NewHealthService creates a HealthService.
func NewHealthService(pg PostgresHealthChecker, valkey ValkeyHealthChecker, source string) *HealthService {
	if source == "" {
		source = "fixtures"
	}
	return &HealthService{
		pg:     pg,
		valkey: valkey,
		source: source,
	}
}

// Check verifies Postgres and Valkey reachability and returns (report, healthy).
func (s *HealthService) Check(ctx context.Context) (HealthReport, bool) {
	checkCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	deps := make(map[string]DependencyStatus, 2)
	healthy := true

	if s.pg == nil {
		healthy = false
		deps["postgres"] = DependencyStatus{Status: "down", Error: "not configured"}
	} else if _, err := s.pg.HealthPing(checkCtx); err != nil {
		healthy = false
		deps["postgres"] = DependencyStatus{Status: "down", Error: err.Error()}
	} else {
		deps["postgres"] = DependencyStatus{Status: "ok"}
	}

	if s.valkey == nil {
		healthy = false
		deps["valkey"] = DependencyStatus{Status: "down", Error: "not configured"}
	} else if err := s.valkey.Ping(checkCtx); err != nil {
		healthy = false
		deps["valkey"] = DependencyStatus{Status: "down", Error: err.Error()}
	} else {
		deps["valkey"] = DependencyStatus{Status: "ok"}
	}

	overall := "ok"
	if !healthy {
		overall = "degraded"
	}

	return HealthReport{
		Status:       overall,
		Source:       s.source,
		Timestamp:    time.Now().UTC(),
		Dependencies: deps,
	}, healthy
}
