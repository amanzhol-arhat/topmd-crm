package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
)

// AnalyticsStore is the minimal sqlc persistence contract required by AnalyticsService.
type AnalyticsStore interface {
	ListOrganizations(ctx context.Context) ([]sqlc.Organization, error)
	GetOrganizationByID(ctx context.Context, id string) (sqlc.Organization, error)
	AnalyticsLeadsByStatus(ctx context.Context, organizationID string) ([]sqlc.AnalyticsLeadsByStatusRow, error)
	AnalyticsLeadsByChannel(ctx context.Context, organizationID string) ([]sqlc.AnalyticsLeadsByChannelRow, error)
	AnalyticsLeadsByType(ctx context.Context, arg sqlc.AnalyticsLeadsByTypeParams) (sqlc.AnalyticsLeadsByTypeRow, error)
}

// AnalyticsBucketDTO is one bar of a histogram («Заявки по этапам» / «Откуда приходят заявки»).
type AnalyticsBucketDTO struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	Count     int    `json:"count"`
	AmountKZT int64  `json:"amount_kzt"`
}

// AnalyticsSummaryDTO is returned by GET /api/analytics/summary. It contains only aggregates (no PII).
type AnalyticsSummaryDTO struct {
	OrganizationIDs       []string             `json:"organization_ids"`
	TotalLeads            int                  `json:"total_leads"`
	DoneCount             int                  `json:"done_count"`
	DonePercent           int                  `json:"done_percent"`
	NightCallbacks        int                  `json:"night_callbacks"`
	NightCallbacksWaiting int                  `json:"night_callbacks_waiting"`
	InWorkCount           int                  `json:"in_work_count"`
	InWorkAmountKZT       int64                `json:"in_work_amount_kzt"`
	ByStatus              []AnalyticsBucketDTO `json:"by_status"`
	ByChannel             []AnalyticsBucketDTO `json:"by_channel"`
	GeneratedAt           time.Time            `json:"generated_at"`
}

var (
	analyticsStatusOrder  = []string{LeadStatusNew, LeadStatusWork, LeadStatusCB, LeadStatusDone, LeadStatusNoCall, LeadStatusRef}
	analyticsChannelOrder = []string{LeadChannelVoice, LeadChannelWA, LeadChannelIG}
)

// AnalyticsService computes the «Аналитика» dashboard KPIs.
//
// Visibility rules:
//   - clinic_operator / clinic_admin: strictly their own organization.
//   - topmd_team: aggregate over every organization (optionally narrowed by ?organization_id).
//   - topmd_support: organizations with settings.support_access = true (aggregates contain no PII).
type AnalyticsService struct {
	store AnalyticsStore
	now   func() time.Time
}

// NewAnalyticsService creates an AnalyticsService.
func NewAnalyticsService(store AnalyticsStore) *AnalyticsService {
	return &AnalyticsService{store: store, now: time.Now}
}

