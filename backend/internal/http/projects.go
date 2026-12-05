package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

type projectHandler struct {
	svc *service.ProjectService
}

type createProjectRequest struct {
	OrganizationID string   `json:"organization_id"`
	Name           string   `json:"name"`
	Channel        string   `json:"channel"`
	State          string   `json:"state"`
	Tags           []string `json:"tags"`
	CurrentStatus  string   `json:"current_status"`
	NextStep       string   `json:"next_step"`
}

type updateProjectRequest struct {
	Name          *string   `json:"name"`
	Channel       *string   `json:"channel"`
	State         *string   `json:"state"`
	Tags          *[]string `json:"tags"`
	CurrentStatus *string   `json:"current_status"`
	NextStep      *string   `json:"next_step"`
}

func (h *projectHandler) List(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	items, err := h.svc.ListProjects(r.Context(), principal, requestedOrgForTeam(r, principal))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *projectHandler) Create(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	var req createProjectRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeServiceError(w, err)
		return
	}

	item, err := h.svc.CreateProject(r.Context(), principal, service.CreateProjectInput{
		OrganizationID: req.OrganizationID,
		Name:           req.Name,
		Channel:        req.Channel,
		State:          req.State,
		Tags:           req.Tags,
		CurrentStatus:  req.CurrentStatus,
		NextStep:       req.NextStep,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (h *projectHandler) Update(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	projectID, err := service.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}

	var req updateProjectRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeServiceError(w, err)
		return
	}

	item, err := h.svc.UpdateProject(r.Context(), principal, projectID, requestedOrgForTeam(r, principal), service.UpdateProjectInput{
		Name:          req.Name,
		Channel:       req.Channel,
		State:         req.State,
		Tags:          req.Tags,
		CurrentStatus: req.CurrentStatus,
		NextStep:      req.NextStep,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}
