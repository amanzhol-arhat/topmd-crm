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
	TaskScopeClinic   = "clinic"
	TaskScopeInternal = "internal"
)

// MaxTaskTitleLength bounds task titles (in runes).
const MaxTaskTitleLength = 300

// TaskStore is the minimal sqlc persistence contract required by TaskService.
type TaskStore interface {
	ListOrganizations(ctx context.Context) ([]sqlc.Organization, error)
	GetOrganizationByID(ctx context.Context, id string) (sqlc.Organization, error)
	GetUserByID(ctx context.Context, arg sqlc.GetUserByIDParams) (sqlc.User, error)
	GetProjectByID(ctx context.Context, arg sqlc.GetProjectByIDParams) (sqlc.Project, error)
	GetLeadByID(ctx context.Context, arg sqlc.GetLeadByIDParams) (sqlc.Lead, error)
	ListTasksWithRefsByOrgAndScopes(ctx context.Context, arg sqlc.ListTasksWithRefsByOrgAndScopesParams) ([]sqlc.ListTasksWithRefsByOrgAndScopesRow, error)
	GetTaskWithRefsByIDAndScopes(ctx context.Context, arg sqlc.GetTaskWithRefsByIDAndScopesParams) (sqlc.GetTaskWithRefsByIDAndScopesRow, error)
	CreateTask(ctx context.Context, arg sqlc.CreateTaskParams) (sqlc.Task, error)
	UpdateTaskInScopes(ctx context.Context, arg sqlc.UpdateTaskInScopesParams) (sqlc.Task, error)
	ToggleTaskDoneInScopes(ctx context.Context, arg sqlc.ToggleTaskDoneInScopesParams) (sqlc.Task, error)
	DeleteTaskInScopes(ctx context.Context, arg sqlc.DeleteTaskInScopesParams) (int64, error)
}

// TaskDTO is the API representation of a task.
type TaskDTO struct {
	ID             string     `json:"id"`
	OrganizationID string     `json:"organization_id"`
	ProjectID      string     `json:"project_id,omitempty"`
	ProjectName    string     `json:"project_name,omitempty"`
	LeadID         string     `json:"lead_id,omitempty"`
	LeadCode       string     `json:"lead_code,omitempty"`
	Scope          string     `json:"scope"`
	Title          string     `json:"title"`
	AssigneeID     string     `json:"assignee_id,omitempty"`
	AssigneeLabel  string     `json:"assignee_label"`
	DueAt          *time.Time `json:"due_at,omitempty"`
	IsDone         bool       `json:"is_done"`
	CreatedAt      time.Time  `json:"created_at"`
}

// CreateTaskInput is the validated payload of POST /api/tasks.
type CreateTaskInput struct {
	// OrganizationID is honoured only for topmd_team; clinic roles always use their own organization.
	OrganizationID string
	Scope          string
	Title          string
	ProjectID      string
	LeadID         string
	AssigneeID     string
	AssigneeLabel  string
	DueAt          *time.Time
}

// UpdateTaskInput is the partial payload of PATCH /api/tasks/{id}. Nil fields are left unchanged.
type UpdateTaskInput struct {
	Title         *string
	ProjectID     *string // "" detaches the project
	AssigneeID    *string // "" clears the assignee
	AssigneeLabel *string
	DueAt         *time.Time
	ClearDueAt    bool
	IsDone        *bool
}

// TaskService enforces strict tenant isolation and scope separation (clinic vs internal).
//
// Visibility rules:
//   - clinic_operator / clinic_admin: strictly their own organization_id and scope = 'clinic'.
//   - topmd_team: only scope = 'internal', in every organization (optionally narrowed by ?organization_id).
//     Clinic workload is exposed to the team only as counters in «Проекты» and «Аналитика».
//   - topmd_support: forbidden.
type TaskService struct {
	store TaskStore
}

// NewTaskService creates a TaskService.
func NewTaskService(store TaskStore) *TaskService {
	return &TaskService{store: store}
}

// IsValidTaskScope reports whether scope is clinic or internal.
func IsValidTaskScope(scope string) bool {
	return scope == TaskScopeClinic || scope == TaskScopeInternal
}

// visibleTaskScopes returns the task scopes a role may read and mutate.
func visibleTaskScopes(role Role) ([]string, error) {
	switch {
	case role.IsClinic():
		return []string{TaskScopeClinic}, nil
	case role == RoleTopMDTeam:
		return []string{TaskScopeInternal}, nil
	default:
		return nil, ErrForbidden
	}
}

