package project

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/perm"
)

// Raise your hand (ADR 0039): someone stuck on a work item asks for help.
// Active requests (open, in progress) form a pool that everyone who can
// see the project reads; anyone with write access takes one ("I'll help"),
// and the requester, the helper or a project manager closes it as resolved
// (with an optional note) or cancelled. The project's managers and the
// item's watchers are notified when a hand goes up; the requester when it
// is taken or resolved.

var helpUrgencies = map[string]bool{"normal": true, "high": true, "blocker": true}

type HelpRequest struct {
	ID            string     `json:"id"`
	ProjectKey    string     `json:"project_key"`
	ProjectName   string     `json:"project_name"`
	WorkItemID    string     `json:"work_item_id"`
	WorkItemKey   string     `json:"work_item_key"`
	WorkItemTitle string     `json:"work_item_title"`
	RequestedBy   string     `json:"requested_by"`
	Requester     string     `json:"requester"`
	Message       string     `json:"message"`
	Urgency       string     `json:"urgency"`
	Status        string     `json:"status"` // open, in_progress, resolved, cancelled
	HelperID      *string    `json:"helper_id"`
	Helper        *string    `json:"helper"`
	TakenAt       *time.Time `json:"taken_at"`
	ClosedBy      *string    `json:"closed_by"`
	ClosedAt      *time.Time `json:"closed_at"`
	Resolution    *string    `json:"resolution"`
	CreatedAt     time.Time  `json:"created_at"`
	Comments      int        `json:"comments"` // number of comments (ADR 0049)
	// What the caller may do with it.
	Mine     bool `json:"mine"` // raised by the caller
	CanTake  bool `json:"can_take"`
	CanClose bool `json:"can_close"`
}

type HelpRequestInput struct {
	Message string `json:"message"`
	Urgency string `json:"urgency"`
}

type HelpClose struct {
	Resolution string `json:"resolution"`
}

// HelpQuery filters the pool.
type HelpQuery struct {
	Status  string // active (default), closed, all
	Project string // project key
	Since   string // created on or after (YYYY-MM-DD)
	Item    string // work item id
	Mine    bool   // raised by or helped by the caller
}

const helpCols = `h.id, p.key, p.name, w.id, p.key || '-' || w.seq, w.title, h.requested_by, ru.display_name,
	h.message, h.urgency, h.status, h.helper_id, hu.display_name, h.taken_at, h.closed_by, h.closed_at, h.resolution, h.created_at,
	(SELECT count(*) FROM help_comment hc WHERE hc.help_request_id = h.id AND hc.deleted_at IS NULL), p.id`
const helpFrom = ` FROM help_request h JOIN project p ON p.id = h.project_id JOIN work_item w ON w.id = h.work_item_id
	JOIN app_user ru ON ru.id = h.requested_by LEFT JOIN app_user hu ON hu.id = h.helper_id`

func scanHelp(row pgx.Row) (HelpRequest, string, error) {
	var h HelpRequest
	var projectID string
	err := row.Scan(&h.ID, &h.ProjectKey, &h.ProjectName, &h.WorkItemID, &h.WorkItemKey, &h.WorkItemTitle, &h.RequestedBy, &h.Requester,
		&h.Message, &h.Urgency, &h.Status, &h.HelperID, &h.Helper, &h.TakenAt, &h.ClosedBy, &h.ClosedAt, &h.Resolution, &h.CreatedAt, &h.Comments, &projectID)
	return h, projectID, err
}

// permit fills CanTake / CanClose for the caller with access acc.
func (h *HelpRequest) permit(a Actor, acc Access) {
	active := h.Status == "open" || h.Status == "in_progress"
	h.Mine = h.RequestedBy == a.UserID
	h.CanTake = active && acc >= AccessWrite && h.RequestedBy != a.UserID && (h.HelperID == nil || *h.HelperID != a.UserID)
	h.CanClose = active && (h.RequestedBy == a.UserID || (h.HelperID != nil && *h.HelperID == a.UserID) || acc >= AccessManage)
}

