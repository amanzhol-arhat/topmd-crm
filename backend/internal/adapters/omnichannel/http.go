package omnichannel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

const defaultHTTPTimeout = 10 * time.Second

// HTTPClient communicates with omnichannel_topmd over HTTP.
type HTTPClient struct {
	baseURL    string
	apiKey     string
	httpClient *http.Client
	logger     *slog.Logger
}

// NewHTTPClient creates an HTTPClient configured with X-Api-Key and safe defaults.
func NewHTTPClient(baseURL, apiKey string, logger *slog.Logger) *HTTPClient {
	if logger == nil {
		logger = slog.Default()
	}
	return &HTTPClient{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		apiKey:  strings.TrimSpace(apiKey),
		httpClient: &http.Client{
			Timeout: defaultHTTPTimeout,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		logger: logger,
	}
}

func (c *HTTPClient) PauseBot(ctx context.Context, req PauseBotRequest) (PauseBotResponse, error) {
	if err := validateChatTarget(req.OrganizationID, req.ExternalChatID); err != nil {
		return PauseBotResponse{}, err
	}

	var resp PauseBotResponse
	if err := c.doJSON(ctx, "/api/bot/pause", req.OrganizationID, req, &resp); err != nil {
		return PauseBotResponse{}, err
	}
	if !resp.OK {
		return PauseBotResponse{}, &APIError{
			Err:        ErrUpstreamUnavailable,
			StatusCode: http.StatusBadGateway,
			Code:       "pause_bot_rejected",
			Message:    "omnichannel_topmd rejected PauseBot request",
		}
	}
	if resp.ExternalChatID == "" {
		resp.ExternalChatID = strings.TrimSpace(req.ExternalChatID)
	}
	if resp.PausedAt.IsZero() {
		resp.PausedAt = time.Now().UTC()
	}
	return resp, nil
}

func (c *HTTPClient) ResumeBot(ctx context.Context, req ResumeBotRequest) (ResumeBotResponse, error) {
	if err := validateChatTarget(req.OrganizationID, req.ExternalChatID); err != nil {
		return ResumeBotResponse{}, err
	}

	var resp ResumeBotResponse
	if err := c.doJSON(ctx, "/api/bot/resume", req.OrganizationID, req, &resp); err != nil {
		return ResumeBotResponse{}, err
	}
	if !resp.OK {
		return ResumeBotResponse{}, &APIError{
			Err:        ErrUpstreamUnavailable,
			StatusCode: http.StatusBadGateway,
			Code:       "resume_bot_rejected",
			Message:    "omnichannel_topmd rejected ResumeBot request",
		}
	}
	if resp.ExternalChatID == "" {
		resp.ExternalChatID = strings.TrimSpace(req.ExternalChatID)
	}
	if resp.ResumedAt.IsZero() {
		resp.ResumedAt = time.Now().UTC()
	}
	return resp, nil
}

func (c *HTTPClient) SendMessage(ctx context.Context, req SendMessageRequest) (SendMessageResponse, error) {
	if err := validateChatTarget(req.OrganizationID, req.ExternalChatID); err != nil {
		return SendMessageResponse{}, err
	}
	if strings.TrimSpace(req.Text) == "" {
		return SendMessageResponse{}, &APIError{
			Err:        ErrValidation,
			StatusCode: 400,
			Code:       "empty_message",
			Message:    "message text is required",
		}
	}

	var resp SendMessageResponse
	if err := c.doJSON(ctx, "/api/messages/send", req.OrganizationID, req, &resp); err != nil {
		return SendMessageResponse{}, err
	}
	if !resp.OK {
		return SendMessageResponse{}, &APIError{
			Err:        ErrUpstreamUnavailable,
			StatusCode: http.StatusBadGateway,
			Code:       "send_message_rejected",
			Message:    "omnichannel_topmd rejected SendMessage request",
		}
	}
	if resp.ExternalChatID == "" {
		resp.ExternalChatID = strings.TrimSpace(req.ExternalChatID)
	}
	if resp.SentAt.IsZero() {
		resp.SentAt = time.Now().UTC()
	}
	return resp, nil
}

type upstreamErrorPayload struct {
	Error   string `json:"error"`
	Message string `json:"message"`
	Code    string `json:"code"`
}

func (c *HTTPClient) doJSON(ctx context.Context, path, orgID string, payload any, out any) error {
	rawReq, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal omnichannel request: %w", err)
	}

	endpoint := c.baseURL + path
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawReq))
	if err != nil {
		return fmt.Errorf("build omnichannel request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set(HeaderAPIKey, c.apiKey)
	httpReq.Header.Set(HeaderOrganizationID, strings.TrimSpace(orgID))

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		// Never log secrets or patient message text.
		c.logger.Warn("omnichannel request failed", "path", path, "organization_id", orgID, "err", err)
		return &APIError{
			Err:        ErrUpstreamUnavailable,
			StatusCode: http.StatusServiceUnavailable,
			Code:       "omnichannel_unavailable",
			Message:    "omnichannel_topmd is unavailable",
		}
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return &APIError{
			Err:        ErrUpstreamUnavailable,
			StatusCode: http.StatusServiceUnavailable,
			Code:       "omnichannel_read_error",
			Message:    "failed to read omnichannel_topmd response",
		}
	}

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		c.logger.Warn("omnichannel auth rejected", "path", path, "organization_id", orgID, "status", resp.StatusCode)
		return &APIError{
			Err:        ErrUnauthorizedUpstream,
			StatusCode: http.StatusBadGateway,
			Code:       "omnichannel_unauthorized",
			Message:    "omnichannel_topmd rejected API credentials",
		}
	}

	if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnprocessableEntity {
		var errBody upstreamErrorPayload
		_ = json.Unmarshal(body, &errBody)
		msg := firstNonEmpty(errBody.Error, errBody.Message, "invalid omnichannel request")
		code := firstNonEmpty(errBody.Code, "validation_error")
		return &APIError{
			Err:        ErrValidation,
			StatusCode: http.StatusBadRequest,
			Code:       code,
			Message:    msg,
		}
	}

	if resp.StatusCode >= 500 || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		c.logger.Warn("omnichannel unexpected status", "path", path, "organization_id", orgID, "status", resp.StatusCode)
		return &APIError{
			Err:        ErrUpstreamUnavailable,
			StatusCode: http.StatusServiceUnavailable,
			Code:       "omnichannel_unavailable",
			Message:    fmt.Sprintf("omnichannel_topmd returned HTTP %d", resp.StatusCode),
		}
	}

	if err := json.Unmarshal(body, out); err != nil {
		return errors.Join(ErrUpstreamUnavailable, fmt.Errorf("decode omnichannel response: %w", err))
	}
	return nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
