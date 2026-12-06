package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TopMDHealth/topmd-crm/backend/internal/adapters/omnichannel"
	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
)

type fakeDialogStore struct {
	mu       sync.Mutex
	orgs     map[string]sqlc.Organization
	users    map[string]sqlc.User
	contacts map[string]sqlc.Contact
	leads    map[string]sqlc.Lead
	events   map[string][]sqlc.LeadEvent
	dialogs  map[string]sqlc.Dialog
	messages map[string][]sqlc.Message
	msgSeq   int
	evtSeq   int
	now      time.Time
}

func newFakeDialogStore(t *testing.T) *fakeDialogStore {
	t.Helper()
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

	phoneRakhat := "+77015550134"
	igAru := "@aru_k"
	phoneNdda := "+77017771026"

	rakhatOpID := mustParseUUID(t, "00000000-0000-4000-8000-000000000101")
	nddaOpID := mustParseUUID(t, "00000000-0000-4000-8000-000000000103")
	cAruID := mustParseUUID(t, "00000000-0000-4000-8000-000000000303")
	cMaratID := mustParseUUID(t, "00000000-0000-4000-8000-000000000302")
	cNddaID := mustParseUUID(t, "00000000-0000-4000-8000-000000000311")
	lAruID := mustParseUUID(t, "00000000-0000-4000-8000-000000000403")
	lMaratID := mustParseUUID(t, "00000000-0000-4000-8000-000000000402")
	lNddaID := mustParseUUID(t, "00000000-0000-4000-8000-000000000411")
	dAruID := mustParseUUID(t, "00000000-0000-4000-8000-000000000601")
	dMaratID := mustParseUUID(t, "00000000-0000-4000-8000-000000000602")
	dNddaID := mustParseUUID(t, "00000000-0000-4000-8000-000000000605")

	return &fakeDialogStore{
		now: now,
		orgs: map[string]sqlc.Organization{
			"rakhat": {ID: "rakhat", Name: "Клиника «Рахат»", Settings: []byte(`{"support_access":true}`)},
			"ndda":   {ID: "ndda", Name: "NDDA", Settings: []byte(`{"support_access":false}`)},
		},
		users: map[string]sqlc.User{
			"00000000-0000-4000-8000-000000000101": {
				ID:             rakhatOpID,
				OrganizationID: "rakhat",
				Email:          "operator@rakhat.kz",
				FullName:       "Оператор 1 (Айгерим)",
				Role:           string(RoleClinicOperator),
				IsActive:       true,
			},
			"00000000-0000-4000-8000-000000000103": {
				ID:             nddaOpID,
				OrganizationID: "ndda",
				Email:          "operator@ndda.kz",
				FullName:       "Оператор NDDA (Динара)",
				Role:           string(RoleClinicOperator),
				IsActive:       true,
			},
		},
		contacts: map[string]sqlc.Contact{
			FormatUUID(cAruID): {
				ID:             cAruID,
				OrganizationID: "rakhat",
				DisplayName:    "Аружан Касымова",
				IgUsername:     &igAru,
				Language:       "ru",
				CreatedAt:      pgtype.Timestamptz{Time: now.Add(-2 * time.Hour), Valid: true},
			},
			FormatUUID(cMaratID): {
				ID:             cMaratID,
				OrganizationID: "rakhat",
				DisplayName:    "Марат Сериков",
				Phone:          &phoneRakhat,
				Language:       "ru",
				CreatedAt:      pgtype.Timestamptz{Time: now.Add(-2 * time.Hour), Valid: true},
			},
			FormatUUID(cNddaID): {
				ID:             cNddaID,
				OrganizationID: "ndda",
				DisplayName:    "Бауыржан Есенов",
				Phone:          &phoneNdda,
				Language:       "ru",
				CreatedAt:      pgtype.Timestamptz{Time: now.Add(-2 * time.Hour), Valid: true},
			},
		},
		leads: map[string]sqlc.Lead{
			FormatUUID(lAruID): {
				ID:             lAruID,
				Code:           "L-1039",
				OrganizationID: "rakhat",
				ContactID:      cAruID,
				Channel:        "ig",
				LeadType:       "Запись",
				Status:         "new",
				Need:           "Консультация дерматолога",
				AmountKzt:      10000,
				AssigneeLabel:  "Бот",
				CreatedAt:      pgtype.Timestamptz{Time: now.Add(-90 * time.Minute), Valid: true},
				UpdatedAt:      pgtype.Timestamptz{Time: now.Add(-90 * time.Minute), Valid: true},
			},
			FormatUUID(lMaratID): {
				ID:             lMaratID,
				Code:           "L-1040",
				OrganizationID: "rakhat",
				ContactID:      cMaratID,
				Channel:        "wa",
				LeadType:       "Перевод на оператора",
				Status:         "new",
				Need:           "УЗИ брюшной полости",
				AmountKzt:      12500,
				AssigneeLabel:  "Бот",
				CreatedAt:      pgtype.Timestamptz{Time: now.Add(-70 * time.Minute), Valid: true},
				UpdatedAt:      pgtype.Timestamptz{Time: now.Add(-70 * time.Minute), Valid: true},
			},
			FormatUUID(lNddaID): {
				ID:             lNddaID,
				Code:           "L-1026",
				OrganizationID: "ndda",
				ContactID:      cNddaID,
				Channel:        "wa",
				LeadType:       "Запись",
				Status:         "new",
				Need:           "Консультация NDDA",
				AmountKzt:      25000,
				AssigneeLabel:  "Бот",
				CreatedAt:      pgtype.Timestamptz{Time: now.Add(-80 * time.Minute), Valid: true},
				UpdatedAt:      pgtype.Timestamptz{Time: now.Add(-80 * time.Minute), Valid: true},
			},
		},
		events: map[string][]sqlc.LeadEvent{},
		dialogs: map[string]sqlc.Dialog{
			FormatUUID(dAruID): {
				ID:             dAruID,
				OrganizationID: "rakhat",
				ContactID:      cAruID,
				LeadID:         lAruID,
				Channel:        "ig",
				ExternalChatID: "ig:@aru_k",
				State:          DialogStateBot,
				LastMessage:    "Давайте на 11:30, пожалуйста.",
				LastMessageAt:  pgtype.Timestamptz{Time: now.Add(-30 * time.Minute), Valid: true},
			},
			FormatUUID(dMaratID): {
				ID:             dMaratID,
				OrganizationID: "rakhat",
				ContactID:      cMaratID,
				LeadID:         lMaratID,
				Channel:        "wa",
				ExternalChatID: "wa:77015550134",
				State:          DialogStateNeedOperator,
				LastMessage:    "Подключаю оператора для +77015550134",
				LastMessageAt:  pgtype.Timestamptz{Time: now.Add(-10 * time.Minute), Valid: true},
			},
			FormatUUID(dNddaID): {
				ID:             dNddaID,
				OrganizationID: "ndda",
				ContactID:      cNddaID,
				LeadID:         lNddaID,
				Channel:        "wa",
				ExternalChatID: "wa:77017771026",
				State:          DialogStateNeedOperator,
				LastMessage:    "Запрос в NDDA",
				LastMessageAt:  pgtype.Timestamptz{Time: now.Add(-20 * time.Minute), Valid: true},
			},
		},
		messages: map[string][]sqlc.Message{
			FormatUUID(dAruID): {
				{
					ID:         mustParseUUID(t, "00000000-0000-4000-8000-000000000701"),
					DialogID:   dAruID,
					SenderType: MessageSenderPatient,
					Body:       "Здравствуйте! Есть ли запись к дерматологу?",
					CreatedAt:  pgtype.Timestamptz{Time: now.Add(-40 * time.Minute), Valid: true},
				},
				{
					ID:         mustParseUUID(t, "00000000-0000-4000-8000-000000000702"),
					DialogID:   dAruID,
					SenderType: MessageSenderBot,
					Body:       "Свободны окна в 11:30 и 14:00.",
					CreatedAt:  pgtype.Timestamptz{Time: now.Add(-35 * time.Minute), Valid: true},
				},
			},
			FormatUUID(dMaratID): {
				{
					ID:         mustParseUUID(t, "00000000-0000-4000-8000-000000000704"),
					DialogID:   dMaratID,
					SenderType: MessageSenderPatient,
					Body:       "Мой номер +77015550134, Марат Сериков, хочу УЗИ",
					CreatedAt:  pgtype.Timestamptz{Time: now.Add(-12 * time.Minute), Valid: true},
				},
			},
		},
	}
}

