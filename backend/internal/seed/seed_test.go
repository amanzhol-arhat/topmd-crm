package seed

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/crypto/bcrypt"

	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
)

type fakeQuerier struct {
	sqlc.Querier

	orgs     map[string]sqlc.Organization
	users    map[string]sqlc.User
	projects map[pgtype.UUID]sqlc.Project
	contacts map[pgtype.UUID]sqlc.Contact
	leads    map[string]sqlc.Lead // key: orgID + ":" + code
	events   map[pgtype.UUID]sqlc.LeadEvent
	dialogs  map[string]sqlc.Dialog // key: orgID + ":" + channel + ":" + externalChatID
	messages map[pgtype.UUID]sqlc.Message
	tasks    map[pgtype.UUID]sqlc.Task
}

func newFakeQuerier() *fakeQuerier {
	return &fakeQuerier{
		orgs:     make(map[string]sqlc.Organization),
		users:    make(map[string]sqlc.User),
		projects: make(map[pgtype.UUID]sqlc.Project),
		contacts: make(map[pgtype.UUID]sqlc.Contact),
		leads:    make(map[string]sqlc.Lead),
		events:   make(map[pgtype.UUID]sqlc.LeadEvent),
		dialogs:  make(map[string]sqlc.Dialog),
		messages: make(map[pgtype.UUID]sqlc.Message),
		tasks:    make(map[pgtype.UUID]sqlc.Task),
	}
}

func (f *fakeQuerier) UpsertOrganization(_ context.Context, arg sqlc.UpsertOrganizationParams) (sqlc.Organization, error) {
	row := sqlc.Organization{ID: arg.ID, Name: arg.Name, Settings: arg.Settings}
	f.orgs[arg.ID] = row
	return row, nil
}

func (f *fakeQuerier) UpsertUserByEmail(_ context.Context, arg sqlc.UpsertUserByEmailParams) (sqlc.User, error) {
	row := sqlc.User{
		ID:             arg.ID,
		OrganizationID: arg.OrganizationID,
		Email:          arg.Email,
		PasswordHash:   arg.PasswordHash,
		FullName:       arg.FullName,
		Role:           arg.Role,
		IsActive:       arg.IsActive,
	}
	if existing, ok := f.users[arg.Email]; ok {
		row.ID = existing.ID
	}
	f.users[arg.Email] = row
	return row, nil
}

func (f *fakeQuerier) UpsertProject(_ context.Context, arg sqlc.UpsertProjectParams) (sqlc.Project, error) {
	row := sqlc.Project{
		ID:             arg.ID,
		OrganizationID: arg.OrganizationID,
		Name:           arg.Name,
		Channel:        arg.Channel,
		State:          arg.State,
		Tags:           arg.Tags,
		CurrentStatus:  arg.CurrentStatus,
		NextStep:       arg.NextStep,
	}
	f.projects[arg.ID] = row
	return row, nil
}

func (f *fakeQuerier) UpsertContactByID(_ context.Context, arg sqlc.UpsertContactByIDParams) (sqlc.Contact, error) {
	row := sqlc.Contact{
		ID:             arg.ID,
		OrganizationID: arg.OrganizationID,
		DisplayName:    arg.DisplayName,
		Phone:          arg.Phone,
		IgUsername:     arg.IgUsername,
		Language:       arg.Language,
		LastFilial:     arg.LastFilial,
	}
	f.contacts[arg.ID] = row
	return row, nil
}

func (f *fakeQuerier) UpsertLeadByCode(_ context.Context, arg sqlc.UpsertLeadByCodeParams) (sqlc.Lead, error) {
	key := arg.OrganizationID + ":" + arg.Code
	row := sqlc.Lead{
		ID:             arg.ID,
		Code:           arg.Code,
		OrganizationID: arg.OrganizationID,
		ProjectID:      arg.ProjectID,
		ContactID:      arg.ContactID,
		Channel:        arg.Channel,
		LeadType:       arg.LeadType,
		Status:         arg.Status,
		Need:           arg.Need,
		AiSummary:      arg.AiSummary,
		AmountKzt:      arg.AmountKzt,
		AssigneeID:     arg.AssigneeID,
		AssigneeLabel:  arg.AssigneeLabel,
		ExternalRef:    arg.ExternalRef,
		CreatedAt:      arg.CreatedAt,
		UpdatedAt:      arg.UpdatedAt,
	}
	if existing, ok := f.leads[key]; ok {
		row.ID = existing.ID
	}
	f.leads[key] = row
	return row, nil
}

func (f *fakeQuerier) UpsertLeadEvent(_ context.Context, arg sqlc.UpsertLeadEventParams) (sqlc.LeadEvent, error) {
	row := sqlc.LeadEvent{
		ID:        arg.ID,
		LeadID:    arg.LeadID,
		ActorType: arg.ActorType,
		ActorID:   arg.ActorID,
		Kind:      arg.Kind,
		Body:      arg.Body,
		Metadata:  arg.Metadata,
		CreatedAt: arg.CreatedAt,
	}
	f.events[arg.ID] = row
	return row, nil
}

func (f *fakeQuerier) UpsertDialog(_ context.Context, arg sqlc.UpsertDialogParams) (sqlc.Dialog, error) {
	key := arg.OrganizationID + ":" + arg.Channel + ":" + arg.ExternalChatID
	row := sqlc.Dialog{
		ID:             arg.ID,
		OrganizationID: arg.OrganizationID,
		ContactID:      arg.ContactID,
		LeadID:         arg.LeadID,
		Channel:        arg.Channel,
		ExternalChatID: arg.ExternalChatID,
		State:          arg.State,
		LastMessage:    arg.LastMessage,
		LastMessageAt:  arg.LastMessageAt,
	}
	if existing, ok := f.dialogs[key]; ok {
		row.ID = existing.ID
	}
	f.dialogs[key] = row
	return row, nil
}

