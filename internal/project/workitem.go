package project

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
)

// WorkItem is one node of the project's work breakdown: a phase, epic,
// feature, story, task, subtask, bug or milestone (FR-301).
type WorkItem struct {
	ID           string  `json:"id"`
	Key          string  `json:"key"` // <project key>-<seq>, e.g. HPM-42
	ProjectKey   string  `json:"project_key"`
	ParentID     *string `json:"parent_id"`
	WBS          string  `json:"wbs"` // 1.2.3, from position among siblings (FR-303)
	Type         string  `json:"type"`
	Title        string  `json:"title"`
	Description  *string `json:"description"`
	Status       string  `json:"status"`
	Priority     int     `json:"priority"`
	StartDate    *string `json:"start_date"`
	FinishDate   *string `json:"finish_date"`
	Deadline     *string `json:"deadline"`
	DurationDays *int    `json:"duration_days"`
	// ConstraintType: asap (default), start_no_earlier_than,
	// finish_no_later_than or must_start_on; ConstraintDate is set with any
	// type except asap (FR-404).
	ConstraintType string   `json:"constraint_type"`
	ConstraintDate *string  `json:"constraint_date"`
	EstimateHours  *float64 `json:"estimate_hours"`
	RemainingHours *float64 `json:"remaining_hours"`
	StoryPoints    *float64 `json:"story_points"` // independent of hours (ADR 0004)
	// PercentComplete (0..100) drives earned value (FR-607); nil = not
	// reported (counts as 100 when the status is done, else 0).
	PercentComplete *int      `json:"percent_complete"`
	SprintID        *string   `json:"sprint_id"`
	AssigneeID      *string   `json:"assignee_id"` // responsible person (FR-304)
	Assignee        *string   `json:"assignee"`    // display name
	SortOrder       float64   `json:"sort_order"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`

	seq       int64
	path      string
	projectID string
}

type WorkItemCreate struct {
	ParentID        *string  `json:"parent_id"`
	Type            string   `json:"type"`
	Title           string   `json:"title"`
	Description     *string  `json:"description"`
	Status          string   `json:"status"`
	Priority        *int     `json:"priority"`
	StartDate       *string  `json:"start_date"`
	FinishDate      *string  `json:"finish_date"`
	Deadline        *string  `json:"deadline"`
	DurationDays    *int     `json:"duration_days"`
	ConstraintType  string   `json:"constraint_type"`
	ConstraintDate  *string  `json:"constraint_date"`
	EstimateHours   *float64 `json:"estimate_hours"`
	RemainingHours  *float64 `json:"remaining_hours"`
	StoryPoints     *float64 `json:"story_points"`
	PercentComplete *int     `json:"percent_complete"`
	SprintID        *string  `json:"sprint_id"`
	AssigneeID      *string  `json:"assignee_id"`
	SortOrder       *float64 `json:"sort_order"` // default: after the last sibling
}

// WorkItemPatch changes a work item. Setting parent_id moves the item with its
// subtree (FR-302); sort_order reorders it among its siblings.
type WorkItemPatch struct {
	ParentID        Opt[string]  `json:"parent_id"`
	Type            Opt[string]  `json:"type"`
	Title           Opt[string]  `json:"title"`
	Description     Opt[string]  `json:"description"`
	Status          Opt[string]  `json:"status"`
	Priority        Opt[int]     `json:"priority"`
	StartDate       Opt[string]  `json:"start_date"`
	FinishDate      Opt[string]  `json:"finish_date"`
	Deadline        Opt[string]  `json:"deadline"`
	DurationDays    Opt[int]     `json:"duration_days"`
	ConstraintType  Opt[string]  `json:"constraint_type"`
	ConstraintDate  Opt[string]  `json:"constraint_date"`
	EstimateHours   Opt[float64] `json:"estimate_hours"`
	RemainingHours  Opt[float64] `json:"remaining_hours"`
	StoryPoints     Opt[float64] `json:"story_points"`
	PercentComplete Opt[int]     `json:"percent_complete"`
	SprintID        Opt[string]  `json:"sprint_id"`
	AssigneeID      Opt[string]  `json:"assignee_id"`
	SortOrder       Opt[float64] `json:"sort_order"`
}

