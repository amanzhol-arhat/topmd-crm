package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	httpapi "github.com/TopMDHealth/topmd-crm/backend/internal/http"
	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

type stubPG struct {
	err error
}

func (s stubPG) HealthPing(_ context.Context) (int32, error) {
	if s.err != nil {
		return 0, s.err
	}
	return 1, nil
}

type stubValkey struct {
	err error
}

func (s stubValkey) Ping(_ context.Context) error {
	return s.err
}

func TestHealthz(t *testing.T) {
	tests := []struct {
		name           string
		pg             service.PostgresHealthChecker
		valkey         service.ValkeyHealthChecker
		wantStatusCode int
		wantStatus     string
		wantPG         string
		wantValkey     string
	}{
		{
			name:           "all dependencies healthy",
			pg:             stubPG{},
			valkey:         stubValkey{},
			wantStatusCode: http.StatusOK,
			wantStatus:     "ok",
			wantPG:         "ok",
			wantValkey:     "ok",
		},
		{
			name:           "postgres down returns 503",
			pg:             stubPG{err: errors.New("connection refused")},
			valkey:         stubValkey{},
			wantStatusCode: http.StatusServiceUnavailable,
			wantStatus:     "degraded",
			wantPG:         "down",
			wantValkey:     "ok",
		},
		{
			name:           "valkey down returns 503",
			pg:             stubPG{},
			valkey:         stubValkey{err: errors.New("timeout")},
			wantStatusCode: http.StatusServiceUnavailable,
			wantStatus:     "degraded",
			wantPG:         "ok",
			wantValkey:     "down",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := service.NewHealthService(tc.pg, tc.valkey, "fixtures")
			router := httpapi.NewRouter(httpapi.RouterOptions{Health: svc})

			req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatusCode {
				t.Fatalf("status code = %d, want %d", rec.Code, tc.wantStatusCode)
			}

			var report service.HealthReport
			if err := json.NewDecoder(rec.Body).Decode(&report); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if report.Status != tc.wantStatus {
				t.Errorf("report.Status = %q, want %q", report.Status, tc.wantStatus)
			}
			if report.Source != "fixtures" {
				t.Errorf("report.Source = %q, want fixtures", report.Source)
			}
			if got := report.Dependencies["postgres"].Status; got != tc.wantPG {
				t.Errorf("postgres status = %q, want %q", got, tc.wantPG)
			}
			if got := report.Dependencies["valkey"].Status; got != tc.wantValkey {
				t.Errorf("valkey status = %q, want %q", got, tc.wantValkey)
			}
		})
	}
}
