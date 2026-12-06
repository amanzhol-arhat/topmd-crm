package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
)

type memLeadStore struct {
	orgs        map[string]sqlc.Organization
	orgOrder    []string
	users       map[string]sqlc.User
	contacts    map[string]sqlc.Contact
	leads       map[string]sqlc.Lead
	events      map[string][]sqlc.LeadEvent
	tasks       []sqlc.Task
	dialogs     map[string]sqlc.Dialog
	seq         int
	now         func() time.Time
	failEventOp bool
	txCount     int
	rollbackCnt int
}

func newMemLeadStore(nowFn func() time.Time) *memLeadStore {
	s := &memLeadStore{
		orgs:     make(map[string]sqlc.Organization),
		users:    make(map[string]sqlc.User),
		contacts: make(map[string]sqlc.Contact),
		leads:    make(map[string]sqlc.Lead),
		events:   make(map[string][]sqlc.LeadEvent),
		dialogs:  make(map[string]sqlc.Dialog),
		now:      nowFn,
	}
	s.orgs["rakhat"] = sqlc.Organization{ID: "rakhat", Name: "Клиника «Рахат»", Settings: []byte(`{"support_access":true}`)}
	s.orgs["ndda"] = sqlc.Organization{ID: "ndda", Name: "NDDA", Settings: []byte(`{"support_access":false}`)}
	s.orgOrder = []string{"rakhat", "ndda"}

	opRakhatID, _ := ParseUUID("00000000-0000-4000-8000-000000000101")
	opNDDAID, _ := ParseUUID("00000000-0000-4000-8000-000000000103")
	s.users[FormatUUID(opRakhatID)] = sqlc.User{
		ID:             opRakhatID,
		OrganizationID: "rakhat",
		Email:          "operator@rakhat.kz",
		FullName:       "Оператор 1 (Айгерим)",
		Role:           string(RoleClinicOperator),
		IsActive:       true,
	}
	s.users[FormatUUID(opNDDAID)] = sqlc.User{
		ID:             opNDDAID,
		OrganizationID: "ndda",
		Email:          "operator@ndda.kz",
		FullName:       "Оператор NDDA (Динара)",
		Role:           string(RoleClinicOperator),
		IsActive:       true,
	}
	return s
}

func (s *memLeadStore) clone() *memLeadStore {
	cp := &memLeadStore{
		orgs:        make(map[string]sqlc.Organization, len(s.orgs)),
		orgOrder:    append([]string(nil), s.orgOrder...),
		users:       make(map[string]sqlc.User, len(s.users)),
		contacts:    make(map[string]sqlc.Contact, len(s.contacts)),
		leads:       make(map[string]sqlc.Lead, len(s.leads)),
		events:      make(map[string][]sqlc.LeadEvent, len(s.events)),
		seq:         s.seq,
		now:         s.now,
		failEventOp: s.failEventOp,
	}
	for k, v := range s.orgs {
		cp.orgs[k] = v
	}
	for k, v := range s.users {
		cp.users[k] = v
	}
	for k, v := range s.contacts {
		cp.contacts[k] = v
	}
	for k, v := range s.leads {
		cp.leads[k] = v
	}
	for k, v := range s.events {
		cp.events[k] = append([]sqlc.LeadEvent(nil), v...)
	}
	return cp
}

// RunInTx simulates real atomic transaction commit/rollback semantics for unit tests.
func (s *memLeadStore) RunInTx(_ context.Context, fn func(txStore LeadStore) error) error {
	s.txCount++
	txCopy := s.clone()
	if err := fn(txCopy); err != nil {
		s.rollbackCnt++
		return err
	}
	s.orgs = txCopy.orgs
	s.users = txCopy.users
	s.contacts = txCopy.contacts
	s.leads = txCopy.leads
	s.events = txCopy.events
	s.seq = txCopy.seq
	return nil
}

func (s *memLeadStore) nextUUID() pgtype.UUID {
	s.seq++
	u, _ := ParseUUID(fmt.Sprintf("00000000-0000-4000-8000-%012d", 9000+s.seq))
	return u
}

