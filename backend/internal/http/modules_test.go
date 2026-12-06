package httpapi_test

// CRM-9: HTTP tests for «Задачи», «Проекты» and «Аналитика».

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
	httpapi "github.com/TopMDHealth/topmd-crm/backend/internal/http"
	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

// --- TaskStore methods for the shared fakeSecurityStore (and fakeLeadStore, which embeds it) ---

func (s *fakeSecurityStore) GetProjectByID(_ context.Context, _ sqlc.GetProjectByIDParams) (sqlc.Project, error) {
	return sqlc.Project{}, pgx.ErrNoRows
}

func (s *fakeSecurityStore) GetLeadByID(_ context.Context, _ sqlc.GetLeadByIDParams) (sqlc.Lead, error) {
	return sqlc.Lead{}, pgx.ErrNoRows
}

func taskToRefsRow(t sqlc.Task) sqlc.GetTaskWithRefsByIDAndScopesRow {
	return sqlc.GetTaskWithRefsByIDAndScopesRow{
		ID: t.ID, OrganizationID: t.OrganizationID, ProjectID: t.ProjectID, LeadID: t.LeadID,
		Scope: t.Scope, Title: t.Title, AssigneeID: t.AssigneeID, AssigneeLabel: t.AssigneeLabel,
		DueAt: t.DueAt, IsDone: t.IsDone, CreatedAt: t.CreatedAt,
	}
}

func (s *fakeSecurityStore) ListTasksWithRefsFiltered(_ context.Context, arg sqlc.ListTasksWithRefsFilteredParams) ([]sqlc.ListTasksWithRefsFilteredRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.filterTaskRowsLocked(arg.OrganizationID, arg.Scopes, arg.StatusFilter, arg.AssigneeFilter, arg.AssigneeLabelFallback, arg.Query)
	if arg.RowOffset > 0 {
		if int(arg.RowOffset) >= len(out) {
			return []sqlc.ListTasksWithRefsFilteredRow{}, nil
		}
		out = out[arg.RowOffset:]
	}
	if arg.RowLimit > 0 && int(arg.RowLimit) < len(out) {
		out = out[:arg.RowLimit]
	}
	return out, nil
}

func (s *fakeSecurityStore) CountTasksFiltered(_ context.Context, arg sqlc.CountTasksFilteredParams) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.filterTaskRowsLocked(arg.OrganizationID, arg.Scopes, arg.StatusFilter, arg.AssigneeFilter, arg.AssigneeLabelFallback, arg.Query)
	return int64(len(out)), nil
}

func (s *fakeSecurityStore) SummarizeTasksByOrgAndScopes(_ context.Context, arg sqlc.SummarizeTasksByOrgAndScopesParams) (sqlc.SummarizeTasksByOrgAndScopesRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var res sqlc.SummarizeTasksByOrgAndScopesRow
	for _, task := range s.tasks {
		if task.OrganizationID != arg.OrganizationID || !slices.Contains(arg.Scopes, task.Scope) {
			continue
		}
		res.TotalCount++
		if task.IsDone {
			res.DoneCount++
			continue
		}
		res.OpenCount++
		isMine := (arg.MyUserID != "" && task.AssigneeID.Valid && service.FormatUUID(task.AssigneeID) == arg.MyUserID) ||
			(arg.MyFullName != "" && !task.AssigneeID.Valid && strings.TrimSpace(task.AssigneeLabel) == strings.TrimSpace(arg.MyFullName))
		if isMine {
			res.MyOpenCount++
		}
		if task.DueAt.Valid && arg.NowAt.Valid && task.DueAt.Time.Before(arg.NowAt.Time) {
			res.OverdueCount++
		}
	}
	return res, nil
}

func (s *fakeSecurityStore) filterTaskRowsLocked(
	orgID string,
	scopes []string,
	statusFilter, assigneeFilter, assigneeLabelFallback, query string,
) []sqlc.ListTasksWithRefsFilteredRow {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]sqlc.ListTasksWithRefsFilteredRow, 0)
	for _, task := range s.tasks {
		if task.OrganizationID != orgID || !slices.Contains(scopes, task.Scope) {
			continue
		}
		if statusFilter == "open" && task.IsDone {
			continue
		}
		if statusFilter == "done" && !task.IsDone {
			continue
		}
		switch assigneeFilter {
		case "":
		case "none":
			if task.AssigneeID.Valid {
				continue
			}
		default:
			matchedID := task.AssigneeID.Valid && service.FormatUUID(task.AssigneeID) == assigneeFilter
			matchedLabel := assigneeLabelFallback != "" && !task.AssigneeID.Valid && strings.TrimSpace(task.AssigneeLabel) == strings.TrimSpace(assigneeLabelFallback)
			if !matchedID && !matchedLabel {
				continue
			}
		}
		ref := taskToRefsRow(task)
		if q != "" {
			hay := strings.ToLower(ref.Title + " " + ref.ProjectName + " " + ref.LeadCode + " " + ref.AssigneeLabel)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, sqlc.ListTasksWithRefsFilteredRow(ref))
	}
	slices.SortFunc(out, func(a, b sqlc.ListTasksWithRefsFilteredRow) int {
		if a.IsDone != b.IsDone {
			if !a.IsDone {
				return -1
			}
			return 1
		}
		if a.DueAt.Valid != b.DueAt.Valid {
			if a.DueAt.Valid {
				return -1
			}
			return 1
		}
		if a.DueAt.Valid && b.DueAt.Valid && !a.DueAt.Time.Equal(b.DueAt.Time) {
			if a.DueAt.Time.Before(b.DueAt.Time) {
				return -1
			}
			return 1
		}
		if !a.CreatedAt.Time.Equal(b.CreatedAt.Time) {
			if a.CreatedAt.Time.After(b.CreatedAt.Time) {
				return -1
			}
			return 1
		}
		return strings.Compare(service.FormatUUID(b.ID), service.FormatUUID(a.ID))
	})
	return out
}