// Summary returns KPI cards and histograms for the organizations visible to principal.
func (s *AnalyticsService) Summary(ctx context.Context, p Principal, requestedOrgID string) (AnalyticsSummaryDTO, error) {
	if s.store == nil {
		return AnalyticsSummaryDTO{}, ErrUnauthorized
	}
	orgIDs, err := s.visibleAnalyticsOrgs(ctx, p, requestedOrgID)
	if err != nil {
		return AnalyticsSummaryDTO{}, err
	}

	byStatus := make(map[string]AnalyticsBucketDTO, len(analyticsStatusOrder))
	byChannel := make(map[string]int, len(analyticsChannelOrder))
	summary := AnalyticsSummaryDTO{OrganizationIDs: orgIDs}

	for _, orgID := range orgIDs {
		statusRows, err := s.store.AnalyticsLeadsByStatus(ctx, orgID)
		if err != nil {
			return AnalyticsSummaryDTO{}, fmt.Errorf("analytics by status for org %s: %w", orgID, err)
		}
		for _, r := range statusRows {
			b := byStatus[r.Status]
			b.Count += int(r.LeadCount)
			b.AmountKZT += r.AmountKzt
			byStatus[r.Status] = b
		}

		channelRows, err := s.store.AnalyticsLeadsByChannel(ctx, orgID)
		if err != nil {
			return AnalyticsSummaryDTO{}, fmt.Errorf("analytics by channel for org %s: %w", orgID, err)
		}
		for _, r := range channelRows {
			byChannel[r.Channel] += int(r.LeadCount)
		}

		night, err := s.store.AnalyticsLeadsByType(ctx, sqlc.AnalyticsLeadsByTypeParams{
			OrganizationID: orgID,
			LeadType:       LeadTypeNightCallback,
		})
		if err != nil {
			return AnalyticsSummaryDTO{}, fmt.Errorf("analytics night callbacks for org %s: %w", orgID, err)
		}
		summary.NightCallbacks += int(night.TotalCount)
		summary.NightCallbacksWaiting += int(night.WaitingCount)
	}

	summary.ByStatus = make([]AnalyticsBucketDTO, 0, len(analyticsStatusOrder))
	for _, status := range analyticsStatusOrder {
		b := byStatus[status]
		b.Key = status
		b.Label = LeadStatusLabel(status)
		summary.ByStatus = append(summary.ByStatus, b)

		summary.TotalLeads += b.Count
		if status == LeadStatusDone {
			summary.DoneCount = b.Count
		}
		if IsActiveLeadStatus(status) {
			summary.InWorkCount += b.Count
			summary.InWorkAmountKZT += b.AmountKZT
		}
	}

	summary.ByChannel = make([]AnalyticsBucketDTO, 0, len(analyticsChannelOrder))
	for _, ch := range analyticsChannelOrder {
		summary.ByChannel = append(summary.ByChannel, AnalyticsBucketDTO{
			Key:   ch,
			Label: LeadChannelLabel(ch),
			Count: byChannel[ch],
		})
	}

	summary.DonePercent = roundedPercent(summary.DoneCount, summary.TotalLeads)
	summary.GeneratedAt = s.now().UTC()
	return summary, nil
}

func (s *AnalyticsService) visibleAnalyticsOrgs(ctx context.Context, p Principal, requestedOrgID string) ([]string, error) {
	trimmed := strings.TrimSpace(requestedOrgID)
	switch {
	case p.Role.IsClinic():
		return []string{p.OrganizationID}, nil

	case p.Role == RoleTopMDTeam:
		if trimmed != "" {
			org, err := s.store.GetOrganizationByID(ctx, trimmed)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return nil, ErrNotFound
				}
				return nil, fmt.Errorf("lookup organization: %w", err)
			}
			return []string{org.ID}, nil
		}
		orgs, err := s.store.ListOrganizations(ctx)
		if err != nil {
			return nil, fmt.Errorf("list organizations for analytics: %w", err)
		}
		out := make([]string, 0, len(orgs))
		for _, org := range orgs {
			out = append(out, org.ID)
		}
		return out, nil

	case p.Role == RoleTopMDSupport:
		if trimmed != "" {
			org, err := s.store.GetOrganizationByID(ctx, trimmed)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return nil, ErrNotFound
				}
				return nil, fmt.Errorf("lookup organization: %w", err)
			}
			if !ParseOrganizationSettings(org.Settings).SupportAccess {
				return nil, ErrSupportAccessDisabled
			}
			return []string{org.ID}, nil
		}
		orgs, err := s.store.ListOrganizations(ctx)
		if err != nil {
			return nil, fmt.Errorf("list organizations for analytics: %w", err)
		}
		out := make([]string, 0, len(orgs))
		for _, org := range orgs {
			if ParseOrganizationSettings(org.Settings).SupportAccess {
				out = append(out, org.ID)
			}
		}
		return out, nil

	default:
		return nil, ErrForbidden
	}
}

// LeadChannelLabel returns the Russian display label for a lead channel.
func LeadChannelLabel(channel string) string {
	switch channel {
	case LeadChannelVoice:
		return "Голос"
	case LeadChannelWA:
		return "WhatsApp"
	case LeadChannelIG:
		return "Instagram"
	default:
		return channel
	}
}

// roundedPercent returns round(part / total * 100) with half-up rounding (0 when total = 0).
func roundedPercent(part, total int) int {
	if total <= 0 || part <= 0 {
		return 0
	}
	return (200*part + total) / (2 * total)
}
