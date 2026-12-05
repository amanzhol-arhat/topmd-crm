package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TopMDHealth/topmd-crm/backend/internal/adapters"
	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
)

type fakeWebhookStore struct {
	mu       sync.Mutex
	orgs     map[string]sqlc.Organization
	contacts map[string]sqlc.Contact
	leads    map[string]sqlc.Lead
	events   map[string][]sqlc.LeadEvent
	dialogs  map[string]sqlc.Dialog
	messages map[string][]sqlc.Message
	tasks    map[string]sqlc.Task
	nextSeq  int
	now      func() time.Time
}

func newFakeWebhookStore() *fakeWebhookStore {
	s := &fakeWebhookStore{
		orgs:     make(map[string]sqlc.Organization),
		contacts: make(map[string]sqlc.Contact),
		leads:    make(map[string]sqlc.Lead),
		events:   make(map[string][]sqlc.LeadEvent),
		dialogs:  make(map[string]sqlc.Dialog),
		messages: make(map[string][]sqlc.Message),
		tasks:    make(map[string]sqlc.Task),
		nextSeq:  1,
		now:      func() time.Time { return time.Now().UTC() },
	}
	s.orgs["rakhat"] = sqlc.Organization{
		ID:       "rakhat",
		Name:     "Клиника «Рахат»",
		Settings: []byte(`{"timezone":"Asia/Almaty","working_hours":"08:00-20:00","support_access":true}`),
	}
	s.orgs["ndda"] = sqlc.Organization{
		ID:       "ndda",
		Name:     "NDDA",
		Settings: []byte(`{"timezone":"Asia/Almaty","working_hours":"09:00-19:00","support_access":true}`),
	}
	s.orgs["topmd_internal"] = sqlc.Organization{
		ID:       "topmd_internal",
		Name:     "TopMD",
		Settings: []byte(`{"timezone":"Asia/Almaty","support_access":false}`),
	}
	return s
}

func (f *fakeWebhookStore) nextUUID() pgtype.UUID {
	f.nextSeq++
	var b [16]byte
	b[14] = byte(f.nextSeq >> 8)
	b[15] = byte(f.nextSeq)
	b[6] = 0x40
	b[8] = 0x80
	return pgtype.UUID{Bytes: b, Valid: true}
}

func (f *fakeWebhookStore) RunInTx(_ context.Context, fn func(txStore WebhookStore) error) error {
	return fn(f)
}

func (f *fakeWebhookStore) GetOrganizationByID(_ context.Context, id string) (sqlc.Organization, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o, ok := f.orgs[id]
	if !ok {
		return sqlc.Organization{}, pgx.ErrNoRows
	}
	return o, nil
}

func (f *fakeWebhookStore) ListOrganizations(_ context.Context) ([]sqlc.Organization, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]sqlc.Organization, 0, len(f.orgs))
	for _, o := range f.orgs {
		out = append(out, o)
	}
	return out, nil
}

func (f *fakeWebhookStore) GetContactByID(_ context.Context, arg sqlc.GetContactByIDParams) (sqlc.Contact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.contacts[FormatUUID(arg.ID)]
	if !ok || c.OrganizationID != arg.OrganizationID {
		return sqlc.Contact{}, pgx.ErrNoRows
	}
	return c, nil
}

func (f *fakeWebhookStore) GetContactByPhone(_ context.Context, arg sqlc.GetContactByPhoneParams) (sqlc.Contact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.contacts {
		if c.OrganizationID == arg.OrganizationID && c.Phone != nil && arg.Phone != nil && *c.Phone == *arg.Phone {
			return c, nil
		}
	}
	return sqlc.Contact{}, pgx.ErrNoRows
}

func (f *fakeWebhookStore) GetContactByIGUsername(_ context.Context, arg sqlc.GetContactByIGUsernameParams) (sqlc.Contact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.contacts {
		if c.OrganizationID == arg.OrganizationID && c.IgUsername != nil && arg.IgUsername != nil && *c.IgUsername == *arg.IgUsername {
			return c, nil
		}
	}
	return sqlc.Contact{}, pgx.ErrNoRows
}