var (
	itemTypes = map[string]bool{"phase": true, "epic": true, "feature": true, "story": true,
		"task": true, "subtask": true, "bug": true, "milestone": true}
	// Scheduling constraints, as in MS Project (FR-1004). asap and alap
	// carry no date; the others need one.
	constraintTypes = map[string]bool{"asap": true, "alap": true, "must_start_on": true, "must_finish_on": true,
		"start_no_earlier_than": true, "start_no_later_than": true, "finish_no_earlier_than": true, "finish_no_later_than": true}
	statusRe  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
	itemRefRe = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9]{1,9})-([1-9][0-9]{0,17})$`)
)

const itemCols = `w.id, p.key, w.parent_id, w.item_type, w.title, w.description, w.status, w.priority,
	to_char(w.start_date, 'YYYY-MM-DD'), to_char(w.finish_date, 'YYYY-MM-DD'), to_char(w.deadline, 'YYYY-MM-DD'),
	w.duration_days, w.constraint_type, to_char(w.constraint_date, 'YYYY-MM-DD'), w.estimate_hours::float8, w.remaining_hours::float8, w.story_points::float8,
	w.percent_complete, w.sprint_id, w.assignee_id, (SELECT display_name FROM app_user WHERE id = w.assignee_id),
	w.sort_order, w.created_at, w.updated_at, w.seq, w.path::text, w.project_id`

func scanItem(row pgx.Row) (WorkItem, error) {
	var w WorkItem
	err := row.Scan(&w.ID, &w.ProjectKey, &w.ParentID, &w.Type, &w.Title, &w.Description, &w.Status, &w.Priority,
		&w.StartDate, &w.FinishDate, &w.Deadline, &w.DurationDays,
		&w.ConstraintType, &w.ConstraintDate, &w.EstimateHours, &w.RemainingHours,
		&w.StoryPoints, &w.PercentComplete, &w.SprintID, &w.AssigneeID, &w.Assignee, &w.SortOrder, &w.CreatedAt, &w.UpdatedAt, &w.seq, &w.path, &w.projectID)
	w.Key = w.ProjectKey + "-" + strconv.FormatInt(w.seq, 10)
	return w, err
}

// ListWorkItems returns the project's live items in tree order (depth first,
// siblings by sort_order), each with its WBS code (FR-302, FR-303).
func (s *Service) ListWorkItems(ctx context.Context, a Actor, projectKey string) ([]WorkItem, error) {
	var out []WorkItem
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, projectKey, AccessRead)
		if err != nil {
			return err
		}
		out, err = loadTree(ctx, tx, p.ID)
		return err
	})
	return out, err
}

func loadTree(ctx context.Context, tx pgx.Tx, projectID string) ([]WorkItem, error) {
	rows, err := tx.Query(ctx, `SELECT `+itemCols+` FROM work_item w JOIN project p ON p.id = w.project_id
		WHERE w.project_id = $1 AND w.deleted_at IS NULL`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []WorkItem
	for rows.Next() {
		w, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		all = append(all, w)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return treeOrder(all), nil
}

// treeOrder sorts items depth first and fills in WBS codes.
func treeOrder(all []WorkItem) []WorkItem {
	children := map[string][]int{} // parent id ("" = root) -> indexes
	for i, w := range all {
		parent := ""
		if w.ParentID != nil {
			parent = *w.ParentID
		}
		children[parent] = append(children[parent], i)
	}
	for _, c := range children {
		sort.Slice(c, func(i, j int) bool {
			a, b := all[c[i]], all[c[j]]
			if a.SortOrder != b.SortOrder {
				return a.SortOrder < b.SortOrder
			}
			return a.seq < b.seq
		})
	}
	out := make([]WorkItem, 0, len(all))
	var walk func(parent, prefix string)
	walk = func(parent, prefix string) {
		for n, i := range children[parent] {
			w := all[i]
			w.WBS = prefix + strconv.Itoa(n+1)
			out = append(out, w)
			walk(w.ID, w.WBS+".")
		}
	}
	walk("", "")
	return out
}

// GetWorkItem returns one item by id or key (HPM-42), with its WBS code.
func (s *Service) GetWorkItem(ctx context.Context, a Actor, ref string) (WorkItem, error) {
	var w WorkItem
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		var err error
		w, err = getItem(ctx, tx, ref, false)
		if err != nil {
			return err
		}
		if err := requireFor(ctx, tx, a, w.projectID, AccessRead, "work item"); err != nil {
			return err
		}
		return withWBS(ctx, tx, &w)
	})
	return w, err
}

func withWBS(ctx context.Context, tx pgx.Tx, w *WorkItem) error {
	tree, err := loadTree(ctx, tx, w.projectID)
	if err != nil {
		return err
	}
	for _, t := range tree {
		if t.ID == w.ID {
			w.WBS = t.WBS
		}
	}
	return nil
}

// getItem finds a live item by UUID or key. forUpdate locks the row.
func getItem(ctx context.Context, tx pgx.Tx, ref string, forUpdate bool) (WorkItem, error) {
	q := `SELECT ` + itemCols + ` FROM work_item w JOIN project p ON p.id = w.project_id WHERE w.deleted_at IS NULL AND `
	var args []any
	switch {
	case uuidRe.MatchString(ref):
		q += `w.id = $1`
		args = []any{ref}
	case itemRefRe.MatchString(ref):
		m := itemRefRe.FindStringSubmatch(ref)
		seq, err := strconv.ParseInt(m[2], 10, 64)
		if err != nil {
			return WorkItem{}, apperr.NotFound("work item")
		}
		q += `p.key = $1 AND w.seq = $2`
		args = []any{strings.ToUpper(m[1]), seq}
	default:
		return WorkItem{}, apperr.NotFound("work item")
	}
	if forUpdate {
		q += ` FOR UPDATE OF w`
	}
	w, err := scanItem(tx.QueryRow(ctx, q, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return w, apperr.NotFound("work item")
	}
	return w, err
}

const constraintList = "one of asap, alap, must_start_on, must_finish_on, start_no_earlier_than, start_no_later_than, finish_no_earlier_than, finish_no_later_than" //servertext

// undatedConstraint reports constraint types that carry no date.
func undatedConstraint(typ string) bool { return typ == "asap" || typ == "alap" }

// checkConstraint validates a scheduling constraint: asap and alap have no
// date, every other type needs one.
func checkConstraint(typ string, date *string) error {
	if !constraintTypes[typ] {
		return apperr.Invalid("constraint_type", constraintList)
	}
	if err := checkDate("constraint_date", date); err != nil {
		return err
	}
	if undatedConstraint(typ) != (date == nil) {
		return apperr.Invalid("constraint_date", "required with every constraint_type except asap and alap, and not allowed with them")
	}
	return nil
}

// bulkKey marks a context that creates many items in one transaction
// (imports). createItemTx then skips the per-item WBS (a whole-tree load,
// which made imports quadratic) and the sprint snapshot; the caller takes
// one snapshot at the end.
type bulkKey struct{}

func bulk(ctx context.Context) context.Context { return context.WithValue(ctx, bulkKey{}, true) }

func validateTitle(t string) (string, error) {
	t = trimmed(t)
	// Characters, not bytes: the database checks length(title) <= 500 and
	// imports cut titles at 500 runes, so Turkish text must not count double.
	if t == "" || utf8.RuneCountInString(t) > 500 {
		return "", apperr.Invalid("title", "required, at most 500 characters")
	}
	return t, nil
}

func (in *WorkItemCreate) validate() error {
	var err error
	if !itemTypes[in.Type] {
		return apperr.Invalid("type", "must be one of phase, epic, feature, story, task, subtask, bug, milestone")
	}
	if in.Title, err = validateTitle(in.Title); err != nil {
		return err
	}
	if in.Status == "" {
		in.Status = "todo"
	}
	if !statusRe.MatchString(in.Status) {
		return apperr.Invalid("status", "lowercase identifier, at most 40 characters")
	}
	if in.Priority != nil && (*in.Priority < 1 || *in.Priority > 5) {
		return apperr.Invalid("priority", "must be between 1 and 5")
	}
	for f, d := range map[string]*string{"start_date": in.StartDate, "finish_date": in.FinishDate, "deadline": in.Deadline} {
		if err := checkDate(f, d); err != nil {
			return err
		}
	}
	if in.StartDate != nil && in.FinishDate != nil && *in.FinishDate < *in.StartDate {
		return apperr.Invalid("finish_date", "must not be before start_date")
	}
	if in.DurationDays != nil && *in.DurationDays < 0 {
		return apperr.Invalid("duration_days", "must not be negative")
	}
	if in.Type == "milestone" && in.DurationDays != nil && *in.DurationDays != 0 {
		return apperr.Invalid("duration_days", "a milestone has duration 0")
	}
	if in.ConstraintType == "" {
		in.ConstraintType = "asap"
	}
	if err := checkConstraint(in.ConstraintType, in.ConstraintDate); err != nil {
		return err
	}
	for f, v := range map[string]*float64{"estimate_hours": in.EstimateHours, "remaining_hours": in.RemainingHours, "story_points": in.StoryPoints} {
		if err := checkNonNeg(f, v); err != nil {
			return err
		}
	}
	return checkPercent(in.PercentComplete)
}

// CreateWorkItem adds an item to a project, optionally under a parent.
func (s *Service) CreateWorkItem(ctx context.Context, a Actor, projectKey string, in WorkItemCreate) (WorkItem, error) {
	if err := in.validate(); err != nil {
		return WorkItem{}, err
	}
	var w WorkItem
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, projectKey, AccessWrite)
		if err != nil {
			return err
		}
		w, err = createItemTx(ctx, tx, a, p, in)
		return err
	})
	return w, err
}

// createItemTx adds a validated item to project p inside tx.
func createItemTx(ctx context.Context, tx pgx.Tx, a Actor, p Project, in WorkItemCreate) (WorkItem, error) {
	var w WorkItem
	var err error
	if p.ArchivedAt != nil {
		return w, errArchived
	}
	parentPath := ""
	if in.ParentID != nil {
		parent, err := getItem(ctx, tx, *in.ParentID, false)
		if err != nil || parent.ProjectKey != p.Key {
			return w, apperr.Invalid("parent_id", "no such work item in this project")
		}
		if err := canParent(parent.Type); err != nil {
			return w, err
		}
		in.ParentID, parentPath = &parent.ID, parent.path
	}
	if err := checkSprint(ctx, tx, p.ID, in.SprintID); err != nil {
		return w, err
	}
	if err := checkRef(ctx, tx, "assignee_id", `SELECT 1 FROM app_user WHERE id = $1 AND status <> 'disabled'`, in.AssigneeID); err != nil {
		return w, err
	}
	// Allocate the next human key; the row lock serialises concurrent creates.
	var seq int64
	if err := tx.QueryRow(ctx, `UPDATE project SET next_item_seq = next_item_seq + 1
		WHERE id = $1 RETURNING next_item_seq - 1`, p.ID).Scan(&seq); err != nil {
		return w, err
	}
	if in.SortOrder == nil {
		var next float64
		if err := tx.QueryRow(ctx, `SELECT coalesce(max(sort_order), 0) + 1 FROM work_item
			WHERE project_id = $1 AND parent_id IS NOT DISTINCT FROM $2 AND deleted_at IS NULL`,
			p.ID, in.ParentID).Scan(&next); err != nil {
			return w, err
		}
		in.SortOrder = &next
	}
	path := strconv.FormatInt(seq, 10)
	if parentPath != "" {
		path = parentPath + "." + path
	}
	priority := 3
	if in.Priority != nil {
		priority = *in.Priority
	}
	var id string
	err = tx.QueryRow(ctx, `
		INSERT INTO work_item (tenant_id, project_id, parent_id, item_type, seq, path, sort_order,
			title, description, status, priority, start_date, finish_date, deadline, duration_days,
			estimate_hours, remaining_hours, story_points, sprint_id, created_by, constraint_type, constraint_date,
			percent_complete, assignee_id)
		VALUES (app.current_tenant(), $1, $2, $3, $4, $5::ltree, $6, $7, $8, $9, $10,
			$11::date, $12::date, $13::date, $14, $15, $16, $17, $18, $19, $20, $21::date, $22, $23)
		RETURNING id`,
		p.ID, in.ParentID, in.Type, seq, path, *in.SortOrder, in.Title, in.Description, in.Status, priority,
		in.StartDate, in.FinishDate, in.Deadline, in.DurationDays,
		in.EstimateHours, in.RemainingHours, in.StoryPoints, in.SprintID, nilIfEmpty(a.UserID),
		in.ConstraintType, in.ConstraintDate, in.PercentComplete, in.AssigneeID).Scan(&id)
	if err != nil {
		return w, mapDBError(err)
	}
	if w, err = getItem(ctx, tx, id, false); err != nil {
		return w, err
	}
	if ctx.Value(bulkKey{}) == nil {
		if err := withWBS(ctx, tx, &w); err != nil {
			return w, err
		}
		if err := snapshotActiveSprint(ctx, tx, p.ID); err != nil {
			return w, err
		}
	}
	if err := onAssigned(ctx, tx, a, w); err != nil {
		return w, err
	}
	return w, audit(ctx, tx, a, "work_item", w.ID, "create", nil, w)
}

// UpdateWorkItem applies a merge patch; a parent change moves the subtree.
func (s *Service) UpdateWorkItem(ctx context.Context, a Actor, ref string, in WorkItemPatch) (WorkItem, error) {
	u, err := patchSets(in)
	if err != nil {
		return WorkItem{}, err
	}
	var w WorkItem
	err = db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		var err error
		w, err = updateItemTx(ctx, tx, a, ref, in, u)
		return err
	})
	return w, err
}

// patchSets validates the patch fields that need no database and turns
// them into SET clauses.
func patchSets(in WorkItemPatch) (update, error) {
	var u update
	if in.Title.Set {
		t, err := validateTitle(in.Title.V)
		if err != nil || !in.Title.Valid {
			return u, apperr.Invalid("title", "required, at most 500 characters")
		}
		u.set("title", "", t)
	}
	if in.Type.Set {
		if !in.Type.Valid || !itemTypes[in.Type.V] {
			return u, apperr.Invalid("type", "must be one of phase, epic, feature, story, task, subtask, bug, milestone")
		}
		u.set("item_type", "", in.Type.V)
	}
	if in.Description.Set {
		u.set("description", "", in.Description.arg())
	}
	if in.Status.Set {
		if !in.Status.Valid || !statusRe.MatchString(in.Status.V) {
			return u, apperr.Invalid("status", "lowercase identifier, at most 40 characters")
		}
		u.set("status", "", in.Status.V)
	}
	if in.Priority.Set {
		if !in.Priority.Valid || in.Priority.V < 1 || in.Priority.V > 5 {
			return u, apperr.Invalid("priority", "must be between 1 and 5")
		}
		u.set("priority", "", in.Priority.V)
	}
	for _, d := range []struct {
		col string
		o   Opt[string]
	}{{"start_date", in.StartDate}, {"finish_date", in.FinishDate}, {"deadline", in.Deadline}} {
		if err := checkOptDate(d.col, d.o); err != nil {
			return u, err
		}
		if d.o.Set {
			u.set(d.col, "::date", d.o.arg())
		}
	}
	if in.DurationDays.Set {
		if in.DurationDays.Valid && in.DurationDays.V < 0 {
			return u, apperr.Invalid("duration_days", "must not be negative")
		}
		u.set("duration_days", "", in.DurationDays.arg())
	}
	if in.ConstraintType.Set || in.ConstraintDate.Set {
		if in.ConstraintType.Set && (!in.ConstraintType.Valid || !constraintTypes[in.ConstraintType.V]) {
			return u, apperr.Invalid("constraint_type", constraintList)
		}
		if err := checkOptDate("constraint_date", in.ConstraintDate); err != nil {
			return u, err
		}
		if in.ConstraintType.Set {
			u.set("constraint_type", "", in.ConstraintType.V)
			if undatedConstraint(in.ConstraintType.V) && !in.ConstraintDate.Set {
				u.set("constraint_date", "::date", nil) // asap and alap carry no date
			}
		}
		if in.ConstraintDate.Set {
			u.set("constraint_date", "::date", in.ConstraintDate.arg())
		}
	}
	for _, n := range []struct {
		col string
		o   Opt[float64]
	}{{"estimate_hours", in.EstimateHours}, {"remaining_hours", in.RemainingHours}, {"story_points", in.StoryPoints}} {
		if err := checkNonNeg(n.col, ptrOf(n.o)); err != nil {
			return u, err
		}
		if n.o.Set {
			u.set(n.col, "", n.o.arg())
		}
	}
	if in.PercentComplete.Set {
		if err := checkPercent(ptrOf(in.PercentComplete)); err != nil {
			return u, err
		}
		u.set("percent_complete", "", in.PercentComplete.arg())
	}
	if in.SortOrder.Set {
		if !in.SortOrder.Valid {
			return u, apperr.Invalid("sort_order", "must be a number")
		}
		u.set("sort_order", "", in.SortOrder.V)
	}

	return u, nil
}

// updateItemTx applies a validated patch to one item inside tx.
func updateItemTx(ctx context.Context, tx pgx.Tx, a Actor, ref string, in WorkItemPatch, u update) (WorkItem, error) {
	u.sets, u.args = slices.Clone(u.sets), slices.Clone(u.args)
	var w WorkItem
	before, err := getItem(ctx, tx, ref, true)
	if err != nil {
		return w, err
	}
	if err := requireFor(ctx, tx, a, before.projectID, AccessWrite, "work item"); err != nil {
		return w, err
	}
	if err := withWBS(ctx, tx, &before); err != nil {
		return w, err
	}
	var projectID string
	var archived *time.Time
	if err := tx.QueryRow(ctx, `SELECT p.id, p.archived_at FROM project p JOIN work_item w ON w.project_id = p.id
		WHERE w.id = $1`, before.ID).Scan(&projectID, &archived); err != nil {
		return w, err
	}
	if archived != nil {
		return w, errArchived
	}
	if in.SprintID.Set {
		if err := checkSprint(ctx, tx, projectID, ptrOf(in.SprintID)); err != nil {
			return w, err
		}
		u.set("sprint_id", "", in.SprintID.arg())
	}
	if in.AssigneeID.Set {
		if err := checkRef(ctx, tx, "assignee_id", `SELECT 1 FROM app_user WHERE id = $1 AND status <> 'disabled'`, ptrOf(in.AssigneeID)); err != nil {
			return w, err
		}
		u.set("assignee_id", "::uuid", in.AssigneeID.arg())
	}
	newType := before.Type
	if in.Type.Set {
		newType = in.Type.V
	}
	if newType == "milestone" && before.Type != "milestone" {
		var kids int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM work_item WHERE parent_id = $1 AND deleted_at IS NULL`,
			before.ID).Scan(&kids); err != nil {
			return w, err
		}
		if kids > 0 {
			return w, apperr.Invalid("type", "an item with children cannot become a milestone")
		}
	}
	if in.ParentID.Set && !sameParent(before.ParentID, in.ParentID) {
		if err := move(ctx, tx, before, projectID, in, &u); err != nil {
			return w, err
		}
	}
	if len(u.sets) > 0 {
		u.sets = append(u.sets, "updated_at = now()")
		id := u.bind(before.ID)
		if _, err := tx.Exec(ctx, `UPDATE work_item SET `+u.clause()+` WHERE id = `+id, u.args...); err != nil {
			return w, mapDBError(err)
		}
	}
	if w, err = getItem(ctx, tx, before.ID, false); err != nil {
		return w, err
	}
	if err := withWBS(ctx, tx, &w); err != nil {
		return w, err
	}
	if len(u.sets) == 0 {
		return w, nil
	}
	if err := snapshotActiveSprint(ctx, tx, projectID); err != nil {
		return w, err
	}
	if err := onItemChanged(ctx, tx, a, before, w); err != nil {
		return w, err
	}
	return w, audit(ctx, tx, a, "work_item", w.ID, "update", before, w)
}

