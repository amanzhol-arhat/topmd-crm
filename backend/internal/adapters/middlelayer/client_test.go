package middlelayer_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TopMDHealth/topmd-crm/backend/internal/adapters/middlelayer"
)

func TestFixturesClient_FullLifecycleAndIdempotency(t *testing.T) {
	ctx := context.Background()
	client := middlelayer.NewFixturesClient()

	// 1. Catalog
	cat, err := client.GetCatalog(ctx, middlelayer.CatalogFilter{})
	if err != nil {
		t.Fatalf("GetCatalog failed: %v", err)
	}
	if cat.Timezone != middlelayer.TimezoneAlmaty {
		t.Fatalf("expected timezone %s, got %s", middlelayer.TimezoneAlmaty, cat.Timezone)
	}
	if len(cat.Branches) < 3 || len(cat.Doctors) < 6 {
		t.Fatalf("expected Rakhat demo branches/doctors, got %d branches, %d doctors", len(cat.Branches), len(cat.Doctors))
	}

	filtered, err := client.GetCatalog(ctx, middlelayer.CatalogFilter{Filial: "Жетысу", Specialty: "Терапевт"})
	if err != nil {
		t.Fatalf("GetCatalog filtered failed: %v", err)
	}
	if len(filtered.Doctors) != 1 || filtered.Doctors[0].ID != "doc-therapist-01" {
		t.Fatalf("expected doc-therapist-01, got %+v", filtered.Doctors)
	}

	// 2. Availability
	avail, err := client.GetAvailability(ctx, middlelayer.AvailabilityRequest{
		DoctorID: "doc-therapist-01",
		DateFrom: "2026-12-06",
		DateTo:   "2026-12-08",
	})
	if err != nil {
		t.Fatalf("GetAvailability failed: %v", err)
	}
	if avail.Timezone != middlelayer.TimezoneAlmaty || len(avail.Items) != 1 || len(avail.Items[0].AvailableDates) != 3 {
		t.Fatalf("unexpected availability: %+v", avail)
	}

	// 3. Slots
	slotsResp, err := client.GetSlots(ctx, "doc-therapist-01", "2026-12-06")
	if err != nil {
		t.Fatalf("GetSlots failed: %v", err)
	}
	if slotsResp.Timezone != middlelayer.TimezoneAlmaty {
		t.Fatalf("expected timezone %s, got %s", middlelayer.TimezoneAlmaty, slotsResp.Timezone)
	}
	if len(slotsResp.Slots) == 0 || !slotsResp.Slots[0].Available {
		t.Fatalf("expected available slots, got %+v", slotsResp.Slots)
	}
	if !strings.HasSuffix(slotsResp.Slots[0].DateTime, "+05:00") {
		t.Fatalf("expected +05:00 offset in Asia/Almaty datetime, got %s", slotsResp.Slots[0].DateTime)
	}

	// 4. Book
	key1 := middlelayer.BuildIdempotencyKey("rakhat", "lead-1042", "doc-therapist-01", "2026-12-06", "10:00")
	bookResp, err := client.Book(ctx, middlelayer.BookRequest{
		IdempotencyKey: key1,
		DoctorID:       "doc-therapist-01",
		Date:           "2026-12-06",
		Time:           "10:00",
		PatientName:    "Айгуль Нурланова",
		PatientPhone:   "8 (701) 555-01-34",
		Comment:        "Приём терапевта",
		LeadID:         "lead-1042",
		OrganizationID: "rakhat",
	})
	if err != nil {
		t.Fatalf("Book failed: %v", err)
	}
	if !bookResp.OK || bookResp.AppointmentID == "" || bookResp.ExternalRef == "" || bookResp.Deduplicated {
		t.Fatalf("unexpected BookResponse: %+v", bookResp)
	}

	// 5. Idempotency replay with same idempotencyKey returns original booking
	replayResp, err := client.Book(ctx, middlelayer.BookRequest{
		IdempotencyKey: key1,
		DoctorID:       "doc-therapist-01",
		Date:           "2026-12-06",
		Time:           "10:00",
		PatientName:    "Айгуль Нурланова",
		PatientPhone:   "+77015550134",
		LeadID:         "lead-1042",
		OrganizationID: "rakhat",
	})
	if err != nil {
		t.Fatalf("idempotent Book replay failed: %v", err)
	}
	if !replayResp.Deduplicated || replayResp.AppointmentID != bookResp.AppointmentID {
		t.Fatalf("expected deduplicated replay with same id %s, got %+v", bookResp.AppointmentID, replayResp)
	}

	// 6. Different idempotencyKey on already booked slot -> ErrBookingRejected (ok:false)
	key2 := middlelayer.BuildIdempotencyKey("rakhat", "lead-9999", "doc-therapist-01", "2026-12-06", "10:00")
	conflictResp, err := client.Book(ctx, middlelayer.BookRequest{
		IdempotencyKey: key2,
		DoctorID:       "doc-therapist-01",
		Date:           "2026-12-06",
		Time:           "10:00",
		PatientName:    "Другой Пациент",
		PatientPhone:   "+77079990011",
	})
	if !errors.Is(err, middlelayer.ErrBookingRejected) {
		t.Fatalf("expected ErrBookingRejected, got %v", err)
	}
	if conflictResp.OK {
		t.Fatalf("expected ok=false on conflict, got %+v", conflictResp)
	}

	// 7. Slot is now marked unavailable in GetSlots
	slotsAfter, err := client.GetSlots(ctx, "doc-therapist-01", "2026-12-06")
	if err != nil {
		t.Fatalf("GetSlots after book failed: %v", err)
	}
	for _, s := range slotsAfter.Slots {
		if s.Start == "10:00" && s.Available {
			t.Fatalf("expected 10:00 slot to be unavailable after booking")
		}
	}

	// 8. GetAppointments finds booking by normalized phone and verifies comment markers
	appts, err := client.GetAppointments(ctx, "+7 701 555 01 34")
	if err != nil {
		t.Fatalf("GetAppointments failed: %v", err)
	}
	if len(appts.Items) != 1 {
		t.Fatalf("expected 1 appointment, got %d", len(appts.Items))
	}
	if !strings.Contains(appts.Items[0].Comment, middlelayer.MarkerBookedViaTopMD) ||
		!strings.Contains(appts.Items[0].Comment, middlelayer.MarkerBookedViaCRM) {
		t.Fatalf("expected comment markers in appointment comment, got %q", appts.Items[0].Comment)
	}

	// 9. Cancel releases the slot
	cancelResp, err := client.Cancel(ctx, middlelayer.CancelRequest{
		AppointmentID: bookResp.AppointmentID,
		Reason:        "Пациент перенёс визит",
	})
	if err != nil {
		t.Fatalf("Cancel failed: %v", err)
	}
	if !cancelResp.OK || cancelResp.Status != "cancelled" {
		t.Fatalf("unexpected cancel response: %+v", cancelResp)
	}

	slotsFreed, err := client.GetSlots(ctx, "doc-therapist-01", "2026-12-06")
	if err != nil {
		t.Fatalf("GetSlots after cancel failed: %v", err)
	}
	for _, s := range slotsFreed.Slots {
		if s.Start == "10:00" && !s.Available {
			t.Fatalf("expected 10:00 slot to be freed after cancel")
		}
	}

	// 10. Re-booking the freed slot with a new key (and even same key) creates a fresh appointment
	rebookKey := middlelayer.BuildRescheduleBookIdempotencyKey("rakhat", "lead-1042", bookResp.AppointmentID, "doc-therapist-01", "2026-12-06", "10:00")
	cancelKey := middlelayer.BuildCancelIdempotencyKey("rakhat", "lead-1042", bookResp.AppointmentID)
	if rebookKey == key1 || rebookKey == cancelKey || cancelKey == key1 {
		t.Fatalf("idempotency keys must be distinct: book=%q cancel=%q rebook=%q", key1, cancelKey, rebookKey)
	}
	rebooked, err := client.Book(ctx, middlelayer.BookRequest{
		IdempotencyKey: rebookKey,
		DoctorID:       "doc-therapist-01",
		Date:           "2026-12-06",
		Time:           "10:00",
		PatientName:    "Айгуль Нурланова",
		PatientPhone:   "+77015550134",
		LeadID:         "lead-1042",
		OrganizationID: "rakhat",
	})
	if err != nil {
		t.Fatalf("re-book after cancel failed: %v", err)
	}
	if rebooked.Deduplicated || rebooked.AppointmentID == bookResp.AppointmentID {
		t.Fatalf("expected fresh appointment after cancel, got %+v", rebooked)
	}

	// 11. Pre-seeded demo appointment L-1031 can be cancelled in fixtures mode
	seededCancel, err := client.Cancel(ctx, middlelayer.CancelRequest{
		AppointmentID:  "1c-rakhat-20261205-1031",
		IdempotencyKey: middlelayer.BuildCancelIdempotencyKey("rakhat", "lead-1031", "1c-rakhat-20261205-1031"),
		Reason:         "Перенос визита",
	})
	if err != nil || !seededCancel.OK || seededCancel.Status != "cancelled" {
		t.Fatalf("expected seeded L-1031 appointment to cancel cleanly, got %+v, err=%v", seededCancel, err)
	}
}