func (f *fakeWebhookStore) UpsertContactByPhone(_ context.Context, arg sqlc.UpsertContactByPhoneParams) (sqlc.Contact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, c := range f.contacts {
		if c.OrganizationID == arg.OrganizationID && c.Phone != nil && arg.Phone != nil && *c.Phone == *arg.Phone {
			if arg.DisplayName != "" {
				c.DisplayName = arg.DisplayName
			}
			f.contacts[k] = c
			return c, nil
		}
	}
	id := f.nextUUID()
	c := sqlc.Contact{
		ID:             id,
		OrganizationID: arg.OrganizationID,
		DisplayName:    arg.DisplayName,
		Phone:          copyStringPtr(arg.Phone),
		IgUsername:     copyStringPtr(arg.IgUsername),
		Language:       arg.Language,
		LastFilial:     copyStringPtr(arg.LastFilial),
		CreatedAt:      pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}
	f.contacts[FormatUUID(id)] = c
	return c, nil
}

func (f *fakeWebhookStore) UpsertContactByIGUsername(_ context.Context, arg sqlc.UpsertContactByIGUsernameParams) (sqlc.Contact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, c := range f.contacts {
		if c.OrganizationID == arg.OrganizationID && c.IgUsername != nil && arg.IgUsername != nil && *c.IgUsername == *arg.IgUsername {
			if arg.DisplayName != "" {
				c.DisplayName = arg.DisplayName
			}
			f.contacts[k] = c
			return c, nil
		}
	}
	id := f.nextUUID()
	c := sqlc.Contact{
		ID:             id,
		OrganizationID: arg.OrganizationID,
		DisplayName:    arg.DisplayName,
		Phone:          copyStringPtr(arg.Phone),
		IgUsername:     copyStringPtr(arg.IgUsername),
		Language:       arg.Language,
		LastFilial:     copyStringPtr(arg.LastFilial),
		CreatedAt:      pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}
	f.contacts[FormatUUID(id)] = c
	return c, nil
}

func (f *fakeWebhookStore) CreateContact(_ context.Context, arg sqlc.CreateContactParams) (sqlc.Contact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := f.nextUUID()
	c := sqlc.Contact{
		ID:             id,
		OrganizationID: arg.OrganizationID,
		DisplayName:    arg.DisplayName,
		Phone:          copyStringPtr(arg.Phone),
		IgUsername:     copyStringPtr(arg.IgUsername),
		Language:       arg.Language,
		LastFilial:     copyStringPtr(arg.LastFilial),
		CreatedAt:      pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}
	f.contacts[FormatUUID(id)] = c
	return c, nil
}

func (f *fakeWebhookStore) LockLeadOrgSequence(_ context.Context, _ string) error {
	return nil
}

func (f *fakeWebhookStore) NextLeadCodeNumber(_ context.Context, organizationID string) (int32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	maxNum := int32(1000)
	for _, l := range f.leads {
		if l.OrganizationID != organizationID {
			continue
		}
		var n int32
		if _, err := fmt.Sscanf(l.Code, "L-%d", &n); err == nil && n > maxNum {
			maxNum = n
		}
	}
	return maxNum + 1, nil
}

func (f *fakeWebhookStore) GetLeadByID(_ context.Context, arg sqlc.GetLeadByIDParams) (sqlc.Lead, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	l, ok := f.leads[FormatUUID(arg.ID)]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return sqlc.Lead{}, pgx.ErrNoRows
	}
	return l, nil
}

func (f *fakeWebhookStore) GetLeadByCode(_ context.Context, arg sqlc.GetLeadByCodeParams) (sqlc.Lead, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, l := range f.leads {
		if l.OrganizationID == arg.OrganizationID && l.Code == arg.Code {
			return l, nil
		}
	}
	return sqlc.Lead{}, pgx.ErrNoRows
}

