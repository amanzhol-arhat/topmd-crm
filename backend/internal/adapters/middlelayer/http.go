package middlelayer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	defaultReadTimeout = 10 * time.Second
	defaultBookTimeout = 20 * time.Second
	maxResponseBytes   = 2 << 20 // 2 MiB
)

// HTTPConfig configures the production HTTP adapter to topmd-middlelayer (/api/site/*).
type HTTPConfig struct {
	BaseURL     string
	SiteKey     string
	ReadTimeout time.Duration
	BookTimeout time.Duration
	HTTPClient  *http.Client
	Logger      *slog.Logger
}

// HTTPClient communicates with clinic 1C exclusively through topmd-middlelayer (/api/site/*).
// It authenticates via X-Site-Key (never logged), enforces Asia/Almaty timezone, and strictly
// forbids automatic retries on Book when the request may have reached 1C.
type HTTPClient struct {
	baseURL     string
	siteKey     string
	readTimeout time.Duration
	bookTimeout time.Duration
	httpClient  *http.Client
	logger      *slog.Logger
}

// NewHTTPClient creates a production HTTP MiddlelayerClient.
func NewHTTPClient(cfg HTTPConfig) (*HTTPClient, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		return nil, errors.New("middlelayer BaseURL is required")
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("invalid middlelayer BaseURL %q", cfg.BaseURL)
	}

	siteKey := strings.TrimSpace(cfg.SiteKey)
	if siteKey == "" {
		return nil, errors.New("middlelayer SITE_API_KEY is required")
	}

	readTimeout := cfg.ReadTimeout
	if readTimeout <= 0 {
		readTimeout = defaultReadTimeout
	}
	bookTimeout := cfg.BookTimeout
	if bookTimeout <= 0 {
		bookTimeout = defaultBookTimeout
	}

	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{
			// Do not auto-follow redirects so POST /api/site/book can never be replayed silently.
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}

	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}

	return &HTTPClient{
		baseURL:     baseURL,
		siteKey:     siteKey,
		readTimeout: readTimeout,
		bookTimeout: bookTimeout,
		httpClient:  client,
		logger:      logger,
	}, nil
}

// GetCatalog calls GET /api/site/catalog.
func (c *HTTPClient) GetCatalog(ctx context.Context, filter CatalogFilter) (CatalogResponse, error) {
	q := url.Values{}
	if v := strings.TrimSpace(filter.BranchID); v != "" {
		q.Set("branchId", v)
	}
	if v := strings.TrimSpace(filter.Filial); v != "" {
		q.Set("filial", v)
	}
	if v := strings.TrimSpace(filter.Specialty); v != "" {
		q.Set("specialty", v)
	}
	if v := strings.TrimSpace(filter.Query); v != "" {
		q.Set("q", v)
	}
	q.Set("tz", TimezoneAlmaty)

	var resp CatalogResponse
	if err := c.doJSON(ctx, http.MethodGet, "/api/site/catalog", q, nil, "", c.readTimeout, false, &resp); err != nil {
		return CatalogResponse{}, err
	}
	if resp.Timezone == "" {
		resp.Timezone = TimezoneAlmaty
	}
	if resp.Source == "" {
		resp.Source = "http"
	}
	return resp, nil
}

// GetAvailability calls GET /api/site/availability.
func (c *HTTPClient) GetAvailability(ctx context.Context, req AvailabilityRequest) (AvailabilityResponse, error) {
	q := url.Values{}
	if v := strings.TrimSpace(req.BranchID); v != "" {
		q.Set("branchId", v)
	}
	if v := strings.TrimSpace(req.Specialty); v != "" {
		q.Set("specialty", v)
	}
	if v := strings.TrimSpace(req.DoctorID); v != "" {
		q.Set("doctorId", v)
	}
	if v := strings.TrimSpace(req.DateFrom); v != "" {
		if _, err := ValidateDate(v); err != nil {
			return AvailabilityResponse{}, err
		}
		q.Set("dateFrom", v)
	}
	if v := strings.TrimSpace(req.DateTo); v != "" {
		if _, err := ValidateDate(v); err != nil {
			return AvailabilityResponse{}, err
		}
		q.Set("dateTo", v)
	}
	q.Set("tz", TimezoneAlmaty)

	var resp AvailabilityResponse
	if err := c.doJSON(ctx, http.MethodGet, "/api/site/availability", q, nil, "", c.readTimeout, false, &resp); err != nil {
		return AvailabilityResponse{}, err
	}
	if resp.Timezone == "" {
		resp.Timezone = TimezoneAlmaty
	}
	return resp, nil
}

