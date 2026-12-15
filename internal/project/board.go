package project

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
)

// Board (FR-409, ADR 0020): columns are work item statuses in order, each
// with a category (todo, in_progress, done) and an optional WIP limit. A
// project without its own columns uses defaultColumns. Cards are the
// stories, tasks and bugs of the active sprint (Scrum) or, with no active
// sprint, of every open sprint and the backlog (Kanban). Moving a card is a
// status change on the work item. WIP limits warn; they do not block.

// BoardColumn is one column of a project's board.
type BoardColumn struct {
	Status   string `json:"status"`
	Name     string `json:"name"`
	Category string `json:"category"` // todo, in_progress, done
	WIPLimit *int   `json:"wip_limit"`
	// Count and OverWIP are filled on the board, not on column settings.
	Count   int  `json:"count"`
	OverWIP bool `json:"over_wip"`
}

// BoardCard is a work item on the board; Column is the status of the
// column it shows in (the first column for a status without a column).
type BoardCard struct {
	BacklogItem
	Column string `json:"column"`
}

// Board is a project's board for one scope.
type Board struct {
	ProjectKey string        `json:"project_key"`
	Mode       string        `json:"mode"`   // scrum (a sprint) or kanban
	Sprint     *Sprint       `json:"sprint"` // scrum only
	Custom     bool          `json:"custom"` // the project has its own columns
	Columns    []BoardColumn `json:"columns"`
	Cards      []BoardCard   `json:"cards"`
}

var defaultColumns = []BoardColumn{
	{Status: "todo", Name: "Yapılacak", Category: "todo"},
	{Status: "in_progress", Name: "Devam ediyor", Category: "in_progress"},
	{Status: "review", Name: "İncelemede", Category: "in_progress"},
	{Status: "done", Name: "Tamamlandı", Category: "done"},
}

// kanbanDoneDays: how long finished cards stay on a Kanban board.
const kanbanDoneDays = 14

var columnCategories = map[string]bool{"todo": true, "in_progress": true, "done": true}

// boardColumns returns the project's columns in order, or the defaults.
func boardColumns(ctx context.Context, tx pgx.Tx, projectID string) ([]BoardColumn, error) {
	cols, err := storedColumns(ctx, tx, projectID)
	if err != nil || len(cols) > 0 {
		return cols, err
	}
	return append([]BoardColumn(nil), defaultColumns...), nil
}