func (f *fakeWebhookStore) FindRecentActiveLeadByContact(_ context.Context, arg sqlc.FindRecentActiveLeadByContactParams) (sqlc.Lead, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var best sqlc.Lead
	found := false
	for _, l := range f.leads {
		if l.OrganizationID != arg.OrganizationID || l.ContactID != arg.ContactID {
			continue
		}
		if l.Status != LeadStatusNew && l.Status != LeadStatusWork && l.Status != LeadStatusCB {
			continue
		}
		if l.CreatedAt.Time.Before(arg.CreatedAt.Time) {
			continue
		}
		if !found || l.CreatedAt.Time.After(best.CreatedAt.Time) {
			best = l
			found = true
		}
	}
	if !found {
		return sqlc.Lead{}, pgx.ErrNoRows
	}
	return best, nil
}

func (f *fakeWebhookStore) FindLatestLeadByContact(_ context.Context, arg sqlc.FindLatestLeadByContactParams) (sqlc.Lead, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var best sqlc.Lead
	found := false
	for _, l := range f.leads {
		if l.OrganizationID != arg.OrganizationID || l.ContactID != arg.ContactID {
			continue
		}
		if !found || l.CreatedAt.Time.After(best.CreatedAt.Time) {
			best = l
			found = true
		}
	}
	if !found {
		return sqlc.Lead{}, pgx.ErrNoRows
	}
	return best, nil
}

func (f *fakeWebhookStore) CreateLead(_ context.Context, arg sqlc.CreateLeadParams) (sqlc.Lead, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := f.nextUUID()
	now := f.now()
	l := sqlc.Lead{
		ID:             id,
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
		CreatedAt:      pgtype.Timestamptz{Time: now, Valid: true},
		UpdatedAt:      pgtype.Timestamptz{Time: now, Valid: true},
	}
	f.leads[FormatUUID(id)] = l
	return l, nil
}

func (f *fakeWebhookStore) UpdateLead(_ context.Context, arg sqlc.UpdateLeadParams) (sqlc.Lead, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := FormatUUID(arg.ID)
	l, ok := f.leads[k]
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
	l.UpdatedAt = pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	f.leads[k] = l
	return l, nil
}

func (f *fakeWebhookStore) TouchLeadUpdatedAt(_ context.Context, arg sqlc.TouchLeadUpdatedAtParams) (sqlc.Lead, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := FormatUUID(arg.ID)
	l, ok := f.leads[k]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return sqlc.Lead{}, pgx.ErrNoRows
	}
	l.UpdatedAt = pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	f.leads[k] = l
	return l, nil
}

func (f *fakeWebhookStore) ListLeadEventsByLead(_ context.Context, arg sqlc.ListLeadEventsByLeadParams) ([]sqlc.LeadEvent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := FormatUUID(arg.LeadID)
	l, ok := f.leads[k]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return nil, nil
	}
	return append([]sqlc.LeadEvent(nil), f.events[k]...), nil
}

func (f *fakeWebhookStore) CreateLeadEvent(_ context.Context, arg sqlc.CreateLeadEventParams) (sqlc.LeadEvent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := FormatUUID(arg.ID)
	l, ok := f.leads[k]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return sqlc.LeadEvent{}, pgx.ErrNoRows
	}
	ev := sqlc.LeadEvent{
		ID:        f.nextUUID(),
		LeadID:    arg.ID,
		ActorType: arg.ActorType,
		ActorID:   arg.ActorID,
		Kind:      arg.Kind,
		Body:      arg.Body,
		Metadata:  append([]byte(nil), arg.Metadata...),
		CreatedAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}
	f.events[k] = append(f.events[k], ev)
	return ev, nil
}

func (f *fakeWebhookStore) dialogKey(orgID, ch, extID string) string {
	return orgID + "|" + ch + "|" + extID
}