func (s *fakeSecurityStore) GetTaskWithRefsByIDAndScopes(_ context.Context, arg sqlc.GetTaskWithRefsByIDAndScopesParams) (sqlc.GetTaskWithRefsByIDAndScopesRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task, ok := s.tasks[service.FormatUUID(arg.ID)]
	if !ok || task.OrganizationID != arg.OrganizationID || !slices.Contains(arg.Scopes, task.Scope) {
		return sqlc.GetTaskWithRefsByIDAndScopesRow{}, pgx.ErrNoRows
	}
	return taskToRefsRow(task), nil
}

func (s *fakeSecurityStore) CreateTask(_ context.Context, arg sqlc.CreateTaskParams) (sqlc.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var id pgtype.UUID
	if err := id.Scan(fmt.Sprintf("00000000-0000-4000-8000-%012d", 900+len(s.tasks))); err != nil {
		return sqlc.Task{}, err
	}
	task := sqlc.Task{
		ID: id, OrganizationID: arg.OrganizationID, ProjectID: arg.ProjectID, LeadID: arg.LeadID,
		Scope: arg.Scope, Title: arg.Title, AssigneeID: arg.AssigneeID, AssigneeLabel: arg.AssigneeLabel,
		DueAt: arg.DueAt, IsDone: arg.IsDone,
		CreatedAt: pgtype.Timestamptz{Time: time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC), Valid: true},
	}
	s.tasks[service.FormatUUID(id)] = task
	return task, nil
}

func (s *fakeSecurityStore) UpdateTaskInScopes(_ context.Context, arg sqlc.UpdateTaskInScopesParams) (sqlc.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := service.FormatUUID(arg.ID)
	task, ok := s.tasks[key]
	if !ok || task.OrganizationID != arg.OrganizationID || !slices.Contains(arg.Scopes, task.Scope) {
		return sqlc.Task{}, pgx.ErrNoRows
	}
	task.Title = arg.Title
	task.ProjectID = arg.ProjectID
	task.AssigneeID = arg.AssigneeID
	task.AssigneeLabel = arg.AssigneeLabel
	task.DueAt = arg.DueAt
	task.IsDone = arg.IsDone
	s.tasks[key] = task
	return task, nil
}

func (s *fakeSecurityStore) ToggleTaskDoneInScopes(_ context.Context, arg sqlc.ToggleTaskDoneInScopesParams) (sqlc.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := service.FormatUUID(arg.ID)
	task, ok := s.tasks[key]
	if !ok || task.OrganizationID != arg.OrganizationID || !slices.Contains(arg.Scopes, task.Scope) {
		return sqlc.Task{}, pgx.ErrNoRows
	}
	task.IsDone = !task.IsDone
	s.tasks[key] = task
	return task, nil
}

func (s *fakeSecurityStore) DeleteTaskInScopes(_ context.Context, arg sqlc.DeleteTaskInScopesParams) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := service.FormatUUID(arg.ID)
	task, ok := s.tasks[key]
	if !ok || task.OrganizationID != arg.OrganizationID || !slices.Contains(arg.Scopes, task.Scope) {
		return 0, nil
	}
	delete(s.tasks, key)
	return 1, nil
}

// --- fakeModulesStore: projects + leads aggregates on top of fakeSecurityStore ---

const (
	projRakhatVoice = "00000000-0000-4000-8000-000000000201"
	projNDDAPilot   = "00000000-0000-4000-8000-000000000205"
	projTopMDCRM    = "00000000-0000-4000-8000-000000000206"
	userRakhatOp    = "00000000-0000-4000-8000-000000000101"
	userTeam        = "00000000-0000-4000-8000-000000000104"
	userNDDAOp      = "00000000-0000-4000-8000-000000000103"
)

type fakeModulesStore struct {
	*fakeSecurityStore
	projects map[string]sqlc.Project
	leads    []sqlc.Lead
}

