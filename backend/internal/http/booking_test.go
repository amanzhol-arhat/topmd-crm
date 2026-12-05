package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/TopMDHealth/topmd-crm/backend/internal/adapters/middlelayer"
	httpapi "github.com/TopMDHealth/topmd-crm/backend/internal/http"
	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

type fakeBookingTxRunner struct {
	store *fakeLeadStore
}

func (r *fakeBookingTxRunner) RunInTx(_ context.Context, fn func(txStore service.BookingStore) error) error {
	return fn(r.store)
}

type failingMiddlelayerClient struct {
	err error
}

func (c *failingMiddlelayerClient) GetCatalog(context.Context, middlelayer.CatalogFilter) (middlelayer.CatalogResponse, error) {
	return middlelayer.CatalogResponse{}, c.err
}

func (c *failingMiddlelayerClient) GetAvailability(context.Context, middlelayer.AvailabilityRequest) (middlelayer.AvailabilityResponse, error) {
	return middlelayer.AvailabilityResponse{}, c.err
}

func (c *failingMiddlelayerClient) GetSlots(context.Context, string, string) (middlelayer.SlotsResponse, error) {
	return middlelayer.SlotsResponse{}, c.err
}

func (c *failingMiddlelayerClient) Book(context.Context, middlelayer.BookRequest) (middlelayer.BookResponse, error) {
	return middlelayer.BookResponse{}, c.err
}

func (c *failingMiddlelayerClient) Cancel(context.Context, middlelayer.CancelRequest) (middlelayer.CancelResponse, error) {
	return middlelayer.CancelResponse{}, c.err
}

func (c *failingMiddlelayerClient) GetAppointments(context.Context, string) (middlelayer.AppointmentsResponse, error) {
	return middlelayer.AppointmentsResponse{}, c.err
}

