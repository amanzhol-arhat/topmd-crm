package service_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TopMDHealth/topmd-crm/backend/internal/adapters/middlelayer"
	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

type fakeBookingStore struct {
	leads     map[string]sqlc.Lead
	contacts  map[string]sqlc.Contact
	users     map[string]sqlc.User
	events    map[string][]sqlc.LeadEvent
	auditLogs []sqlc.AuditLog

	failAuditLog bool
	failEvent    bool
}

func newFakeBookingStore(t *testing.T) *fakeBookingStore {
	t.Helper()
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	ts := pgtype.Timestamptz{Time: now, Valid: true}

	rakhatPhone := "+77015550134"
	nddaPhone := "+77017771026"

	c1 := sqlc.Contact{
		ID:             mustUUID(t, "00000000-0000-4000-8000-000000000301"),
		OrganizationID: "rakhat",
		DisplayName:    "Айгуль Нурланова",
		Phone:          &rakhatPhone,
		Language:       "ru",
		CreatedAt:      ts,
	}
	c2 := sqlc.Contact{
		ID:             mustUUID(t, "00000000-0000-4000-8000-000000000311"),
		OrganizationID: "ndda",
		DisplayName:    "Бауыржан Есенов",
		Phone:          &nddaPhone,
		Language:       "ru",
		CreatedAt:      ts,
	}

	l1 := sqlc.Lead{
		ID:             mustUUID(t, "00000000-0000-4000-8000-000000000401"),
		Code:           "L-1042",
		OrganizationID: "rakhat",
		ContactID:      c1.ID,
		Channel:        "voice",
		LeadType:       "Вручную",
		Status:         service.LeadStatusNew,
		Need:           "Приём терапевта (Жетысу)",
		AmountKzt:      15000,
		AssigneeLabel:  "Бот",
		CreatedAt:      ts,
		UpdatedAt:      ts,
	}
	l2 := sqlc.Lead{
		ID:             mustUUID(t, "00000000-0000-4000-8000-000000000411"),
		Code:           "L-1026",
		OrganizationID: "ndda",
		ContactID:      c2.ID,
		Channel:        "wa",
		LeadType:       "Запись",
		Status:         service.LeadStatusNew,
		Need:           "Запись NDDA",
		AmountKzt:      12000,
		AssigneeLabel:  "Бот",
		CreatedAt:      ts,
		UpdatedAt:      ts,
	}

	u1 := sqlc.User{
		ID:             mustUUID(t, "00000000-0000-4000-8000-000000000101"),
		OrganizationID: "rakhat",
		Email:          "operator@rakhat.kz",
		FullName:       "Оператор 1 (Айгерим)",
		Role:           string(service.RoleClinicOperator),
		IsActive:       true,
	}

	return &fakeBookingStore{
		leads: map[string]sqlc.Lead{
			service.FormatUUID(l1.ID): l1,
			service.FormatUUID(l2.ID): l2,
		},
		contacts: map[string]sqlc.Contact{
			service.FormatUUID(c1.ID): c1,
			service.FormatUUID(c2.ID): c2,
		},
		users: map[string]sqlc.User{
			service.FormatUUID(u1.ID): u1,
		},
		events: map[string][]sqlc.LeadEvent{
			service.FormatUUID(l1.ID): {
				{
					ID:        mustUUID(t, "00000000-0000-4000-8000-000000006001"),
					LeadID:    l1.ID,
					ActorType: service.ActorTypeOperator,
					Kind:      "Создание заявки",
					Body:      "Создана заявка L-1042",
					Metadata:  []byte(`{}`),
					CreatedAt: ts,
				},
			},
		},
	}
}

func (s *fakeBookingStore) clone() *fakeBookingStore {
	cp := &fakeBookingStore{
		leads:        make(map[string]sqlc.Lead, len(s.leads)),
		contacts:     make(map[string]sqlc.Contact, len(s.contacts)),
		users:        make(map[string]sqlc.User, len(s.users)),
		events:       make(map[string][]sqlc.LeadEvent, len(s.events)),
		auditLogs:    append([]sqlc.AuditLog(nil), s.auditLogs...),
		failAuditLog: s.failAuditLog,
		failEvent:    s.failEvent,
	}
	for k, v := range s.leads {
		cp.leads[k] = v
	}
	for k, v := range s.contacts {
		cp.contacts[k] = v
	}
	for k, v := range s.users {
		cp.users[k] = v
	}
	for k, v := range s.events {
		cp.events[k] = append([]sqlc.LeadEvent(nil), v...)
	}
	return cp
}

func (s *fakeBookingStore) RunInTx(_ context.Context, fn func(txStore service.BookingStore) error) error {
	snapshot := s.clone()
	if err := fn(snapshot); err != nil {
		return err
	}
	s.leads = snapshot.leads
	s.events = snapshot.events
	s.auditLogs = snapshot.auditLogs
	return nil
}

