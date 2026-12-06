package middlelayer

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

const (
	// TimezoneAlmaty is the canonical clinic timezone for all 1C slots and appointments.
	TimezoneAlmaty = "Asia/Almaty"

	// HeaderSiteKey is the authentication header required by topmd-middlelayer (/api/site/*).
	HeaderSiteKey = "X-Site-Key"

	// HeaderTimezone communicates the requested timezone to topmd-middlelayer.
	HeaderTimezone = "X-Timezone"

	// HeaderIdempotencyKey mirrors idempotencyKey in HTTP headers for write endpoints.
	HeaderIdempotencyKey = "Idempotency-Key"

	// Booking comment markers required by the 1C middlelayer contract.
	MarkerBookedViaTopMD = "Booked via TopMDHealth"
	MarkerBookedViaCRM   = "Запись через CRM"
)

// Sentinel errors returned by MiddlelayerClient implementations.
var (
	// ErrValidation indicates an invalid request payload or query (HTTP 400).
	ErrValidation = errors.New("middlelayer validation error")

	// ErrBookingRejected indicates a business rejection from 1C (HTTP 200 with ok:false, e.g., slot taken).
	ErrBookingRejected = errors.New("middlelayer booking rejected")

	// ErrWarming indicates 1C / middlelayer cache is warming up (HTTP 503 warming).
	ErrWarming = errors.New("middlelayer warming up")

	// ErrUpstreamUnavailable indicates 1C / middlelayer is unavailable (HTTP 5xx or read transport error).
	ErrUpstreamUnavailable = errors.New("middlelayer unavailable")

	// ErrBookTimeoutUncertain indicates a timeout/transport error during Book where the request
	// may have already reached 1C. Automatic retries are strictly forbidden.
	ErrBookTimeoutUncertain = errors.New("middlelayer book timeout: outcome uncertain, do not retry automatically")

	// ErrUnauthorizedUpstream indicates X-Site-Key rejection (HTTP 401/403).
	ErrUnauthorizedUpstream = errors.New("middlelayer unauthorized")
)

// APIError provides structured metadata on top of a sentinel error for HTTP error mapping.
type APIError struct {
	Err          error
	StatusCode   int
	Code         string
	Message      string
	Warming      bool
	RetryAllowed bool
}

func (e *APIError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return fmt.Sprintf("%s: %s", e.Err.Error(), e.Message)
	}
	return e.Err.Error()
}