func (f *fakeWebhookStore) GetDialogByExternalChatID(_ context.Context, arg sqlc.GetDialogByExternalChatIDParams) (sqlc.Dialog, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.dialogs[f.dialogKey(arg.OrganizationID, arg.Channel, arg.ExternalChatID)]
	if !ok {
		return sqlc.Dialog{}, pgx.ErrNoRows
	}
	return d, nil
}

func (f *fakeWebhookStore) UpsertDialogByExternalChat(_ context.Context, arg sqlc.UpsertDialogByExternalChatParams) (sqlc.Dialog, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := f.dialogKey(arg.OrganizationID, arg.Channel, arg.ExternalChatID)
	d, exists := f.dialogs[k]
	if !exists {
		d = sqlc.Dialog{
			ID:             f.nextUUID(),
			OrganizationID: arg.OrganizationID,
			Channel:        arg.Channel,
			ExternalChatID: arg.ExternalChatID,
		}
	}
	d.ContactID = arg.ContactID
	if arg.LeadID.Valid {
		d.LeadID = arg.LeadID
	}
	d.State = arg.State
	if arg.LastMessage != "" {
		d.LastMessage = arg.LastMessage
	}
	d.LastMessageAt = arg.LastMessageAt
	f.dialogs[k] = d
	return d, nil
}

func (f *fakeWebhookStore) CreateMessage(_ context.Context, arg sqlc.CreateMessageParams) (sqlc.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := FormatUUID(arg.ID)
	m := sqlc.Message{
		ID:         f.nextUUID(),
		DialogID:   arg.ID,
		SenderType: arg.SenderType,
		SenderID:   arg.SenderID,
		Body:       arg.Body,
		CreatedAt:  pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}
	f.messages[k] = append(f.messages[k], m)
	return m, nil
}

func (f *fakeWebhookStore) CreateTask(_ context.Context, arg sqlc.CreateTaskParams) (sqlc.Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := f.nextUUID()
	t := sqlc.Task{
		ID:             id,
		OrganizationID: arg.OrganizationID,
		ProjectID:      arg.ProjectID,
		LeadID:         arg.LeadID,
		Scope:          arg.Scope,
		Title:          arg.Title,
		AssigneeID:     arg.AssigneeID,
		AssigneeLabel:  arg.AssigneeLabel,
		DueAt:          arg.DueAt,
		IsDone:         arg.IsDone,
		CreatedAt:      pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}
	f.tasks[FormatUUID(id)] = t
	return t, nil
}

func (f *fakeWebhookStore) ListTasksByLead(_ context.Context, arg sqlc.ListTasksByLeadParams) ([]sqlc.Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]sqlc.Task, 0)
	for _, t := range f.tasks {
		if t.OrganizationID == arg.OrganizationID && t.LeadID == arg.LeadID {
			out = append(out, t)
		}
	}
	return out, nil
}

type recordingPublisher struct {
	mu     sync.Mutex
	events []publishedRecord
}

type publishedRecord struct {
	orgID     string
	eventType string
	payload   any
}

func (r *recordingPublisher) PublishEvent(_ context.Context, orgID, eventType string, payload any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, publishedRecord{
		orgID:     orgID,
		eventType: eventType,
		payload:   payload,
	})
	return nil
}

func (r *recordingPublisher) types() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.events))
	for _, e := range r.events {
		out = append(out, e.eventType)
	}
	return out
}