func (f *fakeQuerier) UpsertMessage(_ context.Context, arg sqlc.UpsertMessageParams) (sqlc.Message, error) {
	row := sqlc.Message{
		ID:         arg.ID,
		DialogID:   arg.DialogID,
		SenderType: arg.SenderType,
		SenderID:   arg.SenderID,
		Body:       arg.Body,
		CreatedAt:  arg.CreatedAt,
	}
	f.messages[arg.ID] = row
	return row, nil
}

func (f *fakeQuerier) UpsertTask(_ context.Context, arg sqlc.UpsertTaskParams) (sqlc.Task, error) {
	row := sqlc.Task{
		ID:             arg.ID,
		OrganizationID: arg.OrganizationID,
		ProjectID:      arg.ProjectID,
		LeadID:         arg.LeadID,
		Scope:          arg.Scope,
		Title:          arg.Title,
		AssigneeID:     arg.AssigneeID,
		AssigneeLabel:  arg.AssigneeLabel,
		DueAt:          arg.DueAt,
		IsDone:         arg.IsDone,
	}
	f.tasks[arg.ID] = row
	return row, nil
}

func TestSeedIdempotencyAndDomainInvariants(t *testing.T) {
	fq := newFakeQuerier()
	fixedNow := time.Date(2026, 12, 5, 16, 0, 0, 0, time.UTC)
	opts := Options{
		DemoPassword: DefaultDemoPassword,
		BcryptCost:   bcrypt.MinCost,
		Now:          fixedNow,
	}

	// Run twice to verify idempotency (no duplicates)
	first, err := Seed(context.Background(), fq, opts)
	if err != nil {
		t.Fatalf("first Seed() failed: %v", err)
	}
	second, err := Seed(context.Background(), fq, opts)
	if err != nil {
		t.Fatalf("second Seed() failed: %v", err)
	}
	if first != second {
		t.Fatalf("expected identical seed summary on repeat run, got %+v vs %+v", first, second)
	}

	// Verify exact required demo entity counts (CRM-2)
	checks := []struct {
		name string
		got  int
		want int
	}{
		{"organizations", len(fq.orgs), 3},
		{"users", len(fq.users), 5},
		{"projects", len(fq.projects), 6},
		{"contacts", len(fq.contacts), 12},
		{"leads", len(fq.leads), 12},
		{"dialogs", len(fq.dialogs), 5},
		{"tasks", len(fq.tasks), 7},
	}
	for _, tc := range checks {
		if tc.got != tc.want {
			t.Errorf("%s count: got %d, want %d", tc.name, tc.got, tc.want)
		}
	}

	// Verify organizations and Rakhat branches
	rakhatOrg, ok := fq.orgs["rakhat"]
	if !ok {
		t.Fatalf("missing rakhat organization")
	}
	var settings struct {
		Branches      []string `json:"branches"`
		SupportAccess bool     `json:"support_access"`
	}
	if err := json.Unmarshal(rakhatOrg.Settings, &settings); err != nil {
		t.Fatalf("unmarshal rakhat settings: %v", err)
	}
	if len(settings.Branches) != 3 || !settings.SupportAccess {
		t.Errorf("unexpected rakhat settings: %+v", settings)
	}

	// Verify all required roles exist and passwords are valid bcrypt hashes
	wantRoles := map[string]string{
		"operator@rakhat.kz": "clinic_operator",
		"admin@rakhat.kz":    "clinic_admin",
		"operator@ndda.kz":   "clinic_operator",
		"team@topmd.kz":      "topmd_team",
		"support@topmd.kz":   "topmd_support",
	}
	for email, wantRole := range wantRoles {
		u, ok := fq.users[email]
		if !ok {
			t.Errorf("missing demo user %s", email)
			continue
		}
		if u.Role != wantRole {
			t.Errorf("user %s role: got %s, want %s", email, u.Role, wantRole)
		}
		if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(DefaultDemoPassword)); err != nil {
			t.Errorf("user %s password hash does not match default demo password: %v", email, err)
		}
	}

	// Verify Rakhat active leads (new+work+cb) sum equals 84 500 KZT and L-1041 exists
	if _, ok := fq.leads["rakhat:L-1041"]; !ok {
		t.Errorf("missing expected lead rakhat:L-1041")
	}
	if _, ok := fq.leads["ndda:L-1025"]; !ok {
		t.Errorf("missing expected lead ndda:L-1025")
	}
	var activeSum int32
	for _, l := range fq.leads {
		if l.OrganizationID == "rakhat" && (l.Status == "new" || l.Status == "work" || l.Status == "cb") {
			activeSum += l.AmountKzt
		}
	}
	if activeSum != 84500 {
		t.Errorf("rakhat active leads sum: got %d, want 84500", activeSum)
	}

	// Verify tasks have both clinic and internal scopes (including internal task under rakhat for RBAC isolation tests)
	var clinicTasks, internalTasks int
	for _, task := range fq.tasks {
		switch task.Scope {
		case "clinic":
			clinicTasks++
		case "internal":
			internalTasks++
		default:
			t.Errorf("invalid task scope %q", task.Scope)
		}
	}
	if clinicTasks == 0 || internalTasks == 0 {
		t.Errorf("expected both clinic and internal tasks, got clinic=%d internal=%d", clinicTasks, internalTasks)
	}
}