func TestHTTPClient_ContractAndErrorHandling(t *testing.T) {
	const testSiteKey = "super-secret-site-key-12345"

	t.Run("sends X-Site-Key, idempotencyKey, comment markers, and never logs secret", func(t *testing.T) {
		var (
			gotSiteKey        string
			gotTimezone       string
			gotIdempotencyHdr string
			gotBody           middlelayer.BookRequest
		)

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/site/book" || r.Method != http.MethodPost {
				http.NotFound(w, r)
				return
			}
			gotSiteKey = r.Header.Get(middlelayer.HeaderSiteKey)
			gotTimezone = r.Header.Get(middlelayer.HeaderTimezone)
			gotIdempotencyHdr = r.Header.Get(middlelayer.HeaderIdempotencyKey)
			if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
				http.Error(w, "bad json", http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(middlelayer.BookResponse{
				OK:            true,
				AppointmentID: "1c-appt-777",
				ExternalRef:   "1c-appt-777",
				Status:        "booked",
				DoctorID:      gotBody.DoctorID,
				Date:          gotBody.Date,
				Time:          gotBody.Time,
			})
		}))
		defer srv.Close()

		var logBuf bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logBuf, nil))

		client, err := middlelayer.NewHTTPClient(middlelayer.HTTPConfig{
			BaseURL: srv.URL,
			SiteKey: testSiteKey,
			Logger:  logger,
		})
		if err != nil {
			t.Fatalf("NewHTTPClient failed: %v", err)
		}

		key := middlelayer.BuildIdempotencyKey("rakhat", "lead-1042", "doc-therapist-01", "2026-12-06", "09:30")
		resp, err := client.Book(context.Background(), middlelayer.BookRequest{
			IdempotencyKey: key,
			DoctorID:       "doc-therapist-01",
			Date:           "2026-12-06",
			Time:           "09:30",
			PatientName:    "Тест Пациент",
			PatientPhone:   "+77015550134",
			Comment:        "Запись к терапевту",
			LeadID:         "lead-1042",
		})
		if err != nil {
			t.Fatalf("Book failed: %v", err)
		}
		if !resp.OK || resp.ExternalRef != "1c-appt-777" {
			t.Fatalf("unexpected resp: %+v", resp)
		}
		if gotSiteKey != testSiteKey {
			t.Fatalf("expected X-Site-Key %q, got %q", testSiteKey, gotSiteKey)
		}
		if gotTimezone != middlelayer.TimezoneAlmaty {
			t.Fatalf("expected X-Timezone %q, got %q", middlelayer.TimezoneAlmaty, gotTimezone)
		}
		if gotIdempotencyHdr != key || gotBody.IdempotencyKey != key {
			t.Fatalf("idempotencyKey mismatch: hdr=%q body=%q want=%q", gotIdempotencyHdr, gotBody.IdempotencyKey, key)
		}
		if !strings.Contains(gotBody.Comment, middlelayer.MarkerBookedViaTopMD) ||
			!strings.Contains(gotBody.Comment, middlelayer.MarkerBookedViaCRM) {
			t.Fatalf("comment missing required markers: %q", gotBody.Comment)
		}
		if strings.Contains(logBuf.String(), testSiteKey) {
			t.Fatalf("SITE_API_KEY leaked into logs: %s", logBuf.String())
		}
		if strings.Contains(logBuf.String(), "+77015550134") {
			t.Fatalf("patient phone leaked into logs: %s", logBuf.String())
		}
	})

	t.Run("handles HTTP 200 ok:false business rejection (slot taken)", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":false,"errorCode":"slot_taken","message":"Время уже заняли"}`))
		}))
		defer srv.Close()

		client, err := middlelayer.NewHTTPClient(middlelayer.HTTPConfig{
			BaseURL: srv.URL,
			SiteKey: testSiteKey,
			Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		})
		if err != nil {
			t.Fatalf("NewHTTPClient failed: %v", err)
		}

		_, err = client.Book(context.Background(), middlelayer.BookRequest{
			IdempotencyKey: "crm:rakhat:lead-1:doc-1:2026-12-06:10:00",
			DoctorID:       "doc-1",
			Date:           "2026-12-06",
			Time:           "10:00",
			PatientPhone:   "+77015550134",
		})
		if !errors.Is(err, middlelayer.ErrBookingRejected) {
			t.Fatalf("expected ErrBookingRejected, got %v", err)
		}
		var apiErr *middlelayer.APIError
		if !errors.As(err, &apiErr) || apiErr.Code != "slot_taken" || apiErr.RetryAllowed {
			t.Fatalf("expected APIError slot_taken without retry, got %+v", apiErr)
		}
	})

	t.Run("handles HTTP 400 validation error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"errorCode":"invalid_doctor","message":"Врач не найден"}`))
		}))
		defer srv.Close()

		client, _ := middlelayer.NewHTTPClient(middlelayer.HTTPConfig{
			BaseURL: srv.URL,
			SiteKey: testSiteKey,
			Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		})

		_, err := client.GetSlots(context.Background(), "unknown-doc", "2026-12-06")
		if !errors.Is(err, middlelayer.ErrValidation) {
			t.Fatalf("expected ErrValidation, got %v", err)
		}
	})

	t.Run("handles HTTP 503 warming", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"status":"warming","warming":true,"message":"1C cache warming"}`))
		}))
		defer srv.Close()

		client, _ := middlelayer.NewHTTPClient(middlelayer.HTTPConfig{
			BaseURL: srv.URL,
			SiteKey: testSiteKey,
			Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		})

		_, err := client.GetCatalog(context.Background(), middlelayer.CatalogFilter{})
		if !errors.Is(err, middlelayer.ErrWarming) {
			t.Fatalf("expected ErrWarming, got %v", err)
		}
		var apiErr *middlelayer.APIError
		if !errors.As(err, &apiErr) || !apiErr.Warming {
			t.Fatalf("expected APIError with Warming=true, got %+v", apiErr)
		}
	})

	t.Run("strictly forbids automatic retry on Book timeout", func(t *testing.T) {
		var attempts atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			attempts.Add(1)
			// Delay longer than BookTimeout to trigger client timeout after request reached server.
			select {
			case <-time.After(300 * time.Millisecond):
				w.WriteHeader(http.StatusOK)
			case <-r.Context().Done():
			}
		}))
		defer srv.Close()

		client, err := middlelayer.NewHTTPClient(middlelayer.HTTPConfig{
			BaseURL:     srv.URL,
			SiteKey:     testSiteKey,
			BookTimeout: 50 * time.Millisecond,
			Logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		})
		if err != nil {
			t.Fatalf("NewHTTPClient failed: %v", err)
		}

		_, err = client.Book(context.Background(), middlelayer.BookRequest{
			IdempotencyKey: "crm:rakhat:lead-1042:doc-1:2026-12-06:10:00",
			DoctorID:       "doc-1",
			Date:           "2026-12-06",
			Time:           "10:00",
			PatientName:    "Пациент",
			PatientPhone:   "+77015550134",
		})
		if !errors.Is(err, middlelayer.ErrBookTimeoutUncertain) {
			t.Fatalf("expected ErrBookTimeoutUncertain, got %v", err)
		}
		if got := attempts.Load(); got != 1 {
			t.Fatalf("expected strictly 1 attempt (no retry on Book timeout), got %d", got)
		}
		var apiErr *middlelayer.APIError
		if !errors.As(err, &apiErr) || apiErr.RetryAllowed {
			t.Fatalf("expected RetryAllowed=false on Book timeout, got %+v", apiErr)
		}
	})

	t.Run("reads catalog, availability, slots, appointments, and cancel", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get(middlelayer.HeaderSiteKey) != testSiteKey {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/api/site/catalog":
				_ = json.NewEncoder(w).Encode(middlelayer.CatalogResponse{
					Branches: []middlelayer.Branch{{ID: "zhetysu", Name: "Жетысу"}},
					Doctors:  []middlelayer.Doctor{{ID: "doc-1", Name: "Доктор 1", BranchID: "zhetysu"}},
				})
			case "/api/site/availability":
				_ = json.NewEncoder(w).Encode(middlelayer.AvailabilityResponse{
					Items: []middlelayer.DoctorAvailability{{DoctorID: "doc-1", AvailableDates: []string{"2026-12-06"}}},
				})
			case "/api/site/slots":
				if r.URL.Query().Get("doctorId") != "doc-1" || r.URL.Query().Get("date") != "2026-12-06" {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				_ = json.NewEncoder(w).Encode(middlelayer.SlotsResponse{
					DoctorID: "doc-1",
					Date:     "2026-12-06",
					Slots:    []middlelayer.Slot{{Start: "09:00", End: "09:30", Available: true}},
				})
			case "/api/site/appointments":
				_ = json.NewEncoder(w).Encode(middlelayer.AppointmentsResponse{
					Phone: "+77015550134",
					Items: []middlelayer.Appointment{{AppointmentID: "1c-1", Status: "booked"}},
				})
			case "/api/site/cancel":
				_ = json.NewEncoder(w).Encode(middlelayer.CancelResponse{
					OK:            true,
					AppointmentID: "1c-1",
					Status:        "cancelled",
				})
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		client, _ := middlelayer.NewHTTPClient(middlelayer.HTTPConfig{
			BaseURL: srv.URL,
			SiteKey: testSiteKey,
			Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		})
		ctx := context.Background()

		cat, err := client.GetCatalog(ctx, middlelayer.CatalogFilter{Filial: "Жетысу"})
		if err != nil || len(cat.Doctors) != 1 || cat.Timezone != middlelayer.TimezoneAlmaty {
			t.Fatalf("GetCatalog unexpected: %+v, err=%v", cat, err)
		}
		avail, err := client.GetAvailability(ctx, middlelayer.AvailabilityRequest{DoctorID: "doc-1", DateFrom: "2026-12-06"})
		if err != nil || len(avail.Items) != 1 {
			t.Fatalf("GetAvailability unexpected: %+v, err=%v", avail, err)
		}
		slots, err := client.GetSlots(ctx, "doc-1", "2026-12-06")
		if err != nil || len(slots.Slots) != 1 {
			t.Fatalf("GetSlots unexpected: %+v, err=%v", slots, err)
		}
		appts, err := client.GetAppointments(ctx, "8 (701) 555-01-34")
		if err != nil || len(appts.Items) != 1 {
			t.Fatalf("GetAppointments unexpected: %+v, err=%v", appts, err)
		}
		cancelResp, err := client.Cancel(ctx, middlelayer.CancelRequest{AppointmentID: "1c-1"})
		if err != nil || !cancelResp.OK {
			t.Fatalf("Cancel unexpected: %+v, err=%v", cancelResp, err)
		}
	})
}
