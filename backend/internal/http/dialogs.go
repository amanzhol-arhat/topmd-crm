package httpapi

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/TopMDHealth/topmd-crm/backend/internal/adapters/omnichannel"
	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

type dialogHandler struct {
	svc *service.DialogService
}

type takeoverDialogRequest struct {
	Reason string `json:"reason,omitempty"`
}

type sendDialogMessageRequest struct {
	Body string `json:"body"`
	Text string `json:"text,omitempty"`
}

type releaseDialogRequest struct {
	Action string `json:"action,omitempty"`
	Reason string `json:"reason,omitempty"`
}

func (h *dialogHandler) List(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	// Only topmd_support may filter by organization_id; clinic roles strictly ignore it.
	requestedOrgID := ""
	if principal.Role == service.RoleTopMDSupport {
		requestedOrgID = r.URL.Query().Get("organization_id")
	}

	status := r.URL.Query().Get("status")
	if status == "" {
		status = r.URL.Query().Get("state")
	}

	page, err := parsePageQuery(r)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	res, err := h.svc.ListDialogs(r.Context(), principal, service.ListDialogsFilter{
		Channel:        r.URL.Query().Get("channel"),
		Status:         status,
		Query:          r.URL.Query().Get("q"),
		RequestedOrgID: requestedOrgID,
		Limit:          page.Limit,
		HasLimit:       page.HasLimit,
		Offset:         page.Offset,
	})
	if err != nil {
		writeDialogError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, res)
}

func (h *dialogHandler) Messages(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	dialogID, err := service.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}

	requestedOrgID := ""
	if principal.Role == service.RoleTopMDSupport {
		requestedOrgID = r.URL.Query().Get("organization_id")
	}

	res, err := h.svc.GetDialogMessages(r.Context(), principal, dialogID, requestedOrgID)
	if err != nil {
		writeDialogError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, res)
}

func (h *dialogHandler) Takeover(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	dialogID, err := service.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}

	var req takeoverDialogRequest
	if err := decodeOptionalJSON(w, r, &req); err != nil {
		writeServiceError(w, err)
		return
	}

	res, err := h.svc.TakeoverDialog(r.Context(), principal, dialogID, service.TakeoverDialogInput{
		Reason: req.Reason,
	})
	if err != nil {
		writeDialogError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, res)
}

func (h *dialogHandler) SendMessage(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	dialogID, err := service.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}

	var req sendDialogMessageRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeServiceError(w, err)
		return
	}
	body := req.Body
	if body == "" {
		body = req.Text
	}

	res, err := h.svc.SendDialogMessage(r.Context(), principal, dialogID, service.SendDialogMessageInput{
		Body: body,
	})
	if err != nil {
		writeDialogError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, res)
}

func (h *dialogHandler) Release(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	dialogID, err := service.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}

	var req releaseDialogRequest
	if err := decodeOptionalJSON(w, r, &req); err != nil {
		writeServiceError(w, err)
		return
	}

	res, err := h.svc.ReleaseDialog(r.Context(), principal, dialogID, service.ReleaseDialogInput{
		Action: req.Action,
		Reason: req.Reason,
	})
	if err != nil {
		writeDialogError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, res)
}

func writeDialogError(w http.ResponseWriter, err error) {
	if errors.Is(err, service.ErrDialogClosed) {
		writeJSON(w, http.StatusConflict, integrationErrorResponse{
			Error:        "Диалог закрыт. Нажмите «Открыть снова», чтобы продолжить переписку.",
			Code:         "dialog_closed",
			RetryAllowed: false,
		})
		return
	}

	var apiErr *omnichannel.APIError
	if errors.As(err, &apiErr) {
		switch {
		case errors.Is(apiErr, omnichannel.ErrNotConfigured):
			writeJSON(w, http.StatusNotImplemented, integrationErrorResponse{
				Error:        apiErr.Message,
				Code:         apiErr.Code,
				RetryAllowed: false,
			})
			return
		case errors.Is(apiErr, omnichannel.ErrValidation):
			writeJSON(w, http.StatusBadRequest, integrationErrorResponse{
				Error:        apiErr.Message,
				Code:         apiErr.Code,
				RetryAllowed: false,
			})
			return
		case errors.Is(apiErr, omnichannel.ErrUnauthorizedUpstream):
			writeJSON(w, http.StatusBadGateway, integrationErrorResponse{
				Error:        apiErr.Message,
				Code:         apiErr.Code,
				RetryAllowed: false,
			})
			return
		case errors.Is(apiErr, omnichannel.ErrUpstreamUnavailable):
			writeJSON(w, http.StatusServiceUnavailable, integrationErrorResponse{
				Error:        apiErr.Message,
				Code:         apiErr.Code,
				RetryAllowed: true,
			})
			return
		}
	}

	writeServiceError(w, err)
}
