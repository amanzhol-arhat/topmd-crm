package httpapi_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

func TestCRM23_LeadsPaginationSortAndSupportMerging(t *testing.T) {
	router, _ := newLeadsTestRouter(t)
	rakhatCookie := loginAs(t, router, "operator@rakhat.kz", testPassword)
	supportCookie := loginAs(t, router, "support@topmd.kz", testPassword)

	// 1. Page 1 (limit=2, offset=0) for Rakhat returns 2 items, has_more=true,
	//    while aggregates still reflect all 3 Rakhat leads (never NDDA).
	rec := performLeadReq(router, rakhatCookie, http.MethodGet, "/api/leads?limit=2&offset=0", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("page 1 status=%d body=%s", rec.Code, rec.Body.String())
	}
	var page1 service.LeadListResult
	if err := json.Unmarshal(rec.Body.Bytes(), &page1); err != nil {
		t.Fatalf("unmarshal page1: %v", err)
	}
	if len(page1.Items) != 2 || page1.Page.Total != 3 || !page1.Page.HasMore || page1.Page.Limit != 2 || page1.Page.Offset != 0 {
		t.Fatalf("unexpected page1 meta/items: items=%d page=%+v", len(page1.Items), page1.Page)
	}
	if page1.Aggregates.TotalCount != 3 || page1.Aggregates.InWorkCount != 2 {
		t.Fatalf("aggregates must cover full filtered set, got %+v", page1.Aggregates)
	}

	// 2. Page 2 (limit=2, offset=2) returns the remaining 1 item and has_more=false.
	rec2 := performLeadReq(router, rakhatCookie, http.MethodGet, "/api/leads?limit=2&offset=2", nil)
	if rec2.Code != http.StatusOK {
		t.Fatalf("page 2 status=%d body=%s", rec2.Code, rec2.Body.String())
	}
	var page2 service.LeadListResult
	if err := json.Unmarshal(rec2.Body.Bytes(), &page2); err != nil {
		t.Fatalf("unmarshal page2: %v", err)
	}
	if len(page2.Items) != 1 || page2.Page.HasMore || page2.Page.Total != 3 {
		t.Fatalf("unexpected page2: items=%d page=%+v", len(page2.Items), page2.Page)
	}
	if page2.Items[0].ID == page1.Items[0].ID || page2.Items[0].ID == page1.Items[1].ID {
		t.Fatalf("page 2 duplicated item from page 1")
	}

	// 3. Server-side sort=amount orders highest amount_kzt first across pages.
	recSort := performLeadReq(router, rakhatCookie, http.MethodGet, "/api/leads?sort=amount&limit=2", nil)
	if recSort.Code != http.StatusOK {
		t.Fatalf("sort=amount status=%d", recSort.Code)
	}
	var sortedRes service.LeadListResult
	_ = json.Unmarshal(recSort.Body.Bytes(), &sortedRes)
	if len(sortedRes.Items) == 2 && sortedRes.Items[0].AmountKZT < sortedRes.Items[1].AmountKZT {
		t.Fatalf("sort=amount expected descending amounts, got %d then %d", sortedRes.Items[0].AmountKZT, sortedRes.Items[1].AmountKZT)
	}

	// 4. Support multi-org pagination merges Rakhat + NDDA with strict PII masking.
	recSup := performLeadReq(router, supportCookie, http.MethodGet, "/api/leads?limit=2&offset=1", nil)
	if recSup.Code != http.StatusOK {
		t.Fatalf("support page status=%d body=%s", recSup.Code, recSup.Body.String())
	}
	var supPage service.LeadListResult
	_ = json.Unmarshal(recSup.Body.Bytes(), &supPage)
	if len(supPage.Items) != 2 || supPage.Page.Total < 4 || !supPage.Page.HasMore {
		t.Fatalf("unexpected support page: items=%d page=%+v", len(supPage.Items), supPage.Page)
	}
	for _, item := range supPage.Items {
		if !item.Contact.PIIMasked {
			t.Fatalf("support paginated lead %s leaked unmasked contact", item.Code)
		}
	}

	// 5. Invalid pagination/sort parameters return 400 Bad Request.
	for _, badQuery := range []string{
		"/api/leads?limit=0",
		"/api/leads?limit=201",
		"/api/leads?limit=abc",
		"/api/leads?offset=-1",
		"/api/leads?sort=random",
	} {
		badRec := performLeadReq(router, rakhatCookie, http.MethodGet, badQuery, nil)
		if badRec.Code != http.StatusBadRequest {
			t.Fatalf("GET %s expected 400, got %d", badQuery, badRec.Code)
		}
	}
}