func newFakeModulesStore(t *testing.T) *fakeModulesStore {
	t.Helper()
	base := newFakeSecurityStore(t)
	now := pgtype.Timestamptz{Time: time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC), Valid: true}
	s := &fakeModulesStore{fakeSecurityStore: base, projects: map[string]sqlc.Project{}}

	addProject := func(id, orgID, name, channel, state string) {
		s.projects[id] = sqlc.Project{
			ID: mustTestUUID(t, id), OrganizationID: orgID, Name: name, Channel: channel, State: state,
			Tags: []string{"1С"}, CurrentStatus: "сейчас", NextStep: "дальше", CreatedAt: now,
		}
	}
	addProject(projRakhatVoice, "rakhat", "Голосовой агент (входящие)", "voice", "prod")
	addProject(projNDDAPilot, "ndda", "Пилот WhatsApp и Голос NDDA", "wa", "pilot")
	addProject(projTopMDCRM, "topmd_internal", "TopMD CRM v1 (платформа)", "internal", "dev")

	// Link the rakhat clinic task (801) and the rakhat internal task (805) to the rakhat voice project.
	for _, id := range []string{"00000000-0000-4000-8000-000000000801", "00000000-0000-4000-8000-000000000805"} {
		task := base.tasks[id]
		task.ProjectID = mustTestUUID(t, projRakhatVoice)
		base.tasks[id] = task
	}

	addLead := func(n int, orgID, channel, leadType, status string, amount int32, projectID string) {
		lead := sqlc.Lead{
			ID:             mustTestUUID(t, fmt.Sprintf("00000000-0000-4000-8000-%012d", 4000+n)),
			Code:           fmt.Sprintf("L-%d", 2000+n),
			OrganizationID: orgID,
			Channel:        channel,
			LeadType:       leadType,
			Status:         status,
			AmountKzt:      amount,
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		if projectID != "" {
			lead.ProjectID = mustTestUUID(t, projectID)
		}
		s.leads = append(s.leads, lead)
	}
	night := service.LeadTypeNightCallback
	// rakhat: 7 leads, 2 done (29%), 3 night callbacks (2 waiting), in work 35 000 ₸.
	addLead(1, "rakhat", "voice", night, "new", 15000, projRakhatVoice)
	addLead(2, "rakhat", "wa", "Запись", "work", 12000, "")
	addLead(3, "rakhat", "voice", night, "cb", 8000, "")
	addLead(4, "rakhat", "ig", "Запись", "done", 20000, projRakhatVoice)
	addLead(5, "rakhat", "wa", night, "done", 10000, "")
	addLead(6, "rakhat", "voice", "Запись", "nocall", 0, "")
	addLead(7, "rakhat", "ig", "Запись", "ref", 5000, "")
	// ndda: 2 leads (1 done).
	addLead(8, "ndda", "wa", "Запись", "new", 50000, projNDDAPilot)
	addLead(9, "ndda", "voice", night, "done", 30000, "")
	// ndda_locked (support_access = false): 1 lead.
	addLead(10, "ndda_locked", "wa", "Запись", "new", 99999, "")
	return s
}

func (s *fakeModulesStore) GetProjectByID(_ context.Context, arg sqlc.GetProjectByIDParams) (sqlc.Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.projects[service.FormatUUID(arg.ID)]
	if !ok || p.OrganizationID != arg.OrganizationID {
		return sqlc.Project{}, pgx.ErrNoRows
	}
	return p, nil
}

func (s *fakeModulesStore) GetLeadByID(_ context.Context, arg sqlc.GetLeadByIDParams) (sqlc.Lead, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.leads {
		if l.ID == arg.ID && l.OrganizationID == arg.OrganizationID {
			return l, nil
		}
	}
	return sqlc.Lead{}, pgx.ErrNoRows
}

func (s *fakeModulesStore) projectRowLocked(p sqlc.Project, scopes []string) sqlc.GetProjectWithCountsByIDRow {
	row := sqlc.GetProjectWithCountsByIDRow{
		ID: p.ID, OrganizationID: p.OrganizationID, Name: p.Name, Channel: p.Channel, State: p.State,
		Tags: p.Tags, CurrentStatus: p.CurrentStatus, NextStep: p.NextStep, CreatedAt: p.CreatedAt,
	}
	for _, l := range s.leads {
		if l.OrganizationID == p.OrganizationID && l.ProjectID == p.ID {
			row.LeadsCount++
			if service.IsActiveLeadStatus(l.Status) {
				row.ActiveLeadsCount++
			}
		}
	}
	for _, t := range s.tasks {
		if t.OrganizationID == p.OrganizationID && t.ProjectID == p.ID && !t.IsDone && slices.Contains(scopes, t.Scope) {
			row.OpenTasksCount++
		}
	}
	return row
}

func (s *fakeModulesStore) ListProjectsWithCountsByOrg(_ context.Context, arg sqlc.ListProjectsWithCountsByOrgParams) ([]sqlc.ListProjectsWithCountsByOrgRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]sqlc.ListProjectsWithCountsByOrgRow, 0)
	for _, p := range s.projects {
		if p.OrganizationID == arg.OrganizationID {
			out = append(out, sqlc.ListProjectsWithCountsByOrgRow(s.projectRowLocked(p, arg.TaskScopes)))
		}
	}
	return out, nil
}

func (s *fakeModulesStore) GetProjectWithCountsByID(_ context.Context, arg sqlc.GetProjectWithCountsByIDParams) (sqlc.GetProjectWithCountsByIDRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.projects[service.FormatUUID(arg.ID)]
	if !ok || p.OrganizationID != arg.OrganizationID {
		return sqlc.GetProjectWithCountsByIDRow{}, pgx.ErrNoRows
	}
	return s.projectRowLocked(p, arg.TaskScopes), nil
}

func (s *fakeModulesStore) CreateProject(_ context.Context, arg sqlc.CreateProjectParams) (sqlc.Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var id pgtype.UUID
	if err := id.Scan(fmt.Sprintf("00000000-0000-4000-8000-%012d", 2900+len(s.projects))); err != nil {
		return sqlc.Project{}, err
	}
	p := sqlc.Project{
		ID: id, OrganizationID: arg.OrganizationID, Name: arg.Name, Channel: arg.Channel, State: arg.State,
		Tags: arg.Tags, CurrentStatus: arg.CurrentStatus, NextStep: arg.NextStep,
	}
	s.projects[service.FormatUUID(id)] = p
	return p, nil
}

func (s *fakeModulesStore) UpdateProject(_ context.Context, arg sqlc.UpdateProjectParams) (sqlc.Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := service.FormatUUID(arg.ID)
	p, ok := s.projects[key]
	if !ok || p.OrganizationID != arg.OrganizationID {
		return sqlc.Project{}, pgx.ErrNoRows
	}
	p.Name, p.Channel, p.State, p.Tags, p.CurrentStatus, p.NextStep = arg.Name, arg.Channel, arg.State, arg.Tags, arg.CurrentStatus, arg.NextStep
	s.projects[key] = p
	return p, nil
}

