package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
	httpapi "github.com/TopMDHealth/topmd-crm/backend/internal/http"
	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

type fakeLeadStore struct {
	*fakeSecurityStore
	leadMu  sync.Mutex
	leads   map[string]sqlc.Lead
	events  map[string][]sqlc.LeadEvent
	leadSeq int
	now     time.Time
	// dialogs backs CRM-19 «Создать заявку» from a dialog.
	dialogs map[string]sqlc.Dialog
}

func newFakeLeadStore(t *testing.T) *fakeLeadStore {
	t.Helper()
	base := newFakeSecurityStore(t)
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

	s := &fakeLeadStore{
		fakeSecurityStore: base,
		leads:             make(map[string]sqlc.Lead),
		events:            make(map[string][]sqlc.LeadEvent),
		now:               now,
		dialogs:           make(map[string]sqlc.Dialog),
	}

	addLead := func(id, code, orgID, contactID, channel, leadType, status, need, summary string, amount int32, age time.Duration) {
		created := pgtype.Timestamptz{Time: now.Add(-age), Valid: true}
		l := sqlc.Lead{
			ID:             mustTestUUID(t, id),
			Code:           code,
			OrganizationID: orgID,
			ContactID:      mustTestUUID(t, contactID),
			Channel:        channel,
			LeadType:       leadType,
			Status:         status,
			Need:           need,
			AiSummary:      summary,
			AmountKzt:      amount,
			AssigneeLabel:  "Бот",
			CreatedAt:      created,
			UpdatedAt:      created,
		}
		s.leads[id] = l
		s.events[id] = []sqlc.LeadEvent{
			{
				ID:        mustTestUUID(t, fmt.Sprintf("00000000-0000-4000-8000-%012d", 6000+len(s.leads))),
				LeadID:    l.ID,
				ActorType: service.ActorTypeBot,
				Kind:      "Звонок голосового агента",
				Body:      "Первичное обращение",
				Metadata:  []byte(`{}`),
				CreatedAt: created,
			},
		}
	}

	// Rakhat leads: new (15000) + work (18000) + done (20000) -> in_work = 2 / 33000 KZT
	addLead("00000000-0000-4000-8000-000000000401", "L-1041", "rakhat", "00000000-0000-4000-8000-000000000301",
		"voice", "Ночной перезвон", "new", "Приём терапевта (Жетысу)", "Температура 37.8", 15000, 90*time.Minute)
	addLead("00000000-0000-4000-8000-000000000402", "L-1040", "rakhat", "00000000-0000-4000-8000-000000000302",
		"ig", "Запись", "work", "Консультация дерматолога", "Запрос из Instagram @aru_k", 18000, 120*time.Minute)
	addLead("00000000-0000-4000-8000-000000000403", "L-1039", "rakhat", "00000000-0000-4000-8000-000000000301",
		"wa", "Запись", "done", "Чек-ап", "Записан в 1С", 20000, 240*time.Minute)

	// NDDA lead (tenant isolation target)
	addLead("00000000-0000-4000-8000-000000000411", "L-1026", "ndda", "00000000-0000-4000-8000-000000000311",
		"wa", "Запись", "new", "Запись в NDDA", "Запрос NDDA", 12000, 30*time.Minute)

	// NDDA locked org (support_access = false)
	addLead("00000000-0000-4000-8000-000000000412", "L-1025", "ndda_locked", "00000000-0000-4000-8000-000000000312",
		"voice", "Запись", "new", "Секретный запрос", "Скрыто от поддержки", 5000, 20*time.Minute)

	return s
}

func (s *fakeLeadStore) RunInTx(_ context.Context, fn func(txStore service.LeadStore) error) error {
	return fn(s)
}

func (s *fakeLeadStore) nextUUID() pgtype.UUID {
	s.leadSeq++
	var u pgtype.UUID
	_ = u.Scan(fmt.Sprintf("00000000-0000-4000-8000-%012d", 7000+s.leadSeq))
	return u
}

func (s *fakeLeadStore) UpsertContactByPhone(_ context.Context, arg sqlc.UpsertContactByPhoneParams) (sqlc.Contact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, c := range s.contacts {
		if c.OrganizationID == arg.OrganizationID && c.Phone != nil && arg.Phone != nil && *c.Phone == *arg.Phone {
			if arg.DisplayName != "" {
				c.DisplayName = arg.DisplayName
			}
			s.contacts[id] = c
			return c, nil
		}
	}
	c := sqlc.Contact{
		ID:             s.nextUUID(),
		OrganizationID: arg.OrganizationID,
		DisplayName:    arg.DisplayName,
		Phone:          arg.Phone,
		IgUsername:     arg.IgUsername,
		Language:       arg.Language,
		LastFilial:     arg.LastFilial,
		CreatedAt:      pgtype.Timestamptz{Time: s.now, Valid: true},
	}
	s.contacts[service.FormatUUID(c.ID)] = c
	return c, nil
}