func (s *fakeDialogStore) RunInTx(_ context.Context, fn func(txStore DialogStore) error) error {
	return fn(s)
}

func (s *fakeDialogStore) GetOrganizationByID(_ context.Context, id string) (sqlc.Organization, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orgs[id]
	if !ok {
		return sqlc.Organization{}, pgx.ErrNoRows
	}
	return o, nil
}

func (s *fakeDialogStore) ListOrganizations(_ context.Context) ([]sqlc.Organization, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]sqlc.Organization, 0, len(s.orgs))
	for _, o := range s.orgs {
		out = append(out, o)
	}
	return out, nil
}

func (s *fakeDialogStore) GetUserByID(_ context.Context, arg sqlc.GetUserByIDParams) (sqlc.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[FormatUUID(arg.ID)]
	if !ok || u.OrganizationID != arg.OrganizationID {
		return sqlc.User{}, pgx.ErrNoRows
	}
	return u, nil
}

func (s *fakeDialogStore) GetDialogWithContactByID(_ context.Context, arg sqlc.GetDialogWithContactByIDParams) (sqlc.GetDialogWithContactByIDRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.dialogs[FormatUUID(arg.ID)]
	if !ok || d.OrganizationID != arg.OrganizationID {
		return sqlc.GetDialogWithContactByIDRow{}, pgx.ErrNoRows
	}
	return s.joinDialogRow(d), nil
}

