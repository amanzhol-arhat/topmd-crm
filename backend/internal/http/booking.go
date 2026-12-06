package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/TopMDHealth/topmd-crm/backend/internal/adapters/middlelayer"
	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

type bookingHandler struct {
	svc *service.BookingService
}

type bookLeadRequest struct {
	DoctorID    string `json:"doctor_id"`
	Doctor      string `json:"doctor,omitempty"`
	BranchID    string `json:"branch_id,omitempty"`
	Date        string `json:"date"`
	Time        string `json:"time"`
	Slot        string `json:"slot,omitempty"`
	PatientName string `json:"patient_name,omitempty"`
	Phone       string `json:"phone,omitempty"`
	ServiceName string `json:"service_name,omitempty"`
	Comment     string `json:"comment,omitempty"`
	AmountKZT   *int32 `json:"amount_kzt,omitempty"`
}

type cancelBookingRequest struct {
	Reason       string `json:"reason,omitempty"`
	TargetStatus string `json:"target_status,omitempty"`
}

type rescheduleBookingRequest struct {
	DoctorID    string `json:"doctor_id"`
	Doctor      string `json:"doctor,omitempty"`
	BranchID    string `json:"branch_id,omitempty"`
	Date        string `json:"date"`
	Time        string `json:"time"`
	Slot        string `json:"slot,omitempty"`
	PatientName string `json:"patient_name,omitempty"`
	Phone       string `json:"phone,omitempty"`
	ServiceName string `json:"service_name,omitempty"`
	Comment     string `json:"comment,omitempty"`
	Reason      string `json:"reason,omitempty"`
	AmountKZT   *int32 `json:"amount_kzt,omitempty"`
}

type integrationErrorResponse struct {
	Error                string `json:"error"`
	Code                 string `json:"code,omitempty"`
	Warming              bool   `json:"warming,omitempty"`
	RetryAllowed         bool   `json:"retry_allowed"`
	PreviousCancelled    bool   `json:"previous_cancelled,omitempty"`
	CancelledExternalRef string `json:"cancelled_external_ref,omitempty"`
}

func (h *bookingHandler) Catalog(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	q := r.URL.Query()
	branchID := q.Get("branch_id")
	if branchID == "" {
		branchID = q.Get("branchId")
	}

	res, err := h.svc.GetCatalog(r.Context(), principal, middlelayer.CatalogFilter{
		BranchID:  branchID,
		Filial:    q.Get("filial"),
		Specialty: q.Get("specialty"),
		Query:     q.Get("q"),
	})
	if err != nil {
		writeBookingError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, res)
}

func (h *bookingHandler) Slots(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	q := r.URL.Query()
	doctorID := strings.TrimSpace(q.Get("doctor"))
	if doctorID == "" {
		doctorID = strings.TrimSpace(q.Get("doctor_id"))
	}
	if doctorID == "" {
		doctorID = strings.TrimSpace(q.Get("doctorId"))
	}
	date := strings.TrimSpace(q.Get("date"))

	res, err := h.svc.GetSlots(r.Context(), principal, doctorID, date)
	if err != nil {
		writeBookingError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, res)
}

func (h *bookingHandler) BookLead(w http.ResponseWriter, r *http.Request) {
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

	var req bookLeadRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeServiceError(w, err)
		return
	}

	doctorID := strings.TrimSpace(req.DoctorID)
	if doctorID == "" {
		doctorID = strings.TrimSpace(req.Doctor)
	}
	slotTime := strings.TrimSpace(req.Time)
	if slotTime == "" {
		slotTime = strings.TrimSpace(req.Slot)
	}

	res, err := h.svc.BookLead(r.Context(), principal, leadID, service.BookLeadInput{
		DoctorID:    doctorID,
		BranchID:    req.BranchID,
		Date:        req.Date,
		Time:        slotTime,
		PatientName: req.PatientName,
		Phone:       req.Phone,
		ServiceName: req.ServiceName,
		Comment:     req.Comment,
		AmountKZT:   req.AmountKZT,
	})
	if err != nil {
		writeBookingError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, res)
}

func (h *bookingHandler) CancelBooking(w http.ResponseWriter, r *http.Request) {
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

	var req cancelBookingRequest
	if err := decodeOptionalJSON(w, r, &req); err != nil {
		writeServiceError(w, err)
		return
	}

	res, err := h.svc.CancelBooking(r.Context(), principal, leadID, service.CancelBookingInput{
		Reason:       req.Reason,
		TargetStatus: req.TargetStatus,
	})
	if err != nil {
		writeBookingError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, res)
}