// visibleTaskOrgs returns the organizations whose tasks principal may access.
func (s *TaskService) visibleTaskOrgs(ctx context.Context, p Principal, requestedOrgID string) ([]string, error) {
	switch {
	case p.Role.IsClinic():
		return []string{p.OrganizationID}, nil
	case p.Role == RoleTopMDTeam:
		if trimmed := strings.TrimSpace(requestedOrgID); trimmed != "" {
			return []string{trimmed}, nil
		}
		orgs, err := s.store.ListOrganizations(ctx)
		if err != nil {
			return nil, fmt.Errorf("list organizations for tasks: %w", err)
		}
		out := make([]string, 0, len(orgs))
		for _, org := range orgs {
			out = append(out, org.ID)
		}
		return out, nil
	default:
		return nil, ErrForbidden
	}
}

// ListTasks returns tasks visible to principal.
func (s *TaskService) ListTasks(ctx context.Context, p Principal, requestedOrgID string) ([]TaskDTO, error) {
	if s.store == nil {
		return nil, ErrUnauthorized
	}
	scopes, err := visibleTaskScopes(p.Role)
	if err != nil {
		return nil, err
	}
	orgIDs, err := s.visibleTaskOrgs(ctx, p, requestedOrgID)
	if err != nil {
		return nil, err
	}

	out := make([]TaskDTO, 0)
	for _, orgID := range orgIDs {
		rows, err := s.store.ListTasksWithRefsByOrgAndScopes(ctx, sqlc.ListTasksWithRefsByOrgAndScopesParams{
			OrganizationID: orgID,
			Scopes:         scopes,
		})
		if err != nil {
			return nil, fmt.Errorf("list tasks for org %s: %w", orgID, err)
		}
		for _, r := range rows {
			out = append(out, taskRefsRowToDTO(sqlc.GetTaskWithRefsByIDAndScopesRow(r)))
		}
	}
	return out, nil
}

// GetTask returns a single task visible to principal.
// Clinic users never receive tasks from another clinic or tasks with scope = 'internal' (returns ErrNotFound).
func (s *TaskService) GetTask(ctx context.Context, p Principal, taskID pgtype.UUID, requestedOrgID string) (TaskDTO, error) {
	if s.store == nil {
		return TaskDTO{}, ErrUnauthorized
	}
	row, _, err := s.locateTask(ctx, p, taskID, requestedOrgID)
	if err != nil {
		return TaskDTO{}, err
	}
	return taskRefsRowToDTO(row), nil
}