func (s *fakeBookingStore) GetLeadWithContactByID(_ context.Context, arg sqlc.GetLeadWithContactByIDParams) (sqlc.GetLeadWithContactByIDRow, error) {
	l, ok := s.leads[service.FormatUUID(arg.ID)]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return sqlc.GetLeadWithContactByIDRow{}, pgx.ErrNoRows
	}
	c := s.contacts[service.FormatUUID(l.ContactID)]
	return sqlc.GetLeadWithContactByIDRow{
		ID:                 l.ID,
		Code:               l.Code,
		OrganizationID:     l.OrganizationID,
		ProjectID:          l.ProjectID,
		ContactID:          l.ContactID,
		Channel:            l.Channel,
		LeadType:           l.LeadType,
		Status:             l.Status,
		Need:               l.Need,
		AiSummary:          l.AiSummary,
		AmountKzt:          l.AmountKzt,
		AssigneeID:         l.AssigneeID,
		AssigneeLabel:      l.AssigneeLabel,
		ExternalRef:        l.ExternalRef,
		CreatedAt:          l.CreatedAt,
		UpdatedAt:          l.UpdatedAt,
		ContactDisplayName: c.DisplayName,
		ContactPhone:       c.Phone,
		ContactIgUsername:  c.IgUsername,
		ContactLanguage:    c.Language,
		ContactLastFilial:  c.LastFilial,
		ContactCreatedAt:   c.CreatedAt,
	}, nil
}

func (s *fakeBookingStore) GetUserByID(_ context.Context, arg sqlc.GetUserByIDParams) (sqlc.User, error) {
	u, ok := s.users[service.FormatUUID(arg.ID)]
	if !ok || u.OrganizationID != arg.OrganizationID {
		return sqlc.User{}, pgx.ErrNoRows
	}
	return u, nil
}

func (s *fakeBookingStore) UpdateLead(_ context.Context, arg sqlc.UpdateLeadParams) (sqlc.Lead, error) {
	key := service.FormatUUID(arg.ID)
	l, ok := s.leads[key]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return sqlc.Lead{}, pgx.ErrNoRows
	}
	l.Status = arg.Status
	l.Need = arg.Need
	l.AiSummary = arg.AiSummary
	l.AmountKzt = arg.AmountKzt
	l.AssigneeID = arg.AssigneeID
	l.AssigneeLabel = arg.AssigneeLabel
	l.ExternalRef = arg.ExternalRef
	l.UpdatedAt = pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	s.leads[key] = l
	return l, nil
}

func (s *fakeBookingStore) CreateLeadEvent(_ context.Context, arg sqlc.CreateLeadEventParams) (sqlc.LeadEvent, error) {
	if s.failEvent {
		return sqlc.LeadEvent{}, errors.New("simulated lead_event failure")
	}
	key := service.FormatUUID(arg.ID)
	l, ok := s.leads[key]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return sqlc.LeadEvent{}, pgx.ErrNoRows
	}
	ev := sqlc.LeadEvent{
		ID:        pgtype.UUID{Bytes: [16]byte{0, 0, 0, 0, 0, 0, 0x40, 0, 0x80, 0, 0, 0, 0, 0, 0x99, byte(len(s.events[key]) + 1)}, Valid: true},
		LeadID:    l.ID,
		ActorType: arg.ActorType,
		ActorID:   arg.ActorID,
		Kind:      arg.Kind,
		Body:      arg.Body,
		Metadata:  arg.Metadata,
		CreatedAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}
	s.events[key] = append(s.events[key], ev)
	return ev, nil
}

func (s *fakeBookingStore) ListLeadEventsByLead(_ context.Context, arg sqlc.ListLeadEventsByLeadParams) ([]sqlc.ListLeadEventsByLeadRow, error) {
	key := service.FormatUUID(arg.LeadID)
	l, ok := s.leads[key]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return nil, nil
	}
	return leadEventRows(s.events[key]), nil
}

func (s *fakeBookingStore) CreateAuditLog(_ context.Context, arg sqlc.CreateAuditLogParams) (sqlc.AuditLog, error) {
	if s.failAuditLog {
		return sqlc.AuditLog{}, errors.New("simulated audit_log failure")
	}
	row := sqlc.AuditLog{
		ID:             pgtype.UUID{Bytes: [16]byte{0, 0, 0, 0, 0, 0, 0x40, 0, 0x80, 0, 0, 0, 0, 0, 0x88, byte(len(s.auditLogs) + 1)}, Valid: true},
		OrganizationID: arg.OrganizationID,
		UserID:         arg.UserID,
		Action:         arg.Action,
		EntityType:     arg.EntityType,
		EntityID:       arg.EntityID,
		CreatedAt:      pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}
	s.auditLogs = append(s.auditLogs, row)
	return row, nil
}

type stubMiddlelayerClient struct {
	bookCalls     int
	cancelCalls   int
	readCalls     int
	lastReq       middlelayer.BookRequest
	lastCancelReq middlelayer.CancelRequest
	bookResp      middlelayer.BookResponse
	bookErr       error
	cancelResp    middlelayer.CancelResponse
	cancelErr     error
}

func (c *stubMiddlelayerClient) GetCatalog(context.Context, middlelayer.CatalogFilter) (middlelayer.CatalogResponse, error) {
	c.readCalls++
	return middlelayer.CatalogResponse{Timezone: middlelayer.TimezoneAlmaty}, nil
}

func (c *stubMiddlelayerClient) GetAvailability(context.Context, middlelayer.AvailabilityRequest) (middlelayer.AvailabilityResponse, error) {
	return middlelayer.AvailabilityResponse{Timezone: middlelayer.TimezoneAlmaty}, nil
}

func (c *stubMiddlelayerClient) GetSlots(context.Context, string, string) (middlelayer.SlotsResponse, error) {
	c.readCalls++
	return middlelayer.SlotsResponse{Timezone: middlelayer.TimezoneAlmaty}, nil
}

