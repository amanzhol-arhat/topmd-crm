package httpapi_test

// CRM-19: responsible operator, callback with auto-task, comments, refusal reason,
// "my callbacks" filter, author names and lead creation from a dialog.

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

const (
	leadL1041ID      = "00000000-0000-4000-8000-000000000401"
	leadL1026NDDAID  = "00000000-0000-4000-8000-000000000411"
	rakhatOperatorID = "00000000-0000-4000-8000-000000000101"
	rakhatAdminID    = "00000000-0000-4000-8000-000000000102"
	nddaOperatorID   = "00000000-0000-4000-8000-000000000103"
	disabledUserID   = "00000000-0000-4000-8000-000000000106"
)

func decodeLeadDetail(t *testing.T, body []byte) service.LeadDetailDTO {
	t.Helper()
	var d service.LeadDetailDTO
	if err := json.Unmarshal(body, &d); err != nil {
		t.Fatalf("decode lead detail: %v (body=%s)", err, body)
	}
	return d
}

func lastEvent(t *testing.T, d service.LeadDetailDTO) service.LeadEventDTO {
	t.Helper()
	if len(d.Timeline) == 0 {
		t.Fatalf("empty timeline")
	}
	return d.Timeline[len(d.Timeline)-1]
}

func listLeadCodes(t *testing.T, router http.Handler, cookie *http.Cookie, query string) []string {
	t.Helper()
	rec := doRequest(t, router, http.MethodGet, "/api/leads"+query, cookie, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/leads%s = %d (body=%s)", query, rec.Code, rec.Body.String())
	}
	var res service.LeadListResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	codes := make([]string, 0, len(res.Items))
	for _, l := range res.Items {
		codes = append(codes, l.Code)
	}
	return codes
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func TestLeadOperator_AssigneeHistoryWithNames(t *testing.T) {
	router, _ := newLeadsTestRouter(t)
	admin := loginAs(t, router, "admin@rakhat.kz", testPassword)

	rec := doRequest(t, router, http.MethodPatch, "/api/leads/"+leadL1041ID, admin, map[string]any{"assignee_id": rakhatOperatorID})
	if rec.Code != http.StatusOK {
		t.Fatalf("assign = %d (body=%s)", rec.Code, rec.Body.String())
	}
	d := decodeLeadDetail(t, rec.Body.Bytes())
	if d.AssigneeLabel != "Оператор 1 (Айгерим)" {
		t.Fatalf("assignee_label = %q", d.AssigneeLabel)
	}
	ev := lastEvent(t, d)
	if ev.ActorName != "Администратор (Рахат)" {
		t.Fatalf("actor_name = %q, want admin's name", ev.ActorName)
	}
	if !strings.Contains(ev.Body, "Бот → Оператор 1 (Айгерим)") {
		t.Fatalf("history body = %q, want from → to names", ev.Body)
	}

	// Reassign to the admin: history shows both names.
	rec = doRequest(t, router, http.MethodPatch, "/api/leads/"+leadL1041ID, admin, map[string]any{"assignee_id": rakhatAdminID})
	if rec.Code != http.StatusOK {
		t.Fatalf("reassign = %d (body=%s)", rec.Code, rec.Body.String())
	}
	if body := lastEvent(t, decodeLeadDetail(t, rec.Body.Bytes())).Body; !strings.Contains(body, "Оператор 1 (Айгерим) → Администратор (Рахат)") {
		t.Fatalf("reassign history body = %q", body)
	}

	// Only active staff of the same clinic can be responsible.
	for name, id := range map[string]string{
		"disabled employee":   disabledUserID,
		"other clinic's user": nddaOperatorID,
	} {
		rec = doRequest(t, router, http.MethodPatch, "/api/leads/"+leadL1041ID, admin, map[string]any{"assignee_id": id})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: assign = %d, want 400", name, rec.Code)
		}
	}
}