func TestWebhookService_OmnichannelDedupEscalationAndMerge(t *testing.T) {
	store := newFakeWebhookStore()
	dedup := adapters.NewMemoryDedupStore()
	pub := &recordingPublisher{}
	svc := NewWebhookService(store, store, dedup, pub, "fixtures", slog.Default())

	// Fixed daytime timestamp: 12:30 Asia/Almaty (07:30 UTC).
	daytime := time.Date(2026, 12, 6, 7, 30, 0, 0, time.UTC)
	store.now = func() time.Time { return daytime }
	svc.now = func() time.Time { return daytime }

	phone := "+7 (701) 555-22-33"
	res1, err := svc.HandleOmnichannel(context.Background(), OmnichannelWebhookInput{
		EventID:        "evt-wa-001",
		OrganizationID: "rakhat",
		Channel:        LeadChannelWA,
		ExternalChatID: "wa-chat-1",
		DisplayName:    "Дана Серикова",
		Phone:          &phone,
		Message:        "Здравствуйте! Сколько стоит УЗИ?",
		AmountKZT:      12000,
	})
	if err != nil {
		t.Fatalf("HandleOmnichannel first call failed: %v", err)
	}
	if res1.DuplicateEvent || res1.LeadDeduplicated || res1.IsNight {
		t.Fatalf("unexpected flags on first call: %+v", res1)
	}
	if res1.Lead == nil || res1.Lead.Code != "L-1001" {
		t.Fatalf("expected lead L-1001, got %+v", res1.Lead)
	}
	if res1.Dialog == nil || res1.Dialog.State != DialogStateBot {
		t.Fatalf("expected dialog state=bot, got %+v", res1.Dialog)
	}
	if res1.Message == nil || res1.Message.Body != "Здравствуйте! Сколько стоит УЗИ?" {
		t.Fatalf("expected message saved, got %+v", res1.Message)
	}
	if res1.NightTask != nil {
		t.Fatalf("did not expect night task during working hours")
	}

	// Duplicate event_id must be ignored idempotently.
	dupRes, err := svc.HandleOmnichannel(context.Background(), OmnichannelWebhookInput{
		EventID:        "evt-wa-001",
		OrganizationID: "rakhat",
		Channel:        LeadChannelWA,
		ExternalChatID: "wa-chat-1",
		DisplayName:    "Дана Серикова",
		Phone:          &phone,
		Message:        "Здравствуйте! Сколько стоит УЗИ?",
	})
	if err != nil {
		t.Fatalf("duplicate HandleOmnichannel failed: %v", err)
	}
	if !dupRes.DuplicateEvent || dupRes.Status != "duplicate" {
		t.Fatalf("expected duplicate_event=true, got %+v", dupRes)
	}
	if len(store.leads) != 1 {
		t.Fatalf("expected 1 lead after duplicate webhook, got %d", len(store.leads))
	}

	// Follow-up escalation with new event_id within 1 hour: merges into L-1001 and changes state to need_operator.
	res2, err := svc.HandleOmnichannel(context.Background(), OmnichannelWebhookInput{
		EventID:        "evt-wa-002",
		OrganizationID: "rakhat",
		Channel:        LeadChannelWA,
		ExternalChatID: "wa-chat-1",
		DisplayName:    "Дана Серикова",
		Phone:          &phone,
		Message:        "Переведите на оператора, пожалуйста",
		Escalate:       true,
	})
	if err != nil {
		t.Fatalf("escalation HandleOmnichannel failed: %v", err)
	}
	if !res2.LeadDeduplicated {
		t.Fatalf("expected lead deduplication within 1 hour")
	}
	if res2.Lead.Code != "L-1001" {
		t.Fatalf("expected merged lead L-1001, got %s", res2.Lead.Code)
	}
	if res2.Dialog.State != DialogStateNeedOperator {
		t.Fatalf("expected state=need_operator, got %s", res2.Dialog.State)
	}

	wantEvents := []string{
		EventLeadCreated, EventDialogMessage, EventDialogStateChanged,
		EventLeadUpdated, EventDialogMessage, EventDialogStateChanged,
	}
	gotEvents := pub.types()
	if len(gotEvents) != len(wantEvents) {
		t.Fatalf("published events = %v, want %v", gotEvents, wantEvents)
	}
	for i := range wantEvents {
		if gotEvents[i] != wantEvents[i] {
			t.Fatalf("event[%d] = %s, want %s", i, gotEvents[i], wantEvents[i])
		}
	}
}