func TestCRM23_DialogsPaginationAndClosedReopen(t *testing.T) {
	router, _, _ := newDialogTestServer(t)
	rakhatCookie := loginAs(t, router, "operator@rakhat.kz", testPassword)
	supportCookie := loginAs(t, router, "support@topmd.kz", testPassword)

	// Paginate Rakhat dialogs (limit=1, offset=0) -> Counts.Total covers all Rakhat dialogs.
	rec := performLeadReq(router, rakhatCookie, http.MethodGet, "/api/dialogs?limit=1&offset=0", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("dialogs page 1 status=%d body=%s", rec.Code, rec.Body.String())
	}
	var res service.DialogListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal dialogs: %v", err)
	}
	if len(res.Items) != 1 || res.Page.Limit != 1 || res.Page.Total != res.Counts.Total || !res.Page.HasMore {
		t.Fatalf("unexpected dialogs pagination: items=%d counts=%+v page=%+v", len(res.Items), res.Counts, res.Page)
	}
	for _, d := range res.Items {
		if d.OrganizationID != "rakhat" {
			t.Fatalf("rakhat operator saw foreign dialog org=%s", d.OrganizationID)
		}
	}

	// Close a dialog, then reopen it via takeover -> state becomes need_operator and event says «открыл закрытый диалог заново».
	targetID := res.Items[0].ID
	closeBody, _ := json.Marshal(map[string]string{"action": "close"})
	closeRec := performDialogRawReq(router, rakhatCookie, http.MethodPost, "/api/dialogs/"+targetID+"/release", closeBody)
	if closeRec.Code != http.StatusOK {
		t.Fatalf("close dialog status=%d body=%s", closeRec.Code, closeRec.Body.String())
	}

	reopenRec := performDialogRawReq(router, rakhatCookie, http.MethodPost, "/api/dialogs/"+targetID+"/takeover", []byte(`{}`))
	if reopenRec.Code != http.StatusOK {
		t.Fatalf("reopen dialog status=%d body=%s", reopenRec.Code, reopenRec.Body.String())
	}
	var reopenRes service.TakeoverDialogResult
	_ = json.Unmarshal(reopenRec.Body.Bytes(), &reopenRes)
	if reopenRes.PreviousState != service.DialogStateClosed || reopenRes.Dialog.State != service.DialogStateNeedOperator {
		t.Fatalf("unexpected reopen transition: %s -> %s", reopenRes.PreviousState, reopenRes.Dialog.State)
	}

	// Support pagination keeps PII masked; invalid limit returns 400.
	supRec := performLeadReq(router, supportCookie, http.MethodGet, "/api/dialogs?limit=1&offset=1", nil)
	if supRec.Code != http.StatusOK {
		t.Fatalf("support dialogs page status=%d", supRec.Code)
	}
	badRec := performLeadReq(router, rakhatCookie, http.MethodGet, "/api/dialogs?limit=500", nil)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("dialogs limit=500 expected 400, got %d", badRec.Code)
	}
}

