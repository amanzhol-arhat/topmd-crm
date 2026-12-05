package omnichannel

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

// FixturesClient is a thread-safe in-memory OmnichannelClient for CRM_SOURCE=fixtures and tests.
type FixturesClient struct {
	mu          sync.RWMutex
	paused      map[string]bool
	pauseCalls  []PauseBotRequest
	resumeCalls []ResumeBotRequest
	sent        []SendMessageRequest
	seq         int64
	now         func() time.Time
}

// NewFixturesClient creates an in-memory OmnichannelClient without external network calls.
func NewFixturesClient() *FixturesClient {
	return &FixturesClient{
		paused: make(map[string]bool),
		now:    func() time.Time { return time.Now().UTC() },
	}
}

func (c *FixturesClient) PauseBot(ctx context.Context, req PauseBotRequest) (PauseBotResponse, error) {
	if err := ctx.Err(); err != nil {
		return PauseBotResponse{}, err
	}
	if err := validateChatTarget(req.OrganizationID, req.ExternalChatID); err != nil {
		return PauseBotResponse{}, err
	}

	key := fixtureChatKey(req.OrganizationID, req.Channel, req.ExternalChatID)
	now := c.now().UTC()

	c.mu.Lock()
	c.paused[key] = true
	c.pauseCalls = append(c.pauseCalls, req)
	c.mu.Unlock()

	return PauseBotResponse{
		OK:             true,
		ExternalChatID: strings.TrimSpace(req.ExternalChatID),
		BotPaused:      true,
		PausedAt:       now,
	}, nil
}

func (c *FixturesClient) ResumeBot(ctx context.Context, req ResumeBotRequest) (ResumeBotResponse, error) {
	if err := ctx.Err(); err != nil {
		return ResumeBotResponse{}, err
	}
	if err := validateChatTarget(req.OrganizationID, req.ExternalChatID); err != nil {
		return ResumeBotResponse{}, err
	}

	key := fixtureChatKey(req.OrganizationID, req.Channel, req.ExternalChatID)
	now := c.now().UTC()

	c.mu.Lock()
	c.paused[key] = false
	c.resumeCalls = append(c.resumeCalls, req)
	c.mu.Unlock()

	return ResumeBotResponse{
		OK:             true,
		ExternalChatID: strings.TrimSpace(req.ExternalChatID),
		BotPaused:      false,
		ResumedAt:      now,
	}, nil
}

func (c *FixturesClient) SendMessage(ctx context.Context, req SendMessageRequest) (SendMessageResponse, error) {
	if err := ctx.Err(); err != nil {
		return SendMessageResponse{}, err
	}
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

	now := c.now().UTC()

	c.mu.Lock()
	c.seq++
	msgID := fmt.Sprintf("omni-fix-%d", c.seq)
	c.sent = append(c.sent, req)
	c.mu.Unlock()

	return SendMessageResponse{
		OK:                true,
		ExternalMessageID: msgID,
		ExternalChatID:    strings.TrimSpace(req.ExternalChatID),
		SentAt:            now,
	}, nil
}

// IsBotPaused returns whether PauseBot is currently active for the given chat in fixtures mode.
func (c *FixturesClient) IsBotPaused(orgID, channel, externalChatID string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.paused[fixtureChatKey(orgID, channel, externalChatID)]
}

// SentMessages returns a copy of all outbound messages recorded by FixturesClient.
func (c *FixturesClient) SentMessages() []SendMessageRequest {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]SendMessageRequest, len(c.sent))
	copy(out, c.sent)
	return out
}

func fixtureChatKey(orgID, channel, externalChatID string) string {
	return strings.TrimSpace(orgID) + "|" + strings.TrimSpace(channel) + "|" + strings.TrimSpace(externalChatID)
}
