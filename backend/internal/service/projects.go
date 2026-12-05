package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
)

const (
	ProjectStateProd  = "prod"
	ProjectStateTest  = "test"
	ProjectStatePilot = "pilot"
	ProjectStateDev   = "dev"
)

const (
	maxProjectNameLength = 200
	maxProjectTextLength = 1000
	maxProjectTags       = 12
	maxProjectTagLength  = 40
)

// ProjectStore is the minimal sqlc persistence contract required by ProjectService.
type ProjectStore interface {
	ListOrganizations(ctx context.Context) ([]sqlc.Organization, error)
	GetOrganizationByID(ctx context.Context, id string) (sqlc.Organization, error)
	ListProjectsWithCountsByOrg(ctx context.Context, arg sqlc.ListProjectsWithCountsByOrgParams) ([]sqlc.ListProjectsWithCountsByOrgRow, error)
	GetProjectWithCountsByID(ctx context.Context, arg sqlc.GetProjectWithCountsByIDParams) (sqlc.GetProjectWithCountsByIDRow, error)
	CreateProject(ctx context.Context, arg sqlc.CreateProjectParams) (sqlc.Project, error)
	UpdateProject(ctx context.Context, arg sqlc.UpdateProjectParams) (sqlc.Project, error)
}

// ProjectDTO is the API representation of an implementation project card.
type ProjectDTO struct {
	ID               string    `json:"id"`
	OrganizationID   string    `json:"organization_id"`
	OrganizationName string    `json:"organization_name"`
	Name             string    `json:"name"`
	Channel          string    `json:"channel"`
	State            string    `json:"state"`
	Tags             []string  `json:"tags"`
	CurrentStatus    string    `json:"current_status"`
	NextStep         string    `json:"next_step"`
	LeadsCount       int       `json:"leads_count"`
	ActiveLeadsCount int       `json:"active_leads_count"`
	OpenTasksCount   int       `json:"open_tasks_count"`
	CreatedAt        time.Time `json:"created_at"`
}

// CreateProjectInput is the payload of POST /api/projects (topmd_team only).
type CreateProjectInput struct {
	OrganizationID string
	Name           string
	Channel        string
	State          string
	Tags           []string
	CurrentStatus  string
	NextStep       string
}

// UpdateProjectInput is the partial payload of PATCH /api/projects/{id}. Nil fields are left unchanged.
type UpdateProjectInput struct {
	Name          *string
	Channel       *string
	State         *string
	Tags          *[]string
	CurrentStatus *string
	NextStep      *string
}

// ProjectService serves the «Проекты» section.
//
// Visibility rules:
//   - clinic_operator / clinic_admin: read-only, strictly their own organization; open task counters include only scope = 'clinic'.
//   - topmd_team: every organization (optionally narrowed by ?organization_id), counters over clinic + internal tasks
//     (the team sees clinic tasks only as these counters, never as task rows), may create and update projects.
//   - topmd_support: forbidden.
type ProjectService struct {
	store ProjectStore
}

// NewProjectService creates a ProjectService.
func NewProjectService(store ProjectStore) *ProjectService {
	return &ProjectService{store: store}
}

// projectCounterTaskScopes returns the task scopes counted in open_tasks_count for a role.
// Clinic roles never learn about internal tasks; topmd_team gets the full workload as a number only.
func projectCounterTaskScopes(role Role) ([]string, error) {
	switch {
	case role.IsClinic():
		return []string{TaskScopeClinic}, nil
	case role == RoleTopMDTeam:
		return []string{TaskScopeClinic, TaskScopeInternal}, nil
	default:
		return nil, ErrForbidden
	}
}

// IsValidProjectState reports whether state is prod, test, pilot or dev.
func IsValidProjectState(state string) bool {
	switch state {
	case ProjectStateProd, ProjectStateTest, ProjectStatePilot, ProjectStateDev:
		return true
	default:
		return false
	}
}

// IsValidProjectChannel reports whether channel matches the projects.channel CHECK constraint.
func IsValidProjectChannel(channel string) bool {
	switch channel {
	case LeadChannelVoice, LeadChannelWA, LeadChannelIG, "analytics", "internal":
		return true
	default:
		return false
	}
}

// ListProjects returns project cards with lead/task counters visible to principal.
func (s *ProjectService) ListProjects(ctx context.Context, p Principal, requestedOrgID string) ([]ProjectDTO, error) {
	if s.store == nil {
		return nil, ErrUnauthorized
	}
	taskScopes, err := projectCounterTaskScopes(p.Role)
	if err != nil {
		return nil, err
	}
	orgs, err := s.visibleProjectOrgs(ctx, p, requestedOrgID)
	if err != nil {
		return nil, err
	}

	out := make([]ProjectDTO, 0)
	for _, org := range orgs {
		rows, err := s.store.ListProjectsWithCountsByOrg(ctx, sqlc.ListProjectsWithCountsByOrgParams{
			OrganizationID: org.ID,
			TaskScopes:     taskScopes,
		})
		if err != nil {
			return nil, fmt.Errorf("list projects for org %s: %w", org.ID, err)
		}
		for _, r := range rows {
			out = append(out, projectRowToDTO(sqlc.GetProjectWithCountsByIDRow(r), org.Name))
		}
	}
	return out, nil
}