func (e *APIError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// AlmatyLocation returns the Asia/Almaty *time.Location (falling back to fixed UTC+5 if tzdata is absent).
func AlmatyLocation() *time.Location {
	loc, err := time.LoadLocation(TimezoneAlmaty)
	if err != nil {
		return time.FixedZone(TimezoneAlmaty, 5*60*60)
	}
	return loc
}

var (
	dateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	timeRe = regexp.MustCompile(`^\d{2}:\d{2}$`)
)

// ValidateDate verifies YYYY-MM-DD format and calendar validity in Asia/Almaty.
func ValidateDate(date string) (time.Time, error) {
	trimmed := strings.TrimSpace(date)
	if !dateRe.MatchString(trimmed) {
		return time.Time{}, &APIError{
			Err:        ErrValidation,
			StatusCode: 400,
			Code:       "invalid_date",
			Message:    "date must be in YYYY-MM-DD format",
		}
	}
	parsed, err := time.ParseInLocation("2006-01-02", trimmed, AlmatyLocation())
	if err != nil {
		return time.Time{}, &APIError{
			Err:        ErrValidation,
			StatusCode: 400,
			Code:       "invalid_date",
			Message:    "date is not a valid calendar date",
		}
	}
	return parsed, nil
}

// ValidateSlotTime verifies HH:MM 24-hour slot format.
func ValidateSlotTime(slotTime string) (int, int, error) {
	trimmed := strings.TrimSpace(slotTime)
	if !timeRe.MatchString(trimmed) {
		return 0, 0, &APIError{
			Err:        ErrValidation,
			StatusCode: 400,
			Code:       "invalid_time",
			Message:    "time must be in HH:MM format",
		}
	}
	t, err := time.Parse("15:04", trimmed)
	if err != nil {
		return 0, 0, &APIError{
			Err:        ErrValidation,
			StatusCode: 400,
			Code:       "invalid_time",
			Message:    "time must be a valid 24-hour HH:MM value",
		}
	}
	return t.Hour(), t.Minute(), nil
}

// BuildIdempotencyKey constructs a deterministic idempotencyKey bound to lead_id and slot.
func BuildIdempotencyKey(orgID, leadID, doctorID, date, slotTime string) string {
	clean := func(s string) string {
		s = strings.TrimSpace(s)
		s = strings.ReplaceAll(s, " ", "_")
		return s
	}
	return fmt.Sprintf("crm:%s:%s:%s:%s:%s",
		clean(orgID),
		clean(leadID),
		clean(doctorID),
		clean(date),
		clean(slotTime),
	)
}

// BuildCancelIdempotencyKey constructs a deterministic idempotencyKey for cancelling a 1C appointment.
func BuildCancelIdempotencyKey(orgID, leadID, appointmentID string) string {
	clean := func(s string) string {
		s = strings.TrimSpace(s)
		s = strings.ReplaceAll(s, " ", "_")
		return s
	}
	return fmt.Sprintf("crm:%s:%s:cancel:%s",
		clean(orgID),
		clean(leadID),
		clean(appointmentID),
	)
}

// BuildRescheduleBookIdempotencyKey constructs a deterministic idempotencyKey for the new booking
// created during a reschedule, distinct from both the initial booking and the cancellation key.
func BuildRescheduleBookIdempotencyKey(orgID, leadID, previousAppointmentID, doctorID, date, slotTime string) string {
	clean := func(s string) string {
		s = strings.TrimSpace(s)
		s = strings.ReplaceAll(s, " ", "_")
		return s
	}
	return fmt.Sprintf("crm:%s:%s:rebook:%s:%s:%s:%s",
		clean(orgID),
		clean(leadID),
		clean(previousAppointmentID),
		clean(doctorID),
		clean(date),
		clean(slotTime),
	)
}

// EnsureBookingCommentMarkers guarantees that the comment sent to 1C contains both
// "Booked via TopMDHealth" and "Запись через CRM".
func EnsureBookingCommentMarkers(raw string) string {
	comment := strings.TrimSpace(raw)
	hasTopMD := strings.Contains(comment, MarkerBookedViaTopMD)
	hasCRM := strings.Contains(comment, MarkerBookedViaCRM)

	parts := make([]string, 0, 3)
	if comment != "" {
		parts = append(parts, comment)
	}
	if !hasCRM {
		parts = append(parts, MarkerBookedViaCRM)
	}
	if !hasTopMD {
		parts = append(parts, MarkerBookedViaTopMD)
	}
	return strings.Join(parts, " | ")
}

// NormalizePhoneDigits strips non-digits and canonicalizes KZ numbers to +7XXXXXXXXXX.
func NormalizePhoneDigits(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range trimmed {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := b.String()
	if d == "" {
		return ""
	}
	switch {
	case len(d) == 11 && (d[0] == '8' || d[0] == '7'):
		return "+7" + d[1:]
	case len(d) == 10:
		return "+7" + d
	default:
		return "+" + d
	}
}

// CatalogFilter filters doctors/branches returned by GetCatalog.
type CatalogFilter struct {
	BranchID  string
	Filial    string
	Specialty string
	Query     string
}

// Branch describes a clinic filial in 1C.
type Branch struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address,omitempty"`
}

// Doctor describes a bookable doctor in 1C.
type Doctor struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Specialty   string `json:"specialty"`
	BranchID    string `json:"branch_id"`
	BranchName  string `json:"branch_name"`
	PriceKZT    int32  `json:"price_kzt"`
	DurationMin int    `json:"duration_min"`
}

// CatalogResponse is returned by GetCatalog.
type CatalogResponse struct {
	Branches []Branch `json:"branches"`
	Doctors  []Doctor `json:"doctors"`
	Timezone string   `json:"timezone"`
	Source   string   `json:"source"`
}

// AvailabilityRequest queries available dates per doctor/branch/specialty.
type AvailabilityRequest struct {
	BranchID  string
	Specialty string
	DoctorID  string
	DateFrom  string
	DateTo    string
}

// DoctorAvailability summarizes upcoming available dates for a doctor.
type DoctorAvailability struct {
	DoctorID       string   `json:"doctor_id"`
	DoctorName     string   `json:"doctor_name"`
	BranchID       string   `json:"branch_id"`
	BranchName     string   `json:"branch_name"`
	Specialty      string   `json:"specialty"`
	AvailableDates []string `json:"available_dates"`
	NextSlot       string   `json:"next_slot,omitempty"`
}

// AvailabilityResponse is returned by GetAvailability.
type AvailabilityResponse struct {
	Timezone string               `json:"timezone"`
	Items    []DoctorAvailability `json:"items"`
}

