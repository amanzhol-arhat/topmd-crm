package omnichannel

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"
)

const (
	// HeaderAPIKey authenticates outgoing requests to omnichannel_topmd.
	HeaderAPIKey = "X-Api-Key"

	// HeaderOrganizationID scopes outgoing requests to a clinic tenant.
	HeaderOrganizationID = "X-Organization-Id"
)

// Sentinel errors returned by OmnichannelClient implementations.
var (
	ErrValidation           = errors.New("omnichannel validation error")
	ErrNotConfigured        = errors.New("omnichannel integration is not configured")
	ErrUnauthorizedUpstream = errors.New("omnichannel unauthorized")
	ErrUpstreamUnavailable  = errors.New("omnichannel unavailable")
)

// APIError carries structured status/code metadata on top of a sentinel error.
type APIError struct {
	Err        error
	StatusCode int
	Code       string
	Message    string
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

// PauseBotRequest requests pausing the AI bot for an external chat (Bot-to-Human handoff).
type PauseBotRequest struct {
	OrganizationID string `json:"organization_id"`
	Channel        string `json:"channel"`
	ExternalChatID string `json:"external_chat_id"`
	OperatorID     string `json:"operator_id,omitempty"`
	OperatorName   string `json:"operator_name,omitempty"`
	Reason         string `json:"reason,omitempty"`
}

// PauseBotResponse confirms the bot pause state in omnichannel_topmd.
type PauseBotResponse struct {
	OK             bool      `json:"ok"`
	ExternalChatID string    `json:"external_chat_id"`
	BotPaused      bool      `json:"bot_paused"`
	PausedAt       time.Time `json:"paused_at"`
}

// ResumeBotRequest returns dialog control to the AI bot in omnichannel_topmd.
type ResumeBotRequest struct {
	OrganizationID string `json:"organization_id"`
	Channel        string `json:"channel"`
	ExternalChatID string `json:"external_chat_id"`
	OperatorID     string `json:"operator_id,omitempty"`
	OperatorName   string `json:"operator_name,omitempty"`
	Reason         string `json:"reason,omitempty"`
}

// ResumeBotResponse confirms the bot has been resumed in omnichannel_topmd.
type ResumeBotResponse struct {
	OK             bool      `json:"ok"`
	ExternalChatID string    `json:"external_chat_id"`
	BotPaused      bool      `json:"bot_paused"`
	ResumedAt      time.Time `json:"resumed_at"`
}

// SendMessageRequest dispatches an operator message to a patient via omnichannel_topmd.
type SendMessageRequest struct {
	OrganizationID string `json:"organization_id"`
	Channel        string `json:"channel"`
	ExternalChatID string `json:"external_chat_id"`
	Text           string `json:"text"`
	OperatorID     string `json:"operator_id,omitempty"`
	OperatorName   string `json:"operator_name,omitempty"`
}

// SendMessageResponse confirms outbound delivery acceptance by omnichannel_topmd.
type SendMessageResponse struct {
	OK                bool      `json:"ok"`
	ExternalMessageID string    `json:"external_message_id"`
	ExternalChatID    string    `json:"external_chat_id"`
	SentAt            time.Time `json:"sent_at"`
}

// OmnichannelClient defines outbound commands to omnichannel_topmd (WhatsApp, Instagram, etc.).
type OmnichannelClient interface {
	PauseBot(ctx context.Context, req PauseBotRequest) (PauseBotResponse, error)
	ResumeBot(ctx context.Context, req ResumeBotRequest) (ResumeBotResponse, error)
	SendMessage(ctx context.Context, req SendMessageRequest) (SendMessageResponse, error)
}

// UnconfiguredClient fails closed when OMNICHANNEL_URL is not configured in http mode.
type UnconfiguredClient struct{}

func (UnconfiguredClient) PauseBot(_ context.Context, _ PauseBotRequest) (PauseBotResponse, error) {
	return PauseBotResponse{}, &APIError{
		Err:        ErrNotConfigured,
		StatusCode: 501,
		Code:       "integration_not_configured",
		Message:    "omnichannel_topmd integration is not configured",
	}
}

func (UnconfiguredClient) ResumeBot(_ context.Context, _ ResumeBotRequest) (ResumeBotResponse, error) {
	return ResumeBotResponse{}, &APIError{
		Err:        ErrNotConfigured,
		StatusCode: 501,
		Code:       "integration_not_configured",
		Message:    "omnichannel_topmd integration is not configured",
	}
}

func (UnconfiguredClient) SendMessage(_ context.Context, _ SendMessageRequest) (SendMessageResponse, error) {
	return SendMessageResponse{}, &APIError{
		Err:        ErrNotConfigured,
		StatusCode: 501,
		Code:       "integration_not_configured",
		Message:    "omnichannel_topmd integration is not configured",
	}
}

// NewFromEnv builds either the fixtures client (CRM_SOURCE=fixtures) or the HTTP client.
func NewFromEnv(source, baseURL, apiKey string, logger *slog.Logger) (OmnichannelClient, error) {
	if strings.EqualFold(strings.TrimSpace(source), "fixtures") {
		return NewFixturesClient(), nil
	}

	trimmedURL := strings.TrimSpace(baseURL)
	trimmedKey := strings.TrimSpace(apiKey)
	if trimmedURL == "" && trimmedKey == "" {
		return UnconfiguredClient{}, nil
	}
	if trimmedURL == "" {
		return nil, errors.New("OMNICHANNEL_API_KEY is set but OMNICHANNEL_URL is empty")
	}
	parsed, err := url.Parse(trimmedURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, errors.New("OMNICHANNEL_URL must be a valid http or https URL")
	}
	if trimmedKey == "" {
		return nil, errors.New("OMNICHANNEL_URL is set but OMNICHANNEL_API_KEY is empty")
	}

	return NewHTTPClient(trimmedURL, trimmedKey, logger), nil
}

func validateChatTarget(orgID, externalChatID string) error {
	if strings.TrimSpace(orgID) == "" {
		return &APIError{
			Err:        ErrValidation,
			StatusCode: 400,
			Code:       "organization_required",
			Message:    "organization_id is required",
		}
	}
	if strings.TrimSpace(externalChatID) == "" {
		return &APIError{
			Err:        ErrValidation,
			StatusCode: 400,
			Code:       "external_chat_id_required",
			Message:    "external_chat_id is required",
		}
	}
	return nil
}