// GetSlots calls GET /api/site/slots?doctorId=&date=.
func (c *HTTPClient) GetSlots(ctx context.Context, doctorID, date string) (SlotsResponse, error) {
	docID := strings.TrimSpace(doctorID)
	if docID == "" {
		return SlotsResponse{}, &APIError{
			Err:        ErrValidation,
			StatusCode: 400,
			Code:       "missing_doctor",
			Message:    "doctor parameter is required",
		}
	}
	dateStr := strings.TrimSpace(date)
	if dateStr == "" {
		dateStr = time.Now().In(AlmatyLocation()).Format("2006-01-02")
	} else if _, err := ValidateDate(dateStr); err != nil {
		return SlotsResponse{}, err
	}

	q := url.Values{}
	q.Set("doctorId", docID)
	q.Set("date", dateStr)
	q.Set("tz", TimezoneAlmaty)

	var resp SlotsResponse
	if err := c.doJSON(ctx, http.MethodGet, "/api/site/slots", q, nil, "", c.readTimeout, false, &resp); err != nil {
		return SlotsResponse{}, err
	}
	if resp.DoctorID == "" {
		resp.DoctorID = docID
	}
	if resp.Date == "" {
		resp.Date = dateStr
	}
	if resp.Timezone == "" {
		resp.Timezone = TimezoneAlmaty
	}
	return resp, nil
}

// Book calls POST /api/site/book with mandatory idempotencyKey and comment markers.
// Strictly executes a single HTTP attempt — never retries on timeout/network failure
// because the request may have already reached 1C.
func (c *HTTPClient) Book(ctx context.Context, req BookRequest) (BookResponse, error) {
	if err := validateBookRequest(&req); err != nil {
		return BookResponse{}, err
	}

	var resp BookResponse
	err := c.doJSON(ctx, http.MethodPost, "/api/site/book", nil, req, req.IdempotencyKey, c.bookTimeout, true, &resp)
	if err != nil {
		return BookResponse{}, err
	}

	if !resp.OK {
		code := strings.TrimSpace(resp.ErrorCode)
		msg := strings.TrimSpace(resp.Message)
		if isWarmingSignal(resp.Status, code, msg) {
			return resp, &APIError{
				Err:          ErrWarming,
				StatusCode:   http.StatusServiceUnavailable,
				Code:         "warming",
				Message:      firstNonEmpty(msg, "1C cache is warming up"),
				Warming:      true,
				RetryAllowed: true,
			}
		}
		if code == "" {
			code = "booking_rejected"
		}
		if msg == "" {
			msg = "Запись отклонена 1С (возможно, время уже заняли)"
		}
		return resp, &APIError{
			Err:          ErrBookingRejected,
			StatusCode:   http.StatusOK,
			Code:         code,
			Message:      msg,
			RetryAllowed: false,
		}
	}

	if resp.ExternalRef == "" {
		resp.ExternalRef = firstNonEmpty(resp.AppointmentID, req.IdempotencyKey)
	}
	if resp.IdempotencyKey == "" {
		resp.IdempotencyKey = req.IdempotencyKey
	}
	if resp.Timezone == "" {
		resp.Timezone = TimezoneAlmaty
	}
	return resp, nil
}