func (h *bookingHandler) RescheduleBooking(w http.ResponseWriter, r *http.Request) {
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

	var req rescheduleBookingRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeServiceError(w, err)
		return
	}

	doctorID := strings.TrimSpace(req.DoctorID)
	if doctorID == "" {
		doctorID = strings.TrimSpace(req.Doctor)
	}
	slotTime := strings.TrimSpace(req.Time)
	if slotTime == "" {
		slotTime = strings.TrimSpace(req.Slot)
	}

	res, err := h.svc.RescheduleBooking(r.Context(), principal, leadID, service.RescheduleBookingInput{
		DoctorID:    doctorID,
		BranchID:    req.BranchID,
		Date:        req.Date,
		Time:        slotTime,
		PatientName: req.PatientName,
		Phone:       req.Phone,
		ServiceName: req.ServiceName,
		Comment:     req.Comment,
		Reason:      req.Reason,
		AmountKZT:   req.AmountKZT,
	})
	if err != nil {
		writeBookingError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, res)
}

func writeBookingError(w http.ResponseWriter, err error) {
	var apiErr *middlelayer.APIError
	hasAPI := errors.As(err, &apiErr)

	var partialErr *service.ReschedulePartialError
	hasPartial := errors.As(err, &partialErr)

	decorate := func(resp integrationErrorResponse) integrationErrorResponse {
		if hasPartial {
			resp.PreviousCancelled = true
			resp.CancelledExternalRef = partialErr.CancelledExternalRef
		}
		return resp
	}

	switch {
	case errors.Is(err, service.ErrAlreadyBooked):
		writeJSON(w, http.StatusConflict, integrationErrorResponse{
			Error:        "У заявки уже есть активная запись в 1С. Сначала отмените или перенесите её.",
			Code:         "already_booked",
			RetryAllowed: false,
		})
	case errors.Is(err, service.ErrNoActiveBooking):
		writeJSON(w, http.StatusConflict, integrationErrorResponse{
			Error:        "У заявки нет активной записи в 1С",
			Code:         "no_active_booking",
			RetryAllowed: false,
		})
	case errors.Is(err, middlelayer.ErrIntegrationNotConfigured):
		writeJSON(w, http.StatusNotImplemented, integrationErrorResponse{
			Error:        "1C integration is not configured for this clinic",
			Code:         "integration_not_configured",
			RetryAllowed: false,
		})
	case errors.Is(err, middlelayer.ErrValidation):
		resp := integrationErrorResponse{Error: "validation error", Code: "validation_error"}
		if hasAPI {
			if apiErr.Message != "" {
				resp.Error = apiErr.Message
			}
			if apiErr.Code != "" {
				resp.Code = apiErr.Code
			}
		}
		writeJSON(w, http.StatusBadRequest, decorate(resp))
	case errors.Is(err, middlelayer.ErrBookingRejected):
		resp := integrationErrorResponse{Error: "booking rejected by 1C", Code: "booking_rejected", RetryAllowed: false}
		if hasAPI {
			if apiErr.Message != "" {
				resp.Error = apiErr.Message
			}
			if apiErr.Code != "" {
				resp.Code = apiErr.Code
			}
		}
		writeJSON(w, http.StatusConflict, decorate(resp))
	case errors.Is(err, middlelayer.ErrWarming):
		resp := integrationErrorResponse{Error: "1C cache is warming up", Code: "warming", Warming: true, RetryAllowed: true}
		if hasAPI && apiErr.Message != "" {
			resp.Error = apiErr.Message
		}
		writeJSON(w, http.StatusServiceUnavailable, decorate(resp))
	case errors.Is(err, middlelayer.ErrBookTimeoutUncertain):
		resp := integrationErrorResponse{
			Error:        "booking timeout: outcome uncertain, do not retry automatically",
			Code:         "book_timeout_uncertain",
			RetryAllowed: false,
		}
		if hasAPI && apiErr.Message != "" {
			resp.Error = apiErr.Message
		}
		writeJSON(w, http.StatusGatewayTimeout, decorate(resp))
	case errors.Is(err, middlelayer.ErrUpstreamUnavailable):
		resp := integrationErrorResponse{Error: "1C middlelayer unavailable", Code: "upstream_unavailable", RetryAllowed: true}
		if hasAPI {
			if apiErr.Message != "" {
				resp.Error = apiErr.Message
			}
			if apiErr.Code != "" {
				resp.Code = apiErr.Code
			}
		}
		writeJSON(w, http.StatusServiceUnavailable, decorate(resp))
	case errors.Is(err, middlelayer.ErrUnauthorizedUpstream):
		writeJSON(w, http.StatusBadGateway, decorate(integrationErrorResponse{
			Error: "1C middlelayer authentication error",
			Code:  "unauthorized_upstream",
		}))
	default:
		writeServiceError(w, err)
	}
}
