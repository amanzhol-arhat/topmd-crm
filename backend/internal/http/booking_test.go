package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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

func newBookingTestRouter(t *testing.T, mlClients middlelayer.ClientRegistry) (http.Handler, *fakeLeadStore) {
	t.Helper()
	store := newFakeLeadStore(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	authSvc := service.NewAuthService(store, "test-jwt-secret-key-for-crm5-booking", service.DefaultTokenTTL)
	contactSvc := service.NewContactService(store, logger)
	taskSvc := service.NewTaskService(store)
	leadSvc := service.NewLeadService(store, store, logger)
	bookingSvc := service.NewBookingService(store, &fakeBookingTxRunner{store: store}, mlClients, logger)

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
	router, store := newBookingTestRouter(t, middlelayer.NewFixturesRegistry())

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
			router, _ := newBookingTestRouter(t, middlelayer.NewStaticRegistry(map[string]middlelayer.MiddlelayerClient{
				"rakhat": &failingMiddlelayerClient{err: tc.upstream},
			}))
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

// doBookingRequest sends an authenticated JSON request to the router and returns the recorder.
func doBookingRequest(t *testing.T, router http.Handler, cookie *http.Cookie, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestBookingHTTP_PerOrgFixturesIsolation(t *testing.T) {
	router, store := newBookingTestRouter(t, middlelayer.NewFixturesRegistry())
	rakhatCookie := loginAs(t, router, "operator@rakhat.kz", testPassword)
	nddaCookie := loginAs(t, router, "operator@ndda.kz", testPassword)

	catalogDoctorIDs := func(cookie *http.Cookie) []string {
		t.Helper()
		rec := doBookingRequest(t, router, cookie, http.MethodGet, "/api/1c/catalog", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/1c/catalog expected 200, got %d: %s", rec.Code, rec.Body.String())
		}
		var cat middlelayer.CatalogResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &cat); err != nil {
			t.Fatalf("decode catalog: %v", err)
		}
		ids := make([]string, 0, len(cat.Doctors))
		for _, d := range cat.Doctors {
			ids = append(ids, d.ID)
		}
		return ids
	}

	rakhatDoctors := catalogDoctorIDs(rakhatCookie)
	nddaDoctors := catalogDoctorIDs(nddaCookie)
	if len(rakhatDoctors) == 0 || len(nddaDoctors) == 0 {
		t.Fatalf("expected non-empty catalogs, got rakhat=%v ndda=%v", rakhatDoctors, nddaDoctors)
	}
	for _, id := range nddaDoctors {
		if !strings.HasPrefix(id, "ndda-") {
			t.Fatalf("ndda catalog leaked a foreign doctor %q: %v", id, nddaDoctors)
		}
	}
	for _, id := range rakhatDoctors {
		if strings.HasPrefix(id, "ndda-") {
			t.Fatalf("rakhat catalog leaked an ndda doctor %q", id)
		}
	}

	// A doctor of another clinic is unknown in the caller's 1C (slots and booking).
	cases := []struct {
		name   string
		cookie *http.Cookie
		method string
		path   string
		body   string
	}{
		{"ndda slots for rakhat doctor", nddaCookie, http.MethodGet, "/api/1c/slots?doctor=doc-therapist-01&date=2026-12-06", ""},
		{"rakhat slots for ndda doctor", rakhatCookie, http.MethodGet, "/api/1c/slots?doctor=ndda-doc-neuro-01&date=2026-12-06", ""},
		{"ndda books rakhat doctor", nddaCookie, http.MethodPost, "/api/leads/00000000-0000-4000-8000-000000000411/book",
			`{"doctor_id":"doc-therapist-01","date":"2026-12-06","time":"09:30"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := doBookingRequest(t, router, tc.cookie, tc.method, tc.path, tc.body)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "doctor_not_found") {
				t.Fatalf("expected 400 doctor_not_found, got %d: %s", rec.Code, rec.Body.String())
			}
		})
	}

	// Same date/time in both clinics: separate slot pools, no cross-clinic conflict.
	rec := doBookingRequest(t, router, rakhatCookie, http.MethodPost, "/api/leads/00000000-0000-4000-8000-000000000401/book",
		`{"doctor_id":"doc-therapist-01","date":"2026-12-06","time":"09:30"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("rakhat booking expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	rec = doBookingRequest(t, router, nddaCookie, http.MethodPost, "/api/leads/00000000-0000-4000-8000-000000000411/book",
		`{"doctor_id":"ndda-doc-neuro-01","date":"2026-12-06","time":"09:30"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("ndda booking expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var nddaRes service.BookLeadResult
	if err := json.Unmarshal(rec.Body.Bytes(), &nddaRes); err != nil {
		t.Fatalf("decode ndda booking: %v", err)
	}
	if nddaRes.Lead.ExternalRef == nil || !strings.HasPrefix(*nddaRes.Lead.ExternalRef, "1c-ndda-") {
		t.Fatalf("expected ndda external_ref, got %v", nddaRes.Lead.ExternalRef)
	}

	// The ndda booking must not occupy the rakhat slot pool (and vice versa).
	rec = doBookingRequest(t, router, nddaCookie, http.MethodGet, "/api/1c/slots?doctor=ndda-doc-neuro-01&date=2026-12-06", "")
	var nddaSlots middlelayer.SlotsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &nddaSlots); err != nil {
		t.Fatalf("decode ndda slots: %v", err)
	}
	for _, sl := range nddaSlots.Slots {
		if sl.Start == "09:30" && sl.Available {
			t.Fatalf("ndda 09:30 slot must be taken after ndda booking")
		}
		if sl.Start == "10:00" && !sl.Available {
			t.Fatalf("ndda 10:00 slot must stay free")
		}
	}

	if got := len(store.auditLogs); got != 2 {
		t.Fatalf("expected 2 audit_logs (one per clinic), got %d", got)
	}
	for _, a := range store.auditLogs {
		if a.EntityID == "00000000-0000-4000-8000-000000000411" && a.OrganizationID != "ndda" {
			t.Fatalf("ndda booking audit_log written under %q", a.OrganizationID)
		}
	}
}

// recordingMiddlelayer is an httptest topmd-middlelayer that records every request it receives.
type recordingMiddlelayer struct {
	mu              sync.Mutex
	srv             *httptest.Server
	siteKeys        []string
	paths           []string
	orgIDs          []string
	idempotencyKeys []string
	bookSeq         int
}

func newRecordingMiddlelayer(t *testing.T, orgID string) *recordingMiddlelayer {
	t.Helper()
	rm := &recordingMiddlelayer{}
	rm.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rm.mu.Lock()
		rm.siteKeys = append(rm.siteKeys, r.Header.Get(middlelayer.HeaderSiteKey))
		rm.paths = append(rm.paths, r.URL.Path)
		if key := r.Header.Get(middlelayer.HeaderIdempotencyKey); key != "" {
			rm.idempotencyKeys = append(rm.idempotencyKeys, key)
		}
		rm.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/site/catalog":
			_ = json.NewEncoder(w).Encode(middlelayer.CatalogResponse{
				Doctors:  []middlelayer.Doctor{{ID: orgID + "-doc-1", Name: "Врач " + orgID}},
				Timezone: middlelayer.TimezoneAlmaty,
			})
		case "/api/site/slots":
			_ = json.NewEncoder(w).Encode(middlelayer.SlotsResponse{
				DoctorID: r.URL.Query().Get("doctorId"),
				Slots:    []middlelayer.Slot{{Start: "10:00", End: "10:30", Available: true}},
			})
		case "/api/site/book":
			var req middlelayer.BookRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			rm.mu.Lock()
			rm.bookSeq++
			seq := rm.bookSeq
			rm.orgIDs = append(rm.orgIDs, req.OrganizationID)
			rm.mu.Unlock()
			apptID := "1c-" + orgID + "-http-1"
			if seq > 1 {
				apptID = "1c-" + orgID + "-http-2"
			}
			_ = json.NewEncoder(w).Encode(middlelayer.BookResponse{OK: true, AppointmentID: apptID, Status: "booked"})
		case "/api/site/cancel":
			var req middlelayer.CancelRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(middlelayer.CancelResponse{OK: true, AppointmentID: req.AppointmentID, Status: "cancelled"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(rm.srv.Close)
	return rm
}

func (rm *recordingMiddlelayer) snapshot() (siteKeys, paths, orgIDs []string) {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	return append([]string(nil), rm.siteKeys...), append([]string(nil), rm.paths...), append([]string(nil), rm.orgIDs...)
}

func (rm *recordingMiddlelayer) idempotencySnapshot() []string {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	return append([]string(nil), rm.idempotencyKeys...)
}

func TestBookingHTTP_PerOrgHTTPRouting(t *testing.T) {
	rakhatML := newRecordingMiddlelayer(t, "rakhat")
	nddaML := newRecordingMiddlelayer(t, "ndda")

	t.Run("each clinic hits only its own middlelayer with its own X-Site-Key", func(t *testing.T) {
		registry, err := middlelayer.NewHTTPRegistryFromEnv([]string{
			"MIDDLEWARE_URL_RAKHAT=" + rakhatML.srv.URL,
			"SITE_API_KEY_RAKHAT=rakhat-site-key",
			"MIDDLEWARE_URL_NDDA=" + nddaML.srv.URL,
			"SITE_API_KEY_NDDA=ndda-site-key",
		}, middlelayer.HTTPRegistryOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
		if err != nil {
			t.Fatalf("NewHTTPRegistryFromEnv: %v", err)
		}
		router, _ := newBookingTestRouter(t, registry)

		cases := []struct {
			email    string
			leadID   string
			org      string
			own      *recordingMiddlelayer
			foreign  *recordingMiddlelayer
			ownKey   string
			doctorID string
		}{
			{"operator@rakhat.kz", "00000000-0000-4000-8000-000000000401", "rakhat", rakhatML, nddaML, "rakhat-site-key", "rakhat-doc-1"},
			{"operator@ndda.kz", "00000000-0000-4000-8000-000000000411", "ndda", nddaML, rakhatML, "ndda-site-key", "ndda-doc-1"},
		}
		for _, tc := range cases {
			_, foreignBefore, _ := tc.foreign.snapshot()
			_, ownBefore, _ := tc.own.snapshot()
			cookie := loginAs(t, router, tc.email, testPassword)

			rec := doBookingRequest(t, router, cookie, http.MethodGet, "/api/1c/catalog", "")
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), tc.doctorID) {
				t.Fatalf("%s catalog: expected own clinic doctor %s, got %d: %s", tc.org, tc.doctorID, rec.Code, rec.Body.String())
			}
			rec = doBookingRequest(t, router, cookie, http.MethodGet, "/api/1c/slots?doctor="+tc.doctorID+"&date=2026-12-06", "")
			if rec.Code != http.StatusOK {
				t.Fatalf("%s slots: expected 200, got %d: %s", tc.org, rec.Code, rec.Body.String())
			}
			rec = doBookingRequest(t, router, cookie, http.MethodPost, "/api/leads/"+tc.leadID+"/book",
				`{"doctor_id":"`+tc.doctorID+`","date":"2026-12-06","time":"10:00"}`)
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "1c-"+tc.org+"-http-1") {
				t.Fatalf("%s book: expected 200 with own external_ref, got %d: %s", tc.org, rec.Code, rec.Body.String())
			}

			keys, paths, orgIDs := tc.own.snapshot()
			if got := len(paths) - len(ownBefore); got != 3 {
				t.Fatalf("%s: expected 3 requests to own middlelayer, got %d (%v)", tc.org, got, paths)
			}
			for _, k := range keys[len(ownBefore):] {
				if k != tc.ownKey {
					t.Fatalf("%s: wrong X-Site-Key sent to own middlelayer", tc.org)
				}
			}
			if len(orgIDs) == 0 || orgIDs[len(orgIDs)-1] != tc.org {
				t.Fatalf("%s: expected BookRequest.organizationId %q, got %v", tc.org, tc.org, orgIDs)
			}
			if _, foreignAfter, _ := tc.foreign.snapshot(); len(foreignAfter) != len(foreignBefore) {
				t.Fatalf("%s: requests leaked to another clinic's middlelayer: %v", tc.org, foreignAfter[len(foreignBefore):])
			}
		}
	})

	t.Run("clinic without integration gets 501 and nothing is proxied", func(t *testing.T) {
		registry, err := middlelayer.NewHTTPRegistryFromEnv([]string{
			"MIDDLEWARE_URL_RAKHAT=" + rakhatML.srv.URL,
			"SITE_API_KEY_RAKHAT=rakhat-site-key",
		}, middlelayer.HTTPRegistryOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
		if err != nil {
			t.Fatalf("NewHTTPRegistryFromEnv: %v", err)
		}
		router, store := newBookingTestRouter(t, registry)
		nddaCookie := loginAs(t, router, "operator@ndda.kz", testPassword)
		_, rakhatBefore, _ := rakhatML.snapshot()
		_, nddaBefore, _ := nddaML.snapshot()

		requests := []struct{ method, path, body string }{
			{http.MethodGet, "/api/1c/catalog", ""},
			{http.MethodGet, "/api/1c/slots?doctor=doc-therapist-01&date=2026-12-06", ""},
			{http.MethodPost, "/api/leads/00000000-0000-4000-8000-000000000411/book", `{"doctor_id":"doc-therapist-01","date":"2026-12-06","time":"10:00"}`},
		}
		for _, r := range requests {
			rec := doBookingRequest(t, router, nddaCookie, r.method, r.path, r.body)
			if rec.Code != http.StatusNotImplemented {
				t.Fatalf("%s %s: expected 501, got %d: %s", r.method, r.path, rec.Code, rec.Body.String())
			}
			var payload map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
				t.Fatalf("decode 501 payload: %v", err)
			}
			if payload["code"] != "integration_not_configured" || payload["retry_allowed"] != false {
				t.Fatalf("unexpected 501 payload: %v", payload)
			}
		}

		if _, after, _ := rakhatML.snapshot(); len(after) != len(rakhatBefore) {
			t.Fatalf("ndda requests leaked to rakhat middlelayer: %v", after[len(rakhatBefore):])
		}
		if _, after, _ := nddaML.snapshot(); len(after) != len(nddaBefore) {
			t.Fatalf("unconfigured ndda must not reach any middlelayer: %v", after[len(nddaBefore):])
		}
		if len(store.auditLogs) != 0 {
			t.Fatalf("expected 0 audit_logs, got %d", len(store.auditLogs))
		}
	})
}

func TestBookingHTTP_DuplicateGuardCancelAndReschedule(t *testing.T) {
	router, store := newBookingTestRouter(t, middlelayer.NewFixturesRegistry())

	rakhatCookie := loginAs(t, router, "operator@rakhat.kz", testPassword)
	nddaCookie := loginAs(t, router, "operator@ndda.kz", testPassword)
	supportCookie := loginAs(t, router, "support@topmd.kz", testPassword)
	teamCookie := loginAs(t, router, "team@topmd.kz", testPassword)

	const rakhatLead = "00000000-0000-4000-8000-000000000401"
	const nddaLead = "00000000-0000-4000-8000-000000000411"

	// 1. Cancel/Reschedule before any booking -> 409 no_active_booking
	rec := doBookingRequest(t, router, rakhatCookie, http.MethodPost, "/api/leads/"+rakhatLead+"/booking/cancel", `{}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "no_active_booking") {
		t.Fatalf("cancel without booking expected 409 no_active_booking, got %d: %s", rec.Code, rec.Body.String())
	}

	// 2. Book initial slot
	rec = doBookingRequest(t, router, rakhatCookie, http.MethodPost, "/api/leads/"+rakhatLead+"/book",
		`{"doctor_id":"doc-therapist-01","date":"2026-12-06","time":"09:30"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("initial book expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var initialBook service.BookLeadResult
	_ = json.Unmarshal(rec.Body.Bytes(), &initialBook)
	firstRef := *initialBook.Lead.ExternalRef

	// 3. Duplicate booking on the same lead -> 409 already_booked
	rec = doBookingRequest(t, router, rakhatCookie, http.MethodPost, "/api/leads/"+rakhatLead+"/book",
		`{"doctor_id":"doc-cardio-01","date":"2026-12-06","time":"11:00"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "already_booked") {
		t.Fatalf("duplicate book expected 409 already_booked, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Reschedule -> 200 OK, new external_ref, audit action lead.reschedule_1c, old slot freed
	rec = doBookingRequest(t, router, rakhatCookie, http.MethodPost, "/api/leads/"+rakhatLead+"/booking/reschedule",
		`{"doctor_id":"doc-cardio-01","date":"2026-12-06","time":"11:00","reason":"Удобнее позже"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("reschedule expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var reschedRes service.RescheduleBookingResult
	if err := json.Unmarshal(rec.Body.Bytes(), &reschedRes); err != nil {
		t.Fatalf("decode reschedule result: %v", err)
	}
	if reschedRes.PreviousExternalRef != firstRef || reschedRes.Lead.ExternalRef == nil || *reschedRes.Lead.ExternalRef == firstRef {
		t.Fatalf("unexpected external_ref after reschedule: prev=%q new=%v", reschedRes.PreviousExternalRef, reschedRes.Lead.ExternalRef)
	}
	if reschedRes.AuditLog.Action != service.ActionLeadReschedule1C {
		t.Fatalf("expected audit action %s, got %s", service.ActionLeadReschedule1C, reschedRes.AuditLog.Action)
	}

	// Verify old 09:30 slot for doc-therapist-01 is free again
	rec = doBookingRequest(t, router, rakhatCookie, http.MethodGet, "/api/1c/slots?doctor=doc-therapist-01&date=2026-12-06", "")
	var oldDocSlots middlelayer.SlotsResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &oldDocSlots)
	for _, sl := range oldDocSlots.Slots {
		if sl.Start == "09:30" && !sl.Available {
			t.Fatalf("expected old slot 09:30 to be freed after reschedule")
		}
	}

	// 5. Cancel booking with target_status=cb -> 200 OK, external_ref cleared, status=cb, audit action lead.cancel_1c
	rec = doBookingRequest(t, router, rakhatCookie, http.MethodPost, "/api/leads/"+rakhatLead+"/booking/cancel",
		`{"reason":"Пациент передумал","target_status":"cb"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var cancelRes service.CancelBookingResult
	if err := json.Unmarshal(rec.Body.Bytes(), &cancelRes); err != nil {
		t.Fatalf("decode cancel result: %v", err)
	}
	if cancelRes.Lead.Status != service.LeadStatusCB || cancelRes.Lead.ExternalRef != nil {
		t.Fatalf("expected status=cb and nil external_ref, got status=%s ref=%v", cancelRes.Lead.Status, cancelRes.Lead.ExternalRef)
	}
	if cancelRes.AuditLog.Action != service.ActionLeadCancel1C {
		t.Fatalf("expected audit action %s, got %s", service.ActionLeadCancel1C, cancelRes.AuditLog.Action)
	}

	// 6. After cancel, booking again succeeds
	rec = doBookingRequest(t, router, rakhatCookie, http.MethodPost, "/api/leads/"+rakhatLead+"/book",
		`{"doctor_id":"doc-therapist-01","date":"2026-12-06","time":"09:30"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("re-book after cancel expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// 7. Tenant isolation: rakhat operator cannot cancel/reschedule NDDA lead (and vice versa) -> 404
	for _, tc := range []struct {
		name   string
		cookie *http.Cookie
		path   string
		body   string
	}{
		{"rakhat cancels ndda", rakhatCookie, "/api/leads/" + nddaLead + "/booking/cancel", `{}`},
		{"rakhat reschedules ndda", rakhatCookie, "/api/leads/" + nddaLead + "/booking/reschedule", `{"doctor_id":"doc-therapist-01","date":"2026-12-06","time":"10:00"}`},
		{"ndda cancels rakhat", nddaCookie, "/api/leads/" + rakhatLead + "/booking/cancel", `{}`},
		{"ndda reschedules rakhat", nddaCookie, "/api/leads/" + rakhatLead + "/booking/reschedule", `{"doctor_id":"ndda-doc-neuro-01","date":"2026-12-06","time":"10:00"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := doBookingRequest(t, router, tc.cookie, http.MethodPost, tc.path, tc.body)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("%s: expected 404, got %d: %s", tc.name, rec.Code, rec.Body.String())
			}
		})
	}

	// 8. RBAC: support & team -> 403
	for _, tc := range []struct {
		name   string
		cookie *http.Cookie
		path   string
		body   string
	}{
		{"support cancel", supportCookie, "/api/leads/" + rakhatLead + "/booking/cancel", `{}`},
		{"support reschedule", supportCookie, "/api/leads/" + rakhatLead + "/booking/reschedule", `{"doctor_id":"doc-therapist-01","date":"2026-12-06","time":"10:00"}`},
		{"team cancel", teamCookie, "/api/leads/" + rakhatLead + "/booking/cancel", `{}`},
		{"team reschedule", teamCookie, "/api/leads/" + rakhatLead + "/booking/reschedule", `{"doctor_id":"doc-therapist-01","date":"2026-12-06","time":"10:00"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := doBookingRequest(t, router, tc.cookie, http.MethodPost, tc.path, tc.body)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s: expected 403, got %d: %s", tc.name, rec.Code, rec.Body.String())
			}
		})
	}

	// Audit log contains book, reschedule, cancel, and re-book entries
	if len(store.auditLogs) != 4 {
		t.Fatalf("expected 4 audit logs (book, reschedule, cancel, book), got %d: %+v", len(store.auditLogs), store.auditLogs)
	}
}

func TestBookingHTTP_RescheduleHTTPRoutingAndIdempotencyKeys(t *testing.T) {
	rakhatML := newRecordingMiddlelayer(t, "rakhat")
	nddaML := newRecordingMiddlelayer(t, "ndda")

	registry, err := middlelayer.NewHTTPRegistryFromEnv([]string{
		"MIDDLEWARE_URL_RAKHAT=" + rakhatML.srv.URL,
		"SITE_API_KEY_RAKHAT=rakhat-site-key",
		"MIDDLEWARE_URL_NDDA=" + nddaML.srv.URL,
		"SITE_API_KEY_NDDA=ndda-site-key",
	}, middlelayer.HTTPRegistryOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatalf("NewHTTPRegistryFromEnv: %v", err)
	}
	router, _ := newBookingTestRouter(t, registry)
	rakhatCookie := loginAs(t, router, "operator@rakhat.kz", testPassword)

	const rakhatLead = "00000000-0000-4000-8000-000000000401"
	rec := doBookingRequest(t, router, rakhatCookie, http.MethodPost, "/api/leads/"+rakhatLead+"/book",
		`{"doctor_id":"rakhat-doc-1","date":"2026-12-06","time":"10:00"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("book expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = doBookingRequest(t, router, rakhatCookie, http.MethodPost, "/api/leads/"+rakhatLead+"/booking/reschedule",
		`{"doctor_id":"rakhat-doc-1","date":"2026-12-07","time":"10:00","reason":"Перенос"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("reschedule expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	_, paths, _ := rakhatML.snapshot()
	wantPaths := []string{"/api/site/book", "/api/site/cancel", "/api/site/book"}
	if len(paths) != len(wantPaths) {
		t.Fatalf("expected paths %v, got %v", wantPaths, paths)
	}
	for i := range wantPaths {
		if paths[i] != wantPaths[i] {
			t.Fatalf("path[%d] = %q, want %q", i, paths[i], wantPaths[i])
		}
	}
	keys := rakhatML.idempotencySnapshot()
	if len(keys) != 3 || keys[0] == keys[1] || keys[1] == keys[2] || keys[0] == keys[2] {
		t.Fatalf("expected 3 distinct Idempotency-Key headers across book/cancel/rebook, got %v", keys)
	}
	if _, nddaPaths, _ := nddaML.snapshot(); len(nddaPaths) != 0 {
		t.Fatalf("rakhat reschedule leaked requests to ndda middlelayer: %v", nddaPaths)
	}
}