func (s *fakeDialogStore) ListDialogsWithContactFiltered(_ context.Context, arg sqlc.ListDialogsWithContactFilteredParams) ([]sqlc.ListDialogsWithContactFilteredRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]sqlc.ListDialogsWithContactFilteredRow, 0)
	q := strings.ToLower(strings.TrimSpace(arg.Query))
	for _, d := range s.dialogs {
		if d.OrganizationID != arg.OrganizationID {
			continue
		}
		if arg.Channel != "" && d.Channel != arg.Channel {
			continue
		}
		if arg.State != "" && d.State != arg.State {
			continue
		}
		joined := s.joinDialogRow(d)
		if q != "" {
			match := strings.Contains(strings.ToLower(derefString(joined.LeadCode)), q) ||
				strings.Contains(strings.ToLower(derefString(joined.LeadNeed)), q)
			if !match && arg.SearchPii {
				match = strings.Contains(strings.ToLower(joined.LastMessage), q) ||
					strings.Contains(strings.ToLower(joined.ExternalChatID), q) ||
					strings.Contains(strings.ToLower(joined.ContactDisplayName), q) ||
					strings.Contains(strings.ToLower(derefString(joined.ContactPhone)), q) ||
					strings.Contains(strings.ToLower(derefString(joined.ContactIgUsername)), q)
			}
			if !match {
				continue
			}
		}
		out = append(out, sqlc.ListDialogsWithContactFilteredRow(joined))
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].LastMessageAt.Time.Equal(out[j].LastMessageAt.Time) {
			return out[i].LastMessageAt.Time.After(out[j].LastMessageAt.Time)
		}
		return FormatUUID(out[i].ID) > FormatUUID(out[j].ID)
	})
	if arg.RowOffset > 0 {
		if int(arg.RowOffset) >= len(out) {
			return []sqlc.ListDialogsWithContactFilteredRow{}, nil
		}
		out = out[arg.RowOffset:]
	}
	if arg.RowLimit > 0 && int(arg.RowLimit) < len(out) {
		out = out[:arg.RowLimit]
	}
	return out, nil
}

