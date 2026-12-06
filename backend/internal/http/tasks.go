package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

type taskHandler struct {
	svc *service.TaskService
}

type createTaskRequest struct {
	OrganizationID string  `json:"organization_id"`
	Scope          string  `json:"scope"`
	Title          string  `json:"title"`
	ProjectID      string  `json:"project_id"`
	LeadID         string  `json:"lead_id"`
	AssigneeID     string  `json:"assignee_id"`
	AssigneeLabel  string  `json:"assignee_label"`
	DueAt          *string `json:"due_at"`
}

type updateTaskRequest struct {
	Title         *string         `json:"title"`
	ProjectID     *string         `json:"project_id"`
	AssigneeID    *string         `json:"assignee_id"`
	AssigneeLabel *string         `json:"assignee_label"`
	DueAt         json.RawMessage `json:"due_at"`
	IsDone        *bool           `json:"is_done"`
}

// requestedOrgForTeam returns ?organization_id only for topmd_team; clinic roles strictly ignore it.
func requestedOrgForTeam(r *http.Request, p service.Principal) string {
	if p.Role == service.RoleTopMDTeam {
		return r.URL.Query().Get("organization_id")
	}
	return ""
}

func (h *taskHandler) List(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	page, err := parsePageQuery(r)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	res, err := h.svc.ListTasks(r.Context(), principal, service.ListTasksFilter{
		RequestedOrgID: requestedOrgForTeam(r, principal),
		Status:         r.URL.Query().Get("status"),
		Assignee:       r.URL.Query().Get("assignee"),
		Query:          r.URL.Query().Get("q"),
		Limit:          page.Limit,
		HasLimit:       page.HasLimit,
		Offset:         page.Offset,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, res)
}

func (h *taskHandler) Get(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	taskID, err := service.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}

	item, err := h.svc.GetTask(r.Context(), principal, taskID, requestedOrgForTeam(r, principal))
	if err != nil {
		writeServiceError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, item)
}

func (h *taskHandler) Create(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	var req createTaskRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeServiceError(w, err)
		return
	}

	input := service.CreateTaskInput{
		Scope:         req.Scope,
		Title:         req.Title,
		ProjectID:     req.ProjectID,
		LeadID:        req.LeadID,
		AssigneeID:    req.AssigneeID,
		AssigneeLabel: req.AssigneeLabel,
	}
	// organization_id from the body is trusted only for topmd_team (validated in the service).
	if principal.Role == service.RoleTopMDTeam {
		input.OrganizationID = req.OrganizationID
	}
	if req.DueAt != nil && strings.TrimSpace(*req.DueAt) != "" {
		due, err := parseTaskDueAt(*req.DueAt)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		input.DueAt = &due
	}

	item, err := h.svc.CreateTask(r.Context(), principal, input)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (h *taskHandler) Update(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	taskID, err := service.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}

	var req updateTaskRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeServiceError(w, err)
		return
	}

	input := service.UpdateTaskInput{
		Title:         req.Title,
		ProjectID:     req.ProjectID,
		AssigneeID:    req.AssigneeID,
		AssigneeLabel: req.AssigneeLabel,
		IsDone:        req.IsDone,
	}
	if raw := bytes.TrimSpace(req.DueAt); len(raw) > 0 {
		if bytes.Equal(raw, []byte("null")) {
			input.ClearDueAt = true
		} else {
			var s string
			if err := json.Unmarshal(raw, &s); err != nil {
				writeServiceError(w, service.ErrBadRequest)
				return
			}
			if strings.TrimSpace(s) == "" {
				input.ClearDueAt = true
			} else {
				due, err := parseTaskDueAt(s)
				if err != nil {
					writeServiceError(w, err)
					return
				}
				input.DueAt = &due
			}
		}
	}

	item, err := h.svc.UpdateTask(r.Context(), principal, taskID, requestedOrgForTeam(r, principal), input)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *taskHandler) Toggle(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	taskID, err := service.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}

	item, err := h.svc.ToggleTask(r.Context(), principal, taskID, requestedOrgForTeam(r, principal))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *taskHandler) Delete(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	taskID, err := service.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}

	if err := h.svc.DeleteTask(r.Context(), principal, taskID, requestedOrgForTeam(r, principal)); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// parseTaskDueAt accepts RFC 3339 timestamps (`2026-12-06T10:00:00+05:00`).
func parseTaskDueAt(raw string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(raw))
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: due_at must be RFC 3339", service.ErrBadRequest)
	}
	return t, nil
}
