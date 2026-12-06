package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/TopMDHealth/topmd-crm/backend/internal/adapters"
	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
)

// SSE event type names pushed over GET /api/events/stream.
const (
	EventLeadCreated        = "lead.created"
	EventLeadUpdated        = "lead.updated"
	EventDialogMessage      = "dialog.message"
	EventDialogStateChanged = "dialog.state_changed"
)

// OrgEventsChannel builds the Valkey Pub/Sub channel name isolated per organization.
func OrgEventsChannel(orgID string) string {
	return fmt.Sprintf("org:%s:events", strings.TrimSpace(orgID))
}

// RealtimeEvent is the envelope published to Valkey Pub/Sub and streamed over SSE.
type RealtimeEvent struct {
	ID             string          `json:"id"`
	Type           string          `json:"type"`
	OrganizationID string          `json:"organization_id"`
	OccurredAt     time.Time       `json:"occurred_at"`
	Payload        json.RawMessage `json:"payload"`
}

// LeadRealtimePayload carries lead metadata for lead.created and lead.updated events.
type LeadRealtimePayload struct {
	LeadID        string  `json:"lead_id"`
	Code          string  `json:"code"`
	Channel       string  `json:"channel"`
	LeadType      string  `json:"lead_type"`
	Status        string  `json:"status"`
	Need          string  `json:"need"`
	AmountKZT     int32   `json:"amount_kzt"`
	AssigneeLabel string  `json:"assignee_label"`
	Deduplicated  bool    `json:"deduplicated,omitempty"`
	ContactName   string  `json:"contact_name,omitempty"`
	ContactPhone  *string `json:"contact_phone,omitempty"`
	ContactIG     *string `json:"contact_ig,omitempty"`
	PIIMasked     bool    `json:"pii_masked,omitempty"`
}

// DialogMessageRealtimePayload carries dialog/message metadata for dialog.message events.
type DialogMessageRealtimePayload struct {
	DialogID       string  `json:"dialog_id"`
	LeadID         string  `json:"lead_id,omitempty"`
	LeadCode       string  `json:"lead_code,omitempty"`
	Channel        string  `json:"channel"`
	ExternalChatID string  `json:"external_chat_id"`
	State          string  `json:"state"`
	MessageID      string  `json:"message_id"`
	SenderType     string  `json:"sender_type"`
	Body           string  `json:"body"`
	ContactName    string  `json:"contact_name,omitempty"`
	ContactPhone   *string `json:"contact_phone,omitempty"`
	ContactIG      *string `json:"contact_ig,omitempty"`
	PIIMasked      bool    `json:"pii_masked,omitempty"`
}

// DialogStateRealtimePayload carries state transition metadata for dialog.state_changed events.
type DialogStateRealtimePayload struct {
	DialogID       string `json:"dialog_id"`
	LeadID         string `json:"lead_id,omitempty"`
	LeadCode       string `json:"lead_code,omitempty"`
	Channel        string `json:"channel"`
	ExternalChatID string `json:"external_chat_id"`
	PreviousState  string `json:"previous_state,omitempty"`
	State          string `json:"state"`
	ContactName    string `json:"contact_name,omitempty"`
	PIIMasked      bool   `json:"pii_masked,omitempty"`
}

// EventPublisher publishes tenant-scoped realtime events.
type EventPublisher interface {
	PublishEvent(ctx context.Context, orgID, eventType string, payload any) error
}

// RealtimeOrgStore is the minimal organization lookup contract for SSE RBAC verification.
type RealtimeOrgStore interface {
	GetOrganizationByID(ctx context.Context, id string) (sqlc.Organization, error)
	ListOrganizations(ctx context.Context) ([]sqlc.Organization, error)
}

// RealtimeService handles tenant-isolated Pub/Sub publishing and SSE subscriptions.
type RealtimeService struct {
	broker adapters.RealtimeBroker
	orgs   RealtimeOrgStore
	logger *slog.Logger
	now    func() time.Time
}