func (s *fakeDialogStore) AggregateDialogsFiltered(ctx context.Context, arg sqlc.AggregateDialogsFilteredParams) ([]sqlc.AggregateDialogsFilteredRow, error) {
	rows, err := s.ListDialogsWithContactFiltered(ctx, sqlc.ListDialogsWithContactFilteredParams{
		OrganizationID: arg.OrganizationID,
		Channel:        arg.Channel,
		State:          arg.State,
		Query:          arg.Query,
		SearchPii:      arg.SearchPii,
	})
	if err != nil {
		return nil, err
	}
	byState := make(map[string]int64)
	for _, r := range rows {
		byState[r.State]++
	}
	out := make([]sqlc.AggregateDialogsFilteredRow, 0, len(byState))
	for st, cnt := range byState {
		out = append(out, sqlc.AggregateDialogsFilteredRow{State: st, DialogCount: cnt})
	}
	return out, nil
}

func (s *fakeDialogStore) joinDialogRow(d sqlc.Dialog) sqlc.GetDialogWithContactByIDRow {
	c := s.contacts[FormatUUID(d.ContactID)]
	var (
		leadCode   *string
		leadStatus *string
		leadNeed   *string
	)
	if d.LeadID.Valid {
		if l, ok := s.leads[FormatUUID(d.LeadID)]; ok && l.OrganizationID == d.OrganizationID {
			code := l.Code
			status := l.Status
			need := l.Need
			leadCode = &code
			leadStatus = &status
			leadNeed = &need
		}
	}
	return sqlc.GetDialogWithContactByIDRow{
		ID:                 d.ID,
		OrganizationID:     d.OrganizationID,
		ContactID:          d.ContactID,
		LeadID:             d.LeadID,
		Channel:            d.Channel,
		ExternalChatID:     d.ExternalChatID,
		State:              d.State,
		LastMessage:        d.LastMessage,
		LastMessageAt:      d.LastMessageAt,
		ContactDisplayName: c.DisplayName,
		ContactPhone:       c.Phone,
		ContactIgUsername:  c.IgUsername,
		ContactLanguage:    c.Language,
		ContactLastFilial:  c.LastFilial,
		ContactCreatedAt:   c.CreatedAt,
		LeadCode:           leadCode,
		LeadStatus:         leadStatus,
		LeadNeed:           leadNeed,
	}
}

func (s *fakeDialogStore) UpdateDialogState(_ context.Context, arg sqlc.UpdateDialogStateParams) (sqlc.Dialog, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := FormatUUID(arg.ID)
	d, ok := s.dialogs[id]
	if !ok || d.OrganizationID != arg.OrganizationID {
		return sqlc.Dialog{}, pgx.ErrNoRows
	}
	d.State = arg.State
	s.dialogs[id] = d
	return d, nil
}

func (s *fakeDialogStore) UpdateDialogLastMessage(_ context.Context, arg sqlc.UpdateDialogLastMessageParams) (sqlc.Dialog, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := FormatUUID(arg.ID)
	d, ok := s.dialogs[id]
	if !ok || d.OrganizationID != arg.OrganizationID {
		return sqlc.Dialog{}, pgx.ErrNoRows
	}
	d.LastMessage = arg.LastMessage
	d.LastMessageAt = arg.LastMessageAt
	s.dialogs[id] = d
	return d, nil
}

func (s *fakeDialogStore) ListMessagesByDialog(_ context.Context, arg sqlc.ListMessagesByDialogParams) ([]sqlc.Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := FormatUUID(arg.DialogID)
	d, ok := s.dialogs[id]
	if !ok || d.OrganizationID != arg.OrganizationID {
		return nil, nil
	}
	msgs := s.messages[id]
	out := make([]sqlc.Message, len(msgs))
	copy(out, msgs)
	return out, nil
}

func (s *fakeDialogStore) CreateMessage(_ context.Context, arg sqlc.CreateMessageParams) (sqlc.Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := FormatUUID(arg.ID)
	d, ok := s.dialogs[id]
	if !ok || d.OrganizationID != arg.OrganizationID {
		return sqlc.Message{}, pgx.ErrNoRows
	}
	s.msgSeq++
	var msgID pgtype.UUID
	_ = msgID.Scan(fmt.Sprintf("00000000-0000-4000-8000-%012d", 9000+s.msgSeq))
	m := sqlc.Message{
		ID:         msgID,
		DialogID:   d.ID,
		SenderType: arg.SenderType,
		SenderID:   arg.SenderID,
		Body:       arg.Body,
		CreatedAt:  pgtype.Timestamptz{Time: s.now.Add(time.Duration(s.msgSeq) * time.Second), Valid: true},
	}
	s.messages[id] = append(s.messages[id], m)
	return m, nil
}