func (c *stubMiddlelayerClient) Book(_ context.Context, req middlelayer.BookRequest) (middlelayer.BookResponse, error) {
	c.bookCalls++
	c.lastReq = req
	return c.bookResp, c.bookErr
}

func (c *stubMiddlelayerClient) Cancel(_ context.Context, req middlelayer.CancelRequest) (middlelayer.CancelResponse, error) {
	c.cancelCalls++
	c.lastCancelReq = req
	if c.cancelErr != nil {
		return middlelayer.CancelResponse{}, c.cancelErr
	}
	resp := c.cancelResp
	if !resp.OK && resp.Status == "" {
		resp = middlelayer.CancelResponse{OK: true, AppointmentID: req.AppointmentID, Status: "cancelled"}
	}
	return resp, nil
}

func (c *stubMiddlelayerClient) GetAppointments(context.Context, string) (middlelayer.AppointmentsResponse, error) {
	return middlelayer.AppointmentsResponse{Timezone: middlelayer.TimezoneAlmaty}, nil
}

// rakhatOnly binds client to the "rakhat" clinic only (every other organization is not configured).
func rakhatOnly(client middlelayer.MiddlelayerClient) middlelayer.ClientRegistry {
	return middlelayer.NewStaticRegistry(map[string]middlelayer.MiddlelayerClient{"rakhat": client})
}

func mustUUID(t *testing.T, s string) pgtype.UUID {
	t.Helper()
	u, err := service.ParseUUID(s)
	if err != nil {
		t.Fatalf("ParseUUID(%q): %v", s, err)
	}
	return u
}

