package middlelayer_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/TopMDHealth/topmd-crm/backend/internal/adapters/middlelayer"
)

func TestStaticRegistry_ClientForOrg(t *testing.T) {
	rakhat := middlelayer.NewFixturesClient()
	registry := middlelayer.NewStaticRegistry(map[string]middlelayer.MiddlelayerClient{
		"rakhat": rakhat,
		"ndda":   nil, // nil clients are skipped, never served
		"":       rakhat,
	})

	cases := []struct {
		name    string
		orgID   string
		wantErr error
	}{
		{name: "configured clinic", orgID: "rakhat"},
		{name: "configured clinic with spaces", orgID: "  rakhat "},
		{name: "nil client is not configured", orgID: "ndda", wantErr: middlelayer.ErrIntegrationNotConfigured},
		{name: "unknown clinic", orgID: "topmd_internal", wantErr: middlelayer.ErrIntegrationNotConfigured},
		{name: "empty organization", orgID: "", wantErr: middlelayer.ErrIntegrationNotConfigured},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, err := registry.ClientForOrg(tc.orgID)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) || client != nil {
					t.Fatalf("expected (nil, %v), got (%v, %v)", tc.wantErr, client, err)
				}
				return
			}
			if err != nil || client != rakhat {
				t.Fatalf("expected rakhat client, got (%v, %v)", client, err)
			}
		})
	}

	if got := registry.Organizations(); !reflect.DeepEqual(got, []string{"rakhat"}) {
		t.Fatalf("expected [rakhat], got %v", got)
	}

	var nilRegistry *middlelayer.StaticRegistry
	if _, err := nilRegistry.ClientForOrg("rakhat"); !errors.Is(err, middlelayer.ErrIntegrationNotConfigured) {
		t.Fatalf("nil registry must fail closed, got %v", err)
	}
}