// Cancel calls POST /api/site/cancel.
func (c *HTTPClient) Cancel(ctx context.Context, req CancelRequest) (CancelResponse, error) {
	req.AppointmentID = strings.TrimSpace(req.AppointmentID)
	if req.AppointmentID == "" {
		return CancelResponse{}, &APIError{
			Err:        ErrValidation,
			StatusCode: 400,
			Code:       "missing_appointment_id",
			Message:    "appointmentId is required",
		}
	}
	if req.PatientPhone != "" {
		req.PatientPhone = NormalizePhoneDigits(req.PatientPhone)
	}

	var resp CancelResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/site/cancel", nil, req, strings.TrimSpace(req.IdempotencyKey), c.bookTimeout, false, &resp); err != nil {
		return CancelResponse{}, err
	}
	if !resp.OK {
		return resp, &APIError{
			Err:          ErrBookingRejected,
			StatusCode:   http.StatusOK,
			Code:         firstNonEmpty(strings.TrimSpace(resp.ErrorCode), "cancel_rejected"),
			Message:      firstNonEmpty(strings.TrimSpace(resp.Message), "Отмена записи отклонена 1С"),
			RetryAllowed: false,
		}
	}
	return resp, nil
}

// GetAppointments calls GET /api/site/appointments?phone=.
func (c *HTTPClient) GetAppointments(ctx context.Context, phone string) (AppointmentsResponse, error) {
	norm := NormalizePhoneDigits(phone)
	if norm == "" {
		return AppointmentsResponse{}, &APIError{
			Err:        ErrValidation,
			StatusCode: 400,
			Code:       "missing_phone",
			Message:    "phone is required",
		}
	}

	q := url.Values{}
	q.Set("phone", norm)
	q.Set("tz", TimezoneAlmaty)

	var resp AppointmentsResponse
	if err := c.doJSON(ctx, http.MethodGet, "/api/site/appointments", q, nil, "", c.readTimeout, false, &resp); err != nil {
		return AppointmentsResponse{}, err
	}
	if resp.Phone == "" {
		resp.Phone = norm
	}
	if resp.Timezone == "" {
		resp.Timezone = TimezoneAlmaty
	}
	return resp, nil
}

type upstreamErrorEnvelope struct {
	OK        *bool  `json:"ok,omitempty"`
	Status    string `json:"status,omitempty"`
	Error     string `json:"error,omitempty"`
	ErrorCode string `json:"errorCode,omitempty"`
	Code      string `json:"code,omitempty"`
	Message   string `json:"message,omitempty"`
	Warming   bool   `json:"warming,omitempty"`
}

func (c *HTTPClient) doJSON(
	ctx context.Context,
	method string,
	path string,
	query url.Values,
	payload any,
	idempotencyKey string,
	timeout time.Duration,
	isBook bool,
	out any,
) error {
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	endpoint := c.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}

	var bodyReader io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("marshal middlelayer request: %w", err)
		}
		bodyReader = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(reqCtx, method, endpoint, bodyReader)
	if err != nil {
		return fmt.Errorf("build middlelayer request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set(HeaderSiteKey, c.siteKey)
	req.Header.Set(HeaderTimezone, TimezoneAlmaty)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	if idempotencyKey != "" {
		req.Header.Set(HeaderIdempotencyKey, idempotencyKey)
	}

	start := time.Now()
	resp, err := c.httpClient.Do(req)
	durationMS := time.Since(start).Milliseconds()

	if err != nil {
		// Log strictly non-PII, non-secret metadata only.
		c.logger.Warn("middlelayer transport error",
			"method", method,
			"path", path,
			"is_book", isBook,
			"duration_ms", durationMS,
		)
		if isBook {
			// Request may have reached 1C: strictly forbid automatic retries.
			return &APIError{
				Err:          ErrBookTimeoutUncertain,
				StatusCode:   http.StatusGatewayTimeout,
				Code:         "book_timeout_uncertain",
				Message:      "Таймаут или обрыв связи при записи в 1С: статус записи неопределён, автоматический повтор запрещён",
				RetryAllowed: false,
			}
		}
		return &APIError{
			Err:          ErrUpstreamUnavailable,
			StatusCode:   http.StatusServiceUnavailable,
			Code:         "upstream_transport_error",
			Message:      "Прослойка 1С временно недоступна",
			RetryAllowed: true,
		}
	}
	defer resp.Body.Close()

	rawBody, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if readErr != nil {
		if isBook {
			return &APIError{
				Err:          ErrBookTimeoutUncertain,
				StatusCode:   http.StatusGatewayTimeout,
				Code:         "book_response_read_error",
				Message:      "Ошибка чтения ответа 1С после отправки записи: проверьте статус вручную перед повтором",
				RetryAllowed: false,
			}
		}
		return &APIError{
			Err:          ErrUpstreamUnavailable,
			StatusCode:   http.StatusServiceUnavailable,
			Code:         "upstream_read_error",
			Message:      "Ошибка чтения ответа от прослойки 1С",
			RetryAllowed: true,
		}
	}

	c.logger.Info("middlelayer request completed",
		"method", method,
		"path", path,
		"status", resp.StatusCode,
		"duration_ms", durationMS,
	)

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return classifyUpstreamHTTPError(resp.StatusCode, rawBody)
	}

	// Check for warming payload even on HTTP 200 (some middlelayer endpoints return {ok:false, status:"warming"}).
	var env upstreamErrorEnvelope
	if err := json.Unmarshal(rawBody, &env); err == nil {
		if env.Warming || isWarmingSignal(env.Status, firstNonEmpty(env.ErrorCode, env.Code), firstNonEmpty(env.Message, env.Error)) {
			return &APIError{
				Err:          ErrWarming,
				StatusCode:   http.StatusServiceUnavailable,
				Code:         "warming",
				Message:      firstNonEmpty(env.Message, env.Error, "Кэш 1С прогревается, повторите позже"),
				Warming:      true,
				RetryAllowed: true,
			}
		}
	}

	if out != nil && len(bytes.TrimSpace(rawBody)) > 0 {
		if err := json.Unmarshal(rawBody, out); err != nil {
			return &APIError{
				Err:          ErrUpstreamUnavailable,
				StatusCode:   http.StatusBadGateway,
				Code:         "invalid_upstream_json",
				Message:      "Некорректный JSON-ответ от прослойки 1С",
				RetryAllowed: !isBook,
			}
		}
	}

	return nil
}