func TestBookingService_BookLead(t *testing.T) {
	rakhatOp := service.Principal{
		UserID:         mustUUID(t, "00000000-0000-4000-8000-000000000101"),
		OrganizationID: "rakhat",
		Role:           service.RoleClinicOperator,
	}
	supportUser := service.Principal{
		UserID:         mustUUID(t, "00000000-0000-4000-8000-000000000105"),
		OrganizationID: "topmd_internal",
		Role:           service.RoleTopMDSupport,
	}
	teamUser := service.Principal{
		UserID:         mustUUID(t, "00000000-0000-4000-8000-000000000104"),
		OrganizationID: "topmd_internal",
		Role:           service.RoleTopMDTeam,
	}

	rakhatLeadID := mustUUID(t, "00000000-0000-4000-8000-000000000401")
	nddaLeadID := mustUUID(t, "00000000-0000-4000-8000-000000000411")

	t.Run("success saves external_ref, marks done, writes lead_events and audit_logs without PII in logs", func(t *testing.T) {
		store := newFakeBookingStore(t)
		fixtures := middlelayer.NewFixturesClient()
		var logBuf bytes.Buffer
		svc := service.NewBookingService(store, store, rakhatOnly(fixtures), slog.New(slog.NewJSONHandler(&logBuf, nil)))

		res, err := svc.BookLead(context.Background(), rakhatOp, rakhatLeadID, service.BookLeadInput{
			DoctorID: "doc-therapist-01",
			Date:     "2026-12-06",
			Time:     "10:00",
			Comment:  "Утренний приём",
		})
		if err != nil {
			t.Fatalf("BookLead failed: %v", err)
		}
		if res.Lead.Status != service.LeadStatusDone {
			t.Fatalf("expected status done, got %s", res.Lead.Status)
		}
		if res.Lead.ExternalRef == nil || *res.Lead.ExternalRef == "" {
			t.Fatalf("expected external_ref to be persisted")
		}
		if len(res.Lead.Timeline) != 2 || res.Lead.Timeline[1].Kind != "Запись в 1С" {
			t.Fatalf("expected timeline event 'Запись в 1С', got %+v", res.Lead.Timeline)
		}
		if len(store.auditLogs) != 1 || store.auditLogs[0].Action != service.ActionLeadBook1C {
			t.Fatalf("expected audit_log with action %s, got %+v", service.ActionLeadBook1C, store.auditLogs)
		}
		if res.AuditLog.Action != service.ActionLeadBook1C {
			t.Fatalf("expected AuditLog DTO action %s, got %s", service.ActionLeadBook1C, res.AuditLog.Action)
		}
		if strings.Contains(logBuf.String(), "+77015550134") || strings.Contains(logBuf.String(), "Нурланова") {
			t.Fatalf("PII leaked into logs: %s", logBuf.String())
		}
	})

	t.Run("tenant isolation blocks booking foreign clinic lead before calling 1C", func(t *testing.T) {
		store := newFakeBookingStore(t)
		stub := &stubMiddlelayerClient{}
		svc := service.NewBookingService(store, store, rakhatOnly(stub), nil)

		_, err := svc.BookLead(context.Background(), rakhatOp, nddaLeadID, service.BookLeadInput{
			DoctorID: "doc-therapist-01",
			Date:     "2026-12-06",
			Time:     "10:00",
		})
		if !errors.Is(err, service.ErrNotFound) {
			t.Fatalf("expected ErrNotFound for foreign lead, got %v", err)
		}
		if stub.bookCalls != 0 {
			t.Fatalf("expected 0 middlelayer calls on tenant violation, got %d", stub.bookCalls)
		}
	})

	t.Run("RBAC blocks non-clinic roles from catalog, slots, and booking", func(t *testing.T) {
		store := newFakeBookingStore(t)
		svc := service.NewBookingService(store, store, middlelayer.NewFixturesRegistry(), nil)

		for _, p := range []service.Principal{supportUser, teamUser} {
			if _, err := svc.GetCatalog(context.Background(), p, middlelayer.CatalogFilter{}); !errors.Is(err, service.ErrForbidden) {
				t.Fatalf("GetCatalog for %s: expected ErrForbidden, got %v", p.Role, err)
			}
			if _, err := svc.GetSlots(context.Background(), p, "doc-therapist-01", "2026-12-06"); !errors.Is(err, service.ErrForbidden) {
				t.Fatalf("GetSlots for %s: expected ErrForbidden, got %v", p.Role, err)
			}
			if _, err := svc.BookLead(context.Background(), p, rakhatLeadID, service.BookLeadInput{
				DoctorID: "doc-therapist-01",
				Date:     "2026-12-06",
				Time:     "10:00",
			}); !errors.Is(err, service.ErrForbidden) {
				t.Fatalf("BookLead for %s: expected ErrForbidden, got %v", p.Role, err)
			}
		}
	})

	t.Run("upstream errors leave lead status unchanged and do not write audit_logs", func(t *testing.T) {
		cases := []struct {
			name    string
			bookErr error
			wantErr error
		}{
			{
				name:    "slot taken ok:false",
				bookErr: &middlelayer.APIError{Err: middlelayer.ErrBookingRejected, StatusCode: 200, Code: "slot_taken", Message: "Время заняли"},
				wantErr: middlelayer.ErrBookingRejected,
			},
			{
				name:    "503 warming",
				bookErr: &middlelayer.APIError{Err: middlelayer.ErrWarming, StatusCode: 503, Code: "warming", Warming: true},
				wantErr: middlelayer.ErrWarming,
			},
			{
				name:    "book timeout no retry",
				bookErr: &middlelayer.APIError{Err: middlelayer.ErrBookTimeoutUncertain, StatusCode: 504, Code: "book_timeout_uncertain"},
				wantErr: middlelayer.ErrBookTimeoutUncertain,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				store := newFakeBookingStore(t)
				stub := &stubMiddlelayerClient{bookErr: tc.bookErr}
				svc := service.NewBookingService(store, store, rakhatOnly(stub), nil)

				_, err := svc.BookLead(context.Background(), rakhatOp, rakhatLeadID, service.BookLeadInput{
					DoctorID: "doc-therapist-01",
					Date:     "2026-12-06",
					Time:     "10:00",
				})
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("expected %v, got %v", tc.wantErr, err)
				}
				if stub.bookCalls != 1 {
					t.Fatalf("expected strictly 1 book call, got %d", stub.bookCalls)
				}
				if store.leads[service.FormatUUID(rakhatLeadID)].Status != service.LeadStatusNew {
					t.Fatalf("lead status must remain new on booking failure")
				}
				if len(store.auditLogs) != 0 {
					t.Fatalf("expected 0 audit_logs on booking failure, got %d", len(store.auditLogs))
				}
			})
		}
	})

	t.Run("rolls back lead update when audit_log write fails inside tx", func(t *testing.T) {
		store := newFakeBookingStore(t)
		store.failAuditLog = true
		svc := service.NewBookingService(store, store, rakhatOnly(middlelayer.NewFixturesClient()), nil)

		_, err := svc.BookLead(context.Background(), rakhatOp, rakhatLeadID, service.BookLeadInput{
			DoctorID: "doc-therapist-01",
			Date:     "2026-12-06",
			Time:     "10:00",
		})
		if err == nil {
			t.Fatalf("expected tx failure when CreateAuditLog fails")
		}
		if store.leads[service.FormatUUID(rakhatLeadID)].Status != service.LeadStatusNew {
			t.Fatalf("expected lead status to remain new after rollback")
		}
	})

	t.Run("blocks duplicate 1C booking when external_ref is already set without calling 1C", func(t *testing.T) {
		for _, status := range []string{service.LeadStatusDone, service.LeadStatusWork} {
			t.Run("status="+status, func(t *testing.T) {
				store := newFakeBookingStore(t)
				existingRef := "1c-rakhat-20261206-9999"
				lead := store.leads[service.FormatUUID(rakhatLeadID)]
				lead.Status = status
				lead.ExternalRef = &existingRef
				store.leads[service.FormatUUID(rakhatLeadID)] = lead

				stub := &stubMiddlelayerClient{}
				svc := service.NewBookingService(store, store, rakhatOnly(stub), nil)

				_, err := svc.BookLead(context.Background(), rakhatOp, rakhatLeadID, service.BookLeadInput{
					DoctorID: "doc-therapist-01",
					Date:     "2026-12-06",
					Time:     "10:00",
				})
				if !errors.Is(err, service.ErrAlreadyBooked) {
					t.Fatalf("expected ErrAlreadyBooked, got %v", err)
				}
				if stub.bookCalls != 0 {
					t.Fatalf("expected 0 middlelayer calls on duplicate booking, got %d", stub.bookCalls)
				}
				if len(store.auditLogs) != 0 {
					t.Fatalf("expected 0 audit logs on duplicate booking, got %d", len(store.auditLogs))
				}
			})
		}
	})
}