// CreateTask creates a task in the principal's visibility boundary.
func (s *TaskService) CreateTask(ctx context.Context, p Principal, input CreateTaskInput) (TaskDTO, error) {
	if s.store == nil {
		return TaskDTO{}, ErrUnauthorized
	}
	scopes, err := visibleTaskScopes(p.Role)
	if err != nil {
		return TaskDTO{}, err
	}

	title, err := normalizeTaskTitle(input.Title)
	if err != nil {
		return TaskDTO{}, err
	}

	scope := strings.ToLower(strings.TrimSpace(input.Scope))
	orgID := p.OrganizationID
	switch {
	case p.Role.IsClinic():
		if scope == "" {
			scope = TaskScopeClinic
		}
		if scope != TaskScopeClinic {
			return TaskDTO{}, fmt.Errorf("%w: clinic roles may only create scope = 'clinic' tasks", ErrForbidden)
		}
	case p.Role == RoleTopMDTeam:
		if scope == "" {
			scope = TaskScopeInternal
		}
		if !IsValidTaskScope(scope) {
			return TaskDTO{}, fmt.Errorf("%w: invalid scope", ErrBadRequest)
		}
		if scope != TaskScopeInternal {
			return TaskDTO{}, fmt.Errorf("%w: topmd_team may only create scope = 'internal' tasks", ErrForbidden)
		}
		if requested := strings.TrimSpace(input.OrganizationID); requested != "" {
			if _, err := s.store.GetOrganizationByID(ctx, requested); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return TaskDTO{}, fmt.Errorf("%w: unknown organization", ErrBadRequest)
				}
				return TaskDTO{}, fmt.Errorf("lookup organization: %w", err)
			}
			orgID = requested
		}
	}

	projectID, err := s.resolveTaskProject(ctx, orgID, input.ProjectID)
	if err != nil {
		return TaskDTO{}, err
	}

	var leadID pgtype.UUID
	if raw := strings.TrimSpace(input.LeadID); raw != "" {
		if !p.Role.IsClinic() {
			// topmd_team has no access to patient leads.
			return TaskDTO{}, fmt.Errorf("%w: lead binding is available to clinic roles only", ErrForbidden)
		}
		parsed, err := ParseUUID(raw)
		if err != nil {
			return TaskDTO{}, err
		}
		if _, err := s.store.GetLeadByID(ctx, sqlc.GetLeadByIDParams{ID: parsed, OrganizationID: orgID}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return TaskDTO{}, fmt.Errorf("%w: lead not found in organization", ErrBadRequest)
			}
			return TaskDTO{}, fmt.Errorf("lookup lead: %w", err)
		}
		leadID = parsed
	}

	assigneeID, assigneeLabel, err := s.resolveTaskAssignee(ctx, p, orgID, input.AssigneeID, input.AssigneeLabel, true)
	if err != nil {
		return TaskDTO{}, err
	}

	created, err := s.store.CreateTask(ctx, sqlc.CreateTaskParams{
		OrganizationID: orgID,
		ProjectID:      projectID,
		LeadID:         leadID,
		Scope:          scope,
		Title:          title,
		AssigneeID:     assigneeID,
		AssigneeLabel:  assigneeLabel,
		DueAt:          toTimestamptz(input.DueAt),
		IsDone:         false,
	})
	if err != nil {
		return TaskDTO{}, fmt.Errorf("create task: %w", err)
	}

	return s.reloadTask(ctx, created, scopes)
}

// UpdateTask applies a partial update. Scope, organization and lead binding are immutable.
func (s *TaskService) UpdateTask(ctx context.Context, p Principal, taskID pgtype.UUID, requestedOrgID string, input UpdateTaskInput) (TaskDTO, error) {
	if s.store == nil {
		return TaskDTO{}, ErrUnauthorized
	}
	current, scopes, err := s.locateTask(ctx, p, taskID, requestedOrgID)
	if err != nil {
		return TaskDTO{}, err
	}

	params := sqlc.UpdateTaskInScopesParams{
		ID:             current.ID,
		OrganizationID: current.OrganizationID,
		Scopes:         scopes,
		Title:          current.Title,
		ProjectID:      current.ProjectID,
		AssigneeID:     current.AssigneeID,
		AssigneeLabel:  current.AssigneeLabel,
		DueAt:          current.DueAt,
		IsDone:         current.IsDone,
	}

	if input.Title != nil {
		title, err := normalizeTaskTitle(*input.Title)
		if err != nil {
			return TaskDTO{}, err
		}
		params.Title = title
	}
	if input.ProjectID != nil {
		projectID, err := s.resolveTaskProject(ctx, current.OrganizationID, *input.ProjectID)
		if err != nil {
			return TaskDTO{}, err
		}
		params.ProjectID = projectID
	}
	if input.AssigneeID != nil || input.AssigneeLabel != nil {
		rawID, rawLabel := "", ""
		if input.AssigneeID != nil {
			rawID = *input.AssigneeID
		}
		if input.AssigneeLabel != nil {
			rawLabel = *input.AssigneeLabel
		}
		assigneeID, assigneeLabel, err := s.resolveTaskAssignee(ctx, p, current.OrganizationID, rawID, rawLabel, false)
		if err != nil {
			return TaskDTO{}, err
		}
		params.AssigneeID = assigneeID
		params.AssigneeLabel = assigneeLabel
	}
	if input.ClearDueAt {
		params.DueAt = pgtype.Timestamptz{}
	} else if input.DueAt != nil {
		params.DueAt = toTimestamptz(input.DueAt)
	}
	if input.IsDone != nil {
		params.IsDone = *input.IsDone
	}

	updated, err := s.store.UpdateTaskInScopes(ctx, params)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return TaskDTO{}, ErrNotFound
		}
		return TaskDTO{}, fmt.Errorf("update task: %w", err)
	}
	return s.reloadTask(ctx, updated, scopes)
}