func (s *fakeLeadStore) UpsertContactByIGUsername(_ context.Context, arg sqlc.UpsertContactByIGUsernameParams) (sqlc.Contact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, c := range s.contacts {
		if c.OrganizationID == arg.OrganizationID && c.IgUsername != nil && arg.IgUsername != nil && *c.IgUsername == *arg.IgUsername {
			if arg.DisplayName != "" {
				c.DisplayName = arg.DisplayName
			}
			s.contacts[id] = c
			return c, nil
		}
	}
	c := sqlc.Contact{
		ID:             s.nextUUID(),
		OrganizationID: arg.OrganizationID,
		DisplayName:    arg.DisplayName,
		Phone:          arg.Phone,
		IgUsername:     arg.IgUsername,
		Language:       arg.Language,
		LastFilial:     arg.LastFilial,
		CreatedAt:      pgtype.Timestamptz{Time: s.now, Valid: true},
	}
	s.contacts[service.FormatUUID(c.ID)] = c
	return c, nil
}

func (s *fakeLeadStore) CreateContact(_ context.Context, arg sqlc.CreateContactParams) (sqlc.Contact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := sqlc.Contact{
		ID:             s.nextUUID(),
		OrganizationID: arg.OrganizationID,
		DisplayName:    arg.DisplayName,
		Phone:          arg.Phone,
		IgUsername:     arg.IgUsername,
		Language:       arg.Language,
		LastFilial:     arg.LastFilial,
		CreatedAt:      pgtype.Timestamptz{Time: s.now, Valid: true},
	}
	s.contacts[service.FormatUUID(c.ID)] = c
	return c, nil
}

func (s *fakeLeadStore) GetLeadByID(_ context.Context, arg sqlc.GetLeadByIDParams) (sqlc.Lead, error) {
	s.leadMu.Lock()
	defer s.leadMu.Unlock()
	l, ok := s.leads[service.FormatUUID(arg.ID)]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return sqlc.Lead{}, pgx.ErrNoRows
	}
	return l, nil
}

func (s *fakeLeadStore) GetLeadByCode(_ context.Context, arg sqlc.GetLeadByCodeParams) (sqlc.Lead, error) {
	s.leadMu.Lock()
	defer s.leadMu.Unlock()
	for _, l := range s.leads {
		if l.OrganizationID == arg.OrganizationID && l.Code == arg.Code {
			return l, nil
		}
	}
	return sqlc.Lead{}, pgx.ErrNoRows
}

func (s *fakeLeadStore) GetLeadWithContactByID(_ context.Context, arg sqlc.GetLeadWithContactByIDParams) (sqlc.GetLeadWithContactByIDRow, error) {
	s.leadMu.Lock()
	defer s.leadMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()

	l, ok := s.leads[service.FormatUUID(arg.ID)]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return sqlc.GetLeadWithContactByIDRow{}, pgx.ErrNoRows
	}
	c, ok := s.contacts[service.FormatUUID(l.ContactID)]
	if !ok || c.OrganizationID != arg.OrganizationID {
		return sqlc.GetLeadWithContactByIDRow{}, pgx.ErrNoRows
	}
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
		CallbackAt:         l.CallbackAt,
		RefusalReason:      l.RefusalReason,
		ContactDisplayName: c.DisplayName,
		ContactPhone:       c.Phone,
		ContactIgUsername:  c.IgUsername,
		ContactLanguage:    c.Language,
		ContactLastFilial:  c.LastFilial,
		ContactCreatedAt:   c.CreatedAt,
	}, nil
}

func (s *fakeLeadStore) ListLeadsWithContactFiltered(_ context.Context, arg sqlc.ListLeadsWithContactFilteredParams) ([]sqlc.ListLeadsWithContactFilteredRow, error) {
	s.leadMu.Lock()
	defer s.leadMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()

	q := strings.ToLower(arg.Query)
	out := make([]sqlc.ListLeadsWithContactFilteredRow, 0)
	for _, l := range s.leads {
		if l.OrganizationID != arg.OrganizationID {
			continue
		}
		if arg.Channel != "" && l.Channel != arg.Channel {
			continue
		}
		if arg.Status != "" && l.Status != arg.Status {
			continue
		}
		switch arg.AssigneeFilter {
		case "":
		case "none":
			if l.AssigneeID.Valid {
				continue
			}
		default:
			if !l.AssigneeID.Valid || service.FormatUUID(l.AssigneeID) != arg.AssigneeFilter {
				continue
			}
		}
		c, ok := s.contacts[service.FormatUUID(l.ContactID)]
		if !ok {
			continue
		}
		if q != "" {
			matched := strings.Contains(strings.ToLower(l.Code), q) ||
				strings.Contains(strings.ToLower(l.Need), q) ||
				strings.Contains(strings.ToLower(l.AiSummary), q)
			if !matched && arg.SearchPii {
				phone := ""
				if c.Phone != nil {
					phone = *c.Phone
				}
				ig := ""
				if c.IgUsername != nil {
					ig = *c.IgUsername
				}
				matched = strings.Contains(strings.ToLower(c.DisplayName), q) ||
					strings.Contains(strings.ToLower(phone), q) ||
					strings.Contains(strings.ToLower(ig), q)
			}
			if !matched {
				continue
			}
		}
		out = append(out, sqlc.ListLeadsWithContactFilteredRow{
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
			CallbackAt:         l.CallbackAt,
			RefusalReason:      l.RefusalReason,
			ContactDisplayName: c.DisplayName,
			ContactPhone:       c.Phone,
			ContactIgUsername:  c.IgUsername,
			ContactLanguage:    c.Language,
			ContactLastFilial:  c.LastFilial,
			ContactCreatedAt:   c.CreatedAt,
		})
	}
	sortHTTPLeadFilteredRows(out, arg.SortOrder)
	if arg.RowOffset > 0 {
		if int(arg.RowOffset) >= len(out) {
			return []sqlc.ListLeadsWithContactFilteredRow{}, nil
		}
		out = out[arg.RowOffset:]
	}
	if arg.RowLimit > 0 && int(arg.RowLimit) < len(out) {
		out = out[:arg.RowLimit]
	}
	return out, nil
}

