package httpapi

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

type contactHandler struct {
	svc *service.ContactService
}

type revealContactRequest struct {
	Reason         string `json:"reason"`
	OrganizationID string `json:"organization_id,omitempty"`
}

func (h *contactHandler) List(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	// Only topmd_support may narrow clinic view via query param; clinic roles strictly ignore it.
	requestedOrgID := ""
	if principal.Role == service.RoleTopMDSupport {
		requestedOrgID = r.URL.Query().Get("organization_id")
	}

	items, err := h.svc.ListContacts(r.Context(), principal, service.ListContactsFilter{
		Query:          r.URL.Query().Get("q"),
		RequestedOrgID: requestedOrgID,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *contactHandler) Get(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	contactID, err := service.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}

	requestedOrgID := ""
	if principal.Role == service.RoleTopMDSupport {
		requestedOrgID = r.URL.Query().Get("organization_id")
	}

	item, err := h.svc.GetContact(r.Context(), principal, contactID, requestedOrgID)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, item)
}

type updateContactRequest struct {
	DisplayName *string `json:"display_name"`
	Phone       *string `json:"phone"`
	IGUsername  *string `json:"ig_username"`
	Language    *string `json:"language"`
	LastFilial  *string `json:"last_filial"`
}

type contactErrorResponse struct {
	Error string `json:"error"`
	Code  string `json:"code,omitempty"`
	Field string `json:"field,omitempty"`
}

// Update handles PATCH /api/contacts/{id}: correcting a patient's name, phone, Instagram, language or filial.
func (h *contactHandler) Update(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	contactID, err := service.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}

	var req updateContactRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeServiceError(w, err)
		return
	}

	item, err := h.svc.UpdateContact(r.Context(), principal, contactID, service.UpdateContactInput{
		DisplayName: req.DisplayName,
		Phone:       req.Phone,
		IGUsername:  req.IGUsername,
		Language:    req.Language,
		LastFilial:  req.LastFilial,
	})
	if err != nil {
		var validationErr *service.ContactValidationError
		switch {
		case errors.As(err, &validationErr):
			writeJSON(w, http.StatusBadRequest, contactErrorResponse{
				Error: validationErr.Message,
				Code:  "invalid_contact",
				Field: validationErr.Field,
			})
		case errors.Is(err, service.ErrContactConflict):
			writeJSON(w, http.StatusConflict, contactErrorResponse{
				Error: "Пациент с таким телефоном или Instagram уже есть в базе клиники",
				Code:  "contact_conflict",
			})
		default:
			writeServiceError(w, err)
		}
		return
	}

	writeJSON(w, http.StatusOK, item)
}

func (h *contactHandler) Reveal(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	contactID, err := service.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}

	var req revealContactRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeServiceError(w, err)
		return
	}

	requestedOrgID := req.OrganizationID
	if requestedOrgID == "" {
		requestedOrgID = r.URL.Query().Get("organization_id")
	}

	result, err := h.svc.RevealContact(r.Context(), principal, contactID, requestedOrgID, req.Reason)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, result)
}

func (h *contactHandler) ListAuditLogs(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	var limit int32 = 50
	if rawLimit := r.URL.Query().Get("limit"); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed <= 0 {
			writeServiceError(w, service.ErrBadRequest)
			return
		}
		limit = int32(parsed)
	}

	items, err := h.svc.ListAuditLogs(r.Context(), principal, limit)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