func newBookingTestRouter(t *testing.T, mlClient middlelayer.MiddlelayerClient) (http.Handler, *fakeLeadStore) {
	t.Helper()
	store := newFakeLeadStore(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	authSvc := service.NewAuthService(store, "test-jwt-secret-key-for-crm5-booking", service.DefaultTokenTTL)
	contactSvc := service.NewContactService(store, logger)
	taskSvc := service.NewTaskService(store)
	leadSvc := service.NewLeadService(store, store, logger)
	bookingSvc := service.NewBookingService(store, &fakeBookingTxRunner{store: store}, mlClient, logger)

	router := httpapi.NewRouter(httpapi.RouterOptions{
		Auth:     authSvc,
		Contacts: contactSvc,
		Tasks:    taskSvc,
		Leads:    leadSvc,
		Booking:  bookingSvc,
	})
	return router, store
}

func TestBookingHTTP_CatalogSlotsAndBookLead(t *testing.T) {
	router, store := newBookingTestRouter(t, middlelayer.NewFixturesClient())

	rakhatCookie := loginAs(t, router, "operator@rakhat.kz", "TopMD2026!")
	supportCookie := loginAs(t, router, "support@topmd.kz", "TopMD2026!")
	teamCookie := loginAs(t, router, "team@topmd.kz", "TopMD2026!")

	// 1. GET /api/1c/catalog
	req := httptest.NewRequest(http.MethodGet, "/api/1c/catalog?filial=%D0%96%D0%B5%D1%82%D1%8B%D1%81%D1%83", nil)
	req.AddCookie(rakhatCookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/1c/catalog expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var catResp middlelayer.CatalogResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &catResp); err != nil {
		t.Fatalf("decode catalog response: %v", err)
	}
	if catResp.Timezone != middlelayer.TimezoneAlmaty || len(catResp.Doctors) != 2 {
		t.Fatalf("unexpected catalog response: %+v", catResp)
	}

	// 2. GET /api/1c/slots?doctor=doc-therapist-01&date=2026-12-06
	req = httptest.NewRequest(http.MethodGet, "/api/1c/slots?doctor=doc-therapist-01&date=2026-12-06", nil)
	req.AddCookie(rakhatCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/1c/slots expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var slotsResp middlelayer.SlotsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &slotsResp); err != nil {
		t.Fatalf("decode slots response: %v", err)
	}
	if slotsResp.DoctorID != "doc-therapist-01" || len(slotsResp.Slots) == 0 {
		t.Fatalf("unexpected slots response: %+v", slotsResp)
	}

	// 3. POST /api/leads/{id}/book — success
	bookBody := bytes.NewBufferString(`{"doctor_id":"doc-therapist-01","date":"2026-12-06","time":"09:30","comment":"Приём терапевта"}`)
	req = httptest.NewRequest(http.MethodPost, "/api/leads/00000000-0000-4000-8000-000000000401/book", bookBody)
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(rakhatCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/leads/{id}/book expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var bookRes service.BookLeadResult
	if err := json.Unmarshal(rec.Body.Bytes(), &bookRes); err != nil {
		t.Fatalf("decode book result: %v", err)
	}
	if bookRes.Lead.Status != service.LeadStatusDone {
		t.Fatalf("expected status done, got %s", bookRes.Lead.Status)
	}
	if bookRes.Lead.ExternalRef == nil || *bookRes.Lead.ExternalRef == "" {
		t.Fatalf("expected external_ref to be set")
	}
	if bookRes.AuditLog.Action != service.ActionLeadBook1C {
		t.Fatalf("expected audit action %s, got %s", service.ActionLeadBook1C, bookRes.AuditLog.Action)
	}
	if len(bookRes.Lead.Timeline) < 2 || bookRes.Lead.Timeline[len(bookRes.Lead.Timeline)-1].Kind != "Запись в 1С" {
		t.Fatalf("expected timeline event 'Запись в 1С', got %+v", bookRes.Lead.Timeline)
	}
	if len(store.auditLogs) == 0 || store.auditLogs[len(store.auditLogs)-1].Action != service.ActionLeadBook1C {
		t.Fatalf("expected audit log persisted in store, got %+v", store.auditLogs)
	}

	// 4. Booking the same already-taken slot for ANOTHER lead returns 409 Conflict (ok:false)
	bookConflict := bytes.NewBufferString(`{"doctor_id":"doc-therapist-01","date":"2026-12-06","time":"09:30","phone":"+77072221040"}`)
	req = httptest.NewRequest(http.MethodPost, "/api/leads/00000000-0000-4000-8000-000000000402/book", bookConflict)
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(rakhatCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict on slot_taken, got %d: %s", rec.Code, rec.Body.String())
	}

	// 5. Tenant isolation: rakhat operator trying to book NDDA lead -> 404 Not Found
	req = httptest.NewRequest(http.MethodPost, "/api/leads/00000000-0000-4000-8000-000000000411/book",
		bytes.NewBufferString(`{"doctor_id":"doc-therapist-01","date":"2026-12-06","time":"10:00"}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(rakhatCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 Not Found for foreign clinic lead, got %d: %s", rec.Code, rec.Body.String())
	}

	// 6. RBAC: topmd_support and topmd_team -> 403 Forbidden
	rbacCases := []struct {
		name   string
		method string
		path   string
		cookie *http.Cookie
	}{
		{"support catalog", http.MethodGet, "/api/1c/catalog", supportCookie},
		{"support slots", http.MethodGet, "/api/1c/slots?doctor=doc-therapist-01&date=2026-12-06", supportCookie},
		{"support book", http.MethodPost, "/api/leads/00000000-0000-4000-8000-000000000401/book", supportCookie},
		{"team catalog", http.MethodGet, "/api/1c/catalog", teamCookie},
		{"team slots", http.MethodGet, "/api/1c/slots?doctor=doc-therapist-01&date=2026-12-06", teamCookie},
		{"team book", http.MethodPost, "/api/leads/00000000-0000-4000-8000-000000000401/book", teamCookie},
	}
	for _, tc := range rbacCases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(`{"doctor_id":"doc-therapist-01","date":"2026-12-06","time":"10:00"}`))
			req.Header.Set("Content-Type", "application/json")
			req.AddCookie(tc.cookie)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s: expected 403 Forbidden, got %d: %s", tc.name, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestBookingHTTP_ErrorMapping(t *testing.T) {
	cases := []struct {
		name             string
		upstream         error
		method           string
		path             string
		body             string
		wantStatus       int
		wantCode         string
		wantRetryAllowed bool
	}{
		{
			name:             "503 warming on catalog",
			upstream:         &middlelayer.APIError{Err: middlelayer.ErrWarming, StatusCode: 503, Code: "warming", Warming: true, Message: "1C cache warming"},
			method:           http.MethodGet,
			path:             "/api/1c/catalog",
			wantStatus:       http.StatusServiceUnavailable,
			wantCode:         "warming",
			wantRetryAllowed: true,
		},
		{
			name:             "400 validation on slots",
			upstream:         &middlelayer.APIError{Err: middlelayer.ErrValidation, StatusCode: 400, Code: "doctor_not_found", Message: "bad doctor"},
			method:           http.MethodGet,
			path:             "/api/1c/slots?doctor=bad&date=2026-12-06",
			wantStatus:       http.StatusBadRequest,
			wantCode:         "doctor_not_found",
			wantRetryAllowed: false,
		},
		{
			name:             "409 conflict on ok:false booking rejection",
			upstream:         &middlelayer.APIError{Err: middlelayer.ErrBookingRejected, StatusCode: 200, Code: "slot_taken", Message: "Время заняли"},
			method:           http.MethodPost,
			path:             "/api/leads/00000000-0000-4000-8000-000000000401/book",
			body:             `{"doctor_id":"doc-therapist-01","date":"2026-12-06","time":"10:00"}`,
			wantStatus:       http.StatusConflict,
			wantCode:         "slot_taken",
			wantRetryAllowed: false,
		},
		{
			name:             "504 gateway timeout on uncertain book timeout",
			upstream:         &middlelayer.APIError{Err: middlelayer.ErrBookTimeoutUncertain, StatusCode: 504, Code: "book_timeout_uncertain", RetryAllowed: false},
			method:           http.MethodPost,
			path:             "/api/leads/00000000-0000-4000-8000-000000000401/book",
			body:             `{"doctor_id":"doc-therapist-01","date":"2026-12-06","time":"10:00"}`,
			wantStatus:       http.StatusGatewayTimeout,
			wantCode:         "book_timeout_uncertain",
			wantRetryAllowed: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			router, _ := newBookingTestRouter(t, &failingMiddlelayerClient{err: tc.upstream})
			cookie := loginAs(t, router, "operator@rakhat.kz", "TopMD2026!")

			req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
			req.AddCookie(cookie)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("expected status %d, got %d: %s", tc.wantStatus, rec.Code, rec.Body.String())
			}
			var payload map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
				t.Fatalf("decode error json: %v", err)
			}
			if payload["code"] != tc.wantCode {
				t.Fatalf("expected code %q, got %v", tc.wantCode, payload["code"])
			}
			if gotRetry, ok := payload["retry_allowed"].(bool); !ok || gotRetry != tc.wantRetryAllowed {
				t.Fatalf("expected retry_allowed=%v, got %v", tc.wantRetryAllowed, payload["retry_allowed"])
			}
		})
	}
}