// NewRealtimeService creates a RealtimeService backed by Valkey or an in-memory broker.
func NewRealtimeService(broker adapters.RealtimeBroker, orgs RealtimeOrgStore, logger *slog.Logger) *RealtimeService {
	if logger == nil {
		logger = slog.Default()
	}
	return &RealtimeService{
		broker: broker,
		orgs:   orgs,
		logger: logger,
		now:    func() time.Time { return time.Now().UTC() },
	}
}

// PublishEvent serializes and publishes an event to org:<orgID>:events.
func (s *RealtimeService) PublishEvent(ctx context.Context, orgID, eventType string, payload any) error {
	if s == nil || s.broker == nil {
		return nil
	}
	orgID = strings.TrimSpace(orgID)
	eventType = strings.TrimSpace(eventType)
	if orgID == "" || eventType == "" {
		return fmt.Errorf("%w: organization_id and event type are required", ErrBadRequest)
	}

	rawPayload, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal realtime payload: %w", err)
	}

	env := RealtimeEvent{
		ID:             newRealtimeEventID(),
		Type:           eventType,
		OrganizationID: orgID,
		OccurredAt:     s.now().UTC(),
		Payload:        rawPayload,
	}
	rawEnv, err := json.Marshal(env)
	if err != nil {
		return fmt.Errorf("marshal realtime envelope: %w", err)
	}

	channel := OrgEventsChannel(orgID)
	if err := s.broker.Publish(ctx, channel, rawEnv); err != nil {
		s.logger.Warn("failed to publish realtime event",
			"channel", channel,
			"event_type", eventType,
			"organization_id", orgID,
			"err", err,
		)
		return err
	}
	return nil
}

// ResolveStreamScope checks RBAC and returns the isolated organization_id and whether PII must be masked.
func (s *RealtimeService) ResolveStreamScope(ctx context.Context, p Principal, requestedOrgID string) (string, bool, error) {
	switch p.Role {
	case RoleClinicOperator, RoleClinicAdmin:
		// Never trust client organization_id for clinic roles.
		if strings.TrimSpace(p.OrganizationID) == "" {
			return "", false, ErrUnauthorized
		}
		return p.OrganizationID, false, nil

	case RoleTopMDSupport:
		if s.orgs == nil {
			return "", true, ErrForbidden
		}
		targetOrg := strings.TrimSpace(requestedOrgID)
		if targetOrg != "" {
			org, err := s.orgs.GetOrganizationByID(ctx, targetOrg)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return "", true, ErrNotFound
				}
				return "", true, fmt.Errorf("get org for support stream: %w", err)
			}
			if !ParseOrganizationSettings(org.Settings).SupportAccess {
				return "", true, ErrSupportAccessDisabled
			}
			return org.ID, true, nil
		}

		orgs, err := s.orgs.ListOrganizations(ctx)
		if err != nil {
			return "", true, fmt.Errorf("list orgs for support stream: %w", err)
		}
		for _, org := range orgs {
			if ParseOrganizationSettings(org.Settings).SupportAccess {
				return org.ID, true, nil
			}
		}
		return "", true, ErrSupportAccessDisabled

	default:
		return "", false, ErrForbidden
	}
}

// Subscribe attaches to org:<orgID>:events after enforcing RBAC and tenant isolation.
func (s *RealtimeService) Subscribe(
	ctx context.Context,
	p Principal,
	requestedOrgID string,
) (string, <-chan RealtimeEvent, func(), error) {
	if s == nil || s.broker == nil {
		return "", nil, nil, errors.New("realtime broker is not configured")
	}

	orgID, maskPII, err := s.ResolveStreamScope(ctx, p, requestedOrgID)
	if err != nil {
		return "", nil, nil, err
	}

	channel := OrgEventsChannel(orgID)
	rawCh, rawUnsub, err := s.broker.Subscribe(ctx, channel)
	if err != nil {
		return "", nil, nil, fmt.Errorf("subscribe %s: %w", channel, err)
	}

	out := make(chan RealtimeEvent, 64)
	go func() {
		defer close(out)
		for raw := range rawCh {
			var ev RealtimeEvent
			if err := json.Unmarshal(raw, &ev); err != nil {
				continue
			}
			// Defense-in-depth tenant isolation check.
			if ev.OrganizationID != orgID {
				continue
			}
			if maskPII {
				maskedEv, ok := maskRealtimeEventPII(ev)
				if !ok {
					continue
				}
				ev = maskedEv
			}
			select {
			case out <- ev:
			case <-ctx.Done():
				return
			default:
			}
		}
	}()

	return orgID, out, rawUnsub, nil
}

