package project

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
)

// Notifications (FR-901, FR-902, FR-903, ADR 0028). A notification is a
// row per recipient written in the same transaction as the change that
// caused it. Text is stored locale-neutral (kind + subject + detail); the
// web app and the e-mail sender word it in the reader's language.

// NotificationKinds lists every kind in display order.
var NotificationKinds = []string{"mention", "assigned", "comment", "status", "time_submitted", "time_approved", "time_rejected",
	"deadline_soon", "milestone_soon", "budget_threshold", "help_raised", "help_taken", "help_resolved", "help_comment",
	"trip_proposed", "trip_accepted", "trip_declined", "trip_activated", "trip_cancelled",
	"budget_requested", "budget_approved", "budget_rejected", "billing_due"}

// emailByDefault: kinds that go out by e-mail when the user has no
// preference row. Chatty kinds (comment, status) stay in the app.
var emailByDefault = map[string]bool{"mention": true, "assigned": true, "time_rejected": true, "time_submitted": true,
	"deadline_soon": true, "milestone_soon": true, "budget_threshold": true, "help_raised": true,
	"trip_proposed": true, "trip_declined": true, "trip_activated": true, "trip_cancelled": true,
	"budget_requested": true, "budget_rejected": true, "billing_due": true}

// Notification is one entry of a user's notification center.
type Notification struct {
	ID    string  `json:"id"`
	Kind  string  `json:"kind"`
	Title string  `json:"title"` // subject, e.g. "HPM-42 Login page"
	Body  *string `json:"body"`  // detail: comment excerpt, status change, note (Turkish fallback)
	// Params: data of a system-worded notification (ADR 0042), for the
	// client to word in its language; nil for user-written ones.
	Params      map[string]any `json:"params"`
	ProjectKey  *string        `json:"project_key"`
	WorkItemKey *string        `json:"work_item_key"`
	ActorID     *string        `json:"actor_id"`
	Actor       *string        `json:"actor"` // display name
	CreatedAt   time.Time      `json:"created_at"`
	ReadAt      *time.Time     `json:"read_at"`
}

// NotificationPage is the list plus the unread badge count.
type NotificationPage struct {
	Items  []Notification `json:"items"`
	Unread int            `json:"unread"`
}

// NotificationPref is a user's channel choice for one kind.
type NotificationPref struct {
	Kind  string `json:"kind"`
	InApp bool   `json:"in_app"`
	Email bool   `json:"email"`
}

// ReadNotifications marks given ids, or all, as read.
type ReadNotifications struct {
	IDs []string `json:"ids"`
	All bool     `json:"all"`
}

// Watcher is a user who follows a work item.
type Watcher struct {
	UserID      string `json:"user_id"`
	DisplayName string `json:"display_name"`
}

// Watchers is a work item's watcher list and whether the caller is on it.
type Watchers struct {
	Watching bool      `json:"watching"`
	Items    []Watcher `json:"items"`
}

// note is what a change wants to tell its recipients.
type note struct {
	kind      string
	title     string
	body      *string
	params    map[string]any // ADR 0042
	projectID string
	itemID    string
	dedupe    string // optional: one notification per user and key
	// approver: the recipients decide a step of the project, so they are told
	// although they may not see the project itself (ADR 0055).
	approver bool
}

// itemNote starts a note about a work item.
func itemNote(kind string, w WorkItem) note {
	return note{kind: kind, title: clip(w.Key+" "+w.Title, 300), projectID: w.projectID, itemID: w.ID}
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// notify writes n for each user who is active, is not the actor and can
// still see the project, applying their preferences (no row = in app on,
// e-mail by the kind's default). A user with both channels off gets nothing.
type quietKey struct{}

// quiet marks a context whose writes send no notifications (bulk imports,
// which would otherwise send one per created item).
func quiet(ctx context.Context) context.Context { return context.WithValue(ctx, quietKey{}, true) }

func notify(ctx context.Context, tx pgx.Tx, a Actor, users []string, n note) error {
	if ctx.Value(quietKey{}) != nil {
		return nil
	}
	users = slices.DeleteFunc(slices.Compact(slices.Sorted(slices.Values(users))), func(u string) bool {
		return u == "" || u == a.UserID
	})
	if len(users) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO notification (tenant_id, user_id, kind, title, body, project_id, work_item_id, actor_id,
			in_app, email_state, dedupe_key, params)
		SELECT app.current_tenant(), u.id, $2, $3, $4, $5, $6, $7,
			coalesce(p.in_app, true),
			CASE WHEN coalesce(p.email, $8) THEN 'pending' ELSE 'none' END, $9, $10
		FROM app_user u
		LEFT JOIN notification_pref p ON p.user_id = u.id AND p.kind = $2
		WHERE u.id = ANY($1::uuid[]) AND u.status = 'active' AND u.kind = 'human'
			AND (coalesce(p.in_app, true) OR coalesce(p.email, $8))
			AND ($5::uuid IS NULL OR app.project_visible($5, u.id) OR ($11 AND NOT app.project_blocked($5, u.id)))
		ON CONFLICT (user_id, dedupe_key) WHERE dedupe_key IS NOT NULL DO NOTHING`,
		users, n.kind, n.title, n.body, nilIfEmpty(n.projectID), nilIfEmpty(n.itemID), nilIfEmpty(a.UserID),
		emailByDefault[n.kind], nilIfEmpty(n.dedupe), n.params, n.approver)
	return err
}

// watch adds users to an item's watchers (idempotent).
func watch(ctx context.Context, tx pgx.Tx, itemID string, users ...string) error {
	users = slices.DeleteFunc(users, func(u string) bool { return u == "" })
	if len(users) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO watcher (tenant_id, work_item_id, user_id)
		SELECT app.current_tenant(), $1, u FROM unnest($2::uuid[]) u
		ON CONFLICT DO NOTHING`, itemID, users)
	return err
}

