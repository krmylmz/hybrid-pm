package project

import (
	"context"
	"time"
)

// Project status report (FR-802, ADR 0038): one row per project the caller
// can see, built from each project's dashboard (ADR 0026) so the figures
// match the "Özet" tab: leaf progress, late / at-risk counts, budget totals
// in the project currency and the next open milestone.

const maxStatusProjects = 100

type ProjectStatusRow struct {
	Project       Project           `json:"project"`
	Currency      string            `json:"currency"`
	Progress      DashboardProgress `json:"progress"`
	LateCount     int               `json:"late_count"`
	AtRisk        int               `json:"at_risk_count"`
	Budget        *BudgetFigures    `json:"budget"`
	NextMilestone *DashboardItem    `json:"next_milestone"`
	OpenHelp      int               `json:"open_help_requests"`
}

type ProjectStatusReport struct {
	Today     string             `json:"today"`
	Projects  []ProjectStatusRow `json:"projects"`
	Truncated bool               `json:"truncated"`
}

// ProjectStatusReportOf builds the report; portfolio narrows it to the
// projects of one portfolio (not its sub-portfolios).
func (s *Service) ProjectStatusReportOf(ctx context.Context, a Actor, portfolio, today string) (ProjectStatusReport, error) {
	if today == "" {
		today = time.Now().UTC().Format(time.DateOnly)
	} else if err := checkDate("today", &today); err != nil {
		return ProjectStatusReport{}, err
	}
	out := ProjectStatusReport{Today: today, Projects: []ProjectStatusRow{}}
	ps, err := s.ListProjects(ctx, a, false)
	if err != nil {
		return out, err
	}
	help, err := s.openHelpCounts(ctx, a)
	if err != nil {
		return out, err
	}
	for _, p := range ps {
		if portfolio != "" && (p.PortfolioID == nil || *p.PortfolioID != portfolio) {
			continue
		}
		if len(out.Projects) == maxStatusProjects {
			out.Truncated = true
			break
		}
		d, err := s.ProjectDashboardOf(ctx, a, p.Key, today)
		if err != nil {
			return out, err
		}
		row := ProjectStatusRow{Project: d.Project, Currency: d.Currency, Progress: d.Progress, LateCount: d.LateCount,
			AtRisk: d.AtRisk, Budget: d.Budget, OpenHelp: help[p.ID]}
		for i := range d.Milestones {
			if m := d.Milestones[i]; !m.Done && m.Due != nil {
				if row.NextMilestone == nil || *m.Due < *row.NextMilestone.Due {
					row.NextMilestone = &d.Milestones[i]
				}
			}
		}
		out.Projects = append(out.Projects, row)
	}
	return out, nil
}
