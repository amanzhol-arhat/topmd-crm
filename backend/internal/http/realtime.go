package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

const defaultSSEHeartbeat = 25 * time.Second

type realtimeHandler struct {
	svc       *service.RealtimeService
	heartbeat time.Duration
}

// Stream serves GET /api/events/stream as Server-Sent Events isolated by org:<organization_id>:events.
func (h *realtimeHandler) Stream(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "realtime service unavailable"})
		return
	}
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "streaming unsupported"})
		return
	}

	requestedOrg := r.URL.Query().Get("organization_id")
	orgID, events, unsub, err := h.svc.Subscribe(r.Context(), principal, requestedOrg)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	defer unsub()

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	connectedPayload, _ := json.Marshal(map[string]string{
		"organization_id": orgID,
		"channel":         service.OrgEventsChannel(orgID),
	})
	_, _ = fmt.Fprintf(w, "event: connected\ndata: %s\n\n", connectedPayload)
	flusher.Flush()

	hbInterval := h.heartbeat
	if hbInterval <= 0 {
		hbInterval = defaultSSEHeartbeat
	}
	ticker := time.NewTicker(hbInterval)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, open := <-events:
			if !open {
				return
			}
			raw, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "id: %s\nevent: %s\ndata: %s\n\n", ev.ID, ev.Type, raw)
			flusher.Flush()
		case <-ticker.C:
			_, _ = fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}