// followers are an item's watchers plus its assignee.
func followers(ctx context.Context, tx pgx.Tx, w WorkItem) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT user_id::text FROM watcher WHERE work_item_id = $1`, w.ID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	if w.AssigneeID != nil {
		out = append(out, *w.AssigneeID)
	}
	return out, nil
}

// onAssigned tells a new assignee and makes them a watcher.
func onAssigned(ctx context.Context, tx pgx.Tx, a Actor, w WorkItem) error {
	if w.AssigneeID == nil {
		return nil
	}
	if err := watch(ctx, tx, w.ID, *w.AssigneeID); err != nil {
		return err
	}
	return notify(ctx, tx, a, []string{*w.AssigneeID}, itemNote("assigned", w))
}

// onItemChanged sends assignment and status notifications after an update.
func onItemChanged(ctx context.Context, tx pgx.Tx, a Actor, before, after WorkItem) error {
	newAssignee := after.AssigneeID != nil && (before.AssigneeID == nil || *before.AssigneeID != *after.AssigneeID)
	if newAssignee {
		if err := onAssigned(ctx, tx, a, after); err != nil {
			return err
		}
	}
	if before.Status == after.Status {
		return nil
	}
	to, err := followers(ctx, tx, after)
	if err != nil {
		return err
	}
	if newAssignee { // already told by the assignment
		to = slices.DeleteFunc(to, func(u string) bool { return u == *after.AssigneeID })
	}
	cols, err := boardColumns(ctx, tx, after.projectID)
	if err != nil {
		return err
	}
	name := func(status string) string { // the project's column name, else the raw status
		for _, c := range cols {
			if c.Status == status {
				return c.Name
			}
		}
		return status
	}
	n := itemNote("status", after)
	change := name(before.Status) + " → " + name(after.Status)
	n.body = &change
	n.params = map[string]any{"from": name(before.Status), "to": name(after.Status)}
	return notify(ctx, tx, a, to, n)
}

// onComment notifies mentioned users, then the item's other followers,
// and makes the author a watcher.
func onComment(ctx context.Context, tx pgx.Tx, a Actor, w WorkItem, c Comment) error {
	excerpt := clip(c.Body, 280)
	n := itemNote("mention", w)
	n.body = &excerpt
	if err := notify(ctx, tx, a, c.Mentions, n); err != nil {
		return err
	}
	to, err := followers(ctx, tx, w)
	if err != nil {
		return err
	}
	to = slices.DeleteFunc(to, func(u string) bool { return slices.Contains(c.Mentions, u) })
	n.kind = "comment"
	if err := notify(ctx, tx, a, to, n); err != nil {
		return err
	}
	return watch(ctx, tx, w.ID, a.UserID)
}

// onTimeRejected tells the owner of a rejected entry why.
func onTimeRejected(ctx context.Context, tx pgx.Tx, a Actor, e TimeEntry, projectID string, owner *string, reason string) error {
	if owner == nil {
		return nil
	}
	n := note{kind: "time_rejected", title: clip(e.WorkItemKey+" "+e.WorkItemTitle+" · "+e.Date, 300),
		body: &reason, projectID: projectID, itemID: e.WorkItemID,
		params: map[string]any{"item": clip(e.WorkItemKey+" "+e.WorkItemTitle, 280), "date": e.Date}}
	return notify(ctx, tx, a, []string{*owner}, n)
}

// ListNotifications returns the caller's newest in-app notifications.
func (s *Service) ListNotifications(ctx context.Context, a Actor, unreadOnly bool, limit int) (NotificationPage, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	page := NotificationPage{Items: []Notification{}}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM notification WHERE user_id = $1 AND in_app AND read_at IS NULL`,
			a.UserID).Scan(&page.Unread); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT n.id, n.kind, n.title, n.body, p.key, p.key || '-' || w.seq, n.actor_id, u.display_name, n.created_at, n.read_at, n.params
			FROM notification n
			LEFT JOIN project p ON p.id = n.project_id
			LEFT JOIN work_item w ON w.id = n.work_item_id
			LEFT JOIN app_user u ON u.id = n.actor_id
			WHERE n.user_id = $1 AND n.in_app AND (NOT $2 OR n.read_at IS NULL)
			ORDER BY n.created_at DESC, n.id DESC LIMIT $3`, a.UserID, unreadOnly, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var n Notification
			if err := rows.Scan(&n.ID, &n.Kind, &n.Title, &n.Body, &n.ProjectKey, &n.WorkItemKey, &n.ActorID, &n.Actor,
				&n.CreatedAt, &n.ReadAt, &n.Params); err != nil {
				return err
			}
			page.Items = append(page.Items, n)
		}
		return rows.Err()
	})
	return page, err
}

// MarkNotificationsRead marks the caller's notifications read.
func (s *Service) MarkNotificationsRead(ctx context.Context, a Actor, in ReadNotifications) (int, error) {
	if !in.All && (len(in.IDs) == 0 || len(in.IDs) > 500) {
		return 0, apperr.Invalid("ids", "give 1 to 500 notification ids, or all: true")
	}
	for _, id := range in.IDs {
		if !uuidRe.MatchString(id) {
			return 0, apperr.Invalid("ids", "must be notification ids")
		}
	}
	n := 0
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE notification SET read_at = now()
			WHERE user_id = $1 AND read_at IS NULL AND ($2 OR id = ANY($3::uuid[]))`, a.UserID, in.All, in.IDs)
		n = int(tag.RowsAffected())
		return err
	})
	return n, err
}