func (s *fakeDialogStore) GetLeadByID(_ context.Context, arg sqlc.GetLeadByIDParams) (sqlc.Lead, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.leads[FormatUUID(arg.ID)]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return sqlc.Lead{}, pgx.ErrNoRows
	}
	return l, nil
}

func (s *fakeDialogStore) TouchLeadUpdatedAt(_ context.Context, arg sqlc.TouchLeadUpdatedAtParams) (sqlc.Lead, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := FormatUUID(arg.ID)
	l, ok := s.leads[id]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return sqlc.Lead{}, pgx.ErrNoRows
	}
	l.UpdatedAt = pgtype.Timestamptz{Time: s.now, Valid: true}
	s.leads[id] = l
	return l, nil
}

func (s *fakeDialogStore) CreateLeadEvent(_ context.Context, arg sqlc.CreateLeadEventParams) (sqlc.LeadEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := FormatUUID(arg.ID)
	l, ok := s.leads[id]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return sqlc.LeadEvent{}, pgx.ErrNoRows
	}
	s.evtSeq++
	var evtID pgtype.UUID
	_ = evtID.Scan(fmt.Sprintf("00000000-0000-4000-8000-%012d", 8000+s.evtSeq))
	ev := sqlc.LeadEvent{
		ID:        evtID,
		LeadID:    l.ID,
		ActorType: arg.ActorType,
		ActorID:   arg.ActorID,
		Kind:      arg.Kind,
		Body:      arg.Body,
		Metadata:  arg.Metadata,
		CreatedAt: pgtype.Timestamptz{Time: s.now, Valid: true},
	}
	s.events[id] = append(s.events[id], ev)
	return ev, nil
}

type dialogRecordedEvent struct {
	orgID     string
	eventType string
	payload   any
}

type dialogEventRecorder struct {
	mu     sync.Mutex
	events []dialogRecordedEvent
}

func (p *dialogEventRecorder) PublishEvent(_ context.Context, orgID, eventType string, payload any) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.events = append(p.events, dialogRecordedEvent{orgID: orgID, eventType: eventType, payload: payload})
	return nil
}

func mustParseUUID(t *testing.T, raw string) pgtype.UUID {
	t.Helper()
	u, err := ParseUUID(raw)
	if err != nil {
		t.Fatalf("ParseUUID(%q): %v", raw, err)
	}
	return u
}