func sortHTTPLeadFilteredRows(out []sqlc.ListLeadsWithContactFilteredRow, sortOrder string) {
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		switch sortOrder {
		case "old":
			if !a.CreatedAt.Time.Equal(b.CreatedAt.Time) {
				return a.CreatedAt.Time.Before(b.CreatedAt.Time)
			}
		case "updated":
			if !a.UpdatedAt.Time.Equal(b.UpdatedAt.Time) {
				return a.UpdatedAt.Time.After(b.UpdatedAt.Time)
			}
		case "amount":
			if a.AmountKzt != b.AmountKzt {
				return a.AmountKzt > b.AmountKzt
			}
		case "callback":
			if a.CallbackAt.Valid != b.CallbackAt.Valid {
				return a.CallbackAt.Valid
			}
			if a.CallbackAt.Valid && b.CallbackAt.Valid && !a.CallbackAt.Time.Equal(b.CallbackAt.Time) {
				return a.CallbackAt.Time.Before(b.CallbackAt.Time)
			}
		}
		if !a.CreatedAt.Time.Equal(b.CreatedAt.Time) {
			return a.CreatedAt.Time.After(b.CreatedAt.Time)
		}
		return service.FormatUUID(a.ID) > service.FormatUUID(b.ID)
	})
}

func (s *fakeLeadStore) AggregateLeadsFiltered(ctx context.Context, arg sqlc.AggregateLeadsFilteredParams) ([]sqlc.AggregateLeadsFilteredRow, error) {
	rows, err := s.ListLeadsWithContactFiltered(ctx, sqlc.ListLeadsWithContactFilteredParams{
		OrganizationID: arg.OrganizationID,
		Channel:        arg.Channel,
		Status:         arg.Status,
		AssigneeFilter: arg.AssigneeFilter,
		Query:          arg.Query,
		SearchPii:      arg.SearchPii,
	})
	if err != nil {
		return nil, err
	}
	byStatus := make(map[string]sqlc.AggregateLeadsFilteredRow)
	for _, r := range rows {
		cur := byStatus[r.Status]
		cur.Status = r.Status
		cur.LeadCount++
		cur.AmountKzt += int64(r.AmountKzt)
		byStatus[r.Status] = cur
	}
	out := make([]sqlc.AggregateLeadsFilteredRow, 0, len(byStatus))
	for _, v := range byStatus {
		out = append(out, v)
	}
	return out, nil
}

func (s *fakeLeadStore) FindRecentActiveLeadByContact(_ context.Context, arg sqlc.FindRecentActiveLeadByContactParams) (sqlc.Lead, error) {
	s.leadMu.Lock()
	defer s.leadMu.Unlock()

	var best *sqlc.Lead
	for _, l := range s.leads {
		if l.OrganizationID != arg.OrganizationID || l.ContactID != arg.ContactID {
			continue
		}
		if !service.IsActiveLeadStatus(l.Status) {
			continue
		}
		if l.CreatedAt.Time.Before(arg.CreatedAt.Time) {
			continue
		}
		if best == nil || l.CreatedAt.Time.After(best.CreatedAt.Time) {
			cp := l
			best = &cp
		}
	}
	if best == nil {
		return sqlc.Lead{}, pgx.ErrNoRows
	}
	return *best, nil
}

func (s *fakeLeadStore) LockLeadOrgSequence(_ context.Context, _ string) error {
	return nil
}

func (s *fakeLeadStore) NextLeadCodeNumber(_ context.Context, organizationID string) (int32, error) {
	s.leadMu.Lock()
	defer s.leadMu.Unlock()

	maxNum := int32(1000)
	for _, l := range s.leads {
		if l.OrganizationID != organizationID {
			continue
		}
		if strings.HasPrefix(l.Code, "L-") {
			if n, err := strconv.Atoi(strings.TrimPrefix(l.Code, "L-")); err == nil && int32(n) > maxNum {
				maxNum = int32(n)
			}
		}
	}
	return maxNum + 1, nil
}

func (s *fakeLeadStore) CreateLead(_ context.Context, arg sqlc.CreateLeadParams) (sqlc.Lead, error) {
	s.leadMu.Lock()
	defer s.leadMu.Unlock()

	ts := pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	l := sqlc.Lead{
		ID:             s.nextUUID(),
		Code:           arg.Code,
		OrganizationID: arg.OrganizationID,
		ProjectID:      arg.ProjectID,
		ContactID:      arg.ContactID,
		Channel:        arg.Channel,
		LeadType:       arg.LeadType,
		Status:         arg.Status,
		Need:           arg.Need,
		AiSummary:      arg.AiSummary,
		AmountKzt:      arg.AmountKzt,
		AssigneeID:     arg.AssigneeID,
		AssigneeLabel:  arg.AssigneeLabel,
		ExternalRef:    arg.ExternalRef,
		CreatedAt:      ts,
		UpdatedAt:      ts,
	}
	s.leads[service.FormatUUID(l.ID)] = l
	return l, nil
}