func sameParent(cur *string, next Opt[string]) bool {
	if !next.Valid {
		return cur == nil
	}
	return cur != nil && strings.EqualFold(*cur, next.V)
}

// move re-parents an item and rewrites the materialised path of its subtree.
func move(ctx context.Context, tx pgx.Tx, item WorkItem, projectID string, in WorkItemPatch, u *update) error {
	newPrefix := "" // path of the new parent; "" = root
	var parentID any
	if in.ParentID.Valid {
		parent, err := getItem(ctx, tx, in.ParentID.V, false)
		if err != nil || parent.ProjectKey != item.ProjectKey {
			return apperr.Invalid("parent_id", "no such work item in this project")
		}
		if parent.path == item.path || strings.HasPrefix(parent.path, item.path+".") {
			return apperr.Invalid("parent_id", "cannot move an item under itself or its descendants")
		}
		if err := canParent(parent.Type); err != nil {
			return err
		}
		newPrefix, parentID = parent.path, parent.ID
	}
	// subpath(path, nlevel(old) - 1) keeps the item's own label and everything below it.
	if _, err := tx.Exec(ctx, `
		UPDATE work_item SET path = $1::ltree || subpath(path, nlevel($2::ltree) - 1)
		WHERE project_id = $3 AND path <@ $2::ltree`, newPrefix, item.path, projectID); err != nil {
		return err
	}
	u.set("parent_id", "", parentID)
	if !in.SortOrder.Set {
		var next float64
		if err := tx.QueryRow(ctx, `SELECT coalesce(max(sort_order), 0) + 1 FROM work_item
			WHERE project_id = $1 AND parent_id IS NOT DISTINCT FROM $2 AND deleted_at IS NULL`,
			projectID, parentID).Scan(&next); err != nil {
			return err
		}
		u.set("sort_order", "", next)
	}
	return nil
}