func TestDialogServiceTakeoverSendReleaseFlow(t *testing.T) {
	store := newFakeDialogStore(t)
	omni := omnichannel.NewFixturesClient()
	pub := &dialogEventRecorder{}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	svc := NewDialogService(store, store, omni, pub, logger)
	ctx := context.Background()

	rakhatOp := Principal{
		UserID:         mustParseUUID(t, "00000000-0000-4000-8000-000000000101"),
		OrganizationID: "rakhat",
		Role:           RoleClinicOperator,
	}
	aruDialogID := mustParseUUID(t, "00000000-0000-4000-8000-000000000601")

	// 1. List dialogs strictly scoped to rakhat (2 dialogs, ndda excluded).
	listRes, err := svc.ListDialogs(ctx, rakhatOp, ListDialogsFilter{})
	if err != nil {
		t.Fatalf("ListDialogs failed: %v", err)
	}
	if len(listRes.Items) != 2 || listRes.NeedOperatorCount != 1 || listRes.Counts.Bot != 1 {
		t.Fatalf("unexpected list result: items=%d counts=%+v", len(listRes.Items), listRes.Counts)
	}

	// 2. Takeover @aru_k dialog: pauses bot, sets state=need_operator, writes lead_events, pushes SSE.
	takeRes, err := svc.TakeoverDialog(ctx, rakhatOp, aruDialogID, TakeoverDialogInput{})
	if err != nil {
		t.Fatalf("TakeoverDialog failed: %v", err)
	}
	if takeRes.PreviousState != DialogStateBot || takeRes.Dialog.State != DialogStateNeedOperator || !takeRes.BotPaused {
		t.Fatalf("unexpected takeover result: %+v", takeRes)
	}
	if !omni.IsBotPaused("rakhat", "ig", "ig:@aru_k") {
		t.Fatalf("expected OmnichannelClient.PauseBot to be invoked for ig:@aru_k")
	}
	leadEvents := store.events["00000000-0000-4000-8000-000000000403"]
	if len(leadEvents) != 1 || leadEvents[0].Kind != LeadEventKindDialogTakeover {
		t.Fatalf("expected takeover event in lead_events, got %+v", leadEvents)
	}

	// 3. Send operator message: calls SendMessage, saves message, updates last_message, pushes SSE.
	sendRes, err := svc.SendDialogMessage(ctx, rakhatOp, aruDialogID, SendDialogMessageInput{
		Body: "Здравствуйте! Записала вас к дерматологу на субботу 11:30.",
	})
	if err != nil {
		t.Fatalf("SendDialogMessage failed: %v", err)
	}
	if sendRes.Message.SenderType != MessageSenderOperator || sendRes.ExternalMessageID == "" {
		t.Fatalf("unexpected send result: %+v", sendRes)
	}
	if sendRes.Dialog.LastMessage != "Здравствуйте! Записала вас к дерматологу на субботу 11:30." {
		t.Fatalf("dialog last_message not updated: %q", sendRes.Dialog.LastMessage)
	}
	if len(omni.SentMessages()) != 1 {
		t.Fatalf("expected 1 outbound omnichannel message, got %d", len(omni.SentMessages()))
	}

	// 4. Release back to bot: calls ResumeBot, sets state=bot, writes lead_events.
	relBot, err := svc.ReleaseDialog(ctx, rakhatOp, aruDialogID, ReleaseDialogInput{Action: DialogReleaseActionBot})
	if err != nil {
		t.Fatalf("ReleaseDialog(bot) failed: %v", err)
	}
	if relBot.Dialog.State != DialogStateBot || relBot.BotPaused {
		t.Fatalf("unexpected release(bot) result: %+v", relBot)
	}
	if omni.IsBotPaused("rakhat", "ig", "ig:@aru_k") {
		t.Fatalf("expected ResumeBot to unpause bot")
	}

	// 5. Close dialog: sets state=closed, blocks further replies with ErrDialogClosed.
	relClose, err := svc.ReleaseDialog(ctx, rakhatOp, aruDialogID, ReleaseDialogInput{Action: DialogReleaseActionClose})
	if err != nil {
		t.Fatalf("ReleaseDialog(close) failed: %v", err)
	}
	if relClose.Dialog.State != DialogStateClosed {
		t.Fatalf("expected state=closed, got %q", relClose.Dialog.State)
	}
	if _, err := svc.SendDialogMessage(ctx, rakhatOp, aruDialogID, SendDialogMessageInput{Body: "после закрытия"}); !errors.Is(err, ErrDialogClosed) {
		t.Fatalf("expected ErrDialogClosed, got %v", err)
	}

	// Verify SSE events emitted for dialog state changes & messages.
	var hasStateChanged, hasDialogMessage bool
	for _, ev := range pub.events {
		if ev.orgID != "rakhat" {
			t.Fatalf("unexpected org in published event: %s", ev.orgID)
		}
		if ev.eventType == EventDialogStateChanged {
			hasStateChanged = true
		}
		if ev.eventType == EventDialogMessage {
			hasDialogMessage = true
		}
	}
	if !hasStateChanged || !hasDialogMessage {
		t.Fatalf("expected both dialog.state_changed and dialog.message SSE events, got %+v", pub.events)
	}
}