func TestBookingService_CancelAndReschedule(t *testing.T) {
	rakhatOp := service.Principal{
		UserID:         mustUUID(t, "00000000-0000-4000-8000-000000000101"),
		OrganizationID: "rakhat",
		Role:           service.RoleClinicOperator,
	}
	nddaOp := service.Principal{
		UserID:         mustUUID(t, "00000000-0000-4000-8000-000000000103"),
		OrganizationID: "ndda",
		Role:           service.RoleClinicOperator,
	}
	supportUser := service.Principal{
		UserID:         mustUUID(t, "00000000-0000-4000-8000-000000000105"),
		OrganizationID: "topmd_internal",
		Role:           service.RoleTopMDSupport,
	}
	teamUser := service.Principal{
		UserID:         mustUUID(t, "00000000-0000-4000-8000-000000000104"),
		OrganizationID: "topmd_internal",
		Role:           service.RoleTopMDTeam,
	}
	rakhatLeadID := mustUUID(t, "00000000-0000-4000-8000-000000000401")
	nddaLeadID := mustUUID(t, "00000000-0000-4000-8000-000000000411")

	t.Run("cancel clears external_ref, transitions done to work/target, logs event & audit without PII, and allows re-booking", func(t *testing.T) {
		store := newFakeBookingStore(t)
		fixtures := middlelayer.NewFixturesClient()
		var logBuf bytes.Buffer
		svc := service.NewBookingService(store, store, rakhatOnly(fixtures), slog.New(slog.NewJSONHandler(&logBuf, nil)))

		booked, err := svc.BookLead(context.Background(), rakhatOp, rakhatLeadID, service.BookLeadInput{
			DoctorID: "doc-therapist-01",
			Date:     "2026-12-06",
			Time:     "10:00",
		})
		if err != nil {
			t.Fatalf("initial BookLead: %v", err)
		}
		oldRef := *booked.Lead.ExternalRef

		cancelled, err := svc.CancelBooking(context.Background(), rakhatOp, rakhatLeadID, service.CancelBookingInput{
			Reason:       "Ошибочно выбрали врача",
			TargetStatus: service.LeadStatusCB,
		})
		if err != nil {
			t.Fatalf("CancelBooking: %v", err)
		}
		if cancelled.Lead.Status != service.LeadStatusCB {
			t.Fatalf("expected status cb, got %s", cancelled.Lead.Status)
		}
		if cancelled.Lead.ExternalRef != nil {
			t.Fatalf("expected external_ref cleared, got %v", *cancelled.Lead.ExternalRef)
		}
		if cancelled.CancelledExternalRef != oldRef {
			t.Fatalf("expected cancelled_external_ref %q, got %q", oldRef, cancelled.CancelledExternalRef)
		}
		if cancelled.AuditLog.Action != service.ActionLeadCancel1C {
			t.Fatalf("expected audit action %s, got %s", service.ActionLeadCancel1C, cancelled.AuditLog.Action)
		}
		lastEvent := cancelled.Lead.Timeline[len(cancelled.Lead.Timeline)-1]
		if lastEvent.Kind != "Отмена записи в 1С" || !strings.Contains(lastEvent.Body, oldRef) {
			t.Fatalf("unexpected cancel timeline event: %+v", lastEvent)
		}
		if strings.Contains(logBuf.String(), "+77015550134") || strings.Contains(logBuf.String(), "Нурланова") {
			t.Fatalf("PII leaked into logs: %s", logBuf.String())
		}

		// After cancel, the old slot is freed and re-booking succeeds.
		rebooked, err := svc.BookLead(context.Background(), rakhatOp, rakhatLeadID, service.BookLeadInput{
			DoctorID: "doc-therapist-01",
			Date:     "2026-12-06",
			Time:     "10:00",
		})
		if err != nil {
			t.Fatalf("re-booking after cancel failed: %v", err)
		}
		if rebooked.Lead.ExternalRef == nil || *rebooked.Lead.ExternalRef == oldRef {
			t.Fatalf("expected new external_ref after cancel+rebook, got %v", rebooked.Lead.ExternalRef)
		}
	})

	t.Run("reschedule cancels old appointment and books new slot with distinct idempotencyKeys", func(t *testing.T) {
		store := newFakeBookingStore(t)
		stub := &stubMiddlelayerClient{
			bookResp: middlelayer.BookResponse{
				OK:            true,
				AppointmentID: "1c-rakhat-new-2",
				ExternalRef:   "1c-rakhat-new-2",
				DoctorID:      "doc-cardio-01",
				DoctorName:    "Нургалиев Кайрат Болатович",
				BranchName:    "Жетысу",
				Date:          "2026-12-07",
				Time:          "11:00",
			},
		}
		oldRef := "1c-rakhat-old-1"
		lead := store.leads[service.FormatUUID(rakhatLeadID)]
		lead.Status = service.LeadStatusDone
		lead.ExternalRef = &oldRef
		store.leads[service.FormatUUID(rakhatLeadID)] = lead

		var logBuf bytes.Buffer
		svc := service.NewBookingService(store, store, rakhatOnly(stub), slog.New(slog.NewJSONHandler(&logBuf, nil)))

		res, err := svc.RescheduleBooking(context.Background(), rakhatOp, rakhatLeadID, service.RescheduleBookingInput{
			DoctorID: "doc-cardio-01",
			Date:     "2026-12-07",
			Time:     "11:00",
			Reason:   "Пациент попросил перенести на завтра",
		})
		if err != nil {
			t.Fatalf("RescheduleBooking: %v", err)
		}
		if stub.cancelCalls != 1 || stub.bookCalls != 1 {
			t.Fatalf("expected 1 cancel and 1 book call, got cancel=%d book=%d", stub.cancelCalls, stub.bookCalls)
		}
		if stub.lastCancelReq.AppointmentID != oldRef {
			t.Fatalf("expected cancel of %q, got %q", oldRef, stub.lastCancelReq.AppointmentID)
		}
		if stub.lastCancelReq.IdempotencyKey == "" || stub.lastReq.IdempotencyKey == "" {
			t.Fatalf("both cancel and book must pass non-empty idempotencyKey")
		}
		if stub.lastCancelReq.IdempotencyKey == stub.lastReq.IdempotencyKey {
			t.Fatalf("cancel and book must use distinct idempotencyKeys: %q", stub.lastReq.IdempotencyKey)
		}
		if res.PreviousExternalRef != oldRef || res.Lead.ExternalRef == nil || *res.Lead.ExternalRef != "1c-rakhat-new-2" {
			t.Fatalf("unexpected external_ref transition: prev=%q new=%v", res.PreviousExternalRef, res.Lead.ExternalRef)
		}
		if res.Lead.Status != service.LeadStatusDone {
			t.Fatalf("expected status done after reschedule, got %s", res.Lead.Status)
		}
		if res.AuditLog.Action != service.ActionLeadReschedule1C {
			t.Fatalf("expected audit action %s, got %s", service.ActionLeadReschedule1C, res.AuditLog.Action)
		}
		lastEvent := res.Lead.Timeline[len(res.Lead.Timeline)-1]
		if lastEvent.Kind != "Перенос записи в 1С" || !strings.Contains(lastEvent.Body, oldRef) || !strings.Contains(lastEvent.Body, "1c-rakhat-new-2") {
			t.Fatalf("unexpected reschedule timeline event: %+v", lastEvent)
		}
		if strings.Contains(logBuf.String(), "+77015550134") || strings.Contains(logBuf.String(), "Нурланова") {
			t.Fatalf("PII leaked into logs: %s", logBuf.String())
		}
	})

	t.Run("reschedule partial failure persists cancellation truthfully and does not retry Book", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			bookErr error
			wantErr error
		}{
			{
				name:    "new slot taken",
				bookErr: &middlelayer.APIError{Err: middlelayer.ErrBookingRejected, StatusCode: 200, Code: "slot_taken", Message: "Время занято"},
				wantErr: middlelayer.ErrBookingRejected,
			},
			{
				name:    "book timeout uncertain",
				bookErr: &middlelayer.APIError{Err: middlelayer.ErrBookTimeoutUncertain, StatusCode: 504, Code: "book_timeout_uncertain"},
				wantErr: middlelayer.ErrBookTimeoutUncertain,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				store := newFakeBookingStore(t)
				oldRef := "1c-rakhat-old-partial"
				lead := store.leads[service.FormatUUID(rakhatLeadID)]
				lead.Status = service.LeadStatusDone
				lead.ExternalRef = &oldRef
				store.leads[service.FormatUUID(rakhatLeadID)] = lead

				stub := &stubMiddlelayerClient{bookErr: tc.bookErr}
				svc := service.NewBookingService(store, store, rakhatOnly(stub), nil)

				_, err := svc.RescheduleBooking(context.Background(), rakhatOp, rakhatLeadID, service.RescheduleBookingInput{
					DoctorID: "doc-cardio-01",
					Date:     "2026-12-07",
					Time:     "11:00",
				})
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("expected wrapped %v, got %v", tc.wantErr, err)
				}
				var partialErr *service.ReschedulePartialError
				if !errors.As(err, &partialErr) || partialErr.CancelledExternalRef != oldRef {
					t.Fatalf("expected ReschedulePartialError with %q, got %v", oldRef, err)
				}
				if stub.cancelCalls != 1 || stub.bookCalls != 1 {
					t.Fatalf("expected 1 cancel and strictly 1 book call (no retry), got cancel=%d book=%d", stub.cancelCalls, stub.bookCalls)
				}
				updatedLead := store.leads[service.FormatUUID(rakhatLeadID)]
				if updatedLead.ExternalRef != nil {
					t.Fatalf("expected external_ref cleared after partial reschedule, got %v", *updatedLead.ExternalRef)
				}
				if updatedLead.Status != service.LeadStatusWork {
					t.Fatalf("expected status work after partial reschedule, got %s", updatedLead.Status)
				}
				if len(store.auditLogs) != 1 || store.auditLogs[0].Action != service.ActionLeadCancel1C {
					t.Fatalf("expected lead.cancel_1c audit log after partial reschedule, got %+v", store.auditLogs)
				}
			})
		}
	})

	t.Run("reschedule cancel failure aborts before Book and leaves lead unchanged", func(t *testing.T) {
		store := newFakeBookingStore(t)
		oldRef := "1c-rakhat-keep"
		lead := store.leads[service.FormatUUID(rakhatLeadID)]
		lead.Status = service.LeadStatusDone
		lead.ExternalRef = &oldRef
		store.leads[service.FormatUUID(rakhatLeadID)] = lead

		stub := &stubMiddlelayerClient{cancelErr: middlelayer.ErrUpstreamUnavailable}
		svc := service.NewBookingService(store, store, rakhatOnly(stub), nil)

		_, err := svc.RescheduleBooking(context.Background(), rakhatOp, rakhatLeadID, service.RescheduleBookingInput{
			DoctorID: "doc-cardio-01",
			Date:     "2026-12-07",
			Time:     "11:00",
		})
		if !errors.Is(err, middlelayer.ErrUpstreamUnavailable) {
			t.Fatalf("expected ErrUpstreamUnavailable, got %v", err)
		}
		if stub.cancelCalls != 1 || stub.bookCalls != 0 {
			t.Fatalf("expected 1 cancel and 0 book calls, got cancel=%d book=%d", stub.cancelCalls, stub.bookCalls)
		}
		if got := store.leads[service.FormatUUID(rakhatLeadID)].ExternalRef; got == nil || *got != oldRef {
			t.Fatalf("lead external_ref must stay unchanged when cancel fails")
		}
	})

	t.Run("guards: no active booking, invalid target status, tenant isolation, RBAC, unconfigured clinic", func(t *testing.T) {
		store := newFakeBookingStore(t)
		stub := &stubMiddlelayerClient{}
		svc := service.NewBookingService(store, store, rakhatOnly(stub), nil)

		// Lead without external_ref -> ErrNoActiveBooking
		if _, err := svc.CancelBooking(context.Background(), rakhatOp, rakhatLeadID, service.CancelBookingInput{}); !errors.Is(err, service.ErrNoActiveBooking) {
			t.Fatalf("CancelBooking without external_ref: expected ErrNoActiveBooking, got %v", err)
		}
		if _, err := svc.RescheduleBooking(context.Background(), rakhatOp, rakhatLeadID, service.RescheduleBookingInput{
			DoctorID: "doc-therapist-01", Date: "2026-12-07", Time: "10:00",
		}); !errors.Is(err, service.ErrNoActiveBooking) {
			t.Fatalf("RescheduleBooking without external_ref: expected ErrNoActiveBooking, got %v", err)
		}

		// target_status=done on cancel -> ErrBadRequest
		if _, err := svc.CancelBooking(context.Background(), rakhatOp, rakhatLeadID, service.CancelBookingInput{TargetStatus: service.LeadStatusDone}); !errors.Is(err, service.ErrBadRequest) {
			t.Fatalf("CancelBooking target_status=done: expected ErrBadRequest, got %v", err)
		}

		// Tenant isolation: rakhat operator on ndda lead -> ErrNotFound
		if _, err := svc.CancelBooking(context.Background(), rakhatOp, nddaLeadID, service.CancelBookingInput{}); !errors.Is(err, service.ErrNotFound) {
			t.Fatalf("CancelBooking foreign lead: expected ErrNotFound, got %v", err)
		}
		if _, err := svc.RescheduleBooking(context.Background(), rakhatOp, nddaLeadID, service.RescheduleBookingInput{
			DoctorID: "doc-therapist-01", Date: "2026-12-07", Time: "10:00",
		}); !errors.Is(err, service.ErrNotFound) {
			t.Fatalf("RescheduleBooking foreign lead: expected ErrNotFound, got %v", err)
		}

		// RBAC: support & team -> ErrForbidden
		for _, p := range []service.Principal{supportUser, teamUser} {
			if _, err := svc.CancelBooking(context.Background(), p, rakhatLeadID, service.CancelBookingInput{}); !errors.Is(err, service.ErrForbidden) {
				t.Fatalf("CancelBooking for %s: expected ErrForbidden, got %v", p.Role, err)
			}
			if _, err := svc.RescheduleBooking(context.Background(), p, rakhatLeadID, service.RescheduleBookingInput{
				DoctorID: "doc-therapist-01", Date: "2026-12-07", Time: "10:00",
			}); !errors.Is(err, service.ErrForbidden) {
				t.Fatalf("RescheduleBooking for %s: expected ErrForbidden, got %v", p.Role, err)
			}
		}

		// Unconfigured clinic -> ErrIntegrationNotConfigured
		if _, err := svc.CancelBooking(context.Background(), nddaOp, nddaLeadID, service.CancelBookingInput{}); !errors.Is(err, middlelayer.ErrIntegrationNotConfigured) {
			t.Fatalf("CancelBooking unconfigured clinic: expected ErrIntegrationNotConfigured, got %v", err)
		}
		if _, err := svc.RescheduleBooking(context.Background(), nddaOp, nddaLeadID, service.RescheduleBookingInput{
			DoctorID: "ndda-doc-neuro-01", Date: "2026-12-07", Time: "10:00",
		}); !errors.Is(err, middlelayer.ErrIntegrationNotConfigured) {
			t.Fatalf("RescheduleBooking unconfigured clinic: expected ErrIntegrationNotConfigured, got %v", err)
		}

		if stub.cancelCalls != 0 || stub.bookCalls != 0 {
			t.Fatalf("expected 0 middlelayer calls on guard rejections, got cancel=%d book=%d", stub.cancelCalls, stub.bookCalls)
		}
	})
}