func (s *fakeModulesStore) AnalyticsLeadsByStatus(_ context.Context, orgID string) ([]sqlc.AnalyticsLeadsByStatusRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	agg := map[string]*sqlc.AnalyticsLeadsByStatusRow{}
	for _, l := range s.leads {
		if l.OrganizationID != orgID {
			continue
		}
		if agg[l.Status] == nil {
			agg[l.Status] = &sqlc.AnalyticsLeadsByStatusRow{Status: l.Status}
		}
		agg[l.Status].LeadCount++
		agg[l.Status].AmountKzt += int64(l.AmountKzt)
	}
	out := make([]sqlc.AnalyticsLeadsByStatusRow, 0, len(agg))
	for _, r := range agg {
		out = append(out, *r)
	}
	return out, nil
}

func (s *fakeModulesStore) AnalyticsLeadsByChannel(_ context.Context, orgID string) ([]sqlc.AnalyticsLeadsByChannelRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	agg := map[string]int32{}
	for _, l := range s.leads {
		if l.OrganizationID == orgID {
			agg[l.Channel]++
		}
	}
	out := make([]sqlc.AnalyticsLeadsByChannelRow, 0, len(agg))
	for ch, n := range agg {
		out = append(out, sqlc.AnalyticsLeadsByChannelRow{Channel: ch, LeadCount: n})
	}
	return out, nil
}

func (s *fakeModulesStore) AnalyticsLeadsByType(_ context.Context, arg sqlc.AnalyticsLeadsByTypeParams) (sqlc.AnalyticsLeadsByTypeRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var row sqlc.AnalyticsLeadsByTypeRow
	for _, l := range s.leads {
		if l.OrganizationID == arg.OrganizationID && l.LeadType == arg.LeadType {
			row.TotalCount++
			if l.Status == service.LeadStatusNew || l.Status == service.LeadStatusCB {
				row.WaitingCount++
			}
		}
	}
	return row, nil
}

func newModulesTestRouter(t *testing.T) (http.Handler, *fakeModulesStore) {
	t.Helper()
	store := newFakeModulesStore(t)
	router := httpapi.NewRouter(httpapi.RouterOptions{
		Health:    service.NewHealthService(nil, nil, "fixtures"),
		Auth:      service.NewAuthService(store, "test-jwt-secret-key-for-crm9-modules", time.Hour),
		Tasks:     service.NewTaskService(store),
		Projects:  service.NewProjectService(store),
		Analytics: service.NewAnalyticsService(store),
	})
	return router, store
}

