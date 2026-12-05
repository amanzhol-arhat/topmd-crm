package omnichannel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFixturesClientLifecycle(t *testing.T) {
	c := NewFixturesClient()
	ctx := context.Background()

	pauseResp, err := c.PauseBot(ctx, PauseBotRequest{
		OrganizationID: "rakhat",
		Channel:        "ig",
		ExternalChatID: "ig:@aru_k",
		OperatorID:     "op-1",
		OperatorName:   "Айгерим",
	})
	if err != nil {
		t.Fatalf("PauseBot error: %v", err)
	}
	if !pauseResp.OK || !pauseResp.BotPaused || pauseResp.ExternalChatID != "ig:@aru_k" {
		t.Fatalf("unexpected PauseBot response: %+v", pauseResp)
	}
	if !c.IsBotPaused("rakhat", "ig", "ig:@aru_k") {
		t.Fatalf("expected bot to be paused in fixtures client")
	}

	sendResp, err := c.SendMessage(ctx, SendMessageRequest{
		OrganizationID: "rakhat",
		Channel:        "ig",
		ExternalChatID: "ig:@aru_k",
		Text:           "Здравствуйте! Записали вас на 11:30.",
		OperatorID:     "op-1",
	})
	if err != nil {
		t.Fatalf("SendMessage error: %v", err)
	}
	if !sendResp.OK || sendResp.ExternalMessageID == "" {
		t.Fatalf("unexpected SendMessage response: %+v", sendResp)
	}
	if got := len(c.SentMessages()); got != 1 {
		t.Fatalf("expected 1 recorded sent message, got %d", got)
	}

	resumeResp, err := c.ResumeBot(ctx, ResumeBotRequest{
		OrganizationID: "rakhat",
		Channel:        "ig",
		ExternalChatID: "ig:@aru_k",
	})
	if err != nil {
		t.Fatalf("ResumeBot error: %v", err)
	}
	if !resumeResp.OK || resumeResp.BotPaused {
		t.Fatalf("unexpected ResumeBot response: %+v", resumeResp)
	}
	if c.IsBotPaused("rakhat", "ig", "ig:@aru_k") {
		t.Fatalf("expected bot to be resumed")
	}

	// Validation check on empty text.
	if _, err := c.SendMessage(ctx, SendMessageRequest{
		OrganizationID: "rakhat",
		Channel:        "ig",
		ExternalChatID: "ig:@aru_k",
		Text:           "   ",
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for blank message, got %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestHTTPClientEndpointsAndSecurity(t *testing.T) {
	const secretKey = "super-secret-omnichannel-key-9911"
	const secretPatientText = "Пациент Айгуль +77015550134 записана"

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))

	var seenPaths []string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenPaths = append(seenPaths, r.URL.Path)
		if got := r.Header.Get(HeaderAPIKey); got != secretKey {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"bad key"}`))
			return
		}
		if got := r.Header.Get(HeaderOrganizationID); got != "rakhat" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"missing org header"}`))
			return
		}

		switch r.URL.Path {
		case "/api/bot/pause":
			var body PauseBotRequest
			_ = json.NewDecoder(r.Body).Decode(&body)
			_ = json.NewEncoder(w).Encode(PauseBotResponse{
				OK:             true,
				ExternalChatID: body.ExternalChatID,
				BotPaused:      true,
				PausedAt:       time.Now().UTC(),
			})
		case "/api/bot/resume":
			var body ResumeBotRequest
			_ = json.NewDecoder(r.Body).Decode(&body)
			_ = json.NewEncoder(w).Encode(ResumeBotResponse{
				OK:             true,
				ExternalChatID: body.ExternalChatID,
				BotPaused:      false,
				ResumedAt:      time.Now().UTC(),
			})
		case "/api/messages/send":
			var body SendMessageRequest
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Text == "trigger-500" {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"error":"boom"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(SendMessageResponse{
				OK:                true,
				ExternalMessageID: "wa-msg-42",
				ExternalChatID:    body.ExternalChatID,
				SentAt:            time.Now().UTC(),
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		return rec.Result(), nil
	})

	client := NewHTTPClient("http://omnichannel.test", secretKey, logger)
	client.httpClient.Transport = transport
	ctx := context.Background()

	if _, err := client.PauseBot(ctx, PauseBotRequest{
		OrganizationID: "rakhat",
		Channel:        "wa",
		ExternalChatID: "wa:77072221040",
	}); err != nil {
		t.Fatalf("PauseBot failed: %v", err)
	}

	sendResp, err := client.SendMessage(ctx, SendMessageRequest{
		OrganizationID: "rakhat",
		Channel:        "wa",
		ExternalChatID: "wa:77072221040",
		Text:           secretPatientText,
	})
	if err != nil {
		t.Fatalf("SendMessage failed: %v", err)
	}
	if sendResp.ExternalMessageID != "wa-msg-42" {
		t.Fatalf("unexpected external_message_id: %q", sendResp.ExternalMessageID)
	}

	if _, err := client.ResumeBot(ctx, ResumeBotRequest{
		OrganizationID: "rakhat",
		Channel:        "wa",
		ExternalChatID: "wa:77072221040",
	}); err != nil {
		t.Fatalf("ResumeBot failed: %v", err)
	}

	// Upstream 500 should map to ErrUpstreamUnavailable without leaking secret or message PII into logs.
	if _, err := client.SendMessage(ctx, SendMessageRequest{
		OrganizationID: "rakhat",
		Channel:        "wa",
		ExternalChatID: "wa:77072221040",
		Text:           "trigger-500",
	}); !errors.Is(err, ErrUpstreamUnavailable) {
		t.Fatalf("expected ErrUpstreamUnavailable, got %v", err)
	}

	badAuthClient := NewHTTPClient("http://omnichannel.test", "wrong-key", logger)
	badAuthClient.httpClient.Transport = transport
	if _, err := badAuthClient.PauseBot(ctx, PauseBotRequest{
		OrganizationID: "rakhat",
		Channel:        "wa",
		ExternalChatID: "wa:77072221040",
	}); !errors.Is(err, ErrUnauthorizedUpstream) {
		t.Fatalf("expected ErrUnauthorizedUpstream, got %v", err)
	}

	logs := logBuf.String()
	if strings.Contains(logs, secretKey) || strings.Contains(logs, "wrong-key") {
		t.Fatalf("API key leaked into logs: %s", logs)
	}
	if strings.Contains(logs, secretPatientText) {
		t.Fatalf("patient message text leaked into logs: %s", logs)
	}
}

func TestNewFromEnv(t *testing.T) {
	c, err := NewFromEnv("fixtures", "", "", nil)
	if err != nil {
		t.Fatalf("fixtures mode should not fail: %v", err)
	}
	if _, ok := c.(*FixturesClient); !ok {
		t.Fatalf("expected *FixturesClient, got %T", c)
	}

	c, err = NewFromEnv("http", "", "", nil)
	if err != nil {
		t.Fatalf("empty http config should fall back to unconfigured: %v", err)
	}
	if _, err := c.PauseBot(context.Background(), PauseBotRequest{OrganizationID: "rakhat", ExternalChatID: "x"}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("expected ErrNotConfigured, got %v", err)
	}

	if _, err := NewFromEnv("http", "http://omni.local", "", nil); err == nil {
		t.Fatalf("expected error when API key is missing")
	}
	if _, err := NewFromEnv("http", "not-a-url", "key", nil); err == nil {
		t.Fatalf("expected error for invalid URL")
	}
}