func TestBookingService_PerOrgMiddlelayerRouting(t *testing.T) {
	rakhatOp := service.Principal{
		UserID:         mustUUID(t, "00000000-0000-4000-8000-000000000101"),
		OrganizationID: "rakhat",
		Role:           service.RoleClinicOperator,
	}
	nddaOp := service.Principal{
		UserID:         mustUUID(t, "00000000-0000-4000-8000-000000000103"),
		OrganizationID: "ndda",
		Role:           service.RoleClinicOperator,
	}
	rakhatLeadID := mustUUID(t, "00000000-0000-4000-8000-000000000401")
	nddaLeadID := mustUUID(t, "00000000-0000-4000-8000-000000000411")

	t.Run("each clinic is routed only to its own middlelayer client", func(t *testing.T) {
		cases := []struct {
			name      string
			principal service.Principal
			leadID    pgtype.UUID
			wantOrg   string
		}{
			{name: "rakhat operator", principal: rakhatOp, leadID: rakhatLeadID, wantOrg: "rakhat"},
			{name: "ndda operator", principal: nddaOp, leadID: nddaLeadID, wantOrg: "ndda"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				store := newFakeBookingStore(t)
				stubs := map[string]*stubMiddlelayerClient{
					"rakhat": {bookResp: middlelayer.BookResponse{OK: true, AppointmentID: "1c-rakhat-1"}},
					"ndda":   {bookResp: middlelayer.BookResponse{OK: true, AppointmentID: "1c-ndda-1"}},
				}
				registry := middlelayer.NewStaticRegistry(map[string]middlelayer.MiddlelayerClient{
					"rakhat": stubs["rakhat"],
					"ndda":   stubs["ndda"],
				})
				svc := service.NewBookingService(store, store, registry, nil)

				if _, err := svc.GetCatalog(context.Background(), tc.principal, middlelayer.CatalogFilter{}); err != nil {
					t.Fatalf("GetCatalog: %v", err)
				}
				if _, err := svc.GetSlots(context.Background(), tc.principal, "doc-any", "2026-12-06"); err != nil {
					t.Fatalf("GetSlots: %v", err)
				}
				res, err := svc.BookLead(context.Background(), tc.principal, tc.leadID, service.BookLeadInput{
					DoctorID: "doc-any",
					Date:     "2026-12-06",
					Time:     "10:00",
				})
				if err != nil {
					t.Fatalf("BookLead: %v", err)
				}

				for org, stub := range stubs {
					wantCalls := 0
					if org == tc.wantOrg {
						wantCalls = 1
					}
					if stub.bookCalls != wantCalls || stub.readCalls != 2*wantCalls {
						t.Fatalf("org %s: expected book=%d read=%d calls, got book=%d read=%d",
							org, wantCalls, 2*wantCalls, stub.bookCalls, stub.readCalls)
					}
				}
				if got := stubs[tc.wantOrg].lastReq.OrganizationID; got != tc.wantOrg {
					t.Fatalf("expected BookRequest.OrganizationID %q, got %q", tc.wantOrg, got)
				}
				if !strings.HasPrefix(stubs[tc.wantOrg].lastReq.IdempotencyKey, "crm:"+tc.wantOrg+":") {
					t.Fatalf("idempotencyKey must be bound to %s, got %q", tc.wantOrg, stubs[tc.wantOrg].lastReq.IdempotencyKey)
				}
				if res.Lead.ExternalRef == nil || *res.Lead.ExternalRef != "1c-"+tc.wantOrg+"-1" {
					t.Fatalf("expected external_ref from %s middlelayer, got %v", tc.wantOrg, res.Lead.ExternalRef)
				}
			})
		}
	})

	t.Run("clinic without 1C integration fails closed without calling any middlelayer", func(t *testing.T) {
		store := newFakeBookingStore(t)
		rakhatStub := &stubMiddlelayerClient{}
		svc := service.NewBookingService(store, store, rakhatOnly(rakhatStub), nil)

		if _, err := svc.GetCatalog(context.Background(), nddaOp, middlelayer.CatalogFilter{}); !errors.Is(err, middlelayer.ErrIntegrationNotConfigured) {
			t.Fatalf("GetCatalog: expected ErrIntegrationNotConfigured, got %v", err)
		}
		if _, err := svc.GetSlots(context.Background(), nddaOp, "doc-therapist-01", "2026-12-06"); !errors.Is(err, middlelayer.ErrIntegrationNotConfigured) {
			t.Fatalf("GetSlots: expected ErrIntegrationNotConfigured, got %v", err)
		}
		if _, err := svc.BookLead(context.Background(), nddaOp, nddaLeadID, service.BookLeadInput{
			DoctorID: "doc-therapist-01",
			Date:     "2026-12-06",
			Time:     "10:00",
		}); !errors.Is(err, middlelayer.ErrIntegrationNotConfigured) {
			t.Fatalf("BookLead: expected ErrIntegrationNotConfigured, got %v", err)
		}

		if rakhatStub.bookCalls != 0 || rakhatStub.readCalls != 0 {
			t.Fatalf("ndda must never reach rakhat middlelayer: book=%d read=%d", rakhatStub.bookCalls, rakhatStub.readCalls)
		}
		if store.leads[service.FormatUUID(nddaLeadID)].Status != service.LeadStatusNew {
			t.Fatalf("ndda lead must remain unchanged")
		}
		if len(store.auditLogs) != 0 {
			t.Fatalf("expected 0 audit_logs, got %d", len(store.auditLogs))
		}
	})
}

// leadEventRows adapts stored fake events to the ListLeadEventsByLead row type (CRM-19 actor_name).
func leadEventRows(evs []sqlc.LeadEvent) []sqlc.ListLeadEventsByLeadRow {
	out := make([]sqlc.ListLeadEventsByLeadRow, 0, len(evs))
	for _, e := range evs {
		out = append(out, sqlc.ListLeadEventsByLeadRow{
			ID: e.ID, LeadID: e.LeadID, ActorType: e.ActorType, ActorID: e.ActorID,
			Kind: e.Kind, Body: e.Body, Metadata: e.Metadata, CreatedAt: e.CreatedAt,
		})
	}
	return out
}