func (s *fakeLeadStore) UpdateLead(_ context.Context, arg sqlc.UpdateLeadParams) (sqlc.Lead, error) {
	s.leadMu.Lock()
	defer s.leadMu.Unlock()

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
	// Mirrors UpdateLead SQL (CRM-19): callback only in «cb», refusal reason only in «ref».
	if l.Status != "cb" {
		l.CallbackAt = pgtype.Timestamptz{}
	}
	if l.Status != "ref" {
		l.RefusalReason = nil
	}
	s.leads[key] = l
	return l, nil
}

func (s *fakeLeadStore) TouchLeadUpdatedAt(_ context.Context, arg sqlc.TouchLeadUpdatedAtParams) (sqlc.Lead, error) {
	s.leadMu.Lock()
	defer s.leadMu.Unlock()

	key := service.FormatUUID(arg.ID)
	l, ok := s.leads[key]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return sqlc.Lead{}, pgx.ErrNoRows
	}
	l.UpdatedAt = pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	s.leads[key] = l
	return l, nil
}

func (s *fakeLeadStore) ListLeadEventsByLead(_ context.Context, arg sqlc.ListLeadEventsByLeadParams) ([]sqlc.ListLeadEventsByLeadRow, error) {
	s.leadMu.Lock()
	defer s.leadMu.Unlock()

	key := service.FormatUUID(arg.LeadID)
	l, ok := s.leads[key]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return nil, nil
	}
	evs := append([]sqlc.LeadEvent(nil), s.events[key]...)
	sort.Slice(evs, func(i, j int) bool {
		return evs[i].CreatedAt.Time.Before(evs[j].CreatedAt.Time)
	})
	rows := leadEventRows(evs)
	// Mirrors the LEFT JOIN users in ListLeadEventsByLead (CRM-19 actor_name).
	s.mu.Lock()
	for i := range rows {
		for _, u := range s.users {
			if u.ID == rows[i].ActorID && u.OrganizationID == l.OrganizationID {
				rows[i].ActorName = u.FullName
			}
		}
	}
	s.mu.Unlock()
	return rows, nil
}

func (s *fakeLeadStore) CreateLeadEvent(_ context.Context, arg sqlc.CreateLeadEventParams) (sqlc.LeadEvent, error) {
	s.leadMu.Lock()
	defer s.leadMu.Unlock()

	key := service.FormatUUID(arg.ID)
	l, ok := s.leads[key]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return sqlc.LeadEvent{}, pgx.ErrNoRows
	}
	ev := sqlc.LeadEvent{
		ID:        s.nextUUID(),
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

func newLeadsTestRouter(t *testing.T) (http.Handler, *fakeLeadStore) {
	t.Helper()
	store := newFakeLeadStore(t)
	discardLogger := slog.New(slog.NewTextHandler(io.Discard, nil))

	authSvc := service.NewAuthService(store, "test-jwt-secret-key-for-crm4", time.Hour)
	contactSvc := service.NewContactService(store, discardLogger)
	taskSvc := service.NewTaskService(store)
	leadSvc := service.NewLeadService(store, store, discardLogger)

	router := httpapi.NewRouter(httpapi.RouterOptions{
		Auth:     authSvc,
		Contacts: contactSvc,
		Tasks:    taskSvc,
		Leads:    leadSvc,
	})
	return router, store
}

func TestLeadsAPI_ListFilterAndAggregates(t *testing.T) {
	router, _ := newLeadsTestRouter(t)
	rakhatCookie := loginAs(t, router, "operator@rakhat.kz", testPassword)

	tests := []struct {
		name          string
		query         string
		wantStatus    int
		wantCount     int
		wantInWork    int
		wantInWorkAmt int64
		wantFirstCode string
		wantNoNDDA    bool
	}{
		{
			name:          "all rakhat leads with aggregates",
			query:         "?channel=all",
			wantStatus:    http.StatusOK,
			wantCount:     3,
			wantInWork:    2,
			wantInWorkAmt: 33000,
			wantNoNDDA:    true,
		},
		{
			name:          "filter by channel=ig",
			query:         "?channel=ig",
			wantStatus:    http.StatusOK,
			wantCount:     1,
			wantInWork:    1,
			wantInWorkAmt: 18000,
			wantFirstCode: "L-1040",
			wantNoNDDA:    true,
		},
		{
			name:          "search by lead code L-1041",
			query:         "?q=L-1041",
			wantStatus:    http.StatusOK,
			wantCount:     1,
			wantInWork:    1,
			wantInWorkAmt: 15000,
			wantFirstCode: "L-1041",
			wantNoNDDA:    true,
		},
		{
			name:          "search by phone",
			query:         "?q=77015550134",
			wantStatus:    http.StatusOK,
			wantCount:     2, // L-1041 (new) + L-1039 (done)
			wantInWork:    1,
			wantInWorkAmt: 15000,
			wantNoNDDA:    true,
		},
		{
			name:          "filter by status=done",
			query:         "?status=done",
			wantStatus:    http.StatusOK,
			wantCount:     1,
			wantInWork:    0,
			wantInWorkAmt: 0,
			wantFirstCode: "L-1039",
			wantNoNDDA:    true,
		},
		{
			name:          "clinic ignores spoofed organization_id=ndda",
			query:         "?organization_id=ndda",
			wantStatus:    http.StatusOK,
			wantCount:     3,
			wantInWork:    2,
			wantInWorkAmt: 33000,
			wantNoNDDA:    true,
		},
		{
			name:       "invalid channel returns 400",
			query:      "?channel=telegram",
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "invalid status returns 400",
			query:      "?status=unknown",
			wantStatus: http.StatusBadRequest,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/leads"+tc.query, nil)
			req.AddCookie(rakhatCookie)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if tc.wantStatus != http.StatusOK {
				return
			}

			var resp service.LeadListResult
			if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if len(resp.Items) != tc.wantCount {
				t.Fatalf("len(items) = %d, want %d", len(resp.Items), tc.wantCount)
			}
			if resp.Aggregates.InWorkCount != tc.wantInWork {
				t.Fatalf("in_work_count = %d, want %d", resp.Aggregates.InWorkCount, tc.wantInWork)
			}
			if resp.Aggregates.InWorkAmountKZ != tc.wantInWorkAmt {
				t.Fatalf("in_work_amount_kzt = %d, want %d", resp.Aggregates.InWorkAmountKZ, tc.wantInWorkAmt)
			}
			if tc.wantFirstCode != "" && resp.Items[0].Code != tc.wantFirstCode {
				t.Fatalf("first code = %q, want %q", resp.Items[0].Code, tc.wantFirstCode)
			}
			if tc.wantNoNDDA {
				for _, item := range resp.Items {
					if item.OrganizationID != "rakhat" {
						t.Fatalf("tenant leak: saw org %q in rakhat response", item.OrganizationID)
					}
				}
			}
		})
	}
}