func TestWebhookService_VoiceNightLeadCreates0800Task(t *testing.T) {
	almaty := time.FixedZone("Asia/Almaty", 5*3600)

	cases := []struct {
		name         string
		occurredAt   time.Time
		isNightFlag  bool
		wantNight    bool
		wantDueLocal time.Time
	}{
		{
			name:         "evening call 22:40 Almaty creates task for 08:00 next day",
			occurredAt:   time.Date(2026, 12, 5, 22, 40, 0, 0, almaty),
			isNightFlag:  false,
			wantNight:    true,
			wantDueLocal: time.Date(2026, 12, 6, 8, 0, 0, 0, almaty),
		},
		{
			name:         "early morning call 02:15 Almaty creates task for 08:00 same morning",
			occurredAt:   time.Date(2026, 12, 6, 2, 15, 0, 0, almaty),
			isNightFlag:  false,
			wantNight:    true,
			wantDueLocal: time.Date(2026, 12, 6, 8, 0, 0, 0, almaty),
		},
		{
			name:         "explicit is_night=true flag during day triggers night lead and 08:00 next day task",
			occurredAt:   time.Date(2026, 12, 6, 14, 0, 0, 0, almaty),
			isNightFlag:  true,
			wantNight:    true,
			wantDueLocal: time.Date(2026, 12, 7, 8, 0, 0, 0, almaty),
		},
		{
			name:        "daytime call 11:00 Almaty without night flag creates normal booking lead",
			occurredAt:  time.Date(2026, 12, 6, 11, 0, 0, 0, almaty),
			isNightFlag: false,
			wantNight:   false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeWebhookStore()
			svc := NewWebhookService(store, store, adapters.NewMemoryDedupStore(), &recordingPublisher{}, "fixtures", slog.Default())
			ts := tc.occurredAt.UTC()

			res, err := svc.HandleVoice(context.Background(), VoiceWebhookInput{
				EventID:        "evt-voice-" + tc.name,
				OrganizationID: "rakhat",
				CallID:         "call-hubtalk-1",
				DisplayName:    "Айгуль Нурланова",
				Phone:          "+7 701 555 01 34",
				Transcript:     "Пациент: Хочу записаться к терапевту на завтра.",
				AISummary:      "Пациентка просила перезвонить утром для записи к терапевту.",
				DurationSec:    85,
				AmountKZT:      15000,
				IsNight:        tc.isNightFlag,
				OccurredAt:     &ts,
			})
			if err != nil {
				t.Fatalf("HandleVoice failed: %v", err)
			}

			if res.IsNight != tc.wantNight {
				t.Fatalf("is_night = %v, want %v", res.IsNight, tc.wantNight)
			}

			if tc.wantNight {
				if res.Lead.LeadType != LeadTypeNightCallback {
					t.Fatalf("lead_type = %q, want %q", res.Lead.LeadType, LeadTypeNightCallback)
				}
				if res.Dialog.State != DialogStateNightCallback {
					t.Fatalf("dialog.state = %q, want %q", res.Dialog.State, DialogStateNightCallback)
				}
				if res.NightTask == nil {
					t.Fatalf("expected night_task to be created")
				}
				if res.NightTask.Scope != TaskScopeClinic {
					t.Fatalf("night task scope = %q, want clinic", res.NightTask.Scope)
				}
				if res.NightTask.DueAt == nil || !res.NightTask.DueAt.Equal(tc.wantDueLocal.UTC()) {
					t.Fatalf("night task due_at = %v, want %v", res.NightTask.DueAt, tc.wantDueLocal.UTC())
				}
			} else {
				if res.Lead.LeadType == LeadTypeNightCallback {
					t.Fatalf("unexpected night lead_type for daytime call")
				}
				if res.NightTask != nil {
					t.Fatalf("unexpected night_task for daytime call")
				}
			}
		})
	}
}