func TestDialogServiceTenantIsolationAndPIIMasking(t *testing.T) {
	store := newFakeDialogStore(t)
	omni := omnichannel.NewFixturesClient()
	svc := NewDialogService(store, store, omni, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx := context.Background()

	rakhatOp := Principal{
		UserID:         mustParseUUID(t, "00000000-0000-4000-8000-000000000101"),
		OrganizationID: "rakhat",
		Role:           RoleClinicOperator,
	}
	supportUser := Principal{
		UserID:         mustParseUUID(t, "00000000-0000-4000-8000-000000000105"),
		OrganizationID: "topmd_internal",
		Role:           RoleTopMDSupport,
	}
	teamUser := Principal{
		UserID:         mustParseUUID(t, "00000000-0000-4000-8000-000000000104"),
		OrganizationID: "topmd_internal",
		Role:           RoleTopMDTeam,
	}

	nddaDialogID := mustParseUUID(t, "00000000-0000-4000-8000-000000000605")
	maratDialogID := mustParseUUID(t, "00000000-0000-4000-8000-000000000602")

	// Cross-tenant access by rakhat operator to ndda dialog must fail with ErrNotFound.
	if _, err := svc.GetDialogMessages(ctx, rakhatOp, nddaDialogID, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-tenant GetDialogMessages, got %v", err)
	}
	if _, err := svc.TakeoverDialog(ctx, rakhatOp, nddaDialogID, TakeoverDialogInput{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-tenant TakeoverDialog, got %v", err)
	}
	if _, err := svc.SendDialogMessage(ctx, rakhatOp, nddaDialogID, SendDialogMessageInput{Body: "hi"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-tenant SendDialogMessage, got %v", err)
	}
	if _, err := svc.ReleaseDialog(ctx, rakhatOp, nddaDialogID, ReleaseDialogInput{Action: DialogReleaseActionClose}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-tenant ReleaseDialog, got %v", err)
	}

	// topmd_team is forbidden from all dialog endpoints.
	if _, err := svc.ListDialogs(ctx, teamUser, ListDialogsFilter{}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for topmd_team ListDialogs, got %v", err)
	}

	// topmd_support sees only support_access=true orgs (rakhat, not ndda) with PII Masking.
	supportList, err := svc.ListDialogs(ctx, supportUser, ListDialogsFilter{})
	if err != nil {
		t.Fatalf("topmd_support ListDialogs failed: %v", err)
	}
	if len(supportList.Items) != 2 {
		t.Fatalf("expected 2 rakhat dialogs for support, got %d", len(supportList.Items))
	}
	for _, item := range supportList.Items {
		if item.OrganizationID != "rakhat" {
			t.Fatalf("ndda (support_access=false) leaked to support: %s", item.OrganizationID)
		}
		if !item.Contact.PIIMasked {
			t.Fatalf("expected pii_masked=true for support")
		}
		raw, _ := json.Marshal(item)
		if strings.Contains(string(raw), "+77015550134") || strings.Contains(string(raw), "Марат Сериков") || strings.Contains(string(raw), "@aru_k") {
			t.Fatalf("PII leaked in support dialog list item: %s", string(raw))
		}
	}

	// topmd_support reading messages must get redacted message bodies.
	supportMsgs, err := svc.GetDialogMessages(ctx, supportUser, maratDialogID, "")
	if err != nil {
		t.Fatalf("topmd_support GetDialogMessages failed: %v", err)
	}
	rawMsgs, _ := json.Marshal(supportMsgs)
	if strings.Contains(string(rawMsgs), "+77015550134") || strings.Contains(string(rawMsgs), "Марат Сериков") {
		t.Fatalf("PII leaked in support dialog messages: %s", string(rawMsgs))
	}

	// topmd_support mutations must fail with ErrForbidden.
	if _, err := svc.TakeoverDialog(ctx, supportUser, maratDialogID, TakeoverDialogInput{}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for support TakeoverDialog, got %v", err)
	}
	if _, err := svc.SendDialogMessage(ctx, supportUser, maratDialogID, SendDialogMessageInput{Body: "x"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for support SendDialogMessage, got %v", err)
	}
	if _, err := svc.ReleaseDialog(ctx, supportUser, maratDialogID, ReleaseDialogInput{}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for support ReleaseDialog, got %v", err)
	}
}

func (s *fakeDialogStore) ListUserNamesByOrg(_ context.Context, orgID string) ([]sqlc.ListUserNamesByOrgRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]sqlc.ListUserNamesByOrgRow, 0)
	for _, u := range s.users {
		if u.OrganizationID == orgID {
			out = append(out, sqlc.ListUserNamesByOrgRow{ID: u.ID, FullName: u.FullName})
		}
	}
	return out, nil
}