// CreateProject creates an implementation project (topmd_team only).
func (s *ProjectService) CreateProject(ctx context.Context, p Principal, input CreateProjectInput) (ProjectDTO, error) {
	if s.store == nil {
		return ProjectDTO{}, ErrUnauthorized
	}
	if p.Role != RoleTopMDTeam {
		return ProjectDTO{}, ErrForbidden
	}

	orgID := strings.TrimSpace(input.OrganizationID)
	if orgID == "" {
		orgID = p.OrganizationID
	}
	org, err := s.store.GetOrganizationByID(ctx, orgID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ProjectDTO{}, fmt.Errorf("%w: unknown organization", ErrBadRequest)
		}
		return ProjectDTO{}, fmt.Errorf("lookup organization: %w", err)
	}

	params := sqlc.CreateProjectParams{
		OrganizationID: org.ID,
		Name:           strings.TrimSpace(input.Name),
		Channel:        strings.ToLower(strings.TrimSpace(input.Channel)),
		State:          strings.ToLower(strings.TrimSpace(input.State)),
		Tags:           input.Tags,
		CurrentStatus:  strings.TrimSpace(input.CurrentStatus),
		NextStep:       strings.TrimSpace(input.NextStep),
	}
	if params.State == "" {
		params.State = ProjectStateDev
	}
	tags, err := validateProjectFields(params.Name, params.Channel, params.State, params.Tags, params.CurrentStatus, params.NextStep)
	if err != nil {
		return ProjectDTO{}, err
	}
	params.Tags = tags

	created, err := s.store.CreateProject(ctx, params)
	if err != nil {
		return ProjectDTO{}, fmt.Errorf("create project: %w", err)
	}
	return s.reloadProject(ctx, created.ID, org)
}

// UpdateProject applies a partial update to a project (topmd_team only).
func (s *ProjectService) UpdateProject(ctx context.Context, p Principal, projectID pgtype.UUID, requestedOrgID string, input UpdateProjectInput) (ProjectDTO, error) {
	if s.store == nil {
		return ProjectDTO{}, ErrUnauthorized
	}
	if p.Role != RoleTopMDTeam {
		return ProjectDTO{}, ErrForbidden
	}

	current, org, err := s.locateProject(ctx, p, projectID, requestedOrgID)
	if err != nil {
		return ProjectDTO{}, err
	}

	params := sqlc.UpdateProjectParams{
		ID:             current.ID,
		OrganizationID: current.OrganizationID,
		Name:           current.Name,
		Channel:        current.Channel,
		State:          current.State,
		Tags:           current.Tags,
		CurrentStatus:  current.CurrentStatus,
		NextStep:       current.NextStep,
	}
	if input.Name != nil {
		params.Name = strings.TrimSpace(*input.Name)
	}
	if input.Channel != nil {
		params.Channel = strings.ToLower(strings.TrimSpace(*input.Channel))
	}
	if input.State != nil {
		params.State = strings.ToLower(strings.TrimSpace(*input.State))
	}
	if input.Tags != nil {
		params.Tags = *input.Tags
	}
	if input.CurrentStatus != nil {
		params.CurrentStatus = strings.TrimSpace(*input.CurrentStatus)
	}
	if input.NextStep != nil {
		params.NextStep = strings.TrimSpace(*input.NextStep)
	}
	tags, err := validateProjectFields(params.Name, params.Channel, params.State, params.Tags, params.CurrentStatus, params.NextStep)
	if err != nil {
		return ProjectDTO{}, err
	}
	params.Tags = tags

	if _, err := s.store.UpdateProject(ctx, params); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ProjectDTO{}, ErrNotFound
		}
		return ProjectDTO{}, fmt.Errorf("update project: %w", err)
	}
	return s.reloadProject(ctx, current.ID, org)
}