func TestLeadsAPI_CreateDedupPatchAndQuickActions(t *testing.T) {
	router, _ := newLeadsTestRouter(t)
	rakhatCookie := loginAs(t, router, "operator@rakhat.kz", testPassword)

	// 1. POST /api/leads — creates new manual lead L-1042 with spoofed organization_id ignored.
	createBody := `{"organization_id":"ndda","display_name":"Асель Кайратова","phone":"+7 (707) 888-99-00","channel":"wa","need":"УЗИ щитовидной железы","amount_kzt":11000}`
	req := httptest.NewRequest(http.MethodPost, "/api/leads", strings.NewReader(createBody))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(rakhatCookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/leads status = %d, want 201 (body=%s)", rec.Code, rec.Body.String())
	}
	var created service.CreateLeadResult
	if err := json.NewDecoder(rec.Body).Decode(&created); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if created.Deduplicated {
		t.Fatalf("expected deduplicated=false")
	}
	if created.OrganizationID != "rakhat" {
		t.Fatalf("expected organization_id=rakhat (spoofed org ignored), got %q", created.OrganizationID)
	}
	if created.Code != "L-1042" {
		t.Fatalf("expected code L-1042, got %q", created.Code)
	}
	if created.LeadType != service.DefaultManualLeadType {
		t.Fatalf("expected lead_type=%q, got %q", service.DefaultManualLeadType, created.LeadType)
	}
	if created.Contact.Phone == nil || *created.Contact.Phone != "+77078889900" {
		t.Fatalf("expected normalized phone +77078889900, got %v", created.Contact.Phone)
	}
	if len(created.Timeline) != 1 {
		t.Fatalf("expected 1 timeline event, got %d", len(created.Timeline))
	}

	// 2. Second POST /api/leads with same phone within 1 hour -> 200 OK, deduplicated=true, appended to timeline.
	repeatBody := `{"display_name":"Асель Кайратова","phone":"8 707 888 99 00","channel":"voice","need":"Повторный звонок по УЗИ"}`
	req2 := httptest.NewRequest(http.MethodPost, "/api/leads", strings.NewReader(repeatBody))
	req2.Header.Set("Content-Type", "application/json")
	req2.AddCookie(rakhatCookie)
	rec2 := httptest.NewRecorder()
	router.ServeHTTP(rec2, req2)

	if rec2.Code != http.StatusOK {
		t.Fatalf("repeat POST /api/leads status = %d, want 200 (body=%s)", rec2.Code, rec2.Body.String())
	}
	var merged service.CreateLeadResult
	if err := json.NewDecoder(rec2.Body).Decode(&merged); err != nil {
		t.Fatalf("decode repeat response: %v", err)
	}
	if !merged.Deduplicated || merged.ID != created.ID || merged.Code != created.Code {
		t.Fatalf("expected dedup merge into %s (%s), got dedup=%v id=%s code=%s",
			created.ID, created.Code, merged.Deduplicated, merged.ID, merged.Code)
	}
	if len(merged.Timeline) != 2 {
		t.Fatalf("expected 2 timeline events after dedup, got %d", len(merged.Timeline))
	}

	// 3. POST /api/leads/{id}/take -> status='work', assignee=currentUser, timeline grows to 3.
	reqTake := httptest.NewRequest(http.MethodPost, "/api/leads/"+created.ID+"/take", nil)
	reqTake.AddCookie(rakhatCookie)
	recTake := httptest.NewRecorder()
	router.ServeHTTP(recTake, reqTake)

	if recTake.Code != http.StatusOK {
		t.Fatalf("POST /take status = %d, want 200 (body=%s)", recTake.Code, recTake.Body.String())
	}
	var taken service.LeadDetailDTO
	if err := json.NewDecoder(recTake.Body).Decode(&taken); err != nil {
		t.Fatalf("decode take response: %v", err)
	}
	if taken.Status != service.LeadStatusWork {
		t.Fatalf("expected status=work, got %q", taken.Status)
	}
	if taken.AssigneeID != "00000000-0000-4000-8000-000000000101" || taken.AssigneeLabel != "Оператор 1 (Айгерим)" {
		t.Fatalf("unexpected assignee after take: id=%q label=%q", taken.AssigneeID, taken.AssigneeLabel)
	}
	if len(taken.Timeline) != 3 {
		t.Fatalf("expected 3 timeline events after take, got %d", len(taken.Timeline))
	}

	// 4. PATCH /api/leads/{id} -> update status=cb, amount=14500, need -> timeline grows to 4.
	patchBody := `{"status":"cb","amount_kzt":14500,"need":"УЗИ щитовидной + анализы"}`
	reqPatch := httptest.NewRequest(http.MethodPatch, "/api/leads/"+created.ID, strings.NewReader(patchBody))
	reqPatch.Header.Set("Content-Type", "application/json")
	reqPatch.AddCookie(rakhatCookie)
	recPatch := httptest.NewRecorder()
	router.ServeHTTP(recPatch, reqPatch)

	if recPatch.Code != http.StatusOK {
		t.Fatalf("PATCH status = %d, want 200 (body=%s)", recPatch.Code, recPatch.Body.String())
	}
	var patched service.LeadDetailDTO
	if err := json.NewDecoder(recPatch.Body).Decode(&patched); err != nil {
		t.Fatalf("decode patch response: %v", err)
	}
	if patched.Status != service.LeadStatusCB || patched.AmountKZT != 14500 || patched.Need != "УЗИ щитовидной + анализы" {
		t.Fatalf("unexpected patched lead: %+v", patched.LeadDTO)
	}
	if len(patched.Timeline) != 4 {
		t.Fatalf("expected 4 timeline events after patch, got %d", len(patched.Timeline))
	}

	// 5. POST /api/leads/{id}/nocall -> status='nocall', timeline grows to 5.
	reqNoCall := httptest.NewRequest(http.MethodPost, "/api/leads/"+created.ID+"/nocall", nil)
	reqNoCall.AddCookie(rakhatCookie)
	recNoCall := httptest.NewRecorder()
	router.ServeHTTP(recNoCall, reqNoCall)

	if recNoCall.Code != http.StatusOK {
		t.Fatalf("POST /nocall status = %d, want 200 (body=%s)", recNoCall.Code, recNoCall.Body.String())
	}
	var noCalled service.LeadDetailDTO
	if err := json.NewDecoder(recNoCall.Body).Decode(&noCalled); err != nil {
		t.Fatalf("decode nocall response: %v", err)
	}
	if noCalled.Status != service.LeadStatusNoCall || len(noCalled.Timeline) != 5 {
		t.Fatalf("unexpected nocall state: status=%q timeline=%d", noCalled.Status, len(noCalled.Timeline))
	}

	// 6. POST /api/leads/{id}/done -> status='done', timeline grows to 6.
	reqDone := httptest.NewRequest(http.MethodPost, "/api/leads/"+created.ID+"/done", bytes.NewBufferString(`{"note":"Записана на 10:30"}`))
	reqDone.Header.Set("Content-Type", "application/json")
	reqDone.AddCookie(rakhatCookie)
	recDone := httptest.NewRecorder()
	router.ServeHTTP(recDone, reqDone)

	if recDone.Code != http.StatusOK {
		t.Fatalf("POST /done status = %d, want 200 (body=%s)", recDone.Code, recDone.Body.String())
	}
	var doneLead service.LeadDetailDTO
	if err := json.NewDecoder(recDone.Body).Decode(&doneLead); err != nil {
		t.Fatalf("decode done response: %v", err)
	}
	if doneLead.Status != service.LeadStatusDone || len(doneLead.Timeline) != 6 {
		t.Fatalf("unexpected done state: status=%q timeline=%d", doneLead.Status, len(doneLead.Timeline))
	}

	// 7. GET /api/leads/{id} returns full timeline with 6 events.
	reqGet := httptest.NewRequest(http.MethodGet, "/api/leads/"+created.ID, nil)
	reqGet.AddCookie(rakhatCookie)
	recGet := httptest.NewRecorder()
	router.ServeHTTP(recGet, reqGet)
	if recGet.Code != http.StatusOK {
		t.Fatalf("GET /api/leads/{id} status = %d, want 200", recGet.Code)
	}
	var fetched service.LeadDetailDTO
	if err := json.NewDecoder(recGet.Body).Decode(&fetched); err != nil {
		t.Fatalf("decode get response: %v", err)
	}
	if len(fetched.Timeline) != 6 {
		t.Fatalf("expected 6 timeline events on GET, got %d", len(fetched.Timeline))
	}
}