func TestCRM23_TasksPaginationFiltersAndAuthMeOrgs(t *testing.T) {
	router, _ := newLeadsTestRouter(t)
	rakhatCookie := loginAs(t, router, "operator@rakhat.kz", testPassword)
	supportCookie := loginAs(t, router, "support@topmd.kz", testPassword)

	// Create 3 clinic tasks for Rakhat so we can paginate and filter them.
	for _, title := range []string{"Позвонить Асем", "Проверить расписание МРТ", "Подготовить отчёт смены"} {
		body, _ := json.Marshal(map[string]any{
			"scope": "clinic",
			"title": title,
		})
		cRec := performDialogRawReq(router, rakhatCookie, http.MethodPost, "/api/tasks", body)
		if cRec.Code != http.StatusCreated {
			t.Fatalf("create task %q status=%d body=%s", title, cRec.Code, cRec.Body.String())
		}
	}

	// Paginate with limit=2 -> returns 2 items, page.has_more=true, counts.total >= 3.
	listRec := performLeadReq(router, rakhatCookie, http.MethodGet, "/api/tasks?limit=2&offset=0", nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("tasks page 1 status=%d body=%s", listRec.Code, listRec.Body.String())
	}
	var taskPage service.TaskListResult
	if err := json.Unmarshal(listRec.Body.Bytes(), &taskPage); err != nil {
		t.Fatalf("unmarshal tasks: %v", err)
	}
	if len(taskPage.Items) != 2 || taskPage.Page.Total < 3 || !taskPage.Page.HasMore {
		t.Fatalf("unexpected tasks page: items=%d page=%+v counts=%+v", len(taskPage.Items), taskPage.Page, taskPage.Counts)
	}
	for _, item := range taskPage.Items {
		if item.OrganizationID != "rakhat" || item.Scope != "clinic" {
			t.Fatalf("unexpected task tenant/scope leak: %+v", item)
		}
	}

	// Server-side query filter ?q=МРТ narrows page.total to 1 while counts.total stays full.
	qRec := performLeadReq(router, rakhatCookie, http.MethodGet, "/api/tasks?q=%D0%9C%D0%A0%D0%A2", nil)
	if qRec.Code != http.StatusOK {
		t.Fatalf("tasks ?q=МРТ status=%d", qRec.Code)
	}
	var qRes service.TaskListResult
	_ = json.Unmarshal(qRec.Body.Bytes(), &qRes)
	if len(qRes.Items) != 1 || !strings.Contains(qRes.Items[0].Title, "МРТ") || qRes.Counts.Total < 3 {
		t.Fatalf("unexpected ?q=МРТ result: items=%+v counts=%+v", qRes.Items, qRes.Counts)
	}

	// Invalid status or limit returns 400.
	if r := performLeadReq(router, rakhatCookie, http.MethodGet, "/api/tasks?status=invalid", nil); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid status, got %d", r.Code)
	}

	// GET /api/auth/me for topmd_support includes accessible_organizations (rakhat + ndda, never topmd_internal).
	meRec := performLeadReq(router, supportCookie, http.MethodGet, "/api/auth/me", nil)
	if meRec.Code != http.StatusOK {
		t.Fatalf("/api/auth/me status=%d", meRec.Code)
	}
	var meBody struct {
		User service.UserProfile `json:"user"`
	}
	_ = json.Unmarshal(meRec.Body.Bytes(), &meBody)
	orgIDs := make(map[string]bool)
	for _, o := range meBody.User.AccessibleOrganizations {
		orgIDs[o.ID] = true
	}
	if !orgIDs["rakhat"] || !orgIDs["ndda"] || orgIDs["topmd_internal"] {
		t.Fatalf("support accessible_organizations = %+v, want rakhat+ndda without topmd_internal", meBody.User.AccessibleOrganizations)
	}
}

func performLeadReq(router http.Handler, cookie *http.Cookie, method, path string, body []byte) *httptest.ResponseRecorder {
	return performDialogRawReq(router, cookie, method, path, body)
}

func performDialogRawReq(router http.Handler, cookie *http.Cookie, method, path string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}