// ToggleTask flips is_done for a visible task.
func (s *TaskService) ToggleTask(ctx context.Context, p Principal, taskID pgtype.UUID, requestedOrgID string) (TaskDTO, error) {
	if s.store == nil {
		return TaskDTO{}, ErrUnauthorized
	}
	current, scopes, err := s.locateTask(ctx, p, taskID, requestedOrgID)
	if err != nil {
		return TaskDTO{}, err
	}
	toggled, err := s.store.ToggleTaskDoneInScopes(ctx, sqlc.ToggleTaskDoneInScopesParams{
		ID:             current.ID,
		OrganizationID: current.OrganizationID,
		Scopes:         scopes,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return TaskDTO{}, ErrNotFound
		}
		return TaskDTO{}, fmt.Errorf("toggle task: %w", err)
	}
	return s.reloadTask(ctx, toggled, scopes)
}

// DeleteTask permanently deletes a visible task.
// Allowed for clinic_admin (any scope = 'clinic' task in own organization),
// clinic_operator (only their own assigned scope = 'clinic' task in own organization),
// and topmd_team (scope = 'internal'). topmd_support receives ErrForbidden.
func (s *TaskService) DeleteTask(ctx context.Context, p Principal, taskID pgtype.UUID, requestedOrgID string) error {
	if s.store == nil {
		return ErrUnauthorized
	}
	if p.Role != RoleClinicOperator && p.Role != RoleClinicAdmin && p.Role != RoleTopMDTeam {
		return ErrForbidden
	}
	current, scopes, err := s.locateTask(ctx, p, taskID, requestedOrgID)
	if err != nil {
		return err
	}
	if p.Role == RoleClinicOperator {
		if !current.AssigneeID.Valid || FormatUUID(current.AssigneeID) != FormatUUID(p.UserID) {
			return ErrForbidden
		}
	}
	affected, err := s.store.DeleteTaskInScopes(ctx, sqlc.DeleteTaskInScopesParams{
		ID:             current.ID,
		OrganizationID: current.OrganizationID,
		Scopes:         scopes,
	})
	if err != nil {
		return fmt.Errorf("delete task: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// locateTask finds a task within the principal's visible organizations and scopes.
func (s *TaskService) locateTask(ctx context.Context, p Principal, taskID pgtype.UUID, requestedOrgID string) (sqlc.GetTaskWithRefsByIDAndScopesRow, []string, error) {
	scopes, err := visibleTaskScopes(p.Role)
	if err != nil {
		return sqlc.GetTaskWithRefsByIDAndScopesRow{}, nil, err
	}
	orgIDs, err := s.visibleTaskOrgs(ctx, p, requestedOrgID)
	if err != nil {
		return sqlc.GetTaskWithRefsByIDAndScopesRow{}, nil, err
	}
	for _, orgID := range orgIDs {
		row, err := s.store.GetTaskWithRefsByIDAndScopes(ctx, sqlc.GetTaskWithRefsByIDAndScopesParams{
			ID:             taskID,
			OrganizationID: orgID,
			Scopes:         scopes,
		})
		if err == nil {
			return row, scopes, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return sqlc.GetTaskWithRefsByIDAndScopesRow{}, nil, fmt.Errorf("get task: %w", err)
		}
	}
	return sqlc.GetTaskWithRefsByIDAndScopesRow{}, nil, ErrNotFound
}

func (s *TaskService) reloadTask(ctx context.Context, t sqlc.Task, scopes []string) (TaskDTO, error) {
	row, err := s.store.GetTaskWithRefsByIDAndScopes(ctx, sqlc.GetTaskWithRefsByIDAndScopesParams{
		ID:             t.ID,
		OrganizationID: t.OrganizationID,
		Scopes:         scopes,
	})
	if err != nil {
		return TaskDTO{}, fmt.Errorf("reload task: %w", err)
	}
	return taskRefsRowToDTO(row), nil
}

func (s *TaskService) resolveTaskProject(ctx context.Context, orgID, raw string) (pgtype.UUID, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return pgtype.UUID{}, nil
	}
	projectID, err := ParseUUID(trimmed)
	if err != nil {
		return pgtype.UUID{}, err
	}
	if _, err := s.store.GetProjectByID(ctx, sqlc.GetProjectByIDParams{ID: projectID, OrganizationID: orgID}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return pgtype.UUID{}, fmt.Errorf("%w: project not found in organization", ErrBadRequest)
		}
		return pgtype.UUID{}, fmt.Errorf("lookup project: %w", err)
	}
	return projectID, nil
}

// resolveTaskAssignee validates assignee_id against the task organization (or, for topmd_team,
// the team's own organization) and derives assignee_label. When defaultToSelf is set and nothing
// was provided, the current user becomes the assignee.
func (s *TaskService) resolveTaskAssignee(ctx context.Context, p Principal, taskOrgID, rawID, rawLabel string, defaultToSelf bool) (pgtype.UUID, string, error) {
	label := strings.TrimSpace(rawLabel)
	if utf8.RuneCountInString(label) > 120 {
		return pgtype.UUID{}, "", fmt.Errorf("%w: assignee_label is too long", ErrBadRequest)
	}
	trimmedID := strings.TrimSpace(rawID)

	if trimmedID == "" {
		if label != "" || !defaultToSelf {
			return pgtype.UUID{}, label, nil
		}
		self, err := s.store.GetUserByID(ctx, sqlc.GetUserByIDParams{ID: p.UserID, OrganizationID: p.OrganizationID})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return pgtype.UUID{}, "", ErrUnauthorized
			}
			return pgtype.UUID{}, "", fmt.Errorf("lookup current user: %w", err)
		}
		return self.ID, self.FullName, nil
	}

	userID, err := ParseUUID(trimmedID)
	if err != nil {
		return pgtype.UUID{}, "", err
	}
	candidateOrgs := []string{taskOrgID}
	if p.Role == RoleTopMDTeam && p.OrganizationID != taskOrgID {
		candidateOrgs = append(candidateOrgs, p.OrganizationID)
	}
	for _, orgID := range candidateOrgs {
		user, err := s.store.GetUserByID(ctx, sqlc.GetUserByIDParams{ID: userID, OrganizationID: orgID})
		if err == nil {
			if !user.IsActive {
				return pgtype.UUID{}, "", fmt.Errorf("%w: assignee is inactive", ErrBadRequest)
			}
			if label == "" {
				label = user.FullName
			}
			return user.ID, label, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return pgtype.UUID{}, "", fmt.Errorf("lookup assignee: %w", err)
		}
	}
	return pgtype.UUID{}, "", fmt.Errorf("%w: assignee not found in organization", ErrBadRequest)
}