func classifyUpstreamHTTPError(statusCode int, body []byte) error {
	var env upstreamErrorEnvelope
	_ = json.Unmarshal(body, &env)

	code := firstNonEmpty(strings.TrimSpace(env.ErrorCode), strings.TrimSpace(env.Code))
	msg := firstNonEmpty(strings.TrimSpace(env.Message), strings.TrimSpace(env.Error))

	switch statusCode {
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return &APIError{
			Err:          ErrValidation,
			StatusCode:   http.StatusBadRequest,
			Code:         firstNonEmpty(code, "validation_error"),
			Message:      firstNonEmpty(msg, "Ошибка валидации запроса к 1С"),
			RetryAllowed: false,
		}
	case http.StatusUnauthorized, http.StatusForbidden:
		return &APIError{
			Err:          ErrUnauthorizedUpstream,
			StatusCode:   statusCode,
			Code:         firstNonEmpty(code, "unauthorized_upstream"),
			Message:      "Ошибка авторизации CRM в topmd-middlelayer",
			RetryAllowed: false,
		}
	case http.StatusServiceUnavailable:
		if env.Warming || isWarmingSignal(env.Status, code, msg, string(body)) {
			return &APIError{
				Err:          ErrWarming,
				StatusCode:   http.StatusServiceUnavailable,
				Code:         "warming",
				Message:      firstNonEmpty(msg, "Кэш 1С прогревается, попробуйте через несколько секунд"),
				Warming:      true,
				RetryAllowed: true,
			}
		}
		return &APIError{
			Err:          ErrUpstreamUnavailable,
			StatusCode:   http.StatusServiceUnavailable,
			Code:         firstNonEmpty(code, "1c_unavailable"),
			Message:      firstNonEmpty(msg, "1С временно недоступна"),
			RetryAllowed: true,
		}
	default:
		return &APIError{
			Err:          ErrUpstreamUnavailable,
			StatusCode:   statusCode,
			Code:         firstNonEmpty(code, "upstream_error"),
			Message:      firstNonEmpty(msg, fmt.Sprintf("Ошибка прослойки 1С (HTTP %d)", statusCode)),
			RetryAllowed: statusCode >= 500,
		}
	}
}

func isWarmingSignal(fields ...string) bool {
	for _, f := range fields {
		if strings.Contains(strings.ToLower(f), "warming") {
			return true
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
