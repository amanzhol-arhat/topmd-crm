package httpapi

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

type userHandler struct {
	svc          *service.UserService
	cookieSecure bool
}

type codedErrorResponse struct {
	Error string `json:"error"`
	Code  string `json:"code,omitempty"`
}

type listStaffResponse struct {
	Items []service.StaffUserDTO `json:"items"`
}

type createStaffRequest struct {
	FullName string `json:"full_name"`
	Email    string `json:"email"`
	Role     string `json:"role"`
	Mode     string `json:"mode,omitempty"`
	Password string `json:"password,omitempty"`
}

type updateStaffRequest struct {
	FullName *string `json:"full_name,omitempty"`
	Role     *string `json:"role,omitempty"`
	IsActive *bool   `json:"is_active,omitempty"`
}

type staffUserResponse struct {
	User service.StaffUserDTO `json:"user"`
}

type resetStaffPasswordRequest struct {
	Mode     string `json:"mode,omitempty"`
	Password string `json:"password,omitempty"`
}

type changePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

type setupPasswordRequest struct {
	Token       string `json:"token"`
	NewPassword string `json:"new_password"`
}

func (h *userHandler) List(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	items, err := h.svc.ListStaff(r.Context(), principal)
	if err != nil {
		writeUserError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, listStaffResponse{Items: items})
}

func (h *userHandler) Create(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	var req createStaffRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeUserError(w, err)
		return
	}

	res, err := h.svc.CreateStaff(r.Context(), principal, service.CreateStaffInput{
		FullName: req.FullName,
		Email:    req.Email,
		Role:     req.Role,
		Mode:     req.Mode,
		Password: req.Password,
	})
	if err != nil {
		writeUserError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, res)
}

func (h *userHandler) Update(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	targetID, err := service.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeUserError(w, err)
		return
	}

	var req updateStaffRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeUserError(w, err)
		return
	}

	updated, err := h.svc.UpdateStaff(r.Context(), principal, targetID, service.UpdateStaffInput{
		FullName: req.FullName,
		Role:     req.Role,
		IsActive: req.IsActive,
	})
	if err != nil {
		writeUserError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, staffUserResponse{User: updated})
}

func (h *userHandler) ResetPassword(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	targetID, err := service.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		writeUserError(w, err)
		return
	}

	var req resetStaffPasswordRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeUserError(w, err)
		return
	}

	res, err := h.svc.ResetStaffPassword(r.Context(), principal, targetID, service.ResetStaffPasswordInput{
		Mode:     req.Mode,
		Password: req.Password,
	})
	if err != nil {
		writeUserError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, res)
}

func (h *userHandler) ChangeOwnPassword(w http.ResponseWriter, r *http.Request) {
	principal, ok := service.PrincipalFromContext(r.Context())
	if !ok || h.svc == nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
		return
	}

	var req changePasswordRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeUserError(w, err)
		return
	}

	res, err := h.svc.ChangeOwnPassword(r.Context(), principal, service.ChangeOwnPasswordInput{
		CurrentPassword: req.CurrentPassword,
		NewPassword:     req.NewPassword,
	})
	if err != nil {
		writeUserError(w, err)
		return
	}

	setSessionCookie(w, r, res.Token, res.ExpiresAt, h.cookieSecure)
	writeJSON(w, http.StatusOK, authUserResponse{User: res.User})
}

func (h *userHandler) InspectActionToken(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "user service unavailable"})
		return
	}

	rawToken := r.URL.Query().Get("token")
	info, err := h.svc.InspectActionToken(r.Context(), rawToken)
	if err != nil {
		writeUserError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, info)
}

func (h *userHandler) SetupPasswordWithToken(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "user service unavailable"})
		return
	}

	var req setupPasswordRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeUserError(w, err)
		return
	}

	res, err := h.svc.SetupPasswordWithToken(r.Context(), req.Token, req.NewPassword)
	if err != nil {
		writeUserError(w, err)
		return
	}

	setSessionCookie(w, r, res.Token, res.ExpiresAt, h.cookieSecure)
	writeJSON(w, http.StatusOK, authUserResponse{User: res.User})
}

func writeUserError(w http.ResponseWriter, err error) {
	var uErr *service.UserError
	if errors.As(err, &uErr) {
		status := http.StatusBadRequest
		switch {
		case errors.Is(err, service.ErrConflict):
			status = http.StatusConflict
		case errors.Is(err, service.ErrTokenInvalid):
			status = http.StatusGone
		case errors.Is(err, service.ErrForbidden):
			status = http.StatusForbidden
		case errors.Is(err, service.ErrNotFound):
			status = http.StatusNotFound
		case errors.Is(err, service.ErrUnauthorized):
			status = http.StatusUnauthorized
		}
		writeJSON(w, status, codedErrorResponse{
			Error: uErr.Message,
			Code:  uErr.Code,
		})
		return
	}

	switch {
	case errors.Is(err, service.ErrConflict):
		writeJSON(w, http.StatusConflict, errorResponse{Error: "conflict"})
	case errors.Is(err, service.ErrTokenInvalid):
		writeJSON(w, http.StatusGone, codedErrorResponse{
			Error: "Ссылка недействительна или устарела",
			Code:  "token_invalid_or_expired",
		})
	default:
		writeServiceError(w, err)
	}
}
