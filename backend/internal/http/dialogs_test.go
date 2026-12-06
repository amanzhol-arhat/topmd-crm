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
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TopMDHealth/topmd-crm/backend/internal/adapters"
	"github.com/TopMDHealth/topmd-crm/backend/internal/adapters/omnichannel"
	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
	httpapi "github.com/TopMDHealth/topmd-crm/backend/internal/http"
	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

type fakeHTTPDialogStore struct {
	*fakeSecurityStore
	dlgMu    sync.Mutex
	leads    map[string]sqlc.Lead
	events   map[string][]sqlc.LeadEvent
	dialogs  map[string]sqlc.Dialog
	messages map[string][]sqlc.Message
	msgSeq   int
	evtSeq   int
	now      time.Time
}

func newFakeHTTPDialogStore(t *testing.T) *fakeHTTPDialogStore {
	t.Helper()
	base := newFakeSecurityStore(t)
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

	igAru := "@aru_k"
	cAruID := mustTestUUID(t, "00000000-0000-4000-8000-000000000303")
	base.contacts[cAruID.String()] = sqlc.Contact{
		ID:             cAruID,
		OrganizationID: "rakhat",
		DisplayName:    "Аружан Касымова",
		IgUsername:     &igAru,
		Language:       "ru",
		CreatedAt:      pgtype.Timestamptz{Time: now.Add(-2 * time.Hour), Valid: true},
	}

	cRakhatID := mustTestUUID(t, "00000000-0000-4000-8000-000000000301")
	cNddaID := mustTestUUID(t, "00000000-0000-4000-8000-000000000311")

	lAruID := mustTestUUID(t, "00000000-0000-4000-8000-000000000403")
	lRakhatID := mustTestUUID(t, "00000000-0000-4000-8000-000000000401")
	lNddaID := mustTestUUID(t, "00000000-0000-4000-8000-000000000411")

	dAruID := mustTestUUID(t, "00000000-0000-4000-8000-000000000601")
	dRakhatID := mustTestUUID(t, "00000000-0000-4000-8000-000000000602")
	dNddaID := mustTestUUID(t, "00000000-0000-4000-8000-000000000605")

	return &fakeHTTPDialogStore{
		fakeSecurityStore: base,
		now:               now,
		leads: map[string]sqlc.Lead{
			lAruID.String(): {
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
			lRakhatID.String(): {
				ID:             lRakhatID,
				Code:           "L-1041",
				OrganizationID: "rakhat",
				ContactID:      cRakhatID,
				Channel:        "wa",
				LeadType:       "Перевод на оператора",
				Status:         "new",
				Need:           "Приём терапевта",
				AmountKzt:      15000,
				AssigneeLabel:  "Бот",
				CreatedAt:      pgtype.Timestamptz{Time: now.Add(-60 * time.Minute), Valid: true},
				UpdatedAt:      pgtype.Timestamptz{Time: now.Add(-60 * time.Minute), Valid: true},
			},
			lNddaID.String(): {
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
				CreatedAt:      pgtype.Timestamptz{Time: now.Add(-70 * time.Minute), Valid: true},
				UpdatedAt:      pgtype.Timestamptz{Time: now.Add(-70 * time.Minute), Valid: true},
			},
		},
		events: map[string][]sqlc.LeadEvent{},
		dialogs: map[string]sqlc.Dialog{
			dAruID.String(): {
				ID:             dAruID,
				OrganizationID: "rakhat",
				ContactID:      cAruID,
				LeadID:         lAruID,
				Channel:        "ig",
				ExternalChatID: "ig:@aru_k",
				State:          service.DialogStateBot,
				LastMessage:    "Давайте на 11:30, пожалуйста.",
				LastMessageAt:  pgtype.Timestamptz{Time: now.Add(-30 * time.Minute), Valid: true},
			},
			dRakhatID.String(): {
				ID:             dRakhatID,
				OrganizationID: "rakhat",
				ContactID:      cRakhatID,
				LeadID:         lRakhatID,
				Channel:        "wa",
				ExternalChatID: "wa:77015550134",
				State:          service.DialogStateNeedOperator,
				LastMessage:    "Нужен оператор по номеру +77015550134",
				LastMessageAt:  pgtype.Timestamptz{Time: now.Add(-10 * time.Minute), Valid: true},
			},
			dNddaID.String(): {
				ID:             dNddaID,
				OrganizationID: "ndda",
				ContactID:      cNddaID,
				LeadID:         lNddaID,
				Channel:        "wa",
				ExternalChatID: "wa:77017771026",
				State:          service.DialogStateNeedOperator,
				LastMessage:    "Диалог клиники NDDA",
				LastMessageAt:  pgtype.Timestamptz{Time: now.Add(-15 * time.Minute), Valid: true},
			},
		},
		messages: map[string][]sqlc.Message{
			dAruID.String(): {
				{
					ID:         mustTestUUID(t, "00000000-0000-4000-8000-000000000701"),
					DialogID:   dAruID,
					SenderType: service.MessageSenderPatient,
					Body:       "Здравствуйте! Можно к дерматологу?",
					CreatedAt:  pgtype.Timestamptz{Time: now.Add(-35 * time.Minute), Valid: true},
				},
				{
					ID:         mustTestUUID(t, "00000000-0000-4000-8000-000000000702"),
					DialogID:   dAruID,
					SenderType: service.MessageSenderBot,
					Body:       "Свободно в 11:30 и 14:00.",
					CreatedAt:  pgtype.Timestamptz{Time: now.Add(-32 * time.Minute), Valid: true},
				},
			},
			dNddaID.String(): {
				{
					ID:         mustTestUUID(t, "00000000-0000-4000-8000-000000000710"),
					DialogID:   dNddaID,
					SenderType: service.MessageSenderPatient,
					Body:       "Здравствуйте, NDDA!",
					CreatedAt:  pgtype.Timestamptz{Time: now.Add(-15 * time.Minute), Valid: true},
				},
			},
		},
	}
}

func (s *fakeHTTPDialogStore) RunInTx(_ context.Context, fn func(txStore service.DialogStore) error) error {
	return fn(s)
}

func (s *fakeHTTPDialogStore) GetDialogWithContactByID(_ context.Context, arg sqlc.GetDialogWithContactByIDParams) (sqlc.GetDialogWithContactByIDRow, error) {
	s.dlgMu.Lock()
	defer s.dlgMu.Unlock()
	d, ok := s.dialogs[arg.ID.String()]
	if !ok || d.OrganizationID != arg.OrganizationID {
		return sqlc.GetDialogWithContactByIDRow{}, pgx.ErrNoRows
	}
	return s.joinRow(d), nil
}

func (s *fakeHTTPDialogStore) ListDialogsWithContactFiltered(_ context.Context, arg sqlc.ListDialogsWithContactFilteredParams) ([]sqlc.ListDialogsWithContactFilteredRow, error) {
	s.dlgMu.Lock()
	defer s.dlgMu.Unlock()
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
		joined := s.joinRow(d)
		if q != "" {
			leadCode := ""
			if joined.LeadCode != nil {
				leadCode = *joined.LeadCode
			}
			leadNeed := ""
			if joined.LeadNeed != nil {
				leadNeed = *joined.LeadNeed
			}
			match := strings.Contains(strings.ToLower(leadCode), q) ||
				strings.Contains(strings.ToLower(leadNeed), q)
			if !match && arg.SearchPii {
				phone := ""
				if joined.ContactPhone != nil {
					phone = *joined.ContactPhone
				}
				ig := ""
				if joined.ContactIgUsername != nil {
					ig = *joined.ContactIgUsername
				}
				match = strings.Contains(strings.ToLower(joined.LastMessage), q) ||
					strings.Contains(strings.ToLower(joined.ExternalChatID), q) ||
					strings.Contains(strings.ToLower(joined.ContactDisplayName), q) ||
					strings.Contains(strings.ToLower(phone), q) ||
					strings.Contains(strings.ToLower(ig), q)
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
		return service.FormatUUID(out[i].ID) > service.FormatUUID(out[j].ID)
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

func (s *fakeHTTPDialogStore) AggregateDialogsFiltered(ctx context.Context, arg sqlc.AggregateDialogsFilteredParams) ([]sqlc.AggregateDialogsFilteredRow, error) {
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

func (s *fakeHTTPDialogStore) joinRow(d sqlc.Dialog) sqlc.GetDialogWithContactByIDRow {
	c := s.contacts[d.ContactID.String()]
	var leadCode, leadStatus, leadNeed *string
	if d.LeadID.Valid {
		if l, ok := s.leads[d.LeadID.String()]; ok && l.OrganizationID == d.OrganizationID {
			code, status, need := l.Code, l.Status, l.Need
			leadCode, leadStatus, leadNeed = &code, &status, &need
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

func (s *fakeHTTPDialogStore) UpdateDialogState(_ context.Context, arg sqlc.UpdateDialogStateParams) (sqlc.Dialog, error) {
	s.dlgMu.Lock()
	defer s.dlgMu.Unlock()
	d, ok := s.dialogs[arg.ID.String()]
	if !ok || d.OrganizationID != arg.OrganizationID {
		return sqlc.Dialog{}, pgx.ErrNoRows
	}
	d.State = arg.State
	s.dialogs[arg.ID.String()] = d
	return d, nil
}

func (s *fakeHTTPDialogStore) UpdateDialogLastMessage(_ context.Context, arg sqlc.UpdateDialogLastMessageParams) (sqlc.Dialog, error) {
	s.dlgMu.Lock()
	defer s.dlgMu.Unlock()
	d, ok := s.dialogs[arg.ID.String()]
	if !ok || d.OrganizationID != arg.OrganizationID {
		return sqlc.Dialog{}, pgx.ErrNoRows
	}
	d.LastMessage = arg.LastMessage
	d.LastMessageAt = arg.LastMessageAt
	s.dialogs[arg.ID.String()] = d
	return d, nil
}

func (s *fakeHTTPDialogStore) ListMessagesByDialog(_ context.Context, arg sqlc.ListMessagesByDialogParams) ([]sqlc.Message, error) {
	s.dlgMu.Lock()
	defer s.dlgMu.Unlock()
	d, ok := s.dialogs[arg.DialogID.String()]
	if !ok || d.OrganizationID != arg.OrganizationID {
		return nil, nil
	}
	msgs := s.messages[arg.DialogID.String()]
	out := make([]sqlc.Message, len(msgs))
	copy(out, msgs)
	return out, nil
}

func (s *fakeHTTPDialogStore) CreateMessage(_ context.Context, arg sqlc.CreateMessageParams) (sqlc.Message, error) {
	s.dlgMu.Lock()
	defer s.dlgMu.Unlock()
	d, ok := s.dialogs[arg.ID.String()]
	if !ok || d.OrganizationID != arg.OrganizationID {
		return sqlc.Message{}, pgx.ErrNoRows
	}
	s.msgSeq++
	var msgID pgtype.UUID
	_ = msgID.Scan(fmt.Sprintf("00000000-0000-4000-8000-%012d", 9100+s.msgSeq))
	m := sqlc.Message{
		ID:         msgID,
		DialogID:   d.ID,
		SenderType: arg.SenderType,
		SenderID:   arg.SenderID,
		Body:       arg.Body,
		CreatedAt:  pgtype.Timestamptz{Time: s.now.Add(time.Duration(s.msgSeq) * time.Second), Valid: true},
	}
	s.messages[arg.ID.String()] = append(s.messages[arg.ID.String()], m)
	return m, nil
}

func (s *fakeHTTPDialogStore) GetLeadByID(_ context.Context, arg sqlc.GetLeadByIDParams) (sqlc.Lead, error) {
	s.dlgMu.Lock()
	defer s.dlgMu.Unlock()
	l, ok := s.leads[arg.ID.String()]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return sqlc.Lead{}, pgx.ErrNoRows
	}
	return l, nil
}

func (s *fakeHTTPDialogStore) TouchLeadUpdatedAt(_ context.Context, arg sqlc.TouchLeadUpdatedAtParams) (sqlc.Lead, error) {
	s.dlgMu.Lock()
	defer s.dlgMu.Unlock()
	l, ok := s.leads[arg.ID.String()]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return sqlc.Lead{}, pgx.ErrNoRows
	}
	l.UpdatedAt = pgtype.Timestamptz{Time: s.now, Valid: true}
	s.leads[arg.ID.String()] = l
	return l, nil
}

func (s *fakeHTTPDialogStore) CreateLeadEvent(_ context.Context, arg sqlc.CreateLeadEventParams) (sqlc.LeadEvent, error) {
	s.dlgMu.Lock()
	defer s.dlgMu.Unlock()
	l, ok := s.leads[arg.ID.String()]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return sqlc.LeadEvent{}, pgx.ErrNoRows
	}
	s.evtSeq++
	var evtID pgtype.UUID
	_ = evtID.Scan(fmt.Sprintf("00000000-0000-4000-8000-%012d", 8100+s.evtSeq))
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
	s.events[arg.ID.String()] = append(s.events[arg.ID.String()], ev)
	return ev, nil
}

func newDialogTestServer(t *testing.T) (http.Handler, *fakeHTTPDialogStore, *omnichannel.FixturesClient) {
	t.Helper()
	store := newFakeHTTPDialogStore(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	broker := adapters.NewMemoryRealtimeBroker()
	realtimeSvc := service.NewRealtimeService(broker, store, logger)
	authSvc := service.NewAuthService(store, "test-dialog-jwt-secret", time.Hour)
	omni := omnichannel.NewFixturesClient()
	dialogSvc := service.NewDialogService(store, store, omni, realtimeSvc, logger)

	router := httpapi.NewRouter(httpapi.RouterOptions{
		Auth:     authSvc,
		Dialogs:  dialogSvc,
		Realtime: realtimeSvc,
		Source:   "fixtures",
	})
	return router, store, omni
}

func TestDialogsHTTPRBACAndTenantIsolation(t *testing.T) {
	router, _, _ := newDialogTestServer(t)

	rakhatCookie := loginAs(t, router, "operator@rakhat.kz", testPassword)
	nddaCookie := loginAs(t, router, "operator@ndda.kz", testPassword)
	supportCookie := loginAs(t, router, "support@topmd.kz", testPassword)
	teamCookie := loginAs(t, router, "team@topmd.kz", testPassword)

	const (
		aruDialogID  = "00000000-0000-4000-8000-000000000601"
		nddaDialogID = "00000000-0000-4000-8000-000000000605"
	)

	cases := []struct {
		name       string
		method     string
		path       string
		body       string
		cookie     *http.Cookie
		wantStatus int
	}{
		{
			name:       "unauthenticated list rejected",
			method:     http.MethodGet,
			path:       "/api/dialogs",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "rakhat operator lists own dialogs (ignores client org override)",
			method:     http.MethodGet,
			path:       "/api/dialogs?organization_id=ndda",
			cookie:     rakhatCookie,
			wantStatus: http.StatusOK,
		},
		{
			name:       "rakhat operator cannot read ndda dialog messages",
			method:     http.MethodGet,
			path:       "/api/dialogs/" + nddaDialogID + "/messages",
			cookie:     rakhatCookie,
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "rakhat operator cannot takeover ndda dialog",
			method:     http.MethodPost,
			path:       "/api/dialogs/" + nddaDialogID + "/takeover",
			cookie:     rakhatCookie,
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "rakhat operator cannot send message to ndda dialog",
			method:     http.MethodPost,
			path:       "/api/dialogs/" + nddaDialogID + "/messages",
			body:       `{"body":"Попытка доступа"}`,
			cookie:     rakhatCookie,
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "ndda operator cannot read rakhat dialog messages",
			method:     http.MethodGet,
			path:       "/api/dialogs/" + aruDialogID + "/messages",
			cookie:     nddaCookie,
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "topmd_team forbidden from dialogs",
			method:     http.MethodGet,
			path:       "/api/dialogs",
			cookie:     teamCookie,
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "topmd_support can read dialogs with PII masking",
			method:     http.MethodGet,
			path:       "/api/dialogs",
			cookie:     supportCookie,
			wantStatus: http.StatusOK,
		},
		{
			name:       "topmd_support forbidden from takeover",
			method:     http.MethodPost,
			path:       "/api/dialogs/" + aruDialogID + "/takeover",
			cookie:     supportCookie,
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "topmd_support forbidden from sending messages",
			method:     http.MethodPost,
			path:       "/api/dialogs/" + aruDialogID + "/messages",
			body:       `{"body":"test"}`,
			cookie:     supportCookie,
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "topmd_support forbidden from release",
			method:     http.MethodPost,
			path:       "/api/dialogs/" + aruDialogID + "/release",
			body:       `{"action":"close"}`,
			cookie:     supportCookie,
			wantStatus: http.StatusForbidden,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var bodyReader io.Reader
			if tc.body != "" {
				bodyReader = bytes.NewBufferString(tc.body)
			}
			req := httptest.NewRequest(tc.method, tc.path, bodyReader)
			if tc.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			if tc.cookie != nil {
				req.AddCookie(tc.cookie)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("got HTTP %d, want %d; body=%s", rec.Code, tc.wantStatus, rec.Body.String())
			}

			if tc.cookie == supportCookie && tc.wantStatus == http.StatusOK {
				raw := rec.Body.String()
				if strings.Contains(raw, "+77015550134") || strings.Contains(raw, "@aru_k") {
					t.Fatalf("PII leaked to topmd_support: %s", raw)
				}
			}
		})
	}
}

func TestDialogsHTTPTakeoverMessageReleaseEndToEnd(t *testing.T) {
	router, store, omni := newDialogTestServer(t)
	rakhatCookie := loginAs(t, router, "operator@rakhat.kz", testPassword)
	const aruDialogID = "00000000-0000-4000-8000-000000000601"

	// 1. Initial list: 1 need_operator, 1 bot.
	req := httptest.NewRequest(http.MethodGet, "/api/dialogs", nil)
	req.AddCookie(rakhatCookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/dialogs failed: %d %s", rec.Code, rec.Body.String())
	}
	var listRes service.DialogListResponse
	if err := json.NewDecoder(rec.Body).Decode(&listRes); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(listRes.Items) != 2 || listRes.NeedOperatorCount != 1 {
		t.Fatalf("expected 2 rakhat dialogs and need_operator_count=1, got %+v", listRes)
	}

	// 2. Takeover @aru_k (empty body supported).
	req = httptest.NewRequest(http.MethodPost, "/api/dialogs/"+aruDialogID+"/takeover", nil)
	req.AddCookie(rakhatCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST takeover failed: %d %s", rec.Code, rec.Body.String())
	}
	var takeRes service.TakeoverDialogResult
	if err := json.NewDecoder(rec.Body).Decode(&takeRes); err != nil {
		t.Fatalf("decode takeover: %v", err)
	}
	if takeRes.Dialog.State != service.DialogStateNeedOperator || !takeRes.BotPaused {
		t.Fatalf("unexpected takeover result: %+v", takeRes)
	}
	if !omni.IsBotPaused("rakhat", "ig", "ig:@aru_k") {
		t.Fatalf("expected PauseBot called for @aru_k")
	}
	if len(store.events["00000000-0000-4000-8000-000000000403"]) != 1 {
		t.Fatalf("expected lead_events entry created on takeover")
	}

	// 3. Send operator message.
	req = httptest.NewRequest(http.MethodPost, "/api/dialogs/"+aruDialogID+"/messages", bytes.NewBufferString(`{"body":"Записала вас на субботу 11:30!"}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(rakhatCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST messages failed: %d %s", rec.Code, rec.Body.String())
	}
	var sendRes service.SendDialogMessageResult
	if err := json.NewDecoder(rec.Body).Decode(&sendRes); err != nil {
		t.Fatalf("decode send: %v", err)
	}
	if sendRes.Message.SenderType != service.MessageSenderOperator || sendRes.Message.Body != "Записала вас на субботу 11:30!" {
		t.Fatalf("unexpected sent message: %+v", sendRes.Message)
	}

	// 4. Fetch messages history: should now have 3 messages.
	req = httptest.NewRequest(http.MethodGet, "/api/dialogs/"+aruDialogID+"/messages", nil)
	req.AddCookie(rakhatCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET messages failed: %d %s", rec.Code, rec.Body.String())
	}
	var msgsRes service.DialogMessagesResponse
	if err := json.NewDecoder(rec.Body).Decode(&msgsRes); err != nil {
		t.Fatalf("decode messages: %v", err)
	}
	if len(msgsRes.Messages) != 3 {
		t.Fatalf("expected 3 messages after operator reply, got %d", len(msgsRes.Messages))
	}
	// CRM-19: operator messages carry the author's name instead of a generic «Оператор».
	if sendRes.Message.SenderName != "Оператор 1 (Айгерим)" {
		t.Fatalf("sent message sender_name = %q", sendRes.Message.SenderName)
	}
	for _, m := range msgsRes.Messages {
		if m.SenderType == service.MessageSenderOperator && m.SenderName != "Оператор 1 (Айгерим)" {
			t.Fatalf("history operator message sender_name = %q", m.SenderName)
		}
		if m.SenderType != service.MessageSenderOperator && m.SenderName != "" {
			t.Fatalf("non-operator message must not carry sender_name: %+v", m)
		}
	}

	// 5. Release (close): state -> closed, subsequent send -> 409 Conflict.
	req = httptest.NewRequest(http.MethodPost, "/api/dialogs/"+aruDialogID+"/release", bytes.NewBufferString(`{"action":"close"}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(rakhatCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST release failed: %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/api/dialogs/"+aruDialogID+"/messages", bytes.NewBufferString(`{"body":"Сообщение в закрытый диалог"}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(rakhatCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict on closed dialog, got %d: %s", rec.Code, rec.Body.String())
	}
}