func (s *ProjectService) visibleProjectOrgs(ctx context.Context, p Principal, requestedOrgID string) ([]sqlc.Organization, error) {
	switch {
	case p.Role.IsClinic():
		org, err := s.store.GetOrganizationByID(ctx, p.OrganizationID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, ErrUnauthorized
			}
			return nil, fmt.Errorf("lookup own organization: %w", err)
		}
		return []sqlc.Organization{org}, nil
	case p.Role == RoleTopMDTeam:
		if trimmed := strings.TrimSpace(requestedOrgID); trimmed != "" {
			org, err := s.store.GetOrganizationByID(ctx, trimmed)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return nil, ErrNotFound
				}
				return nil, fmt.Errorf("lookup organization: %w", err)
			}
			return []sqlc.Organization{org}, nil
		}
		orgs, err := s.store.ListOrganizations(ctx)
		if err != nil {
			return nil, fmt.Errorf("list organizations for projects: %w", err)
		}
		return orgs, nil
	default:
		return nil, ErrForbidden
	}
}

func (s *ProjectService) locateProject(ctx context.Context, p Principal, projectID pgtype.UUID, requestedOrgID string) (sqlc.GetProjectWithCountsByIDRow, sqlc.Organization, error) {
	taskScopes, err := projectCounterTaskScopes(p.Role)
	if err != nil {
		return sqlc.GetProjectWithCountsByIDRow{}, sqlc.Organization{}, err
	}
	orgs, err := s.visibleProjectOrgs(ctx, p, requestedOrgID)
	if err != nil {
		return sqlc.GetProjectWithCountsByIDRow{}, sqlc.Organization{}, err
	}
	for _, org := range orgs {
		row, err := s.store.GetProjectWithCountsByID(ctx, sqlc.GetProjectWithCountsByIDParams{
			ID:             projectID,
			OrganizationID: org.ID,
			TaskScopes:     taskScopes,
		})
		if err == nil {
			return row, org, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return sqlc.GetProjectWithCountsByIDRow{}, sqlc.Organization{}, fmt.Errorf("get project: %w", err)
		}
	}
	return sqlc.GetProjectWithCountsByIDRow{}, sqlc.Organization{}, ErrNotFound
}

func (s *ProjectService) reloadProject(ctx context.Context, projectID pgtype.UUID, org sqlc.Organization) (ProjectDTO, error) {
	row, err := s.store.GetProjectWithCountsByID(ctx, sqlc.GetProjectWithCountsByIDParams{
		ID:             projectID,
		OrganizationID: org.ID,
		TaskScopes:     []string{TaskScopeClinic, TaskScopeInternal},
	})
	if err != nil {
		return ProjectDTO{}, fmt.Errorf("reload project: %w", err)
	}
	return projectRowToDTO(row, org.Name), nil
}

func validateProjectFields(name, channel, state string, tags []string, currentStatus, nextStep string) ([]string, error) {
	if name == "" {
		return nil, fmt.Errorf("%w: name is required", ErrBadRequest)
	}
	if utf8.RuneCountInString(name) > maxProjectNameLength {
		return nil, fmt.Errorf("%w: name is too long", ErrBadRequest)
	}
	if !IsValidProjectChannel(channel) {
		return nil, fmt.Errorf("%w: invalid channel", ErrBadRequest)
	}
	if !IsValidProjectState(state) {
		return nil, fmt.Errorf("%w: invalid state", ErrBadRequest)
	}
	if utf8.RuneCountInString(currentStatus) > maxProjectTextLength || utf8.RuneCountInString(nextStep) > maxProjectTextLength {
		return nil, fmt.Errorf("%w: text field is too long", ErrBadRequest)
	}
	cleaned := make([]string, 0, len(tags))
	seen := make(map[string]struct{}, len(tags))
	for _, tag := range tags {
		t := strings.TrimSpace(tag)
		if t == "" {
			continue
		}
		if utf8.RuneCountInString(t) > maxProjectTagLength {
			return nil, fmt.Errorf("%w: tag is too long", ErrBadRequest)
		}
		if _, dup := seen[t]; dup {
			continue
		}
		seen[t] = struct{}{}
		cleaned = append(cleaned, t)
	}
	if len(cleaned) > maxProjectTags {
		return nil, fmt.Errorf("%w: too many tags", ErrBadRequest)
	}
	return cleaned, nil
}

func projectRowToDTO(r sqlc.GetProjectWithCountsByIDRow, orgName string) ProjectDTO {
	tags := r.Tags
	if tags == nil {
		tags = []string{}
	}
	return ProjectDTO{
		ID:               FormatUUID(r.ID),
		OrganizationID:   r.OrganizationID,
		OrganizationName: orgName,
		Name:             r.Name,
		Channel:          r.Channel,
		State:            r.State,
		Tags:             tags,
		CurrentStatus:    r.CurrentStatus,
		NextStep:         r.NextStep,
		LeadsCount:       int(r.LeadsCount),
		ActiveLeadsCount: int(r.ActiveLeadsCount),
		OpenTasksCount:   int(r.OpenTasksCount),
		CreatedAt:        r.CreatedAt.Time.UTC(),
	}
}