func maskRealtimeEventPII(ev RealtimeEvent) (RealtimeEvent, bool) {
	switch ev.Type {
	case EventLeadCreated, EventLeadUpdated:
		var p LeadRealtimePayload
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return RealtimeEvent{}, false
		}
		contact := sqlc.Contact{
			DisplayName: p.ContactName,
			Phone:       p.ContactPhone,
			IgUsername:  p.ContactIG,
		}
		p.ContactName = MaskDisplayName(p.ContactPhone)
		p.ContactPhone = MaskPhone(p.ContactPhone)
		p.ContactIG = MaskIGUsername(p.ContactIG)
		p.Need = redactContactPIIFromText(p.Need, contact)
		p.LeadType = redactContactPIIFromText(p.LeadType, contact)
		p.PIIMasked = true
		b, err := json.Marshal(p)
		if err != nil {
			return RealtimeEvent{}, false
		}
		ev.Payload = b
		return ev, true

	case EventDialogMessage:
		var p DialogMessageRealtimePayload
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return RealtimeEvent{}, false
		}
		contact := sqlc.Contact{
			DisplayName: p.ContactName,
			Phone:       p.ContactPhone,
			IgUsername:  p.ContactIG,
		}
		rawChatID := strings.TrimSpace(p.ExternalChatID)
		p.ExternalChatID = MaskExternalChatID(p.Channel)
		p.ContactName = MaskDisplayName(p.ContactPhone)
		p.ContactPhone = MaskPhone(p.ContactPhone)
		p.ContactIG = MaskIGUsername(p.ContactIG)
		p.Body = redactContactPIIFromText(p.Body, contact)
		if len([]rune(rawChatID)) >= 3 {
			p.Body = replaceCaseInsensitive(p.Body, rawChatID, p.ExternalChatID)
		}
		p.PIIMasked = true
		b, err := json.Marshal(p)
		if err != nil {
			return RealtimeEvent{}, false
		}
		ev.Payload = b
		return ev, true

	case EventDialogStateChanged:
		var p DialogStateRealtimePayload
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return RealtimeEvent{}, false
		}
		p.ExternalChatID = MaskExternalChatID(p.Channel)
		if strings.TrimSpace(p.ContactName) != "" {
			p.ContactName = MaskDisplayName(nil)
		}
		p.PIIMasked = true
		b, err := json.Marshal(p)
		if err != nil {
			return RealtimeEvent{}, false
		}
		ev.Payload = b
		return ev, true

	default:
		// Fail-closed: never stream unknown unmasked event types to topmd_support.
		return RealtimeEvent{}, false
	}
}

func newRealtimeEventID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("evt-%d", time.Now().UnixNano())
	}
	return fmt.Sprintf("evt-%d-%s", time.Now().UnixMilli(), hex.EncodeToString(b[:]))
}

func buildLeadRealtimePayload(lead LeadDTO, deduplicated bool) LeadRealtimePayload {
	return LeadRealtimePayload{
		LeadID:        lead.ID,
		Code:          lead.Code,
		Channel:       lead.Channel,
		LeadType:      lead.LeadType,
		Status:        lead.Status,
		Need:          lead.Need,
		AmountKZT:     lead.AmountKZT,
		AssigneeLabel: lead.AssigneeLabel,
		Deduplicated:  deduplicated,
		ContactName:   lead.Contact.DisplayName,
		ContactPhone:  lead.Contact.Phone,
		ContactIG:     lead.Contact.IGUsername,
	}
}
