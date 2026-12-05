package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

type leadHandler struct {
	svc *service.LeadService
}

type createLeadRequest struct {
	ContactID   string  `json:"contact_id,omitempty"`
	DisplayName string  `json:"display_name,omitempty"`
	Phone       *string `json:"phone,omitempty"`
	IGUsername  *string `json:"ig_username,omitempty"`
	Language    string  `json:"language,omitempty"`
	LastFilial  *string `json:"last_filial,omitempty"`
	ProjectID   string  `json:"project_id,omitempty"`
	Channel     string  `json:"channel"`
	LeadType    string  `json:"lead_type,omitempty"`
	Status      string  `json:"status,omitempty"`
	Need        string  `json:"need"`
	AISummary   string  `json:"ai_summary,omitempty"`
	AmountKZT   int32   `json:"amount_kzt,omitempty"`
	ExternalRef *string `json:"external_ref,omitempty"`
}

type updateLeadRequest struct {
	Status        *string `json:"status,omitempty"`
	Need          *string `json:"need,omitempty"`
	AISummary     *string `json:"ai_summary,omitempty"`
	AmountKZT     *int32  `json:"amount_kzt,omitempty"`
	AssigneeID    *string `json:"assignee_id,omitempty"`
	AssigneeLabel *string `json:"assignee_label,omitempty"`
	ExternalRef   *string `json:"external_ref,omitempty"`
}

type quickActionRequest struct {
	Note        string  `json:"note,omitempty"`
	ExternalRef *string `json:"external_ref,omitempty"`
	AmountKZT   *int32  `json:"amount_kzt,omitempty"`
}

func (h *leadHandler) List(w http.ResponseWriter, r *http.Request) {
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

	result, err := h.svc.ListLeads(r.Context(), principal, service.ListLeadsFilter{
		Channel:        r.URL.Query().Get("channel"),
		Status:         r.URL.Query().Get("status"),
		Query:          r.URL.Query().Get("q"),
		RequestedOrgID: requestedOrgID,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, result)
}

func (h *leadHandler) Get(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	leadID, err := service.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}

	requestedOrgID := ""
	if principal.Role == service.RoleTopMDSupport {
		requestedOrgID = r.URL.Query().Get("organization_id")
	}

	detail, err := h.svc.GetLead(r.Context(), principal, leadID, requestedOrgID)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, detail)
}

func (h *leadHandler) Create(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	var req createLeadRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeServiceError(w, err)
		return
	}

	res, err := h.svc.CreateLead(r.Context(), principal, service.CreateLeadInput{
		ContactID:   req.ContactID,
		DisplayName: req.DisplayName,
		Phone:       req.Phone,
		IGUsername:  req.IGUsername,
		Language:    req.Language,
		LastFilial:  req.LastFilial,
		ProjectID:   req.ProjectID,
		Channel:     req.Channel,
		LeadType:    req.LeadType,
		Status:      req.Status,
		Need:        req.Need,
		AISummary:   req.AISummary,
		AmountKZT:   req.AmountKZT,
		ExternalRef: req.ExternalRef,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}

	statusCode := http.StatusCreated
	if res.Deduplicated {
		statusCode = http.StatusOK
	}
	writeJSON(w, statusCode, res)
}

func (h *leadHandler) Update(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	leadID, err := service.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}

	var req updateLeadRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeServiceError(w, err)
		return
	}

	detail, err := h.svc.UpdateLead(r.Context(), principal, leadID, service.UpdateLeadInput{
		Status:        req.Status,
		Need:          req.Need,
		AISummary:     req.AISummary,
		AmountKZT:     req.AmountKZT,
		AssigneeID:    req.AssigneeID,
		AssigneeLabel: req.AssigneeLabel,
		ExternalRef:   req.ExternalRef,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, detail)
}

func (h *leadHandler) Take(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	leadID, err := service.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}

	detail, err := h.svc.TakeLead(r.Context(), principal, leadID)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, detail)
}

func (h *leadHandler) Done(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	leadID, err := service.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}

	var req quickActionRequest
	if err := decodeOptionalJSON(w, r, &req); err != nil {
		writeServiceError(w, err)
		return
	}

	detail, err := h.svc.MarkLeadDone(r.Context(), principal, leadID, service.QuickActionInput{
		Note:        req.Note,
		ExternalRef: req.ExternalRef,
		AmountKZT:   req.AmountKZT,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, detail)
}

func (h *leadHandler) NoCall(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	leadID, err := service.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}

	var req quickActionRequest
	if err := decodeOptionalJSON(w, r, &req); err != nil {
		writeServiceError(w, err)
		return
	}

	detail, err := h.svc.MarkLeadNoCall(r.Context(), principal, leadID, service.QuickActionInput{
		Note:        req.Note,
		ExternalRef: req.ExternalRef,
		AmountKZT:   req.AmountKZT,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, detail)
}

func decodeOptionalJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if r.Body == nil {
		return nil
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return service.ErrBadRequest
	}
	return nil
}