func storedColumns(ctx context.Context, tx pgx.Tx, projectID string) ([]BoardColumn, error) {
	rows, err := tx.Query(ctx, `SELECT status, name, category, wip_limit FROM board_column
		WHERE project_id = $1 ORDER BY position, status`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BoardColumn
	for rows.Next() {
		var c BoardColumn
		if err := rows.Scan(&c.Status, &c.Name, &c.Category, &c.WIPLimit); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// placeCards puts each card in its status's column (else the first one)
// and counts the columns against their WIP limits.
func placeCards(cols []BoardColumn, items []BacklogItem) []BoardCard {
	idx := make(map[string]int, len(cols))
	for i, c := range cols {
		idx[c.Status] = i
	}
	cards := make([]BoardCard, 0, len(items))
	for _, it := range items {
		i, ok := idx[it.Status]
		if !ok {
			i = 0
		}
		cols[i].Count++
		cards = append(cards, BoardCard{BacklogItem: it, Column: cols[i].Status})
	}
	for i := range cols {
		c := &cols[i]
		c.OverWIP = c.WIPLimit != nil && c.Category != "done" && c.Count > *c.WIPLimit
	}
	return cards
}

// ProjectBoard returns the board of a sprint (sprintID), of the active
// sprint (sprintID "") or, without one, of every open item (Kanban).
func (s *Service) ProjectBoard(ctx context.Context, a Actor, projectKey, sprintID string) (Board, error) {
	var out Board
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, projectKey, AccessRead)
		if err != nil {
			return err
		}
		stored, err := storedColumns(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		cols := stored
		if len(cols) == 0 {
			cols = append([]BoardColumn(nil), defaultColumns...)
		}
		out = Board{ProjectKey: p.Key, Mode: "kanban", Custom: len(stored) > 0, Columns: cols}
		if sprintID == "" {
			err := tx.QueryRow(ctx, `SELECT id FROM sprint WHERE project_id = $1 AND state = 'active'`, p.ID).Scan(&sprintID)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		if sprintID != "" {
			sp, spProject, err := getSprint(ctx, tx, sprintID, false)
			if err != nil || spProject != p.ID {
				return apperr.NotFound("sprint")
			}
			out.Mode, out.Sprint = "scrum", &sp
		}
		done := map[string]bool{}
		for _, c := range cols {
			if c.Category == "done" {
				done[c.Status] = true
			}
		}
		all, err := loadBacklog(ctx, tx, p.ID, done)
		if err != nil {
			return err
		}
		closed := map[string]bool{}
		if out.Sprint == nil {
			rows, err := tx.Query(ctx, `SELECT id FROM sprint WHERE project_id = $1 AND state = 'closed'`, p.ID)
			if err != nil {
				return err
			}
			for rows.Next() {
				var id string
				if err := rows.Scan(&id); err != nil {
					rows.Close()
					return err
				}
				closed[id] = true
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
		}
		kanbanDoneSince := time.Now().AddDate(0, 0, -kanbanDoneDays)
		var items []BacklogItem
		for _, it := range all {
			switch {
			case out.Sprint != nil:
				if it.SprintID != nil && *it.SprintID == out.Sprint.ID {
					items = append(items, it)
				}
			case it.SprintID != nil && closed[*it.SprintID]:
			case it.Done && it.UpdatedAt.Before(kanbanDoneSince):
				// Kanban shows recently finished work only.
			default:
				items = append(items, it)
			}
		}
		out.Cards = placeCards(out.Columns, items)
		return nil
	})
	return out, err
}

// SetBoardColumns replaces a project's columns (project managers). Statuses
// must be distinct and at least one column must be done. Items whose status
// loses its column show in the first column until moved.
func (s *Service) SetBoardColumns(ctx context.Context, a Actor, projectKey string, cols []BoardColumn) ([]BoardColumn, error) {
	if len(cols) == 0 || len(cols) > 12 {
		return nil, apperr.Invalid("columns", "between 1 and 12 columns")
	}
	seen := map[string]bool{}
	hasDone := false
	for i := range cols {
		c := &cols[i]
		c.Name = trimmed(c.Name)
		switch {
		case !statusRe.MatchString(c.Status):
			return nil, apperr.Invalid("status", "lowercase identifier, at most 40 characters")
		case seen[c.Status]:
			return nil, apperr.Invalid("status", "each column needs its own status")
		case c.Name == "" || len([]rune(c.Name)) > 60:
			return nil, apperr.Invalid("name", "required, at most 60 characters")
		case !columnCategories[c.Category]:
			return nil, apperr.Invalid("category", "todo, in_progress or done")
		case c.WIPLimit != nil && (*c.WIPLimit < 1 || *c.WIPLimit > 999):
			return nil, apperr.Invalid("wip_limit", "between 1 and 999, or null")
		}
		seen[c.Status] = true
		hasDone = hasDone || c.Category == "done"
		c.Count, c.OverWIP = 0, false
	}
	if !hasDone {
		return nil, apperr.Invalid("category", "at least one column must be done")
	}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, projectKey, AccessManage)
		if err != nil {
			return err
		}
		if err := writableProject(ctx, tx, p.ID); err != nil {
			return err
		}
		before, err := boardColumns(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM board_column WHERE project_id = $1`, p.ID); err != nil {
			return err
		}
		for i, c := range cols {
			if _, err := tx.Exec(ctx, `INSERT INTO board_column (tenant_id, project_id, status, name, category, position, wip_limit)
				VALUES (app.current_tenant(), $1, $2, $3, $4, $5, $6)`, p.ID, c.Status, c.Name, c.Category, i, c.WIPLimit); err != nil {
				return mapDBError(err)
			}
		}
		return audit(ctx, tx, a, "board", p.ID, "update", before, cols)
	})
	if err != nil {
		return nil, err
	}
	return cols, nil
}