func (s *memLeadStore) GetOrganizationByID(_ context.Context, id string) (sqlc.Organization, error) {
	org, ok := s.orgs[id]
	if !ok {
		return sqlc.Organization{}, pgx.ErrNoRows
	}
	return org, nil
}

func (s *memLeadStore) ListOrganizations(_ context.Context) ([]sqlc.Organization, error) {
	out := make([]sqlc.Organization, 0, len(s.orgOrder))
	for _, id := range s.orgOrder {
		out = append(out, s.orgs[id])
	}
	return out, nil
}

func (s *memLeadStore) GetUserByID(_ context.Context, arg sqlc.GetUserByIDParams) (sqlc.User, error) {
	u, ok := s.users[FormatUUID(arg.ID)]
	if !ok || u.OrganizationID != arg.OrganizationID {
		return sqlc.User{}, pgx.ErrNoRows
	}
	return u, nil
}

func (s *memLeadStore) GetContactByID(_ context.Context, arg sqlc.GetContactByIDParams) (sqlc.Contact, error) {
	c, ok := s.contacts[FormatUUID(arg.ID)]
	if !ok || c.OrganizationID != arg.OrganizationID {
		return sqlc.Contact{}, pgx.ErrNoRows
	}
	return c, nil
}

func (s *memLeadStore) UpsertContactByPhone(_ context.Context, arg sqlc.UpsertContactByPhoneParams) (sqlc.Contact, error) {
	for id, c := range s.contacts {
		if c.OrganizationID == arg.OrganizationID && c.Phone != nil && arg.Phone != nil && *c.Phone == *arg.Phone {
			if arg.DisplayName != "" {
				c.DisplayName = arg.DisplayName
			}
			if arg.IgUsername != nil {
				c.IgUsername = copyStringPtr(arg.IgUsername)
			}
			if arg.LastFilial != nil {
				c.LastFilial = copyStringPtr(arg.LastFilial)
			}
			s.contacts[id] = c
			return c, nil
		}
	}
	c := sqlc.Contact{
		ID:             s.nextUUID(),
		OrganizationID: arg.OrganizationID,
		DisplayName:    arg.DisplayName,
		Phone:          copyStringPtr(arg.Phone),
		IgUsername:     copyStringPtr(arg.IgUsername),
		Language:       arg.Language,
		LastFilial:     copyStringPtr(arg.LastFilial),
		CreatedAt:      pgtype.Timestamptz{Time: s.now(), Valid: true},
	}
	s.contacts[FormatUUID(c.ID)] = c
	return c, nil
}

func (s *memLeadStore) UpsertContactByIGUsername(_ context.Context, arg sqlc.UpsertContactByIGUsernameParams) (sqlc.Contact, error) {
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
		Phone:          copyStringPtr(arg.Phone),
		IgUsername:     copyStringPtr(arg.IgUsername),
		Language:       arg.Language,
		LastFilial:     copyStringPtr(arg.LastFilial),
		CreatedAt:      pgtype.Timestamptz{Time: s.now(), Valid: true},
	}
	s.contacts[FormatUUID(c.ID)] = c
	return c, nil
}

func (s *memLeadStore) CreateContact(_ context.Context, arg sqlc.CreateContactParams) (sqlc.Contact, error) {
	c := sqlc.Contact{
		ID:             s.nextUUID(),
		OrganizationID: arg.OrganizationID,
		DisplayName:    arg.DisplayName,
		Phone:          copyStringPtr(arg.Phone),
		IgUsername:     copyStringPtr(arg.IgUsername),
		Language:       arg.Language,
		LastFilial:     copyStringPtr(arg.LastFilial),
		CreatedAt:      pgtype.Timestamptz{Time: s.now(), Valid: true},
	}
	s.contacts[FormatUUID(c.ID)] = c
	return c, nil
}

func (s *memLeadStore) GetLeadByID(_ context.Context, arg sqlc.GetLeadByIDParams) (sqlc.Lead, error) {
	l, ok := s.leads[FormatUUID(arg.ID)]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return sqlc.Lead{}, pgx.ErrNoRows
	}
	return l, nil
}

