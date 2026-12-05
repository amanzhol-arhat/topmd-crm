package httpapi

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

// WebhookSecretHeader carries the shared secret for authenticating incoming webhook requests.
const WebhookSecretHeader = "X-Webhook-Secret"

type webhookHandler struct {
	svc    *service.WebhookService
	source string
}

// RequireWebhookSecret verifies X-Webhook-Secret using constant-time comparison.
// Fails closed if expectedSecret is not configured.
func RequireWebhookSecret(expectedSecret string) func(http.Handler) http.Handler {
	expected := strings.TrimSpace(expectedSecret)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if expected == "" {
				writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "webhook secret is not configured"})
				return
			}
			provided := strings.TrimSpace(r.Header.Get(WebhookSecretHeader))
			if provided == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
				writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "invalid webhook secret"})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (h *webhookHandler) Omnichannel(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "webhook service unavailable"})
		return
	}
	var req service.OmnichannelWebhookInput
	if err := decodeJSON(w, r, &req); err != nil {
		writeServiceError(w, err)
		return
	}
	res, err := h.svc.HandleOmnichannel(r.Context(), req)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *webhookHandler) Voice(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "webhook service unavailable"})
		return
	}
	var req service.VoiceWebhookInput
	if err := decodeJSON(w, r, &req); err != nil {
		writeServiceError(w, err)
		return
	}
	res, err := h.svc.HandleVoice(r.Context(), req)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *webhookHandler) Binotel(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "webhook service unavailable"})
		return
	}
	var req service.BinotelWebhookInput
	if err := decodeJSON(w, r, &req); err != nil {
		writeServiceError(w, err)
		return
	}
	res, err := h.svc.HandleBinotel(r.Context(), req)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *webhookHandler) Simulate(w http.ResponseWriter, r *http.Request) {
	if h.source != "fixtures" {
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "not found"})
		return
	}
	if h.svc == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "webhook service unavailable"})
		return
	}

	var req service.SimulateWebhookInput
	if err := decodeOptionalJSON(w, r, &req); err != nil {
		writeServiceError(w, err)
		return
	}
	res, err := h.svc.SimulateWebhook(r.Context(), req)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