func normalizeTaskTitle(raw string) (string, error) {
	title := strings.TrimSpace(raw)
	if title == "" {
		return "", fmt.Errorf("%w: title is required", ErrBadRequest)
	}
	if utf8.RuneCountInString(title) > MaxTaskTitleLength {
		return "", fmt.Errorf("%w: title is too long", ErrBadRequest)
	}
	return title, nil
}

func toTimestamptz(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: t.UTC(), Valid: true}
}

func taskRefsRowToDTO(t sqlc.GetTaskWithRefsByIDAndScopesRow) TaskDTO {
	dto := TaskDTO{
		ID:             FormatUUID(t.ID),
		OrganizationID: t.OrganizationID,
		ProjectID:      FormatUUID(t.ProjectID),
		ProjectName:    t.ProjectName,
		LeadID:         FormatUUID(t.LeadID),
		LeadCode:       t.LeadCode,
		Scope:          t.Scope,
		Title:          t.Title,
		AssigneeID:     FormatUUID(t.AssigneeID),
		AssigneeLabel:  t.AssigneeLabel,
		IsDone:         t.IsDone,
		CreatedAt:      t.CreatedAt.Time.UTC(),
	}
	if t.DueAt.Valid {
		due := t.DueAt.Time.UTC()
		dto.DueAt = &due
	}
	return dto
}

func toTaskDTO(t sqlc.Task) TaskDTO {
	dto := TaskDTO{
		ID:             FormatUUID(t.ID),
		OrganizationID: t.OrganizationID,
		ProjectID:      FormatUUID(t.ProjectID),
		LeadID:         FormatUUID(t.LeadID),
		Scope:          t.Scope,
		Title:          t.Title,
		AssigneeID:     FormatUUID(t.AssigneeID),
		AssigneeLabel:  t.AssigneeLabel,
		IsDone:         t.IsDone,
		CreatedAt:      t.CreatedAt.Time.UTC(),
	}
	if t.DueAt.Valid {
		due := t.DueAt.Time.UTC()
		dto.DueAt = &due
	}
	return dto
}