func doModulesRequest(t *testing.T, router http.Handler, cookie *http.Cookie, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != "" {
		reader = bytes.NewReader([]byte(body))
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func decodeBody[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %T: %v; body=%s", out, err, rec.Body.String())
	}
	return out
}

func TestTasksAPI_ScopeIsolationRBACAndMutations(t *testing.T) {
	router, store := newModulesTestRouter(t)
	rakhatOp := loginAs(t, router, "operator@rakhat.kz", testPassword)
	rakhatAdmin := loginAs(t, router, "admin@rakhat.kz", testPassword)
	nddaOp := loginAs(t, router, "operator@ndda.kz", testPassword)
	team := loginAs(t, router, "team@topmd.kz", testPassword)
	support := loginAs(t, router, "support@topmd.kz", testPassword)

	const (
		taskRakhatClinic   = "00000000-0000-4000-8000-000000000801"
		taskNDDAClinic     = "00000000-0000-4000-8000-000000000804"
		taskRakhatInternal = "00000000-0000-4000-8000-000000000805"
		taskTopMDInternal  = "00000000-0000-4000-8000-000000000806"
	)

	t.Run("RBAC and tenant isolation matrix", func(t *testing.T) {
		cases := []struct {
			name       string
			cookie     *http.Cookie
			method     string
			path       string
			body       string
			wantStatus int
		}{
			{"rakhat operator cannot toggle ndda clinic task", rakhatOp, http.MethodPost, "/api/tasks/" + taskNDDAClinic + "/toggle", "", http.StatusNotFound},
			{"rakhat operator cannot toggle own-org internal task", rakhatOp, http.MethodPost, "/api/tasks/" + taskRakhatInternal + "/toggle", "", http.StatusNotFound},
			{"rakhat operator cannot patch topmd internal task", rakhatOp, http.MethodPatch, "/api/tasks/" + taskTopMDInternal, `{"title":"hack"}`, http.StatusNotFound},
			{"ndda operator cannot patch rakhat clinic task", nddaOp, http.MethodPatch, "/api/tasks/" + taskRakhatClinic, `{"is_done":true}`, http.StatusNotFound},
			{"clinic admin cannot create internal task", rakhatAdmin, http.MethodPost, "/api/tasks", `{"title":"Секретная задача","scope":"internal"}`, http.StatusForbidden},
			{"clinic operator cannot bind foreign project", rakhatOp, http.MethodPost, "/api/tasks", `{"title":"Задача","project_id":"` + projNDDAPilot + `"}`, http.StatusBadRequest},
			{"clinic operator cannot assign user of another clinic", rakhatOp, http.MethodPost, "/api/tasks", `{"title":"Задача","assignee_id":"` + userNDDAOp + `"}`, http.StatusBadRequest},
			{"empty title rejected", rakhatOp, http.MethodPost, "/api/tasks", `{"title":"   "}`, http.StatusBadRequest},
			{"invalid due_at rejected", rakhatOp, http.MethodPost, "/api/tasks", `{"title":"Задача","due_at":"завтра"}`, http.StatusBadRequest},
			{"team cannot create clinic task", team, http.MethodPost, "/api/tasks", `{"title":"Задача","organization_id":"rakhat","scope":"clinic"}`, http.StatusForbidden},
			{"team cannot bind patient lead", team, http.MethodPost, "/api/tasks", `{"title":"Задача","lead_id":"00000000-0000-4000-8000-000000004001","organization_id":"rakhat"}`, http.StatusForbidden},
			{"team cannot read clinic task", team, http.MethodGet, "/api/tasks/" + taskRakhatClinic, "", http.StatusNotFound},
			{"team cannot toggle clinic task", team, http.MethodPost, "/api/tasks/" + taskNDDAClinic + "/toggle", "", http.StatusNotFound},
			{"team cannot patch clinic task", team, http.MethodPatch, "/api/tasks/" + taskRakhatClinic, `{"is_done":true}`, http.StatusNotFound},
			{"team unknown organization rejected", team, http.MethodPost, "/api/tasks", `{"title":"Задача","organization_id":"ghost"}`, http.StatusBadRequest},
			{"support cannot list tasks", support, http.MethodGet, "/api/tasks", "", http.StatusForbidden},
			{"support cannot create tasks", support, http.MethodPost, "/api/tasks", `{"title":"Задача"}`, http.StatusForbidden},
			{"support cannot toggle tasks", support, http.MethodPost, "/api/tasks/" + taskRakhatClinic + "/toggle", "", http.StatusForbidden},
			{"support cannot delete tasks", support, http.MethodDelete, "/api/tasks/" + taskRakhatClinic, "", http.StatusForbidden},
			{"clinic operator cannot delete unassigned clinic task", rakhatOp, http.MethodDelete, "/api/tasks/" + taskRakhatClinic, "", http.StatusForbidden},
			{"clinic operator cannot delete ndda clinic task", rakhatOp, http.MethodDelete, "/api/tasks/" + taskNDDAClinic, "", http.StatusNotFound},
			{"clinic operator cannot delete internal task", rakhatOp, http.MethodDelete, "/api/tasks/" + taskRakhatInternal, "", http.StatusNotFound},
			{"clinic admin cannot delete ndda clinic task", rakhatAdmin, http.MethodDelete, "/api/tasks/" + taskNDDAClinic, "", http.StatusNotFound},
			{"clinic admin cannot delete ndda clinic task with query org", rakhatAdmin, http.MethodDelete, "/api/tasks/" + taskNDDAClinic + "?organization_id=ndda", "", http.StatusNotFound},
			{"clinic admin cannot delete own-org internal task", rakhatAdmin, http.MethodDelete, "/api/tasks/" + taskRakhatInternal, "", http.StatusNotFound},
			{"team cannot delete clinic task", team, http.MethodDelete, "/api/tasks/" + taskRakhatClinic, "", http.StatusNotFound},
			{"anonymous cannot create tasks", nil, http.MethodPost, "/api/tasks", `{"title":"Задача"}`, http.StatusUnauthorized},
			{"anonymous cannot delete tasks", nil, http.MethodDelete, "/api/tasks/" + taskRakhatClinic, "", http.StatusUnauthorized},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				rec := doModulesRequest(t, router, tc.cookie, tc.method, tc.path, tc.body)
				if rec.Code != tc.wantStatus {
					t.Fatalf("status = %d, want %d; body=%s", rec.Code, tc.wantStatus, rec.Body.String())
				}
			})
		}
	})

	t.Run("rakhat operator lists only own clinic tasks, even with ?organization_id", func(t *testing.T) {
		rec := doModulesRequest(t, router, rakhatOp, http.MethodGet, "/api/tasks?organization_id=topmd_internal", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		resp := decodeBody[struct{ Items []service.TaskDTO }](t, rec)
		for _, item := range resp.Items {
			if item.OrganizationID != "rakhat" || item.Scope != service.TaskScopeClinic {
				t.Fatalf("leaked task to clinic operator: %+v", item)
			}
		}
		if len(resp.Items) != 1 {
			t.Fatalf("got %d tasks, want 1", len(resp.Items))
		}
	})

	t.Run("clinic operator creates clinic task in own org with self as default assignee", func(t *testing.T) {
		body := `{"title":"Перезвонить по L-2001","organization_id":"ndda","project_id":"` + projRakhatVoice + `","lead_id":"00000000-0000-4000-8000-000000004001","due_at":"2026-12-07T09:00:00+05:00"}`
		rec := doModulesRequest(t, router, rakhatOp, http.MethodPost, "/api/tasks", body)
		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
		}
		task := decodeBody[service.TaskDTO](t, rec)
		if task.OrganizationID != "rakhat" {
			t.Errorf("organization_id = %q, want rakhat (body organization_id must be ignored)", task.OrganizationID)
		}
		if task.Scope != service.TaskScopeClinic || task.IsDone {
			t.Errorf("scope/is_done = %q/%v", task.Scope, task.IsDone)
		}
		if task.AssigneeID != userRakhatOp || task.AssigneeLabel != "Оператор 1 (Айгерим)" {
			t.Errorf("assignee = %q / %q, want current user", task.AssigneeID, task.AssigneeLabel)
		}
		if task.DueAt == nil || !task.DueAt.Equal(time.Date(2026, 12, 7, 4, 0, 0, 0, time.UTC)) {
			t.Errorf("due_at = %v", task.DueAt)
		}
		if task.ProjectID != projRakhatVoice {
			t.Errorf("project_id = %q", task.ProjectID)
		}
	})

	t.Run("clinic operator toggles and patches own clinic task", func(t *testing.T) {
		rec := doModulesRequest(t, router, rakhatOp, http.MethodPost, "/api/tasks/"+taskRakhatClinic+"/toggle", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("toggle status = %d, body=%s", rec.Code, rec.Body.String())
		}
		if !decodeBody[service.TaskDTO](t, rec).IsDone {
			t.Fatalf("toggle did not mark task done")
		}

		rec = doModulesRequest(t, router, rakhatOp, http.MethodPatch, "/api/tasks/"+taskRakhatClinic,
			`{"title":"Перезвонить повторно","is_done":false,"due_at":"2026-12-06T12:00:00Z","assignee_label":"Оператор 2"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("patch status = %d, body=%s", rec.Code, rec.Body.String())
		}
		task := decodeBody[service.TaskDTO](t, rec)
		if task.Title != "Перезвонить повторно" || task.IsDone || task.AssigneeLabel != "Оператор 2" || task.AssigneeID != "" {
			t.Fatalf("unexpected patched task: %+v", task)
		}
		if task.DueAt == nil {
			t.Fatalf("due_at should be set")
		}

		rec = doModulesRequest(t, router, rakhatOp, http.MethodPatch, "/api/tasks/"+taskRakhatClinic, `{"due_at":null}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("clear due_at status = %d", rec.Code)
		}
		if decodeBody[service.TaskDTO](t, rec).DueAt != nil {
			t.Fatalf("due_at should be cleared")
		}
		if store.tasks[taskRakhatClinic].Scope != service.TaskScopeClinic {
			t.Fatalf("scope must be immutable")
		}
	})

	t.Run("topmd_team sees only internal tasks of every org and can toggle them", func(t *testing.T) {
		rec := doModulesRequest(t, router, team, http.MethodGet, "/api/tasks", "")
		resp := decodeBody[struct{ Items []service.TaskDTO }](t, rec)
		if len(resp.Items) != 2 {
			t.Fatalf("got %d tasks, want 2 internal tasks", len(resp.Items))
		}
		for _, item := range resp.Items {
			if item.Scope != service.TaskScopeInternal {
				t.Fatalf("leaked clinic task to topmd_team: %+v", item)
			}
		}

		rec = doModulesRequest(t, router, team, http.MethodPost, "/api/tasks/"+taskRakhatInternal+"/toggle", "")
		if rec.Code != http.StatusOK || !decodeBody[service.TaskDTO](t, rec).IsDone {
			t.Fatalf("team toggle internal: status=%d body=%s", rec.Code, rec.Body.String())
		}
	})

	t.Run("topmd_team creates internal tasks (own org by default or a chosen org)", func(t *testing.T) {
		rec := doModulesRequest(t, router, team, http.MethodPost, "/api/tasks", `{"title":"Выкатить релиз в k3s"}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
		}
		task := decodeBody[service.TaskDTO](t, rec)
		if task.Scope != service.TaskScopeInternal || task.OrganizationID != "topmd_internal" || task.AssigneeID != userTeam {
			t.Fatalf("unexpected default team task: %+v", task)
		}

		rec = doModulesRequest(t, router, team, http.MethodPost, "/api/tasks",
			`{"title":"Маппинг слотов 1С NDDA","organization_id":"ndda","project_id":"`+projNDDAPilot+`","assignee_id":"`+userTeam+`"}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
		}
		task = decodeBody[service.TaskDTO](t, rec)
		if task.Scope != service.TaskScopeInternal || task.OrganizationID != "ndda" || task.AssigneeLabel != "Команда TopMD (Архат)" {
			t.Fatalf("unexpected internal task created by team for ndda: %+v", task)
		}

		// Internal tasks stay invisible to the clinic they were created for.
		ndda := decodeBody[struct{ Items []service.TaskDTO }](t, doModulesRequest(t, router, nddaOp, http.MethodGet, "/api/tasks", ""))
		if slices.ContainsFunc(ndda.Items, func(it service.TaskDTO) bool { return it.ID == task.ID }) {
			t.Fatalf("ndda operator must not see an internal task")
		}
	})

	t.Run("clinic operator can delete own assigned task but not colleague's task", func(t *testing.T) {
		createRec := doModulesRequest(t, router, rakhatOp, http.MethodPost, "/api/tasks", `{"title":"Ошибочная задача оператора"}`)
		if createRec.Code != http.StatusCreated {
			t.Fatalf("create own task status = %d; body=%s", createRec.Code, createRec.Body.String())
		}
		ownTask := decodeBody[service.TaskDTO](t, createRec)

		delRec := doModulesRequest(t, router, rakhatOp, http.MethodDelete, "/api/tasks/"+ownTask.ID, "")
		if delRec.Code != http.StatusNoContent {
			t.Fatalf("operator delete own task status = %d, want 204; body=%s", delRec.Code, delRec.Body.String())
		}
		if got := doModulesRequest(t, router, rakhatOp, http.MethodGet, "/api/tasks/"+ownTask.ID, ""); got.Code != http.StatusNotFound {
			t.Fatalf("expected 404 after operator deletes own task, got %d", got.Code)
		}

		adminTaskRec := doModulesRequest(t, router, rakhatAdmin, http.MethodPost, "/api/tasks", `{"title":"Задача администратора"}`)
		if adminTaskRec.Code != http.StatusCreated {
			t.Fatalf("create admin task status = %d", adminTaskRec.Code)
		}
		adminTask := decodeBody[service.TaskDTO](t, adminTaskRec)

		forbidRec := doModulesRequest(t, router, rakhatOp, http.MethodDelete, "/api/tasks/"+adminTask.ID, "")
		if forbidRec.Code != http.StatusForbidden {
			t.Fatalf("operator deleting colleague task expected 403, got %d", forbidRec.Code)
		}
	})

	t.Run("clinic admin deletes own clinic task and topmd_team deletes internal task", func(t *testing.T) {
		rec := doModulesRequest(t, router, rakhatAdmin, http.MethodDelete, "/api/tasks/"+taskRakhatClinic, "")
		if rec.Code != http.StatusNoContent {
			t.Fatalf("clinic_admin delete status = %d, want 204; body=%s", rec.Code, rec.Body.String())
		}
		if got := doModulesRequest(t, router, rakhatAdmin, http.MethodGet, "/api/tasks/"+taskRakhatClinic, ""); got.Code != http.StatusNotFound {
			t.Fatalf("expected 404 after delete, got %d", got.Code)
		}
		if again := doModulesRequest(t, router, rakhatAdmin, http.MethodDelete, "/api/tasks/"+taskRakhatClinic, ""); again.Code != http.StatusNotFound {
			t.Fatalf("expected 404 on second delete, got %d", again.Code)
		}

		rec = doModulesRequest(t, router, team, http.MethodDelete, "/api/tasks/"+taskRakhatInternal, "")
		if rec.Code != http.StatusNoContent {
			t.Fatalf("topmd_team delete internal status = %d, want 204; body=%s", rec.Code, rec.Body.String())
		}
		if got := doModulesRequest(t, router, team, http.MethodGet, "/api/tasks/"+taskRakhatInternal, ""); got.Code != http.StatusNotFound {
			t.Fatalf("expected 404 after team delete, got %d", got.Code)
		}

		if got := doModulesRequest(t, router, nddaOp, http.MethodGet, "/api/tasks/"+taskNDDAClinic, ""); got.Code != http.StatusOK {
			t.Fatalf("ndda clinic task must remain intact, got %d", got.Code)
		}
	})
}