func TestOrgEnvSuffix(t *testing.T) {
	cases := map[string]string{
		"rakhat":         "RAKHAT",
		"ndda":           "NDDA",
		"topmd_internal": "TOPMD_INTERNAL",
		"clinic-2":       "CLINIC_2",
	}
	for in, want := range cases {
		if got := middlelayer.OrgEnvSuffix(in); got != want {
			t.Fatalf("OrgEnvSuffix(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNewHTTPRegistryFromEnv(t *testing.T) {
	const (
		rakhatKey = "rakhat-secret-key-value"
		nddaKey   = "ndda-secret-key-value"
		legacyKey = "legacy-secret-key-value"
	)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	cases := []struct {
		name     string
		env      []string
		wantOrgs []string
		wantErr  string
	}{
		{
			name:     "no integrations configured",
			env:      []string{"PATH=/usr/bin"},
			wantOrgs: []string{},
		},
		{
			name: "per-org pairs",
			env: []string{
				"MIDDLEWARE_URL_RAKHAT=http://rakhat-ml.local:8090",
				"SITE_API_KEY_RAKHAT=" + rakhatKey,
				"MIDDLEWARE_URL_NDDA=https://ndda-ml.local",
				"SITE_API_KEY_NDDA=" + nddaKey,
			},
			wantOrgs: []string{"ndda", "rakhat"},
		},
		{
			name: "legacy pair bound to MIDDLEWARE_DEFAULT_ORG plus per-org",
			env: []string{
				"MIDDLEWARE_URL=http://legacy-ml.local",
				"SITE_API_KEY=" + legacyKey,
				"MIDDLEWARE_DEFAULT_ORG=rakhat",
				"MIDDLEWARE_URL_NDDA=https://ndda-ml.local",
				"SITE_API_KEY_NDDA=" + nddaKey,
			},
			wantOrgs: []string{"ndda", "rakhat"},
		},
		{
			name: "per-org URL with empty value is ignored",
			env: []string{
				"MIDDLEWARE_URL_NDDA=",
				"SITE_API_KEY_NDDA=" + nddaKey,
			},
			wantOrgs: []string{},
		},
		{
			name:    "legacy pair without default org is ambiguous",
			env:     []string{"MIDDLEWARE_URL=http://legacy-ml.local", "SITE_API_KEY=" + legacyKey},
			wantErr: "MIDDLEWARE_DEFAULT_ORG",
		},
		{
			name:    "default org without legacy URL",
			env:     []string{"MIDDLEWARE_DEFAULT_ORG=rakhat"},
			wantErr: "MIDDLEWARE_URL is empty",
		},
		{
			name:    "invalid default org",
			env:     []string{"MIDDLEWARE_URL=http://legacy-ml.local", "SITE_API_KEY=" + legacyKey, "MIDDLEWARE_DEFAULT_ORG=rak-hat"},
			wantErr: "invalid MIDDLEWARE_DEFAULT_ORG",
		},
		{
			name:    "missing per-org site key",
			env:     []string{"MIDDLEWARE_URL_RAKHAT=http://rakhat-ml.local"},
			wantErr: "SITE_API_KEY_RAKHAT is empty",
		},
		{
			name:    "invalid per-org URL",
			env:     []string{"MIDDLEWARE_URL_RAKHAT=not-a-url", "SITE_API_KEY_RAKHAT=" + rakhatKey},
			wantErr: "MIDDLEWARE_URL_RAKHAT",
		},
		{
			name:    "lowercase or punctuated env suffix",
			env:     []string{"MIDDLEWARE_URL_rakhat=http://rakhat-ml.local", "SITE_API_KEY_rakhat=" + rakhatKey},
			wantErr: "invalid env name",
		},
		{
			name: "same org configured twice",
			env: []string{
				"MIDDLEWARE_URL=http://legacy-ml.local",
				"SITE_API_KEY=" + legacyKey,
				"MIDDLEWARE_DEFAULT_ORG=rakhat",
				"MIDDLEWARE_URL_RAKHAT=http://rakhat-ml.local",
				"SITE_API_KEY_RAKHAT=" + rakhatKey,
			},
			wantErr: "configured twice",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			registry, err := middlelayer.NewHTTPRegistryFromEnv(tc.env, middlelayer.HTTPRegistryOptions{Logger: logger})
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
				}
				for _, secret := range []string{rakhatKey, nddaKey, legacyKey} {
					if strings.Contains(err.Error(), secret) {
						t.Fatalf("site key leaked into error: %v", err)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			got := registry.Organizations()
			if got == nil {
				got = []string{}
			}
			if !reflect.DeepEqual(got, tc.wantOrgs) {
				t.Fatalf("expected orgs %v, got %v", tc.wantOrgs, got)
			}
			for _, org := range tc.wantOrgs {
				client, err := registry.ClientForOrg(org)
				if err != nil {
					t.Fatalf("ClientForOrg(%q): %v", org, err)
				}
				if _, ok := client.(*middlelayer.HTTPClient); !ok {
					t.Fatalf("expected *HTTPClient for %q, got %T", org, client)
				}
			}
		})
	}
}

func TestNewRegistryFromEnv_FixturesIgnoresHTTPEnv(t *testing.T) {
	registry, err := middlelayer.NewRegistryFromEnv("fixtures", []string{
		"MIDDLEWARE_URL=http://legacy-ml.local", // would be ambiguous in http mode
	}, nil)
	if err != nil {
		t.Fatalf("fixtures registry: %v", err)
	}
	if got := registry.Organizations(); !reflect.DeepEqual(got, middlelayer.FixtureOrganizations()) {
		t.Fatalf("expected fixture orgs %v, got %v", middlelayer.FixtureOrganizations(), got)
	}
	for _, org := range registry.Organizations() {
		client, err := registry.ClientForOrg(org)
		if err != nil {
			t.Fatalf("ClientForOrg(%q): %v", org, err)
		}
		fc, ok := client.(*middlelayer.FixturesClient)
		if !ok || fc.OrganizationID() != org {
			t.Fatalf("expected FixturesClient bound to %q, got %T", org, client)
		}
	}

	if _, err := middlelayer.NewRegistryFromEnv("http", []string{"MIDDLEWARE_URL=http://legacy-ml.local"}, nil); err == nil {
		t.Fatalf("http mode must reject ambiguous legacy MIDDLEWARE_URL")
	}
}

func TestFixturesClient_PerOrgIsolation(t *testing.T) {
	ctx := context.Background()
	if _, err := middlelayer.NewFixturesClientForOrg("unknown_clinic"); !errors.Is(err, middlelayer.ErrIntegrationNotConfigured) {
		t.Fatalf("expected ErrIntegrationNotConfigured for unknown clinic, got %v", err)
	}

	registry := middlelayer.NewFixturesRegistry()
	rakhat, _ := registry.ClientForOrg("rakhat")
	ndda, _ := registry.ClientForOrg("ndda")

	// 1. Catalogs (branches and doctors) do not overlap between clinics.
	rakhatCat, err := rakhat.GetCatalog(ctx, middlelayer.CatalogFilter{})
	if err != nil {
		t.Fatalf("rakhat catalog: %v", err)
	}
	nddaCat, err := ndda.GetCatalog(ctx, middlelayer.CatalogFilter{})
	if err != nil {
		t.Fatalf("ndda catalog: %v", err)
	}
	seen := map[string]bool{}
	for _, d := range rakhatCat.Doctors {
		seen[d.ID] = true
	}
	for _, b := range rakhatCat.Branches {
		seen[b.ID] = true
	}
	for _, d := range nddaCat.Doctors {
		if seen[d.ID] {
			t.Fatalf("doctor %q present in both clinics", d.ID)
		}
	}
	for _, b := range nddaCat.Branches {
		if seen[b.ID] {
			t.Fatalf("branch %q present in both clinics", b.ID)
		}
	}

	// 2. A doctor of another clinic is unknown.
	if _, err := ndda.GetSlots(ctx, "doc-therapist-01", "2026-12-06"); !errors.Is(err, middlelayer.ErrValidation) {
		t.Fatalf("expected ErrValidation for foreign doctor slots, got %v", err)
	}

	// 3. Same phone, same idempotencyKey, same date/time: separate slot pools, no cross-clinic replay.
	const phone = "+77015550134"
	const sharedKey = "crm:shared:lead:doc:2026-12-06:10:00"
	rakhatBook, err := rakhat.Book(ctx, middlelayer.BookRequest{
		IdempotencyKey: sharedKey, DoctorID: "doc-therapist-01", Date: "2026-12-06", Time: "10:00",
		PatientPhone: phone, OrganizationID: "rakhat",
	})
	if err != nil {
		t.Fatalf("rakhat book: %v", err)
	}
	nddaBook, err := ndda.Book(ctx, middlelayer.BookRequest{
		IdempotencyKey: sharedKey, DoctorID: "ndda-doc-neuro-01", Date: "2026-12-06", Time: "10:00",
		PatientPhone: phone, OrganizationID: "ndda",
	})
	if err != nil {
		t.Fatalf("ndda book: %v", err)
	}
	if nddaBook.Deduplicated || nddaBook.AppointmentID == rakhatBook.AppointmentID {
		t.Fatalf("idempotencyKey replayed across clinics: rakhat=%+v ndda=%+v", rakhatBook, nddaBook)
	}
	if !strings.HasPrefix(rakhatBook.AppointmentID, "1c-rakhat-") || !strings.HasPrefix(nddaBook.AppointmentID, "1c-ndda-") {
		t.Fatalf("appointment IDs must carry their clinic: rakhat=%q ndda=%q", rakhatBook.AppointmentID, nddaBook.AppointmentID)
	}

	// 4. GetAppointments by the same phone returns only the clinic's own records.
	for _, tc := range []struct {
		org    string
		client middlelayer.MiddlelayerClient
		wantID string
	}{
		{"rakhat", rakhat, rakhatBook.AppointmentID},
		{"ndda", ndda, nddaBook.AppointmentID},
	} {
		appts, err := tc.client.GetAppointments(ctx, phone)
		if err != nil {
			t.Fatalf("%s GetAppointments: %v", tc.org, err)
		}
		if len(appts.Items) != 1 || appts.Items[0].AppointmentID != tc.wantID {
			t.Fatalf("%s GetAppointments leaked or missing records: %+v", tc.org, appts.Items)
		}
	}

	// 5. Cancelling in one clinic cannot touch another clinic's appointment.
	if _, err := ndda.Cancel(ctx, middlelayer.CancelRequest{AppointmentID: rakhatBook.AppointmentID}); !errors.Is(err, middlelayer.ErrBookingRejected) {
		t.Fatalf("expected appointment_not_found when cancelling foreign appointment, got %v", err)
	}

	// 6. A request mis-routed to another clinic's client is rejected before any reservation.
	_, err = ndda.Book(ctx, middlelayer.BookRequest{
		IdempotencyKey: "crm:rakhat:lead-x:ndda-doc-neuro-01:2026-12-06:11:00", DoctorID: "ndda-doc-neuro-01",
		Date: "2026-12-06", Time: "11:00", PatientPhone: phone, OrganizationID: "rakhat",
	})
	var apiErr *middlelayer.APIError
	if !errors.Is(err, middlelayer.ErrValidation) || !errors.As(err, &apiErr) || apiErr.Code != "organization_mismatch" {
		t.Fatalf("expected organization_mismatch, got %v", err)
	}
	slots, err := ndda.GetSlots(ctx, "ndda-doc-neuro-01", "2026-12-06")
	if err != nil {
		t.Fatalf("ndda slots: %v", err)
	}
	for _, s := range slots.Slots {
		if s.Start == "11:00" && !s.Available {
			t.Fatalf("mis-routed booking must not reserve the 11:00 slot")
		}
	}
}