func TestWebhookService_BinotelReconciliationAndTenantIsolation(t *testing.T) {
	store := newFakeWebhookStore()
	pub := &recordingPublisher{}
	svc := NewWebhookService(store, store, adapters.NewMemoryDedupStore(), pub, "fixtures", slog.Default())

	// Seed a lead in rakhat via voice webhook.
	voiceRes, err := svc.HandleVoice(context.Background(), VoiceWebhookInput{
		EventID:        "evt-v-seed",
		OrganizationID: "rakhat",
		CallID:         "call-1",
		DisplayName:    "Ерлан Ахметов",
		Phone:          "+77075551122",
		Transcript:     "Нужна запись к ЛОРу",
		AISummary:      "Запись к ЛОРу",
		DurationSec:    45,
	})
	if err != nil {
		t.Fatalf("seed voice webhook failed: %v", err)
	}

	// Cross-tenant attempt: ndda cannot attach Binotel event to rakhat's lead.
	_, err = svc.HandleBinotel(context.Background(), BinotelWebhookInput{
		EventID:        "evt-binotel-cross-tenant",
		OrganizationID: "ndda",
		CallID:         "b-999",
		LeadID:         voiceRes.Lead.ID,
		OperatorName:   "Оператор NDDA",
		Disposition:    "ANSWERED",
		DurationSec:    30,
	})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound on cross-tenant binotel webhook, got %v", err)
	}

	// Valid rakhat reconciliation by phone.
	binRes, err := svc.HandleBinotel(context.Background(), BinotelWebhookInput{
		EventID:        "evt-binotel-ok-1",
		OrganizationID: "rakhat",
		CallID:         "b-101",
		Phone:          "+7 (707) 555-11-22",
		OperatorName:   "Оператор 1 (Айгерим)",
		OperatorExt:    "101",
		Disposition:    "ANSWERED",
		DurationSec:    68,
		Note:           "Пациент подтвердил визит",
	})
	if err != nil {
		t.Fatalf("HandleBinotel failed: %v", err)
	}
	if binRes.Lead == nil || len(binRes.Lead.Timeline) < 2 {
		t.Fatalf("expected Binotel event in timeline, got %+v", binRes.Lead)
	}
	lastEv := binRes.Lead.Timeline[len(binRes.Lead.Timeline)-1]
	if lastEv.Kind != LeadEventKindBinotel {
		t.Fatalf("last timeline kind = %q, want %q", lastEv.Kind, LeadEventKindBinotel)
	}

	var meta map[string]any
	if err := json.Unmarshal(lastEv.Metadata, &meta); err != nil {
		t.Fatalf("unmarshal binotel metadata: %v", err)
	}
	if meta["call_id"] != "b-101" || meta["disposition"] != "ANSWERED" {
		t.Fatalf("unexpected binotel metadata: %+v", meta)
	}
}

func TestWebhookService_SimulateOnlyInFixturesMode(t *testing.T) {
	store := newFakeWebhookStore()

	httpSvc := NewWebhookService(store, store, adapters.NewMemoryDedupStore(), &recordingPublisher{}, "http", slog.Default())
	if _, err := httpSvc.SimulateWebhook(context.Background(), SimulateWebhookInput{}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden in http mode, got %v", err)
	}

	fixSvc := NewWebhookService(store, store, adapters.NewMemoryDedupStore(), &recordingPublisher{}, "fixtures", slog.Default())
	res, err := fixSvc.SimulateWebhook(context.Background(), SimulateWebhookInput{
		Kind:     "omnichannel",
		Channel:  "wa",
		Escalate: true,
	})
	if err != nil {
		t.Fatalf("SimulateWebhook in fixtures mode failed: %v", err)
	}
	if res.Lead == nil || res.Dialog == nil || res.Dialog.State != DialogStateNeedOperator {
		t.Fatalf("unexpected simulation result: %+v", res)
	}
}