func TestLeadOperator_CallbackCreatesTaskAndMyCallbacksFilter(t *testing.T) {
	router, store := newLeadsTestRouter(t)
	operator := loginAs(t, router, "operator@rakhat.kz", testPassword)
	admin := loginAs(t, router, "admin@rakhat.kz", testPassword)

	at := time.Now().Add(3 * time.Hour).UTC().Truncate(time.Minute)
	rec := doRequest(t, router, http.MethodPost, "/api/leads/"+leadL1041ID+"/callback", operator,
		map[string]any{"callback_at": at.Format(time.RFC3339), "note": "просила после обеда"})
	if rec.Code != http.StatusOK {
		t.Fatalf("callback = %d (body=%s)", rec.Code, rec.Body.String())
	}
	d := decodeLeadDetail(t, rec.Body.Bytes())
	if d.Status != service.LeadStatusCB {
		t.Fatalf("status = %q, want cb", d.Status)
	}
	if d.CallbackAt == nil || !d.CallbackAt.Equal(at) {
		t.Fatalf("callback_at = %v, want %v", d.CallbackAt, at)
	}
	// Unassigned lead: whoever schedules the call becomes responsible.
	if d.AssigneeID != rakhatOperatorID {
		t.Fatalf("assignee_id = %q, want the operator", d.AssigneeID)
	}
	ev := lastEvent(t, d)
	if ev.Kind != "Перезвон" || ev.ActorName != "Оператор 1 (Айгерим)" || !strings.Contains(ev.Body, "просила после обеда") {
		t.Fatalf("callback event = %+v", ev)
	}

	callbackTasks := func() []sqlc.Task {
		store.mu.Lock()
		defer store.mu.Unlock()
		var out []sqlc.Task
		for _, task := range store.tasks {
			if service.FormatUUID(task.LeadID) == leadL1041ID {
				out = append(out, task)
			}
		}
		return out
	}
	tasks := callbackTasks()
	if len(tasks) != 1 {
		t.Fatalf("callback tasks = %d, want 1", len(tasks))
	}
	task := tasks[0]
	if task.Title != "Перезвонить по заявке L-1041" || task.Scope != "clinic" || task.IsDone {
		t.Fatalf("task = %+v", task)
	}
	if !task.DueAt.Valid || !task.DueAt.Time.Equal(at) || service.FormatUUID(task.AssigneeID) != rakhatOperatorID {
		t.Fatalf("task due/assignee = %v / %s", task.DueAt, service.FormatUUID(task.AssigneeID))
	}
	if strings.Contains(task.Title, "Айгуль") {
		t.Fatalf("task title must not contain patient PII: %q", task.Title)
	}

	// Rescheduling moves the open task instead of creating a duplicate.
	later := at.Add(24 * time.Hour)
	rec = doRequest(t, router, http.MethodPost, "/api/leads/"+leadL1041ID+"/callback", operator,
		map[string]any{"callback_at": later.Format(time.RFC3339)})
	if rec.Code != http.StatusOK {
		t.Fatalf("reschedule = %d (body=%s)", rec.Code, rec.Body.String())
	}
	if tasks = callbackTasks(); len(tasks) != 1 || !tasks[0].DueAt.Time.Equal(later) {
		t.Fatalf("after reschedule tasks = %+v", tasks)
	}

	// «Мои → Перезвон»: the operator finds the lead, the admin does not (not theirs).
	if codes := listLeadCodes(t, router, operator, "?assignee=me&status=cb"); len(codes) != 1 || codes[0] != "L-1041" {
		t.Fatalf("operator my callbacks = %v, want [L-1041]", codes)
	}
	if codes := listLeadCodes(t, router, admin, "?assignee=me&status=cb"); len(codes) != 0 {
		t.Fatalf("admin my callbacks = %v, want empty", codes)
	}
	if codes := listLeadCodes(t, router, admin, "?assignee="+rakhatOperatorID); !contains(codes, "L-1041") {
		t.Fatalf("admin filter by operator = %v, want L-1041", codes)
	}
	if codes := listLeadCodes(t, router, admin, "?assignee=none"); contains(codes, "L-1041") {
		t.Fatalf("assignee=none must exclude the assigned lead: %v", codes)
	}
	if rec = doRequest(t, router, http.MethodGet, "/api/leads?assignee=garbage", admin, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid assignee filter = %d, want 400", rec.Code)
	}

	// Leaving «Перезвонить» clears the callback time.
	rec = doRequest(t, router, http.MethodPatch, "/api/leads/"+leadL1041ID, operator, map[string]any{"status": "work"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status work = %d", rec.Code)
	}
	if d = decodeLeadDetail(t, rec.Body.Bytes()); d.CallbackAt != nil {
		t.Fatalf("callback_at must be cleared outside cb, got %v", d.CallbackAt)
	}
}

func TestLeadOperator_CallbackValidationAndAccess(t *testing.T) {
	router, _ := newLeadsTestRouter(t)
	operator := loginAs(t, router, "operator@rakhat.kz", testPassword)
	support := loginAs(t, router, "support@topmd.kz", testPassword)
	nddaOperator := loginAs(t, router, "operator@ndda.kz", testPassword)
	future := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)

	cases := []struct {
		name   string
		cookie *http.Cookie
		lead   string
		body   map[string]any
		want   int
	}{
		{"past time", operator, leadL1041ID, map[string]any{"callback_at": time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339)}, http.StatusBadRequest},
		{"bad format", operator, leadL1041ID, map[string]any{"callback_at": "завтра в 15"}, http.StatusBadRequest},
		{"too far", operator, leadL1041ID, map[string]any{"callback_at": time.Now().AddDate(1, 0, 0).UTC().Format(time.RFC3339)}, http.StatusBadRequest},
		{"support is read-only", support, leadL1041ID, map[string]any{"callback_at": future}, http.StatusForbidden},
		{"other clinic's lead", nddaOperator, leadL1041ID, map[string]any{"callback_at": future}, http.StatusNotFound},
		{"own clinic ok", nddaOperator, leadL1026NDDAID, map[string]any{"callback_at": future}, http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := doRequest(t, router, http.MethodPost, "/api/leads/"+tc.lead+"/callback", tc.cookie, tc.body)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}

func TestLeadOperator_Comments(t *testing.T) {
	router, _ := newLeadsTestRouter(t)
	operator := loginAs(t, router, "operator@rakhat.kz", testPassword)
	support := loginAs(t, router, "support@topmd.kz", testPassword)
	nddaOperator := loginAs(t, router, "operator@ndda.kz", testPassword)

	rec := doRequest(t, router, http.MethodPost, "/api/leads/"+leadL1041ID+"/comments", operator, map[string]any{"text": "  Пациентка просит женщину-врача  "})
	if rec.Code != http.StatusCreated {
		t.Fatalf("comment = %d (body=%s)", rec.Code, rec.Body.String())
	}
	ev := lastEvent(t, decodeLeadDetail(t, rec.Body.Bytes()))
	if ev.Kind != "Комментарий" || ev.Body != "Пациентка просит женщину-врача" || ev.ActorName != "Оператор 1 (Айгерим)" || ev.CreatedAt.IsZero() {
		t.Fatalf("comment event = %+v", ev)
	}

	for name, tc := range map[string]struct {
		cookie *http.Cookie
		text   string
		want   int
	}{
		"empty":        {operator, "   ", http.StatusBadRequest},
		"too long":     {operator, strings.Repeat("я", 2001), http.StatusBadRequest},
		"support":      {support, "hi", http.StatusForbidden},
		"other clinic": {nddaOperator, "hi", http.StatusNotFound},
	} {
		if rec := doRequest(t, router, http.MethodPost, "/api/leads/"+leadL1041ID+"/comments", tc.cookie, map[string]any{"text": tc.text}); rec.Code != tc.want {
			t.Fatalf("%s: status = %d, want %d", name, rec.Code, tc.want)
		}
	}
}

func TestLeadOperator_RefusalReason(t *testing.T) {
	router, _ := newLeadsTestRouter(t)
	operator := loginAs(t, router, "operator@rakhat.kz", testPassword)
	patch := func(body map[string]any) (int, service.LeadDetailDTO) {
		rec := doRequest(t, router, http.MethodPatch, "/api/leads/"+leadL1041ID, operator, body)
		if rec.Code != http.StatusOK {
			return rec.Code, service.LeadDetailDTO{}
		}
		return rec.Code, decodeLeadDetail(t, rec.Body.Bytes())
	}

	if code, _ := patch(map[string]any{"status": "work", "refusal_reason": "spam"}); code != http.StatusBadRequest {
		t.Fatalf("reason outside ref = %d, want 400", code)
	}
	if code, _ := patch(map[string]any{"status": "ref", "refusal_reason": "lol"}); code != http.StatusBadRequest {
		t.Fatalf("invalid reason = %d, want 400", code)
	}

	code, d := patch(map[string]any{"status": "ref", "refusal_reason": "spam"})
	if code != http.StatusOK || d.RefusalReason == nil || *d.RefusalReason != "spam" {
		t.Fatalf("ref+spam = %d / %v", code, d.RefusalReason)
	}
	if body := lastEvent(t, d).Body; !strings.Contains(body, "Причина отказа: Спам") {
		t.Fatalf("history body = %q", body)
	}

	code, d = patch(map[string]any{"refusal_reason": "duplicate"})
	if code != http.StatusOK || d.RefusalReason == nil || *d.RefusalReason != "duplicate" {
		t.Fatalf("change reason = %d / %v", code, d.RefusalReason)
	}

	// Reopening the lead drops the reason.
	code, d = patch(map[string]any{"status": "work"})
	if code != http.StatusOK || d.RefusalReason != nil {
		t.Fatalf("reopen = %d / %v, want reason cleared", code, d.RefusalReason)
	}
}

func TestLeadOperator_CreateLeadFromDialog(t *testing.T) {
	router, store := newLeadsTestRouter(t)
	operator := loginAs(t, router, "operator@rakhat.kz", testPassword)
	nddaOperator := loginAs(t, router, "operator@ndda.kz", testPassword)
	support := loginAs(t, router, "support@topmd.kz", testPassword)

	dialogID := "00000000-0000-4000-8000-000000000551"
	store.dialogs[dialogID] = sqlc.Dialog{
		ID:             mustTestUUID(t, dialogID),
		OrganizationID: "rakhat",
		ContactID:      mustTestUUID(t, "00000000-0000-4000-8000-000000000302"),
		Channel:        "ig",
		ExternalChatID: "ig-chat-1",
		State:          "need_operator",
		LastMessage:    "Хочу записаться к косметологу",
		LastMessageAt:  pgtype.Timestamptz{Time: time.Now(), Valid: true},
	}

	if rec := doRequest(t, router, http.MethodPost, "/api/dialogs/"+dialogID+"/lead", nddaOperator, map[string]any{}); rec.Code != http.StatusNotFound {
		t.Fatalf("other clinic = %d, want 404", rec.Code)
	}
	if rec := doRequest(t, router, http.MethodPost, "/api/dialogs/"+dialogID+"/lead", support, map[string]any{}); rec.Code != http.StatusForbidden {
		t.Fatalf("support = %d, want 403", rec.Code)
	}

	rec := doRequest(t, router, http.MethodPost, "/api/dialogs/"+dialogID+"/lead", operator, map[string]any{})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create from dialog = %d (body=%s)", rec.Code, rec.Body.String())
	}
	var res service.CreateLeadResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if res.Channel != "ig" || res.Need != "Хочу записаться к косметологу" || res.ContactID != "00000000-0000-4000-8000-000000000302" {
		t.Fatalf("lead = channel %q need %q contact %q", res.Channel, res.Need, res.ContactID)
	}
	if ev := lastEvent(t, res.LeadDetailDTO); ev.Kind != "Связь с диалогом" || ev.ActorName != "Оператор 1 (Айгерим)" {
		t.Fatalf("link event = %+v", ev)
	}
	if linked := store.dialogs[dialogID].LeadID; service.FormatUUID(linked) != res.ID {
		t.Fatalf("dialog lead_id = %s, want %s", service.FormatUUID(linked), res.ID)
	}

	if rec := doRequest(t, router, http.MethodPost, "/api/dialogs/"+dialogID+"/lead", operator, map[string]any{}); rec.Code != http.StatusConflict {
		t.Fatalf("second create = %d, want 409", rec.Code)
	}
}