// NotificationPrefs returns the caller's channels for every kind.
func (s *Service) NotificationPrefs(ctx context.Context, a Actor) ([]NotificationPref, error) {
	var out []NotificationPref
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		var err error
		out, err = prefsOf(ctx, tx, a.UserID)
		return err
	})
	return out, err
}

func prefsOf(ctx context.Context, tx pgx.Tx, userID string) ([]NotificationPref, error) {
	saved := map[string]NotificationPref{}
	rows, err := tx.Query(ctx, `SELECT kind, in_app, email FROM notification_pref WHERE user_id = $1`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p NotificationPref
		if err := rows.Scan(&p.Kind, &p.InApp, &p.Email); err != nil {
			return nil, err
		}
		saved[p.Kind] = p
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]NotificationPref, 0, len(NotificationKinds))
	for _, k := range NotificationKinds {
		p, ok := saved[k]
		if !ok {
			p = NotificationPref{Kind: k, InApp: true, Email: emailByDefault[k]}
		}
		out = append(out, p)
	}
	return out, nil
}

// SetNotificationPrefs stores the given kinds' channels; others keep theirs.
func (s *Service) SetNotificationPrefs(ctx context.Context, a Actor, in []NotificationPref) ([]NotificationPref, error) {
	if len(in) == 0 || len(in) > len(NotificationKinds) {
		return nil, apperr.Invalid("prefs", "give one entry per kind")
	}
	for _, p := range in {
		if !slices.Contains(NotificationKinds, p.Kind) {
			return nil, apperr.Invalid("kind", "unknown notification kind %q", p.Kind)
		}
	}
	var out []NotificationPref
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		for _, p := range in {
			if _, err := tx.Exec(ctx, `INSERT INTO notification_pref (tenant_id, user_id, kind, in_app, email)
				VALUES (app.current_tenant(), $1, $2, $3, $4)
				ON CONFLICT (user_id, kind) DO UPDATE SET in_app = EXCLUDED.in_app, email = EXCLUDED.email`,
				a.UserID, p.Kind, p.InApp, p.Email); err != nil {
				return err
			}
		}
		var err error
		out, err = prefsOf(ctx, tx, a.UserID)
		return err
	})
	return out, err
}

// ListWatchers returns who follows a work item.
func (s *Service) ListWatchers(ctx context.Context, a Actor, ref string) (Watchers, error) {
	out := Watchers{Items: []Watcher{}}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		w, err := itemFor(ctx, tx, a, ref, AccessRead)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT u.id, u.display_name FROM watcher x JOIN app_user u ON u.id = x.user_id
			WHERE x.work_item_id = $1 ORDER BY lower(u.display_name), u.id`, w.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v Watcher
			if err := rows.Scan(&v.UserID, &v.DisplayName); err != nil {
				return err
			}
			out.Watching = out.Watching || v.UserID == a.UserID
			out.Items = append(out.Items, v)
		}
		return rows.Err()
	})
	return out, err
}

// SetWatching adds or removes the caller as a watcher; reading is enough.
func (s *Service) SetWatching(ctx context.Context, a Actor, ref string, on bool) (Watchers, error) {
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		w, err := itemFor(ctx, tx, a, ref, AccessRead)
		if err != nil {
			return err
		}
		if on {
			return watch(ctx, tx, w.ID, a.UserID)
		}
		_, err = tx.Exec(ctx, `DELETE FROM watcher WHERE work_item_id = $1 AND user_id = $2`, w.ID, a.UserID)
		return err
	})
	if err != nil {
		return Watchers{}, err
	}
	return s.ListWatchers(ctx, a, ref)
}