func TestProjectsAPI_CountersAndRBAC(t *testing.T) {
	router, _ := newModulesTestRouter(t)
	rakhatOp := loginAs(t, router, "operator@rakhat.kz", testPassword)
	team := loginAs(t, router, "team@topmd.kz", testPassword)
	support := loginAs(t, router, "support@topmd.kz", testPassword)

	t.Run("clinic operator sees only own projects and clinic-only task counters", func(t *testing.T) {
		rec := doModulesRequest(t, router, rakhatOp, http.MethodGet, "/api/projects?organization_id=ndda", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		resp := decodeBody[struct{ Items []service.ProjectDTO }](t, rec)
		if len(resp.Items) != 1 || resp.Items[0].ID != projRakhatVoice {
			t.Fatalf("items = %+v, want only rakhat voice project", resp.Items)
		}
		p := resp.Items[0]
		if p.OrganizationName != "Клиника «Рахат»" || p.LeadsCount != 2 || p.ActiveLeadsCount != 1 {
			t.Errorf("unexpected counters: %+v", p)
		}
		if p.OpenTasksCount != 1 {
			t.Errorf("open_tasks_count = %d, want 1 (internal task must not be counted for clinic)", p.OpenTasksCount)
		}
	})

	t.Run("topmd_team sees every org with full counters", func(t *testing.T) {
		resp := decodeBody[struct{ Items []service.ProjectDTO }](t, doModulesRequest(t, router, team, http.MethodGet, "/api/projects", ""))
		if len(resp.Items) != 3 {
			t.Fatalf("got %d projects, want 3", len(resp.Items))
		}
		for _, p := range resp.Items {
			if p.ID == projRakhatVoice && p.OpenTasksCount != 2 {
				t.Errorf("team open_tasks_count = %d, want 2 (clinic + internal)", p.OpenTasksCount)
			}
		}
	})

	cases := []struct {
		name       string
		cookie     *http.Cookie
		method     string
		path       string
		body       string
		wantStatus int
	}{
		{"support forbidden from projects", support, http.MethodGet, "/api/projects", "", http.StatusForbidden},
		{"clinic operator cannot create projects", rakhatOp, http.MethodPost, "/api/projects", `{"name":"X","channel":"wa"}`, http.StatusForbidden},
		{"clinic operator cannot patch projects", rakhatOp, http.MethodPatch, "/api/projects/" + projRakhatVoice, `{"state":"dev"}`, http.StatusForbidden},
		{"team invalid state rejected", team, http.MethodPost, "/api/projects", `{"name":"X","channel":"wa","state":"live"}`, http.StatusBadRequest},
		{"team invalid channel rejected", team, http.MethodPost, "/api/projects", `{"name":"X","channel":"telegram"}`, http.StatusBadRequest},
		{"team unknown project 404", team, http.MethodPatch, "/api/projects/00000000-0000-4000-8000-000000009999", `{"state":"dev"}`, http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := doModulesRequest(t, router, tc.cookie, tc.method, tc.path, tc.body)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}

	t.Run("topmd_team creates and updates a project", func(t *testing.T) {
		rec := doModulesRequest(t, router, team, http.MethodPost, "/api/projects",
			`{"organization_id":"ndda","name":"Instagram NDDA","channel":"ig","tags":["Instagram"," ","Instagram"],"current_status":"запуск"}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
		}
		created := decodeBody[service.ProjectDTO](t, rec)
		if created.State != service.ProjectStateDev || created.OrganizationName != "NDDA" || len(created.Tags) != 1 {
			t.Fatalf("unexpected project: %+v", created)
		}

		rec = doModulesRequest(t, router, team, http.MethodPatch, "/api/projects/"+created.ID, `{"state":"pilot","next_step":"обучение"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("patch status = %d, body=%s", rec.Code, rec.Body.String())
		}
		updated := decodeBody[service.ProjectDTO](t, rec)
		if updated.State != service.ProjectStatePilot || updated.NextStep != "обучение" || updated.Name != "Instagram NDDA" {
			t.Fatalf("unexpected update: %+v", updated)
		}
	})
}

func TestAnalyticsSummary_KPIsAndIsolation(t *testing.T) {
	router, store := newModulesTestRouter(t)
	rakhatOp := loginAs(t, router, "operator@rakhat.kz", testPassword)
	team := loginAs(t, router, "team@topmd.kz", testPassword)
	support := loginAs(t, router, "support@topmd.kz", testPassword)

	getSummary := func(t *testing.T, cookie *http.Cookie, path string) service.AnalyticsSummaryDTO {
		t.Helper()
		rec := doModulesRequest(t, router, cookie, http.MethodGet, path, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
		}
		return decodeBody[service.AnalyticsSummaryDTO](t, rec)
	}

	t.Run("rakhat operator KPIs are computed strictly over rakhat leads", func(t *testing.T) {
		s := getSummary(t, rakhatOp, "/api/analytics/summary?organization_id=ndda")
		if !slices.Equal(s.OrganizationIDs, []string{"rakhat"}) {
			t.Fatalf("organization_ids = %v", s.OrganizationIDs)
		}
		if s.TotalLeads != 7 || s.DoneCount != 2 || s.DonePercent != 29 {
			t.Errorf("total/done/percent = %d/%d/%d, want 7/2/29", s.TotalLeads, s.DoneCount, s.DonePercent)
		}
		if s.NightCallbacks != 3 || s.NightCallbacksWaiting != 2 {
			t.Errorf("night = %d (waiting %d), want 3 (2)", s.NightCallbacks, s.NightCallbacksWaiting)
		}
		if s.InWorkCount != 3 || s.InWorkAmountKZT != 35000 {
			t.Errorf("in work = %d / %d ₸, want 3 / 35000 ₸", s.InWorkCount, s.InWorkAmountKZT)
		}
		wantStages := []string{"new", "work", "cb", "done", "nocall", "ref"}
		if len(s.ByStatus) != len(wantStages) {
			t.Fatalf("by_status = %+v", s.ByStatus)
		}
		for i, b := range s.ByStatus {
			if b.Key != wantStages[i] {
				t.Errorf("by_status[%d] = %q, want %q", i, b.Key, wantStages[i])
			}
		}
		if s.ByStatus[3].Label != "Записан" || s.ByStatus[3].Count != 2 || s.ByStatus[3].AmountKZT != 30000 {
			t.Errorf("done bucket = %+v", s.ByStatus[3])
		}
		channels := map[string]int{}
		for _, b := range s.ByChannel {
			channels[b.Key] = b.Count
		}
		if channels["voice"] != 3 || channels["wa"] != 2 || channels["ig"] != 2 {
			t.Errorf("by_channel = %v", channels)
		}
	})

	t.Run("KPIs are recalculated after a lead moves to done", func(t *testing.T) {
		store.mu.Lock()
		for i := range store.leads {
			if store.leads[i].Code == "L-2002" { // rakhat, work -> done
				store.leads[i].Status = service.LeadStatusDone
			}
		}
		store.mu.Unlock()
		s := getSummary(t, rakhatOp, "/api/analytics/summary")
		if s.DoneCount != 3 || s.DonePercent != 43 || s.InWorkAmountKZT != 23000 {
			t.Errorf("after move: done=%d percent=%d in_work=%d, want 3/43/23000", s.DoneCount, s.DonePercent, s.InWorkAmountKZT)
		}
	})

	t.Run("topmd_team aggregates every organization or narrows by organization_id", func(t *testing.T) {
		s := getSummary(t, team, "/api/analytics/summary")
		if s.TotalLeads != 10 {
			t.Errorf("team total = %d, want 10", s.TotalLeads)
		}
		s = getSummary(t, team, "/api/analytics/summary?organization_id=ndda")
		if s.TotalLeads != 2 || s.DonePercent != 50 {
			t.Errorf("team ndda total/percent = %d/%d, want 2/50", s.TotalLeads, s.DonePercent)
		}
		if rec := doModulesRequest(t, router, team, http.MethodGet, "/api/analytics/summary?organization_id=ghost", ""); rec.Code != http.StatusNotFound {
			t.Errorf("unknown org status = %d, want 404", rec.Code)
		}
	})

	t.Run("topmd_support sees only support_access organizations, no PII in payload", func(t *testing.T) {
		rec := doModulesRequest(t, router, support, http.MethodGet, "/api/analytics/summary", "")
		s := decodeBody[service.AnalyticsSummaryDTO](t, rec)
		if !slices.Equal(s.OrganizationIDs, []string{"rakhat", "ndda"}) || s.TotalLeads != 9 {
			t.Errorf("support orgs/total = %v/%d, want [rakhat ndda]/9", s.OrganizationIDs, s.TotalLeads)
		}
		if strings.Contains(rec.Body.String(), "+7") {
			t.Errorf("analytics payload must not contain phone numbers")
		}
		if rec := doModulesRequest(t, router, support, http.MethodGet, "/api/analytics/summary?organization_id=ndda_locked", ""); rec.Code != http.StatusForbidden {
			t.Errorf("ndda_locked status = %d, want 403", rec.Code)
		}
	})

	t.Run("anonymous request is rejected", func(t *testing.T) {
		if rec := doModulesRequest(t, router, nil, http.MethodGet, "/api/analytics/summary", ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", rec.Code)
		}
	})
}
