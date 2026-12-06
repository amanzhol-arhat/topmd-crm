package service

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
)

func TestMaskRealtimeEventPII_StrictSupportMasking(t *testing.T) {
	phone := "+77015550134"
	ig := "@aigul_kz"

	tests := []struct {
		name           string
		event          RealtimeEvent
		wantOK         bool
		forbiddenLeaks []string
		mustContain    []string
	}{
		{
			name: "lead.created masks contact fields and redacts PII in need",
			event: func() RealtimeEvent {
				raw, _ := json.Marshal(LeadRealtimePayload{
					LeadID:        "00000000-0000-4000-8000-000000000499",
					Code:          "L-1042",
					Channel:       LeadChannelWA,
					LeadType:      "Перевод на оператора",
					Status:        LeadStatusNew,
					Need:          "Айгуль просила УЗИ, тел +7 (701) 555-01-34, запасной 8 707 123-45-67, инста @aigul_kz",
					AmountKZT:     15000,
					AssigneeLabel: "Бот",
					ContactName:   "Айгуль Нурланова",
					ContactPhone:  &phone,
					ContactIG:     &ig,
				})
				return RealtimeEvent{
					ID:             "evt-1",
					Type:           EventLeadCreated,
					OrganizationID: "rakhat",
					OccurredAt:     time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC),
					Payload:        raw,
				}
			}(),
			wantOK: true,
			forbiddenLeaks: []string{
				"Айгуль", "Нурланова", "+77015550134", "77015550134",
				"(701) 555-01-34", "707 123-45-67", "@aigul_kz", "aigul_kz",
			},
			mustContain: []string{
				`"pii_masked":true`,
				`"contact_name":"Пациент …0134"`,
				`"contact_phone":"+7 ••• ••• 0134"`,
				`"contact_ig":"@••••"`,
				"+7 ••• ••• 4567",
				"УЗИ",
				"L-1042",
			},
		},
		{
			name: "dialog.message masks external_chat_id, contact fields, and PII in body",
			event: func() RealtimeEvent {
				raw, _ := json.Marshal(DialogMessageRealtimePayload{
					DialogID:       "00000000-0000-4000-8000-000000000601",
					LeadID:         "00000000-0000-4000-8000-000000000403",
					LeadCode:       "L-1039",
					Channel:        LeadChannelIG,
					ExternalChatID: "ig:@aru_k",
					State:          DialogStateNeedOperator,
					MessageID:      "00000000-0000-4000-8000-000000000701",
					SenderType:     MessageSenderPatient,
					Body:           "Я Аружан Касымова, пишите в @aru_k или звоните 87015550134, почта aru@mail.kz, чат ig:@aru_k",
					ContactName:    "Аружан Касымова",
					ContactPhone:   &phone,
					ContactIG:      strPtr("@aru_k"),
				})
				return RealtimeEvent{
					ID:             "evt-2",
					Type:           EventDialogMessage,
					OrganizationID: "rakhat",
					OccurredAt:     time.Date(2026, 12, 6, 9, 5, 0, 0, time.UTC),
					Payload:        raw,
				}
			}(),
			wantOK: true,
			forbiddenLeaks: []string{
				"Аружан", "Касымова", "@aru_k", "aru_k", "87015550134",
				"+77015550134", "aru@mail.kz",
			},
			mustContain: []string{
				`"pii_masked":true`,
				`"external_chat_id":"ig:••••"`,
				`"contact_name":"Пациент …0134"`,
				`"contact_phone":"+7 ••• ••• 0134"`,
				`"contact_ig":"@••••"`,
				"••••@••••",
			},
		},
		{
			name: "dialog.state_changed masks external_chat_id and contact_name",
			event: func() RealtimeEvent {
				raw, _ := json.Marshal(DialogStateRealtimePayload{
					DialogID:       "00000000-0000-4000-8000-000000000602",
					LeadID:         "00000000-0000-4000-8000-000000000402",
					LeadCode:       "L-1040",
					Channel:        LeadChannelWA,
					ExternalChatID: "wa-77015550134",
					PreviousState:  DialogStateBot,
					State:          DialogStateNeedOperator,
					ContactName:    "Марат Сериков",
				})
				return RealtimeEvent{
					ID:             "evt-3",
					Type:           EventDialogStateChanged,
					OrganizationID: "rakhat",
					OccurredAt:     time.Date(2026, 12, 6, 9, 10, 0, 0, time.UTC),
					Payload:        raw,
				}
			}(),
			wantOK: true,
			forbiddenLeaks: []string{
				"wa-77015550134", "77015550134", "Марат", "Сериков",
			},
			mustContain: []string{
				`"pii_masked":true`,
				`"external_chat_id":"wa:••••"`,
				`"contact_name":"Пациент …"`,
			},
		},
		{
			name: "malformed payload fails closed (dropped)",
			event: RealtimeEvent{
				ID:             "evt-bad-json",
				Type:           EventDialogMessage,
				OrganizationID: "rakhat",
				Payload:        json.RawMessage(`{"body":"Айгуль +77015550134"`),
			},
			wantOK: false,
		},
		{
			name: "unknown event type fails closed (dropped)",
			event: RealtimeEvent{
				ID:             "evt-unknown",
				Type:           "custom.unrecognized",
				OrganizationID: "rakhat",
				Payload:        json.RawMessage(`{"phone":"+77015550134"}`),
			},
			wantOK: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			masked, ok := maskRealtimeEventPII(tc.event)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tc.wantOK)
			}
			if !tc.wantOK {
				return
			}

			wire, err := json.Marshal(masked)
			if err != nil {
				t.Fatalf("marshal masked event: %v", err)
			}
			raw := string(wire)

			for _, leak := range tc.forbiddenLeaks {
				if strings.Contains(raw, leak) {
					t.Errorf("PII LEAK %q found in masked SSE event: %s", leak, raw)
				}
			}
			for _, want := range tc.mustContain {
				if !strings.Contains(raw, want) {
					t.Errorf("expected %q in masked SSE event, got: %s", want, raw)
				}
			}
		})
	}
}

