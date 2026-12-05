package httpapi

import (
	"net/http"

	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

type analyticsHandler struct {
	svc *service.AnalyticsService
}

func (h *analyticsHandler) Summary(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	// Clinic roles strictly ignore ?organization_id; topmd_team / topmd_support may narrow the summary.
	requestedOrgID := ""
	if !principal.Role.IsClinic() {
		requestedOrgID = r.URL.Query().Get("organization_id")
	}

	summary, err := h.svc.Summary(r.Context(), principal, requestedOrgID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, summary)
}