func (s *memLeadStore) GetLeadByCode(_ context.Context, arg sqlc.GetLeadByCodeParams) (sqlc.Lead, error) {
	for _, l := range s.leads {
		if l.OrganizationID == arg.OrganizationID && l.Code == arg.Code {
			return l, nil
		}
	}
	return sqlc.Lead{}, pgx.ErrNoRows
}

func (s *memLeadStore) GetLeadWithContactByID(_ context.Context, arg sqlc.GetLeadWithContactByIDParams) (sqlc.GetLeadWithContactByIDRow, error) {
	l, ok := s.leads[FormatUUID(arg.ID)]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return sqlc.GetLeadWithContactByIDRow{}, pgx.ErrNoRows
	}
	c, ok := s.contacts[FormatUUID(l.ContactID)]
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

func (s *memLeadStore) ListLeadsWithContactFiltered(_ context.Context, arg sqlc.ListLeadsWithContactFilteredParams) ([]sqlc.ListLeadsWithContactFilteredRow, error) {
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
		c, ok := s.contacts[FormatUUID(l.ContactID)]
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
			ContactDisplayName: c.DisplayName,
			ContactPhone:       c.Phone,
			ContactIgUsername:  c.IgUsername,
			ContactLanguage:    c.Language,
			ContactLastFilial:  c.LastFilial,
			ContactCreatedAt:   c.CreatedAt,
		})
	}
	sortLeadFilteredRows(out, arg.SortOrder)
	return sliceLeadRows(out, arg.RowLimit, arg.RowOffset), nil
}

func sortLeadFilteredRows(out []sqlc.ListLeadsWithContactFilteredRow, sortOrder string) {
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
		return FormatUUID(a.ID) > FormatUUID(b.ID)
	})
}

func sliceLeadRows(rows []sqlc.ListLeadsWithContactFilteredRow, limit, offset int32) []sqlc.ListLeadsWithContactFilteredRow {
	if offset < 0 {
		offset = 0
	}
	if int(offset) >= len(rows) {
		return []sqlc.ListLeadsWithContactFilteredRow{}
	}
	rows = rows[offset:]
	if limit > 0 && int(limit) < len(rows) {
		rows = rows[:limit]
	}
	return rows
}

