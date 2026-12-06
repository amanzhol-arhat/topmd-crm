package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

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
	RefusalReason *string `json:"refusal_reason,omitempty"`
}

type leadCallbackRequest struct {
	CallbackAt string `json:"callback_at"`
	Note       string `json:"note,omitempty"`
}

type leadCommentRequest struct {
	Text string `json:"text"`
}

type leadFromDialogRequest struct {
	Need string `json:"need,omitempty"`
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

	page, err := parsePageQuery(r)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	result, err := h.svc.ListLeads(r.Context(), principal, service.ListLeadsFilter{
		Channel:        r.URL.Query().Get("channel"),
		Status:         r.URL.Query().Get("status"),
		Query:          r.URL.Query().Get("q"),
		Assignee:       r.URL.Query().Get("assignee"),
		Sort:           r.URL.Query().Get("sort"),
		RequestedOrgID: requestedOrgID,
		Limit:          page.Limit,
		HasLimit:       page.HasLimit,
		Offset:         page.Offset,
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

	requestedOrgID := ""
	if principal.Role == service.RoleTopMDSupport {
		requestedOrgID = r.URL.Query().Get("organization_id")
	}

	// {id} accepts either the lead UUID or its code (L-1041) for deep links.
	detail, err := h.svc.GetLeadByRef(r.Context(), principal, chi.URLParam(r, "id"), requestedOrgID)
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
		RefusalReason: req.RefusalReason,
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

// Callback handles POST /api/leads/{id}/callback (CRM-19): stage «Перезвонить», time and auto-task.
func (h *leadHandler) Callback(w http.ResponseWriter, r *http.Request) {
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
	var req leadCallbackRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeServiceError(w, err)
		return
	}
	callbackAt, err := time.Parse(time.RFC3339, strings.TrimSpace(req.CallbackAt))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "callback_at must be an RFC 3339 timestamp", Code: "invalid_callback_at"})
		return
	}
	detail, err := h.svc.SetLeadCallback(r.Context(), principal, leadID, service.SetLeadCallbackInput{
		CallbackAt: callbackAt,
		Note:       req.Note,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// AddComment handles POST /api/leads/{id}/comments (CRM-19).
func (h *leadHandler) AddComment(w http.ResponseWriter, r *http.Request) {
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
	var req leadCommentRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeServiceError(w, err)
		return
	}
	detail, err := h.svc.AddLeadComment(r.Context(), principal, leadID, req.Text)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, detail)
}

// CreateFromDialog handles POST /api/dialogs/{id}/lead (CRM-19).
func (h *leadHandler) CreateFromDialog(w http.ResponseWriter, r *http.Request) {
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
	var req leadFromDialogRequest
	if err := decodeOptionalJSON(w, r, &req); err != nil {
		writeServiceError(w, err)
		return
	}
	res, err := h.svc.CreateLeadFromDialog(r.Context(), principal, dialogID, service.CreateLeadFromDialogInput{Need: req.Need})
	if err != nil {
		if errors.Is(err, service.ErrDialogHasLead) {
			writeJSON(w, http.StatusConflict, errorResponse{Error: "dialog already has a lead", Code: "dialog_already_linked"})
			return
		}
		writeServiceError(w, err)
		return
	}
	status := http.StatusCreated
	if res.Deduplicated {
		status = http.StatusOK
	}
	writeJSON(w, status, res)
}