func validHelpText(field, s string, required bool) (string, error) {
	s = strings.TrimSpace(s)
	if (required && s == "") || utf8.RuneCountInString(s) > 2000 {
		if required {
			return "", apperr.Invalid(field, "required, at most 2000 characters")
		}
		return "", apperr.Invalid(field, "at most 2000 characters")
	}
	return s, nil
}

// RaiseHand opens a help request on a work item.
func (s *Service) RaiseHand(ctx context.Context, a Actor, ref string, in HelpRequestInput) (HelpRequest, error) {
	msg, err := validHelpText("message", in.Message, true)
	if err != nil {
		return HelpRequest{}, err
	}
	if in.Urgency == "" {
		in.Urgency = "normal"
	}
	if !helpUrgencies[in.Urgency] {
		return HelpRequest{}, apperr.Invalid("urgency", "must be normal, high or blocker")
	}
	var out HelpRequest
	err = db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		w, err := itemFor(ctx, tx, a, ref, AccessWrite)
		if err != nil {
			return err
		}
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO help_request (tenant_id, project_id, work_item_id, requested_by, message, urgency)
			VALUES (app.current_tenant(), $1, $2, $3, $4, $5) RETURNING id`, w.projectID, w.ID, a.UserID, msg, in.Urgency).Scan(&id); err != nil {
			var pg *pgconn.PgError
			if errors.As(err, &pg) && pg.Code == "23505" {
				return apperr.Conflict("help_request_open", "you already have an open help request on this item")
			}
			return mapDBError(err)
		}
		if out, err = loadHelp(ctx, tx, a, id, false); err != nil {
			return err
		}
		to, err := projectManagers(ctx, tx, w.projectID)
		if err != nil {
			return err
		}
		more, err := followers(ctx, tx, w)
		if err != nil {
			return err
		}
		n := itemNote("help_raised", w)
		body := clip(msg, 500)
		n.body = &body
		if err := notify(ctx, tx, a, append(to, more...), n); err != nil {
			return err
		}
		return audit(ctx, tx, a, "help_request", id, "create", nil, out)
	})
	return out, err
}

// loadHelp reads one request and checks the caller can see its project.
func loadHelp(ctx context.Context, tx pgx.Tx, a Actor, id string, forUpdate bool) (HelpRequest, error) {
	if !uuidRe.MatchString(id) {
		return HelpRequest{}, apperr.NotFound("help request")
	}
	q := `SELECT ` + helpCols + helpFrom + ` WHERE h.id = $1 AND w.deleted_at IS NULL`
	if forUpdate {
		q += ` FOR UPDATE OF h`
	}
	h, projectID, err := scanHelp(tx.QueryRow(ctx, q, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return h, apperr.NotFound("help request")
	}
	if err != nil {
		return h, err
	}
	acc, err := projectAccess(ctx, tx, a, projectID)
	if err != nil {
		return h, err
	}
	if acc == AccessNone {
		return h, apperr.NotFound("help request")
	}
	h.permit(a, acc)
	return h, nil
}

// ListHelpRequests is the pool: requests in every project the caller can
// see, urgent and oldest first among active ones, newest first otherwise.
func (s *Service) ListHelpRequests(ctx context.Context, a Actor, q HelpQuery) ([]HelpRequest, error) {
	var statuses []string
	switch q.Status {
	case "", "active":
		statuses = []string{"open", "in_progress"}
	case "closed":
		statuses = []string{"resolved", "cancelled"}
	case "all":
		statuses = []string{"open", "in_progress", "resolved", "cancelled"}
	default:
		return nil, apperr.Invalid("status", "must be active, closed or all")
	}
	var since *string
	if q.Since != "" {
		if err := checkDate("since", &q.Since); err != nil {
			return nil, err
		}
		since = &q.Since
	}
	var item *string
	if q.Item != "" {
		if !uuidRe.MatchString(q.Item) {
			return nil, apperr.Invalid("item", "must be a work item id")
		}
		item = &q.Item
	}
	out := []HelpRequest{}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+helpCols+`, coalesce(m.role, ''), app.project_overseen(p.id, $1)`+helpFrom+`
			LEFT JOIN project_member m ON m.project_id = p.id AND m.user_id = $1
			WHERE w.deleted_at IS NULL AND p.archived_at IS NULL AND h.status = ANY($2)
			  AND ($3 OR m.user_id IS NOT NULL OR app.project_overseen(p.id, $1)) AND NOT app.project_blocked(p.id, $1)
			  AND ($4 = '' OR p.key = upper($4))
			  AND ($5::date IS NULL OR h.created_at >= $5::date)
			  AND (NOT $6 OR h.requested_by = $1 OR h.helper_id = $1)
			  AND ($7::uuid IS NULL OR h.work_item_id = $7)
			ORDER BY (h.status IN ('open', 'in_progress')) DESC,
				CASE WHEN h.status IN ('open', 'in_progress') THEN CASE h.urgency WHEN 'blocker' THEN 0 WHEN 'high' THEN 1 ELSE 2 END END,
				CASE WHEN h.status IN ('open', 'in_progress') THEN h.created_at END,
				h.created_at DESC
			LIMIT 1000`, nilIfEmpty(a.UserID), statuses, a.Can(perm.ProjectAll), q.Project, since, q.Mine, item)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var h HelpRequest
			var projectID, role string
			var overseen bool
			if err := rows.Scan(&h.ID, &h.ProjectKey, &h.ProjectName, &h.WorkItemID, &h.WorkItemKey, &h.WorkItemTitle, &h.RequestedBy, &h.Requester,
				&h.Message, &h.Urgency, &h.Status, &h.HelperID, &h.Helper, &h.TakenAt, &h.ClosedBy, &h.ClosedAt, &h.Resolution, &h.CreatedAt, &h.Comments, &projectID, &role, &overseen); err != nil {
				return err
			}
			acc := max(accessFor(a, role), overseeAccess(overseen))
			if acc == AccessNone {
				continue
			}
			h.permit(a, acc)
			out = append(out, h)
		}
		return rows.Err()
	})
	return out, err
}

// TakeHelpRequest makes the caller the helper of an active request.
func (s *Service) TakeHelpRequest(ctx context.Context, a Actor, id string) (HelpRequest, error) {
	var out HelpRequest
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		h, err := loadHelp(ctx, tx, a, id, true)
		if err != nil {
			return err
		}
		if !h.CanTake {
			switch {
			case h.Status != "open" && h.Status != "in_progress":
				return apperr.Conflict("help_request_closed", "this help request is closed")
			case h.RequestedBy == a.UserID:
				return apperr.Invalid("id", "you cannot take your own help request")
			case h.HelperID != nil && *h.HelperID == a.UserID:
				return nil
			}
			return apperr.Forbidden("your role in this project is read-only")
		}
		before := h
		if _, err := tx.Exec(ctx, `UPDATE help_request SET status = 'in_progress', helper_id = $2, taken_at = now() WHERE id = $1`, id, a.UserID); err != nil {
			return err
		}
		if out, err = loadHelp(ctx, tx, a, id, false); err != nil {
			return err
		}
		if err := helpNotify(ctx, tx, a, out, "help_taken", nil); err != nil {
			return err
		}
		return audit(ctx, tx, a, "help_request", id, "take", before, out)
	})
	if err == nil && out.ID == "" {
		return s.getHelp(ctx, a, id)
	}
	return out, err
}

func (s *Service) getHelp(ctx context.Context, a Actor, id string) (HelpRequest, error) {
	var out HelpRequest
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		var err error
		out, err = loadHelp(ctx, tx, a, id, false)
		return err
	})
	return out, err
}

// CloseHelpRequest resolves (resolved = true) or cancels an active request.
func (s *Service) CloseHelpRequest(ctx context.Context, a Actor, id string, resolved bool, in HelpClose) (HelpRequest, error) {
	note, err := validHelpText("resolution", in.Resolution, false)
	if err != nil {
		return HelpRequest{}, err
	}
	status := "cancelled"
	if resolved {
		status = "resolved"
	}
	var out HelpRequest
	err = db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		h, err := loadHelp(ctx, tx, a, id, true)
		if err != nil {
			return err
		}
		if h.Status != "open" && h.Status != "in_progress" {
			return apperr.Conflict("help_request_closed", "this help request is closed")
		}
		if !h.CanClose {
			return apperr.Forbidden("only the requester, the helper or a project manager can close a help request")
		}
		if _, err := tx.Exec(ctx, `UPDATE help_request SET status = $2, closed_by = $3, closed_at = now(), resolution = $4 WHERE id = $1`,
			id, status, a.UserID, nilIfEmpty(note)); err != nil {
			return err
		}
		if out, err = loadHelp(ctx, tx, a, id, false); err != nil {
			return err
		}
		if resolved {
			var body *string
			if note != "" {
				body = &note
			}
			to := []string{h.RequestedBy}
			if h.HelperID != nil {
				to = append(to, *h.HelperID)
			}
			if err := helpNotifyTo(ctx, tx, a, out, "help_resolved", body, to); err != nil {
				return err
			}
		}
		return audit(ctx, tx, a, "help_request", id, status, h, out)
	})
	return out, err
}

func helpNotify(ctx context.Context, tx pgx.Tx, a Actor, h HelpRequest, kind string, body *string) error {
	return helpNotifyTo(ctx, tx, a, h, kind, body, []string{h.RequestedBy})
}

func helpNotifyTo(ctx context.Context, tx pgx.Tx, a Actor, h HelpRequest, kind string, body *string, to []string) error {
	var projectID string
	if err := tx.QueryRow(ctx, `SELECT project_id FROM help_request WHERE id = $1`, h.ID).Scan(&projectID); err != nil {
		return err
	}
	if body == nil {
		m := clip(h.Message, 500)
		body = &m
	}
	n := note{kind: kind, title: clip(h.WorkItemKey+" "+h.WorkItemTitle, 300), body: body, projectID: projectID, itemID: h.WorkItemID}
	return notify(ctx, tx, a, to, n)
}

// openHelpCounts counts active requests per project id (caller's view is
// applied by the report, which only lists visible projects).
func (s *Service) openHelpCounts(ctx context.Context, a Actor) (map[string]int, error) {
	out := map[string]int{}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT h.project_id, count(*) FROM help_request h JOIN work_item w ON w.id = h.work_item_id
			WHERE h.status IN ('open', 'in_progress') AND w.deleted_at IS NULL GROUP BY h.project_id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			var n int
			if err := rows.Scan(&id, &n); err != nil {
				return err
			}
			out[id] = n
		}
		return rows.Err()
	})
	return out, err
}

// HelpPoolCount is the number of active requests the caller can see (the
// navigation badge).
func (s *Service) HelpPoolCount(ctx context.Context, a Actor) (int, error) {
	var n int
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM help_request h JOIN project p ON p.id = h.project_id
			JOIN work_item w ON w.id = h.work_item_id
			WHERE h.status IN ('open', 'in_progress') AND w.deleted_at IS NULL AND p.archived_at IS NULL
			  AND ($1 OR EXISTS (SELECT 1 FROM project_member m WHERE m.project_id = p.id AND m.user_id = $2) OR app.project_overseen(p.id, $2))
			  AND NOT app.project_blocked(p.id, $2)`,
			a.Can(perm.ProjectAll), nilIfEmpty(a.UserID)).Scan(&n)
	})
	return n, err
}