func (s *memLeadStore) AggregateLeadsFiltered(ctx context.Context, arg sqlc.AggregateLeadsFilteredParams) ([]sqlc.AggregateLeadsFilteredRow, error) {
	rows, err := s.ListLeadsWithContactFiltered(ctx, sqlc.ListLeadsWithContactFilteredParams{
		OrganizationID: arg.OrganizationID,
		Channel:        arg.Channel,
		Status:         arg.Status,
		AssigneeFilter: arg.AssigneeFilter,
		Query:          arg.Query,
		SearchPii:      arg.SearchPii,
		RowLimit:       0,
		RowOffset:      0,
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

func (s *memLeadStore) FindRecentActiveLeadByContact(_ context.Context, arg sqlc.FindRecentActiveLeadByContactParams) (sqlc.Lead, error) {
	var best *sqlc.Lead
	for _, l := range s.leads {
		if l.OrganizationID != arg.OrganizationID || l.ContactID != arg.ContactID {
			continue
		}
		if !IsActiveLeadStatus(l.Status) {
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

func (s *memLeadStore) LockLeadOrgSequence(_ context.Context, _ string) error {
	return nil
}

func (s *memLeadStore) NextLeadCodeNumber(_ context.Context, organizationID string) (int32, error) {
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

func (s *memLeadStore) CreateLead(_ context.Context, arg sqlc.CreateLeadParams) (sqlc.Lead, error) {
	now := pgtype.Timestamptz{Time: s.now(), Valid: true}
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
		ExternalRef:    copyStringPtr(arg.ExternalRef),
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	s.leads[FormatUUID(l.ID)] = l
	return l, nil
}

func (s *memLeadStore) UpdateLead(_ context.Context, arg sqlc.UpdateLeadParams) (sqlc.Lead, error) {
	key := FormatUUID(arg.ID)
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
	l.ExternalRef = copyStringPtr(arg.ExternalRef)
	l.UpdatedAt = pgtype.Timestamptz{Time: s.now(), Valid: true}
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

func (s *memLeadStore) TouchLeadUpdatedAt(_ context.Context, arg sqlc.TouchLeadUpdatedAtParams) (sqlc.Lead, error) {
	key := FormatUUID(arg.ID)
	l, ok := s.leads[key]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return sqlc.Lead{}, pgx.ErrNoRows
	}
	l.UpdatedAt = pgtype.Timestamptz{Time: s.now(), Valid: true}
	s.leads[key] = l
	return l, nil
}

func (s *memLeadStore) ListLeadEventsByLead(_ context.Context, arg sqlc.ListLeadEventsByLeadParams) ([]sqlc.ListLeadEventsByLeadRow, error) {
	key := FormatUUID(arg.LeadID)
	l, ok := s.leads[key]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return nil, nil
	}
	evs := append([]sqlc.LeadEvent(nil), s.events[key]...)
	sort.Slice(evs, func(i, j int) bool {
		return evs[i].CreatedAt.Time.Before(evs[j].CreatedAt.Time)
	})
	return leadEventRows(evs), nil
}

func (s *memLeadStore) CreateLeadEvent(_ context.Context, arg sqlc.CreateLeadEventParams) (sqlc.LeadEvent, error) {
	if s.failEventOp {
		return sqlc.LeadEvent{}, errors.New("injected event write failure")
	}
	key := FormatUUID(arg.ID)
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
		CreatedAt: pgtype.Timestamptz{Time: s.now(), Valid: true},
	}
	s.events[key] = append(s.events[key], ev)
	return ev, nil
}

func TestNormalizePhoneAndIGUsername(t *testing.T) {
	phoneTests := []struct {
		in   string
		want string
	}{
		{"+77015550134", "+77015550134"},
		{"+7 (701) 555-01-34", "+77015550134"},
		{"8 701 555 01 34", "+77015550134"},
		{"7015550134", "+77015550134"},
		{"   ", ""},
	}
	for _, tc := range phoneTests {
		if got := NormalizePhone(tc.in); got != tc.want {
			t.Errorf("NormalizePhone(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	igTests := []struct {
		in   string
		want string
	}{
		{"@aru_k", "@aru_k"},
		{"Aru_K", "@aru_k"},
		{"  @Alina_Almaty ", "@alina_almaty"},
		{"@", ""},
		{"", ""},
	}
	for _, tc := range igTests {
		if got := NormalizeIGUsername(tc.in); got != tc.want {
			t.Errorf("NormalizeIGUsername(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestLeadService_Deduplication1HourWindow(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	store := newMemLeadStore(func() time.Time { return now })
	svc := NewLeadService(store, store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	svc.now = func() time.Time { return now }

	opID, _ := ParseUUID("00000000-0000-4000-8000-000000000101")
	rakhatOp := Principal{UserID: opID, OrganizationID: "rakhat", Role: RoleClinicOperator}

	nddaOpID, _ := ParseUUID("00000000-0000-4000-8000-000000000103")
	nddaOp := Principal{UserID: nddaOpID, OrganizationID: "ndda", Role: RoleClinicOperator}

	phoneRaw1 := "+7 (701) 555-01-34"
	phoneRaw2 := "8 701 555 01 34"

	// 1. Initial creation -> new lead L-1001.
	first, err := svc.CreateLead(context.Background(), rakhatOp, CreateLeadInput{
		DisplayName: "Айгуль Нурланова",
		Phone:       &phoneRaw1,
		Channel:     LeadChannelVoice,
		Need:        "Запись к терапевту",
		AmountKZT:   15000,
	})
	if err != nil {
		t.Fatalf("first CreateLead failed: %v", err)
	}
	if first.Deduplicated {
		t.Fatalf("expected Deduplicated=false for first lead")
	}
	if first.Code != "L-1001" {
		t.Fatalf("expected code L-1001, got %q", first.Code)
	}
	if first.LeadType != DefaultManualLeadType {
		t.Fatalf("expected lead_type %q, got %q", DefaultManualLeadType, first.LeadType)
	}
	if len(first.Timeline) != 1 {
		t.Fatalf("expected 1 timeline event, got %d", len(first.Timeline))
	}

	// 2. Repeat request 30 minutes later with differently formatted same phone -> merged into L-1001.
	now = now.Add(30 * time.Minute)
	second, err := svc.CreateLead(context.Background(), rakhatOp, CreateLeadInput{
		DisplayName: "Айгуль Нурланова",
		Phone:       &phoneRaw2,
		Channel:     LeadChannelWA,
		Need:        "Уточняет время приёма",
	})
	if err != nil {
		t.Fatalf("second CreateLead failed: %v", err)
	}
	if !second.Deduplicated {
		t.Fatalf("expected Deduplicated=true for repeat within 1 hour")
	}
	if second.ID != first.ID || second.Code != first.Code {
		t.Fatalf("expected same lead %s (%s), got %s (%s)", first.ID, first.Code, second.ID, second.Code)
	}
	if len(second.Timeline) != 2 {
		t.Fatalf("expected 2 timeline events after dedup, got %d", len(second.Timeline))
	}
	if second.Timeline[1].Kind != "Повторное обращение (склейка)" {
		t.Fatalf("unexpected dedup event kind: %q", second.Timeline[1].Kind)
	}

	// 3. Same phone in a DIFFERENT clinic (ndda) within 1 hour -> MUST NOT merge across tenants!
	otherClinic, err := svc.CreateLead(context.Background(), nddaOp, CreateLeadInput{
		DisplayName: "Айгуль Нурланова",
		Phone:       &phoneRaw1,
		Channel:     LeadChannelWA,
		Need:        "Консультация в NDDA",
	})
	if err != nil {
		t.Fatalf("other clinic CreateLead failed: %v", err)
	}
	if otherClinic.Deduplicated {
		t.Fatalf("must not deduplicate across different organizations")
	}
	if otherClinic.OrganizationID != "ndda" {
		t.Fatalf("expected org ndda, got %q", otherClinic.OrganizationID)
	}

	// 4. Repeat request in rakhat after > 60 minutes -> creates a NEW lead L-1002.
	now = now.Add(31 * time.Minute) // total 61 min after first
	third, err := svc.CreateLead(context.Background(), rakhatOp, CreateLeadInput{
		DisplayName: "Айгуль Нурланова",
		Phone:       &phoneRaw1,
		Channel:     LeadChannelVoice,
		Need:        "Новый запрос спустя час",
	})
	if err != nil {
		t.Fatalf("third CreateLead failed: %v", err)
	}
	if third.Deduplicated {
		t.Fatalf("expected Deduplicated=false after 60 minutes")
	}
	if third.Code != "L-1002" {
		t.Fatalf("expected code L-1002, got %q", third.Code)
	}

	// 5. Close L-1002 (done) and immediately create another lead for same phone -> creates L-1003 (done is not active).
	lead2UUID, _ := ParseUUID(third.ID)
	if _, err := svc.MarkLeadDone(context.Background(), rakhatOp, lead2UUID, QuickActionInput{}); err != nil {
		t.Fatalf("MarkLeadDone failed: %v", err)
	}
	now = now.Add(5 * time.Minute)
	fourth, err := svc.CreateLead(context.Background(), rakhatOp, CreateLeadInput{
		DisplayName: "Айгуль Нурланова",
		Phone:       &phoneRaw1,
		Channel:     LeadChannelWA,
		Need:        "Повторный визит после закрытой заявки",
	})
	if err != nil {
		t.Fatalf("fourth CreateLead failed: %v", err)
	}
	if fourth.Deduplicated {
		t.Fatalf("closed lead (status=done) must not absorb new lead")
	}
	if fourth.Code != "L-1003" {
		t.Fatalf("expected code L-1003, got %q", fourth.Code)
	}
}

func TestLeadService_TransactionRollbackOnEventFailure(t *testing.T) {
	now := time.Date(2026, 12, 5, 11, 0, 0, 0, time.UTC)
	store := newMemLeadStore(func() time.Time { return now })
	svc := NewLeadService(store, store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	svc.now = func() time.Time { return now }

	opID, _ := ParseUUID("00000000-0000-4000-8000-000000000101")
	rakhatOp := Principal{UserID: opID, OrganizationID: "rakhat", Role: RoleClinicOperator}

	// Inject failure in CreateLeadEvent: CreateLead must roll back completely.
	store.failEventOp = true
	phone := "+77019990001"
	if _, err := svc.CreateLead(context.Background(), rakhatOp, CreateLeadInput{
		DisplayName: "Тест Отката",
		Phone:       &phone,
		Channel:     LeadChannelVoice,
		Need:        "Проверка транзакции",
	}); err == nil {
		t.Fatalf("expected error when CreateLeadEvent fails")
	}
	if len(store.leads) != 0 || len(store.contacts) != 0 {
		t.Fatalf("expected full transaction rollback, got %d leads and %d contacts", len(store.leads), len(store.contacts))
	}
	if store.rollbackCnt != 1 {
		t.Fatalf("expected rollbackCnt=1, got %d", store.rollbackCnt)
	}

	// Create successfully, then inject failure on TakeLead -> status must remain "new".
	store.failEventOp = false
	created, err := svc.CreateLead(context.Background(), rakhatOp, CreateLeadInput{
		DisplayName: "Тест Отката",
		Phone:       &phone,
		Channel:     LeadChannelVoice,
		Need:        "Проверка транзакции",
	})
	if err != nil {
		t.Fatalf("CreateLead failed: %v", err)
	}

	store.failEventOp = true
	leadUUID, _ := ParseUUID(created.ID)
	if _, err := svc.TakeLead(context.Background(), rakhatOp, leadUUID); err == nil {
		t.Fatalf("expected error on TakeLead when event write fails")
	}
	persisted := store.leads[created.ID]
	if persisted.Status != LeadStatusNew {
		t.Fatalf("expected status to remain %q after rollback, got %q", LeadStatusNew, persisted.Status)
	}
}

func TestLeadService_AggregatesAndCrossOrgAssigneeBlocked(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	store := newMemLeadStore(func() time.Time { return now })
	svc := NewLeadService(store, store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	svc.now = func() time.Time { return now }

	opID, _ := ParseUUID("00000000-0000-4000-8000-000000000101")
	rakhatOp := Principal{UserID: opID, OrganizationID: "rakhat", Role: RoleClinicOperator}

	specs := []struct {
		phone  string
		status string
		amount int32
	}{
		{"+77010000001", LeadStatusNew, 15000},
		{"+77010000002", LeadStatusWork, 18000},
		{"+77010000003", LeadStatusCB, 9000},
		{"+77010000004", LeadStatusDone, 25000},
		{"+77010000005", LeadStatusNoCall, 7000},
		{"+77010000006", LeadStatusRef, 12000},
	}

	var firstLeadID pgtype.UUID
	for i, sp := range specs {
		p := sp.phone
		res, err := svc.CreateLead(context.Background(), rakhatOp, CreateLeadInput{
			DisplayName: fmt.Sprintf("Пациент %d", i+1),
			Phone:       &p,
			Channel:     LeadChannelWA,
			Status:      sp.status,
			Need:        "Запрос",
			AmountKZT:   sp.amount,
		})
		if err != nil {
			t.Fatalf("CreateLead[%d]: %v", i, err)
		}
		if i == 0 {
			firstLeadID, _ = ParseUUID(res.ID)
		}
	}

	listRes, err := svc.ListLeads(context.Background(), rakhatOp, ListLeadsFilter{Channel: "all"})
	if err != nil {
		t.Fatalf("ListLeads: %v", err)
	}
	if listRes.Aggregates.TotalCount != 6 {
		t.Fatalf("expected total_count=6, got %d", listRes.Aggregates.TotalCount)
	}
	if listRes.Aggregates.InWorkCount != 3 {
		t.Fatalf("expected in_work_count=3 (new+work+cb), got %d", listRes.Aggregates.InWorkCount)
	}
	// 15000 + 18000 + 9000 = 42000
	if listRes.Aggregates.InWorkAmountKZ != 42000 {
		t.Fatalf("expected in_work_amount_kzt=42000, got %d", listRes.Aggregates.InWorkAmountKZ)
	}

	// Attempt to assign an operator from ndda to a rakhat lead -> ErrBadRequest.
	nddaAssignee := "00000000-0000-4000-8000-000000000103"
	if _, err := svc.UpdateLead(context.Background(), rakhatOp, firstLeadID, UpdateLeadInput{
		AssigneeID: &nddaAssignee,
	}); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("expected ErrBadRequest when assigning cross-org user, got %v", err)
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

func (s *memLeadStore) UpdateLeadCallbackAt(_ context.Context, arg sqlc.UpdateLeadCallbackAtParams) (sqlc.Lead, error) {
	key := FormatUUID(arg.ID)
	l, ok := s.leads[key]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return sqlc.Lead{}, pgx.ErrNoRows
	}
	l.CallbackAt = arg.CallbackAt
	s.leads[key] = l
	return l, nil
}

func (s *memLeadStore) UpdateLeadRefusalReason(_ context.Context, arg sqlc.UpdateLeadRefusalReasonParams) (sqlc.Lead, error) {
	key := FormatUUID(arg.ID)
	l, ok := s.leads[key]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return sqlc.Lead{}, pgx.ErrNoRows
	}
	l.RefusalReason = copyStringPtr(arg.RefusalReason)
	s.leads[key] = l
	return l, nil
}

func (s *memLeadStore) CreateTask(_ context.Context, arg sqlc.CreateTaskParams) (sqlc.Task, error) {
	t := sqlc.Task{
		ID: s.nextUUID(), OrganizationID: arg.OrganizationID,
		ProjectID: arg.ProjectID, LeadID: arg.LeadID, Scope: arg.Scope, Title: arg.Title,
		AssigneeID: arg.AssigneeID, AssigneeLabel: arg.AssigneeLabel, DueAt: arg.DueAt, IsDone: arg.IsDone,
		CreatedAt: pgtype.Timestamptz{Time: s.now(), Valid: true},
	}
	s.tasks = append(s.tasks, t)
	return t, nil
}

func (s *memLeadStore) RescheduleOpenLeadTask(_ context.Context, arg sqlc.RescheduleOpenLeadTaskParams) (int64, error) {
	var n int64
	for i, t := range s.tasks {
		if t.OrganizationID == arg.OrganizationID && t.LeadID == arg.LeadID && t.Title == arg.Title && !t.IsDone {
			s.tasks[i].DueAt = arg.DueAt
			s.tasks[i].AssigneeID = arg.AssigneeID
			s.tasks[i].AssigneeLabel = arg.AssigneeLabel
			n++
		}
	}
	return n, nil
}

func (s *memLeadStore) GetDialogByID(_ context.Context, arg sqlc.GetDialogByIDParams) (sqlc.Dialog, error) {
	d, ok := s.dialogs[FormatUUID(arg.ID)]
	if !ok || d.OrganizationID != arg.OrganizationID {
		return sqlc.Dialog{}, pgx.ErrNoRows
	}
	return d, nil
}

func (s *memLeadStore) LinkDialogLead(_ context.Context, arg sqlc.LinkDialogLeadParams) (int64, error) {
	key := FormatUUID(arg.ID)
	d, ok := s.dialogs[key]
	if !ok || d.OrganizationID != arg.OrganizationID || d.LeadID.Valid {
		return 0, nil
	}
	d.LeadID = arg.LeadID
	s.dialogs[key] = d
	return 1, nil
}