func TestRedactLeadEventMetadataPII(t *testing.T) {
	phone := "+77015550134"
	ig := "@aru_k"
	contact := sqlc.Contact{
		DisplayName: "Аружан Касымова",
		Phone:       &phone,
		IgUsername:  &ig,
	}
	meta, _ := json.Marshal(map[string]any{
		"source":           "omnichannel_topmd",
		"channel":          "ig",
		"external_chat_id": "ig:@aru_k",
		"need":             "Аружан просит запись, тел +7 (701) 555-01-34",
	})
	rows := []sqlc.LeadEvent{
		{
			ID:        pgtype.UUID{},
			LeadID:    pgtype.UUID{},
			ActorType: ActorTypeBot,
			Kind:      "Эскалация от бота",
			Body:      "Входящее сообщение от Аружан (@aru_k), тел +77015550134",
			Metadata:  meta,
			CreatedAt: pgtype.Timestamptz{Time: time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC), Valid: true},
		},
	}

	masked := toLeadEventDTOsMasked(leadEventRows(rows), contact, true)
	wire, _ := json.Marshal(masked)
	raw := string(wire)

	for _, leak := range []string{"Аружан", "Касымова", "@aru_k", "+77015550134", "(701) 555-01-34"} {
		if strings.Contains(raw, leak) {
			t.Fatalf("PII LEAK %q in masked lead_events: %s", leak, raw)
		}
	}
	if !strings.Contains(raw, `"external_chat_id":"ig:••••"`) {
		t.Fatalf("expected masked external_chat_id in lead_events metadata, got: %s", raw)
	}
}

func strPtr(s string) *string { return &s }
