package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
)

const (
	TaskScopeClinic   = "clinic"
	TaskScopeInternal = "internal"
)

// TaskStore is the minimal sqlc persistence contract required by TaskService.
type TaskStore interface {
	ListOrganizations(ctx context.Context) ([]sqlc.Organization, error)
	ListTasksByOrgAndScope(ctx context.Context, arg sqlc.ListTasksByOrgAndScopeParams) ([]sqlc.Task, error)
	GetTaskByIDAndScope(ctx context.Context, arg sqlc.GetTaskByIDAndScopeParams) (sqlc.Task, error)
}

// TaskDTO is the API representation of a task.
type TaskDTO struct {
	ID             string     `json:"id"`
	OrganizationID string     `json:"organization_id"`
	ProjectID      string     `json:"project_id,omitempty"`
	LeadID         string     `json:"lead_id,omitempty"`
	Scope          string     `json:"scope"`
	Title          string     `json:"title"`
	AssigneeID     string     `json:"assignee_id,omitempty"`
	AssigneeLabel  string     `json:"assignee_label"`
	DueAt          *time.Time `json:"due_at,omitempty"`
	IsDone         bool       `json:"is_done"`
	CreatedAt      time.Time  `json:"created_at"`
}

// TaskService enforces strict tenant isolation and scope separation (clinic vs internal).
type TaskService struct {
	store TaskStore
}

// NewTaskService creates a TaskService.
func NewTaskService(store TaskStore) *TaskService {
	return &TaskService{store: store}
}

// ListTasks returns tasks visible to principal:
// - clinic_operator / clinic_admin: strictly their own organization_id and scope = 'clinic'.
// - topmd_team: internal tasks (scope = 'internal'), optionally narrowed by requestedOrgID.
// - topmd_support: forbidden.
func (s *TaskService) ListTasks(ctx context.Context, p Principal, requestedOrgID string) ([]TaskDTO, error) {
	if s.store == nil {
		return nil, ErrUnauthorized
	}

	switch p.Role {
	case RoleClinicOperator, RoleClinicAdmin:
		rows, err := s.store.ListTasksByOrgAndScope(ctx, sqlc.ListTasksByOrgAndScopeParams{
			OrganizationID: p.OrganizationID,
			Scope:          TaskScopeClinic,
		})
		if err != nil {
			return nil, fmt.Errorf("list clinic tasks: %w", err)
		}
		return toTaskDTOs(rows), nil

	case RoleTopMDTeam:
		trimmedOrg := strings.TrimSpace(requestedOrgID)
		if trimmedOrg != "" {
			rows, err := s.store.ListTasksByOrgAndScope(ctx, sqlc.ListTasksByOrgAndScopeParams{
				OrganizationID: trimmedOrg,
				Scope:          TaskScopeInternal,
			})
			if err != nil {
				return nil, fmt.Errorf("list internal tasks for org %s: %w", trimmedOrg, err)
			}
			return toTaskDTOs(rows), nil
		}

		orgs, err := s.store.ListOrganizations(ctx)
		if err != nil {
			return nil, fmt.Errorf("list organizations for internal tasks: %w", err)
		}
		out := make([]TaskDTO, 0)
		for _, org := range orgs {
			rows, err := s.store.ListTasksByOrgAndScope(ctx, sqlc.ListTasksByOrgAndScopeParams{
				OrganizationID: org.ID,
				Scope:          TaskScopeInternal,
			})
			if err != nil {
				return nil, fmt.Errorf("list internal tasks for org %s: %w", org.ID, err)
			}
			out = append(out, toTaskDTOs(rows)...)
		}
		return out, nil

	default:
		return nil, ErrForbidden
	}
}

// GetTask returns a single task visible to principal.
// Clinic users never receive tasks from another clinic or tasks with scope = 'internal' (returns ErrNotFound).
func (s *TaskService) GetTask(ctx context.Context, p Principal, taskID pgtype.UUID, requestedOrgID string) (TaskDTO, error) {
	if s.store == nil {
		return TaskDTO{}, ErrUnauthorized
	}

	switch p.Role {
	case RoleClinicOperator, RoleClinicAdmin:
		row, err := s.store.GetTaskByIDAndScope(ctx, sqlc.GetTaskByIDAndScopeParams{
			ID:             taskID,
			OrganizationID: p.OrganizationID,
			Scope:          TaskScopeClinic,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return TaskDTO{}, ErrNotFound
			}
			return TaskDTO{}, fmt.Errorf("get clinic task: %w", err)
		}
		return toTaskDTO(row), nil

	case RoleTopMDTeam:
		trimmedOrg := strings.TrimSpace(requestedOrgID)
		if trimmedOrg != "" {
			row, err := s.store.GetTaskByIDAndScope(ctx, sqlc.GetTaskByIDAndScopeParams{
				ID:             taskID,
				OrganizationID: trimmedOrg,
				Scope:          TaskScopeInternal,
			})
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return TaskDTO{}, ErrNotFound
				}
				return TaskDTO{}, fmt.Errorf("get internal task: %w", err)
			}
			return toTaskDTO(row), nil
		}

		orgs, err := s.store.ListOrganizations(ctx)
		if err != nil {
			return TaskDTO{}, fmt.Errorf("list organizations for internal task lookup: %w", err)
		}
		for _, org := range orgs {
			row, err := s.store.GetTaskByIDAndScope(ctx, sqlc.GetTaskByIDAndScopeParams{
				ID:             taskID,
				OrganizationID: org.ID,
				Scope:          TaskScopeInternal,
			})
			if err == nil {
				return toTaskDTO(row), nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return TaskDTO{}, fmt.Errorf("get internal task: %w", err)
			}
		}
		return TaskDTO{}, ErrNotFound

	default:
		return TaskDTO{}, ErrForbidden
	}
}

func toTaskDTOs(rows []sqlc.Task) []TaskDTO {
	out := make([]TaskDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, toTaskDTO(r))
	}
	return out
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
