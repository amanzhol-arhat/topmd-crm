package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
)

// Test fakes of other services do not record contact corrections.
func (s *memLeadStore) ListContactPreviousNamesByOrg(context.Context, string) ([]sqlc.ListContactPreviousNamesByOrgRow, error) {
	return nil, nil
}

func (s *fakeDialogStore) ListContactPreviousNamesByOrg(context.Context, string) ([]sqlc.ListContactPreviousNamesByOrgRow, error) {
	return nil, nil
}

func strp(v string) *string { return &v }

func TestPhoneSearchDigits(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"", ""},
		{"Айгуль", ""},
		{"013", ""},
		{"0134", "0134"},
		{"8 701 555 01 34", "77015550134"},
		{"+7 (701) 555-01-34", "77015550134"},
		{"87015550134", "77015550134"},
		{"7015550134", "7015550134"},
		{"L-1041", ""},
		{"@aru_k", ""},
	}
	for _, tc := range tests {
		if got := phoneSearchDigits(tc.in); got != tc.want {
			t.Errorf("phoneSearchDigits(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestApplyContactInput(t *testing.T) {
	base := sqlc.Contact{DisplayName: "Айгуль Нурланова", Phone: strp("+77015550134"), Language: "ru"}

	tests := []struct {
		name      string
		in        UpdateContactInput
		wantField string
		check     func(t *testing.T, c sqlc.Contact)
	}{
		{
			name: "trims and collapses spaces in name",
			in:   UpdateContactInput{DisplayName: strp("  Айгуль   Нурланқызы ")},
			check: func(t *testing.T, c sqlc.Contact) {
				if c.DisplayName != "Айгуль Нурланқызы" {
					t.Fatalf("name = %q", c.DisplayName)
				}
			},
		},
		{
			name: "normalizes phone with 8",
			in:   UpdateContactInput{Phone: strp("8 (701) 555-01-35")},
			check: func(t *testing.T, c sqlc.Contact) {
				if c.Phone == nil || *c.Phone != "+77015550135" {
					t.Fatalf("phone = %v", c.Phone)
				}
			},
		},
		{
			name: "clears phone when instagram is set",
			in:   UpdateContactInput{Phone: strp(""), IGUsername: strp("Aru_K")},
			check: func(t *testing.T, c sqlc.Contact) {
				if c.Phone != nil || c.IgUsername == nil || *c.IgUsername != "@aru_k" {
					t.Fatalf("phone = %v, ig = %v", c.Phone, c.IgUsername)
				}
			},
		},
		{
			name: "clears filial with blank string",
			in:   UpdateContactInput{LastFilial: strp("  ")},
			check: func(t *testing.T, c sqlc.Contact) {
				if c.LastFilial != nil {
					t.Fatalf("filial = %v", c.LastFilial)
				}
			},
		},
		{name: "empty name", in: UpdateContactInput{DisplayName: strp(" ")}, wantField: ContactFieldDisplayName},
		{name: "too long name", in: UpdateContactInput{DisplayName: strp(strings.Repeat("я", contactNameMaxLen+1))}, wantField: ContactFieldDisplayName},
		{name: "letters in phone", in: UpdateContactInput{Phone: strp("+7 701 55x 01 34")}, wantField: ContactFieldPhone},
		{name: "too many digits", in: UpdateContactInput{Phone: strp("+7701555013412345")}, wantField: ContactFieldPhone},
		{name: "no contact method left", in: UpdateContactInput{Phone: strp("")}, wantField: ContactFieldPhone},
		{name: "cyrillic instagram", in: UpdateContactInput{IGUsername: strp("@айгуль")}, wantField: ContactFieldIGUsername},
		{name: "unknown language", in: UpdateContactInput{Language: strp("de")}, wantField: ContactFieldLanguage},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := applyContactInput(base, tc.in)
			if tc.wantField != "" {
				var vErr *ContactValidationError
				if !errors.As(err, &vErr) || vErr.Field != tc.wantField || !errors.Is(err, ErrBadRequest) {
					t.Fatalf("err = %v, want validation error on %s", err, tc.wantField)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			tc.check(t, got)
		})
	}
}

func TestDiffContactAndMaskedHistory(t *testing.T) {
	before := sqlc.Contact{DisplayName: "Айгуль Нурланова", Phone: strp("+77015550134"), Language: "ru"}
	after := before
	after.DisplayName = "Айгуль Нурланқызы"
	after.Language = "kk"
	after.LastFilial = strp("Жетысу")

	changes := diffContact(before, after)
	if len(changes) != 3 {
		t.Fatalf("changes = %+v, want 3", changes)
	}
	if len(diffContact(before, before)) != 0 {
		t.Fatalf("identical contacts must produce no changes")
	}

	raw, _ := json.Marshal(changes)
	masked := decodeContactChanges(raw, true)
	for _, ch := range masked {
		switch ch.Field {
		case ContactFieldDisplayName:
			if !ch.Masked || ch.From != nil || ch.To != nil {
				t.Fatalf("name change must be masked: %+v", ch)
			}
		case ContactFieldLanguage:
			if ch.Masked || ch.To == nil || *ch.To != "kk" {
				t.Fatalf("language change must stay visible: %+v", ch)
			}
		}
	}

	// Unknown fields are hidden from masked readers (fail-closed).
	unknown := decodeContactChanges([]byte(`[{"field":"passport","from":"N123","to":"N456"}]`), true)
	if len(unknown) != 1 || unknown[0].From != nil || unknown[0].To != nil {
		t.Fatalf("unknown field must be masked: %+v", unknown)
	}
	if got := decodeContactChanges([]byte(`not json`), true); len(got) != 0 {
		t.Fatalf("broken JSON must yield empty changes, got %+v", got)
	}
}

func TestContactNameAliasesRedactPreviousName(t *testing.T) {
	id := pgtype.UUID{Bytes: [16]byte{1}, Valid: true}
	phone := strp("+77015550135")
	history := []sqlc.ListContactEventsByContactRow{{
		ContactID: id,
		Changes:   []byte(`[{"field":"display_name","from":"Айгуль Нурланова","to":"Айгуль Нурланқызы"},{"field":"language","from":"ru","to":"kk"}]`),
	}}
	aliases := aliasesFromHistory(id, history)

	got := aliases.text(id, phone, "Звонила Айгуль Нурланова по записи")
	if strings.Contains(got, "Нурланова") || strings.Contains(got, "Айгуль") {
		t.Fatalf("previous name not redacted: %q", got)
	}

	meta := aliases.metadata(id, phone, json.RawMessage(`{"note":"пациент Нурланова перезвонит"}`))
	if strings.Contains(string(meta), "Нурланова") {
		t.Fatalf("previous name not redacted in metadata: %s", meta)
	}

	var empty contactNameAliases
	if empty.text(id, phone, "Нурланова") != "Нурланова" {
		t.Fatalf("nil aliases must be a no-op")
	}
}