func TestLeadsAPI_TenantIsolationAndRBACPIIMasking(t *testing.T) {
	router, _ := newLeadsTestRouter(t)

	rakhatCookie := loginAs(t, router, "operator@rakhat.kz", testPassword)
	nddaCookie := loginAs(t, router, "operator@ndda.kz", testPassword)
	teamCookie := loginAs(t, router, "team@topmd.kz", testPassword)
	supportCookie := loginAs(t, router, "support@topmd.kz", testPassword)

	const (
		rakhatLeadID = "00000000-0000-4000-8000-000000000401"
		nddaLeadID   = "00000000-0000-4000-8000-000000000411"
		lockedLeadID = "00000000-0000-4000-8000-000000000412"
	)

	// Table-driven tenant isolation & RBAC checks.
	cases := []struct {
		name       string
		cookie     *http.Cookie
		method     string
		path       string
		body       string
		wantStatus int
	}{
		{"unauthenticated list", nil, http.MethodGet, "/api/leads", "", http.StatusUnauthorized},
		{"rakhat cannot GET ndda lead", rakhatCookie, http.MethodGet, "/api/leads/" + nddaLeadID, "", http.StatusNotFound},
		{"rakhat cannot PATCH ndda lead", rakhatCookie, http.MethodPatch, "/api/leads/" + nddaLeadID, `{"status":"work"}`, http.StatusNotFound},
		{"rakhat cannot take ndda lead", rakhatCookie, http.MethodPost, "/api/leads/" + nddaLeadID + "/take", "", http.StatusNotFound},
		{"rakhat cannot mark ndda lead done", rakhatCookie, http.MethodPost, "/api/leads/" + nddaLeadID + "/done", "", http.StatusNotFound},
		{"rakhat cannot mark ndda lead nocall", rakhatCookie, http.MethodPost, "/api/leads/" + nddaLeadID + "/nocall", "", http.StatusNotFound},
		{"ndda cannot GET rakhat lead", nddaCookie, http.MethodGet, "/api/leads/" + rakhatLeadID, "", http.StatusNotFound},
		{"topmd_team forbidden on GET /api/leads", teamCookie, http.MethodGet, "/api/leads", "", http.StatusForbidden},
		{"topmd_team forbidden on GET /api/leads/{id}", teamCookie, http.MethodGet, "/api/leads/" + rakhatLeadID, "", http.StatusForbidden},
		{"topmd_team forbidden on POST /api/leads", teamCookie, http.MethodPost, "/api/leads", `{"display_name":"X","channel":"wa"}`, http.StatusForbidden},
		{"topmd_support forbidden on POST /api/leads", supportCookie, http.MethodPost, "/api/leads", `{"display_name":"X","channel":"wa"}`, http.StatusForbidden},
		{"topmd_support forbidden on PATCH /api/leads/{id}", supportCookie, http.MethodPatch, "/api/leads/" + rakhatLeadID, `{"status":"work"}`, http.StatusForbidden},
		{"topmd_support forbidden on POST /take", supportCookie, http.MethodPost, "/api/leads/" + rakhatLeadID + "/take", "", http.StatusForbidden},
		{"topmd_support forbidden on support_access=false org", supportCookie, http.MethodGet, "/api/leads?organization_id=ndda_locked", "", http.StatusForbidden},
		{"topmd_support 404 on lead from support_access=false org", supportCookie, http.MethodGet, "/api/leads/" + lockedLeadID, "", http.StatusNotFound},
		// Deep links /leads/L-1041: {id} also accepts the lead code, scoped to the caller's tenant.
		{"rakhat GET own lead by code", rakhatCookie, http.MethodGet, "/api/leads/L-1041", "", http.StatusOK},
		{"rakhat GET own lead by lower-case code", rakhatCookie, http.MethodGet, "/api/leads/l-1041", "", http.StatusOK},
		{"rakhat cannot GET ndda lead by code", rakhatCookie, http.MethodGet, "/api/leads/L-1026", "", http.StatusNotFound},
		{"ndda cannot GET rakhat lead by code", nddaCookie, http.MethodGet, "/api/leads/L-1041", "", http.StatusNotFound},
		{"rakhat GET unknown code", rakhatCookie, http.MethodGet, "/api/leads/L-9999", "", http.StatusNotFound},
		{"rakhat GET garbage ref", rakhatCookie, http.MethodGet, "/api/leads/not-a-lead", "", http.StatusNotFound},
		{"topmd_team forbidden on GET lead by code", teamCookie, http.MethodGet, "/api/leads/L-1041", "", http.StatusForbidden},
		{"topmd_support GET lead by code", supportCookie, http.MethodGet, "/api/leads/L-1041", "", http.StatusOK},
		{"topmd_support 404 on code from support_access=false org", supportCookie, http.MethodGet, "/api/leads/L-1025", "", http.StatusNotFound},
		{"rakhat cannot PATCH by code (UUID only)", rakhatCookie, http.MethodPatch, "/api/leads/L-1041", `{"status":"work"}`, http.StatusBadRequest},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var body io.Reader
			if tc.body != "" {
				body = strings.NewReader(tc.body)
			}
			req := httptest.NewRequest(tc.method, tc.path, body)
			if tc.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			if tc.cookie != nil {
				req.AddCookie(tc.cookie)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}

	// Verify topmd_support receives strictly PII-masked contacts on GET /api/leads/{id}
	// and cannot oracle hidden PII via ?q=Айгуль.
	req := httptest.NewRequest(http.MethodGet, "/api/leads/"+rakhatLeadID, nil)
	req.AddCookie(supportCookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("support GET lead status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	var detail service.LeadDetailDTO
	if err := json.NewDecoder(rec.Body).Decode(&detail); err != nil {
		t.Fatalf("decode support lead: %v", err)
	}
	if !detail.Contact.PIIMasked {
		t.Fatalf("expected pii_masked=true for topmd_support")
	}
	if detail.Contact.DisplayName != "Пациент …0134" {
		t.Fatalf("expected masked display_name, got %q", detail.Contact.DisplayName)
	}
	if detail.Contact.Phone == nil || *detail.Contact.Phone != "+7 ••• ••• 0134" {
		t.Fatalf("expected masked phone, got %v", detail.Contact.Phone)
	}
	if strings.Contains(rec.Body.String(), "Айгуль") || strings.Contains(rec.Body.String(), "77015550134") {
		t.Fatalf("raw PII leaked in topmd_support lead response: %s", rec.Body.String())
	}

	// The code-based deep link must return the same masked payload for topmd_support.
	reqByCode := httptest.NewRequest(http.MethodGet, "/api/leads/L-1041", nil)
	reqByCode.AddCookie(supportCookie)
	recByCode := httptest.NewRecorder()
	router.ServeHTTP(recByCode, reqByCode)
	var detailByCode service.LeadDetailDTO
	if err := json.NewDecoder(recByCode.Body).Decode(&detailByCode); err != nil {
		t.Fatalf("decode support lead by code: %v", err)
	}
	if detailByCode.ID != rakhatLeadID || !detailByCode.Contact.PIIMasked {
		t.Fatalf("support GET by code: id=%q pii_masked=%v, want %q/true", detailByCode.ID, detailByCode.Contact.PIIMasked, rakhatLeadID)
	}
	if strings.Contains(recByCode.Body.String(), "77015550134") {
		t.Fatalf("raw phone leaked in support lead-by-code response")
	}

	// PII search oracle prevention: support searching by patient real name gets 0 results.
	reqOracle := httptest.NewRequest(http.MethodGet, "/api/leads?q=%D0%90%D0%B9%D0%B3%D1%83%D0%BB%D1%8C", nil)
	reqOracle.AddCookie(supportCookie)
	recOracle := httptest.NewRecorder()
	router.ServeHTTP(recOracle, reqOracle)
	if recOracle.Code != http.StatusOK {
		t.Fatalf("support search status = %d, want 200", recOracle.Code)
	}
	var oracleResp service.LeadListResult
	if err := json.NewDecoder(recOracle.Body).Decode(&oracleResp); err != nil {
		t.Fatalf("decode oracle response: %v", err)
	}
	if len(oracleResp.Items) != 0 {
		t.Fatalf("expected 0 results when topmd_support searches raw patient name, got %d", len(oracleResp.Items))
	}

	// Verify ai_summary PII redaction for topmd_support (L-1040 contains "@aru_k" in ai_summary).
	reqIG := httptest.NewRequest(http.MethodGet, "/api/leads/00000000-0000-4000-8000-000000000402", nil)
	reqIG.AddCookie(supportCookie)
	recIG := httptest.NewRecorder()
	router.ServeHTTP(recIG, reqIG)
	if recIG.Code != http.StatusOK {
		t.Fatalf("support GET IG lead status = %d, want 200", recIG.Code)
	}
	if strings.Contains(recIG.Body.String(), "@aru_k") {
		t.Fatalf("raw Instagram handle leaked in topmd_support lead ai_summary: %s", recIG.Body.String())
	}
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

// --- CRM-19 fakes ---

func (s *fakeLeadStore) UpdateLeadCallbackAt(_ context.Context, arg sqlc.UpdateLeadCallbackAtParams) (sqlc.Lead, error) {
	s.leadMu.Lock()
	defer s.leadMu.Unlock()
	key := service.FormatUUID(arg.ID)
	l, ok := s.leads[key]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return sqlc.Lead{}, pgx.ErrNoRows
	}
	l.CallbackAt = arg.CallbackAt
	s.leads[key] = l
	return l, nil
}

func (s *fakeLeadStore) UpdateLeadRefusalReason(_ context.Context, arg sqlc.UpdateLeadRefusalReasonParams) (sqlc.Lead, error) {
	s.leadMu.Lock()
	defer s.leadMu.Unlock()
	key := service.FormatUUID(arg.ID)
	l, ok := s.leads[key]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return sqlc.Lead{}, pgx.ErrNoRows
	}
	l.RefusalReason = arg.RefusalReason
	s.leads[key] = l
	return l, nil
}

func (s *fakeLeadStore) RescheduleOpenLeadTask(_ context.Context, arg sqlc.RescheduleOpenLeadTaskParams) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int64
	for id, t := range s.tasks {
		if t.OrganizationID == arg.OrganizationID && t.LeadID == arg.LeadID && t.Title == arg.Title && !t.IsDone {
			t.DueAt = arg.DueAt
			t.AssigneeID = arg.AssigneeID
			t.AssigneeLabel = arg.AssigneeLabel
			s.tasks[id] = t
			n++
		}
	}
	return n, nil
}

func (s *fakeLeadStore) GetDialogByID(_ context.Context, arg sqlc.GetDialogByIDParams) (sqlc.Dialog, error) {
	s.leadMu.Lock()
	defer s.leadMu.Unlock()
	d, ok := s.dialogs[service.FormatUUID(arg.ID)]
	if !ok || d.OrganizationID != arg.OrganizationID {
		return sqlc.Dialog{}, pgx.ErrNoRows
	}
	return d, nil
}

func (s *fakeLeadStore) LinkDialogLead(_ context.Context, arg sqlc.LinkDialogLeadParams) (int64, error) {
	s.leadMu.Lock()
	defer s.leadMu.Unlock()
	key := service.FormatUUID(arg.ID)
	d, ok := s.dialogs[key]
	if !ok || d.OrganizationID != arg.OrganizationID || d.LeadID.Valid {
		return 0, nil
	}
	d.LeadID = arg.LeadID
	s.dialogs[key] = d
	return 1, nil
}