// Slot represents a single bookable time window in Asia/Almaty.
type Slot struct {
	Start     string `json:"start"`
	End       string `json:"end"`
	DateTime  string `json:"datetime"`
	Available bool   `json:"available"`
}

// SlotsResponse is returned by GetSlots.
type SlotsResponse struct {
	DoctorID   string `json:"doctor_id"`
	DoctorName string `json:"doctor_name"`
	BranchID   string `json:"branch_id,omitempty"`
	BranchName string `json:"branch_name,omitempty"`
	Date       string `json:"date"`
	Timezone   string `json:"timezone"`
	Slots      []Slot `json:"slots"`
}

// BookRequest submits an appointment booking to topmd-middlelayer (/api/site/book).
type BookRequest struct {
	IdempotencyKey string `json:"idempotencyKey"`
	DoctorID       string `json:"doctorId"`
	BranchID       string `json:"branchId,omitempty"`
	Date           string `json:"date"`
	Time           string `json:"time"`
	PatientName    string `json:"patientName"`
	PatientPhone   string `json:"patientPhone"`
	ServiceName    string `json:"serviceName,omitempty"`
	Comment        string `json:"comment"`
	LeadID         string `json:"leadId,omitempty"`
	OrganizationID string `json:"organizationId,omitempty"`
}

// BookResponse is returned by Book.
type BookResponse struct {
	OK             bool   `json:"ok"`
	AppointmentID  string `json:"appointmentId,omitempty"`
	ExternalRef    string `json:"externalRef,omitempty"`
	IdempotencyKey string `json:"idempotencyKey,omitempty"`
	Status         string `json:"status,omitempty"`
	DoctorID       string `json:"doctorId,omitempty"`
	DoctorName     string `json:"doctorName,omitempty"`
	BranchID       string `json:"branchId,omitempty"`
	BranchName     string `json:"branchName,omitempty"`
	Date           string `json:"date,omitempty"`
	Time           string `json:"time,omitempty"`
	Timezone       string `json:"timezone,omitempty"`
	Message        string `json:"message,omitempty"`
	ErrorCode      string `json:"errorCode,omitempty"`
	Deduplicated   bool   `json:"deduplicated,omitempty"`
}

// CancelRequest cancels an existing 1C appointment via topmd-middlelayer (/api/site/cancel).
type CancelRequest struct {
	AppointmentID  string `json:"appointmentId"`
	IdempotencyKey string `json:"idempotencyKey,omitempty"`
	PatientPhone   string `json:"patientPhone,omitempty"`
	Reason         string `json:"reason,omitempty"`
}

// CancelResponse is returned by Cancel.
type CancelResponse struct {
	OK            bool   `json:"ok"`
	AppointmentID string `json:"appointmentId,omitempty"`
	Status        string `json:"status,omitempty"`
	Message       string `json:"message,omitempty"`
	ErrorCode     string `json:"errorCode,omitempty"`
}

// Appointment represents an appointment record returned by GetAppointments.
type Appointment struct {
	AppointmentID string `json:"appointmentId"`
	DoctorID      string `json:"doctorId"`
	DoctorName    string `json:"doctorName"`
	BranchID      string `json:"branchId,omitempty"`
	BranchName    string `json:"branchName,omitempty"`
	Date          string `json:"date"`
	Time          string `json:"time"`
	Timezone      string `json:"timezone"`
	PatientName   string `json:"patientName,omitempty"`
	PatientPhone  string `json:"patientPhone,omitempty"`
	Status        string `json:"status"`
	Comment       string `json:"comment,omitempty"`
}

// AppointmentsResponse is returned by GetAppointments.
type AppointmentsResponse struct {
	Phone    string        `json:"phone"`
	Timezone string        `json:"timezone"`
	Items    []Appointment `json:"items"`
}

// MiddlelayerClient defines the strict boundary between TopMD CRM and clinic 1C via topmd-middlelayer.
// Direct 1C calls from CRM are strictly prohibited.
type MiddlelayerClient interface {
	GetCatalog(ctx context.Context, filter CatalogFilter) (CatalogResponse, error)
	GetAvailability(ctx context.Context, req AvailabilityRequest) (AvailabilityResponse, error)
	GetSlots(ctx context.Context, doctorID, date string) (SlotsResponse, error)
	Book(ctx context.Context, req BookRequest) (BookResponse, error)
	Cancel(ctx context.Context, req CancelRequest) (CancelResponse, error)
	GetAppointments(ctx context.Context, phone string) (AppointmentsResponse, error)
}