// DeleteWorkItem soft-deletes an item and its subtree.
func (s *Service) DeleteWorkItem(ctx context.Context, a Actor, ref string) error {
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		w, err := getItem(ctx, tx, ref, true)
		if err != nil {
			return err
		}
		return deleteItemTx(ctx, tx, a, w)
	})
}

// deleteItemTx soft-deletes an item and its subtree inside tx.
func deleteItemTx(ctx context.Context, tx pgx.Tx, a Actor, w WorkItem) error {
	if err := requireFor(ctx, tx, a, w.projectID, AccessWrite, "work item"); err != nil {
		return err
	}
	var projectID string
	var archived *time.Time
	if err := tx.QueryRow(ctx, `SELECT p.id, p.archived_at FROM project p JOIN work_item w ON w.project_id = p.id
		WHERE w.id = $1`, w.ID).Scan(&projectID, &archived); err != nil {
		return err
	}
	if archived != nil {
		return errArchived
	}
	if _, err := tx.Exec(ctx, `UPDATE work_item SET deleted_at = now(), updated_at = now()
		WHERE project_id = $1 AND path <@ $2::ltree AND deleted_at IS NULL`, projectID, w.path); err != nil {
		return err
	}
	if err := snapshotActiveSprint(ctx, tx, projectID); err != nil {
		return err
	}
	return audit(ctx, tx, a, "work_item", w.ID, "delete", w, nil)
}

// canParent enforces the first-cut hierarchy rule: milestones are leaves.
// Per-project type sets (FR-301) will extend this.
func canParent(parentType string) error {
	if parentType == "milestone" {
		return apperr.Invalid("parent_id", "a milestone cannot have children")
	}
	return nil
}

func checkSprint(ctx context.Context, tx pgx.Tx, projectID string, id *string) error {
	if id == nil {
		return nil
	}
	if !uuidRe.MatchString(*id) {
		return apperr.Invalid("sprint_id", "must be a UUID")
	}
	var state string
	err := tx.QueryRow(ctx, `SELECT state FROM sprint WHERE id = $1 AND project_id = $2`, *id, projectID).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.Invalid("sprint_id", "no such sprint in this project")
	}
	if err == nil && state == "closed" {
		return apperr.Invalid("sprint_id", "the sprint is closed")
	}
	return err
}

func checkPercent(v *int) error {
	if v != nil && (*v < 0 || *v > 100) {
		return apperr.Invalid("percent_complete", "must be between 0 and 100")
	}
	return nil
}
