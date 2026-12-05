package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

type taskHandler struct {
	svc *service.TaskService
}

func (h *taskHandler) List(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	// Only topmd_team may filter internal tasks by organization_id; clinic roles strictly ignore it.
	requestedOrgID := ""
	if principal.Role == service.RoleTopMDTeam {
		requestedOrgID = r.URL.Query().Get("organization_id")
	}

	items, err := h.svc.ListTasks(r.Context(), principal, requestedOrgID)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"items": items})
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

	requestedOrgID := ""
	if principal.Role == service.RoleTopMDTeam {
		requestedOrgID = r.URL.Query().Get("organization_id")
	}

	item, err := h.svc.GetTask(r.Context(), principal, taskID, requestedOrgID)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, item)
}
