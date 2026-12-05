package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

type healthHandler struct {
	svc *service.HealthService
}

func (h *healthHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	report, ok := h.svc.Check(r.Context())

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if ok {
		w.WriteHeader(http.StatusOK)
	} else {
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	_ = json.NewEncoder(w).Encode(report)
}
