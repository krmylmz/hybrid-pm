package project

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"mime"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
)

// Work item collaboration (FR-309, FR-311, ADR 0022): comments with
// @mentions, attachments, acceptance criteria / checklist and the activity
// history read from the audit log.
//
//   - Anyone who can read the project comments (system viewers and guests
//     stay read-only); authors edit and delete their own comments, project
//     managers delete any.
//   - Attachments and checklist entries need write access.
//   - Attachment bytes are stored in the database (MaxAttachmentBytes each).

// MaxAttachmentBytes is the largest file one attachment may hold.
const MaxAttachmentBytes = 10 << 20

// Comment is one comment on a work item.
type Comment struct {
	ID         string     `json:"id"`
	WorkItemID string     `json:"work_item_id"`
	AuthorID   string     `json:"author_id"`
	Author     string     `json:"author"`
	Body       string     `json:"body"`
	Mentions   []string   `json:"mentions"`
	CreatedAt  time.Time  `json:"created_at"`
	EditedAt   *time.Time `json:"edited_at"`
}

type CommentInput struct {
	Body     string   `json:"body"`
	Mentions []string `json:"mentions"` // user ids
}

// Attachment is a file's metadata.
type Attachment struct {
	ID          string    `json:"id"`
	WorkItemID  string    `json:"work_item_id"`
	FileName    string    `json:"file_name"`
	ContentType string    `json:"content_type"`
	SizeBytes   int64     `json:"size_bytes"`
	SHA256      string    `json:"sha256"`
	UploadedBy  *string   `json:"uploaded_by"`
	Uploader    *string   `json:"uploader"`
	CreatedAt   time.Time `json:"created_at"`
}

// ChecklistItem is an acceptance criterion or a checklist entry.
type ChecklistItem struct {
	ID         string  `json:"id"`
	WorkItemID string  `json:"work_item_id"`
	Kind       string  `json:"kind"` // acceptance, check
	Text       string  `json:"text"`
	Done       bool    `json:"done"`
	Position   float64 `json:"position"`
}

type ChecklistCreate struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

type ChecklistPatch struct {
	Text     Opt[string]  `json:"text"`
	Done     Opt[bool]    `json:"done"`
	Position Opt[float64] `json:"position"`
}

// Change is one field that an update changed.
type Change struct {
	Field string          `json:"field"`
	From  json.RawMessage `json:"from"`
	To    json.RawMessage `json:"to"`
}

// Activity is one entry of a work item's history.
type Activity struct {
	At      time.Time       `json:"at"`
	Actor   *string         `json:"actor"`
	Entity  string          `json:"entity"` // work_item, comment, attachment, checklist_item, assignment, ...
	Action  string          `json:"action"`
	Changes []Change        `json:"changes,omitempty"` // work item updates
	Summary json.RawMessage `json:"summary,omitempty"` // the other entity as written
}

// itemFor loads a live work item and checks access to its project.
func itemFor(ctx context.Context, tx pgx.Tx, a Actor, ref string, need Access) (WorkItem, error) {
	w, err := getItem(ctx, tx, ref, false)
	if err != nil {
		return w, err
	}
	if err := requireFor(ctx, tx, a, w.projectID, need, "work item"); err != nil {
		return w, err
	}
	if need >= AccessWrite {
		return w, writableProject(ctx, tx, w.projectID)
	}
	return w, nil
}

const commentCols = `c.id, c.work_item_id, c.author_id, u.display_name, c.body, c.mentions::text[], c.created_at, c.edited_at`
const commentFrom = ` FROM comment c JOIN app_user u ON u.id = c.author_id`

func scanComment(row pgx.Row) (Comment, error) {
	var c Comment
	err := row.Scan(&c.ID, &c.WorkItemID, &c.AuthorID, &c.Author, &c.Body, &c.Mentions, &c.CreatedAt, &c.EditedAt)
	if c.Mentions == nil {
		c.Mentions = []string{}
	}
	return c, err
}

// ListComments returns a work item's comments, oldest first.
func (s *Service) ListComments(ctx context.Context, a Actor, ref string) ([]Comment, error) {
	out := []Comment{}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		w, err := itemFor(ctx, tx, a, ref, AccessRead)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+commentCols+commentFrom+`
			WHERE c.work_item_id = $1 AND c.deleted_at IS NULL ORDER BY c.created_at, c.id`, w.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			c, err := scanComment(rows)
			if err != nil {
				return err
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	return out, err
}

func validBody(body string) (string, error) {
	body = strings.TrimSpace(body)
	if body == "" || utf8.RuneCountInString(body) > 20000 {
		return "", apperr.Invalid("body", "required, at most 20000 characters")
	}
	return body, nil
}

// checkMentions keeps distinct mentioned users who can see the project.
func checkMentions(ctx context.Context, tx pgx.Tx, projectID string, ids []string) ([]string, error) {
	out := []string{}
	for _, id := range ids {
		if !uuidRe.MatchString(id) {
			return nil, apperr.Invalid("mentions", "must be user ids")
		}
		if slices.Contains(out, id) {
			continue
		}
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM app_user u WHERE u.id = $1 AND u.status <> 'disabled'
				AND (u.role IN ('admin', 'pmo') OR EXISTS (SELECT 1 FROM project_member m WHERE m.project_id = $2 AND m.user_id = u.id)))`,
			id, projectID).Scan(&ok); err != nil {
			return nil, err
		}
		if !ok {
			return nil, apperr.Invalid("mentions", "a mentioned user cannot see this project")
		}
		out = append(out, id)
	}
	return out, nil
}

// AddComment comments on a work item; anyone who can read it may.
func (s *Service) AddComment(ctx context.Context, a Actor, ref string, in CommentInput) (Comment, error) {
	body, err := validBody(in.Body)
	if err != nil {
		return Comment{}, err
	}
	if len(in.Mentions) > 50 {
		return Comment{}, apperr.Invalid("mentions", "at most 50")
	}
	var c Comment
	err = db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		w, err := itemFor(ctx, tx, a, ref, AccessRead)
		if err != nil {
			return err
		}
		if err := writableProject(ctx, tx, w.projectID); err != nil {
			return err
		}
		mentions, err := checkMentions(ctx, tx, w.projectID, in.Mentions)
		if err != nil {
			return err
		}
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO comment (tenant_id, work_item_id, author_id, body, mentions)
			VALUES (app.current_tenant(), $1, $2, $3, $4::uuid[]) RETURNING id`, w.ID, a.UserID, body, mentions).Scan(&id); err != nil {
			return mapDBError(err)
		}
		if c, err = scanComment(tx.QueryRow(ctx, `SELECT `+commentCols+commentFrom+` WHERE c.id = $1`, id)); err != nil {
			return err
		}
		if err := onComment(ctx, tx, a, w, c); err != nil {
			return err
		}
		return audit(ctx, tx, a, "comment", c.ID, "create", nil, c)
	})
	return c, err
}

// commentFor loads a live comment and its project.
func commentFor(ctx context.Context, tx pgx.Tx, a Actor, id string) (Comment, string, error) {
	if !uuidRe.MatchString(id) {
		return Comment{}, "", apperr.NotFound("comment")
	}
	var projectID string
	c, err := scanComment(tx.QueryRow(ctx, `SELECT `+commentCols+commentFrom+`
		JOIN work_item w ON w.id = c.work_item_id
		WHERE c.id = $1 AND c.deleted_at IS NULL AND w.deleted_at IS NULL FOR UPDATE OF c`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return c, "", apperr.NotFound("comment")
	}
	if err != nil {
		return c, "", err
	}
	if err := tx.QueryRow(ctx, `SELECT project_id FROM work_item WHERE id = $1`, c.WorkItemID).Scan(&projectID); err != nil {
		return c, "", err
	}
	if err := requireFor(ctx, tx, a, projectID, AccessRead, "comment"); err != nil {
		return c, "", err
	}
	return c, projectID, nil
}

// UpdateComment edits one's own comment.
func (s *Service) UpdateComment(ctx context.Context, a Actor, id string, in CommentInput) (Comment, error) {
	body, err := validBody(in.Body)
	if err != nil {
		return Comment{}, err
	}
	var c Comment
	err = db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		before, projectID, err := commentFor(ctx, tx, a, id)
		if err != nil {
			return err
		}
		if before.AuthorID != a.UserID {
			return apperr.Forbidden("only the author edits a comment")
		}
		if err := writableProject(ctx, tx, projectID); err != nil {
			return err
		}
		mentions, err := checkMentions(ctx, tx, projectID, in.Mentions)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE comment SET body = $2, mentions = $3::uuid[], edited_at = now() WHERE id = $1`,
			before.ID, body, mentions); err != nil {
			return mapDBError(err)
		}
		if c, err = scanComment(tx.QueryRow(ctx, `SELECT `+commentCols+commentFrom+` WHERE c.id = $1`, before.ID)); err != nil {
			return err
		}
		return audit(ctx, tx, a, "comment", c.ID, "update", before, c)
	})
	return c, err
}

// DeleteComment removes a comment: its author, or a project manager.
func (s *Service) DeleteComment(ctx context.Context, a Actor, id string) error {
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		c, projectID, err := commentFor(ctx, tx, a, id)
		if err != nil {
			return err
		}
		if c.AuthorID != a.UserID {
			if _, err := require(ctx, tx, a, projectID, AccessManage); err != nil {
				return apperr.Forbidden("only the author or a project manager deletes a comment")
			}
		}
		if err := writableProject(ctx, tx, projectID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE comment SET deleted_at = now() WHERE id = $1`, c.ID); err != nil {
			return err
		}
		return audit(ctx, tx, a, "comment", c.ID, "delete", c, nil)
	})
}

const attachmentCols = `t.id, t.work_item_id, t.file_name, t.content_type, t.size_bytes, t.sha256, t.uploaded_by, u.display_name, t.created_at`
const attachmentFrom = ` FROM attachment t LEFT JOIN app_user u ON u.id = t.uploaded_by`

func scanAttachment(row pgx.Row) (Attachment, error) {
	var t Attachment
	err := row.Scan(&t.ID, &t.WorkItemID, &t.FileName, &t.ContentType, &t.SizeBytes, &t.SHA256, &t.UploadedBy, &t.Uploader, &t.CreatedAt)
	return t, err
}

// ListAttachments returns a work item's files, newest first.
func (s *Service) ListAttachments(ctx context.Context, a Actor, ref string) ([]Attachment, error) {
	out := []Attachment{}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		w, err := itemFor(ctx, tx, a, ref, AccessRead)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+attachmentCols+attachmentFrom+`
			WHERE t.work_item_id = $1 AND t.deleted_at IS NULL ORDER BY t.created_at DESC, t.id`, w.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			t, err := scanAttachment(rows)
			if err != nil {
				return err
			}
			out = append(out, t)
		}
		return rows.Err()
	})
	return out, err
}

// cleanFileName keeps the base name, without control characters or quotes.
func cleanFileName(name string) string {
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '"' || r == '/' {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if name == "" || name == "." {
		return "file"
	}
	for utf8.RuneCountInString(name) > 200 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	return name
}

// cleanContentType keeps a well-formed media type, else octet-stream.
func cleanContentType(ct string) string {
	mt, _, err := mime.ParseMediaType(ct)
	if err != nil || mt == "" || len(mt) > 100 {
		return "application/octet-stream"
	}
	return mt
}

// AddAttachment stores a file on a work item (write access).
func (s *Service) AddAttachment(ctx context.Context, a Actor, ref, fileName, contentType string, data []byte) (Attachment, error) {
	if len(data) > MaxAttachmentBytes {
		return Attachment{}, apperr.Invalid("file", "at most 10 MB")
	}
	if len(data) == 0 {
		return Attachment{}, apperr.Invalid("file", "empty file")
	}
	sum := sha256.Sum256(data)
	var t Attachment
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		w, err := itemFor(ctx, tx, a, ref, AccessWrite)
		if err != nil {
			return err
		}
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO attachment (tenant_id, work_item_id, file_name, content_type, size_bytes, sha256, uploaded_by)
			VALUES (app.current_tenant(), $1, $2, $3, $4, $5, $6) RETURNING id`,
			w.ID, cleanFileName(fileName), cleanContentType(contentType), len(data), hex.EncodeToString(sum[:]), nilIfEmpty(a.UserID)).Scan(&id); err != nil {
			return mapDBError(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO attachment_blob (attachment_id, tenant_id, data) VALUES ($1, app.current_tenant(), $2)`, id, data); err != nil {
			return err
		}
		if t, err = scanAttachment(tx.QueryRow(ctx, `SELECT `+attachmentCols+attachmentFrom+` WHERE t.id = $1`, id)); err != nil {
			return err
		}
		return audit(ctx, tx, a, "attachment", t.ID, "create", nil, t)
	})
	return t, err
}

// attachmentFor loads a live attachment of a live item and checks access.
func attachmentFor(ctx context.Context, tx pgx.Tx, a Actor, id string, need Access) (Attachment, error) {
	if !uuidRe.MatchString(id) {
		return Attachment{}, apperr.NotFound("attachment")
	}
	var projectID string
	var t Attachment
	err := tx.QueryRow(ctx, `SELECT `+attachmentCols+`, w.project_id`+attachmentFrom+`
		JOIN work_item w ON w.id = t.work_item_id
		WHERE t.id = $1 AND t.deleted_at IS NULL AND w.deleted_at IS NULL`, id).Scan(&t.ID, &t.WorkItemID, &t.FileName,
		&t.ContentType, &t.SizeBytes, &t.SHA256, &t.UploadedBy, &t.Uploader, &t.CreatedAt, &projectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, apperr.NotFound("attachment")
	}
	if err != nil {
		return t, err
	}
	if err := requireFor(ctx, tx, a, projectID, need, "attachment"); err != nil {
		return t, err
	}
	if need >= AccessWrite {
		return t, writableProject(ctx, tx, projectID)
	}
	return t, nil
}

// GetAttachment returns a file's metadata and bytes.
func (s *Service) GetAttachment(ctx context.Context, a Actor, id string) (Attachment, []byte, error) {
	var t Attachment
	var data []byte
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		var err error
		if t, err = attachmentFor(ctx, tx, a, id, AccessRead); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT data FROM attachment_blob WHERE attachment_id = $1`, t.ID).Scan(&data)
	})
	return t, data, err
}

// DeleteAttachment removes a file (write access); the bytes go at once.
func (s *Service) DeleteAttachment(ctx context.Context, a Actor, id string) error {
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		t, err := attachmentFor(ctx, tx, a, id, AccessWrite)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE attachment SET deleted_at = now() WHERE id = $1`, t.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM attachment_blob WHERE attachment_id = $1`, t.ID); err != nil {
			return err
		}
		return audit(ctx, tx, a, "attachment", t.ID, "delete", t, nil)
	})
}

const checklistCols = `id, work_item_id, kind, text, done, position`

func scanChecklist(row pgx.Row) (ChecklistItem, error) {
	var c ChecklistItem
	err := row.Scan(&c.ID, &c.WorkItemID, &c.Kind, &c.Text, &c.Done, &c.Position)
	return c, err
}

// ListChecklist returns acceptance criteria, then checklist entries.
func (s *Service) ListChecklist(ctx context.Context, a Actor, ref string) ([]ChecklistItem, error) {
	out := []ChecklistItem{}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		w, err := itemFor(ctx, tx, a, ref, AccessRead)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+checklistCols+` FROM checklist_item WHERE work_item_id = $1
			ORDER BY kind, position, created_at, id`, w.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			c, err := scanChecklist(rows)
			if err != nil {
				return err
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	return out, err
}

func validCheckText(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > 1000 {
		return "", apperr.Invalid("text", "required, at most 1000 characters")
	}
	return s, nil
}

// AddChecklistItem adds an acceptance criterion or a checklist entry.
func (s *Service) AddChecklistItem(ctx context.Context, a Actor, ref string, in ChecklistCreate) (ChecklistItem, error) {
	if in.Kind != "acceptance" && in.Kind != "check" {
		return ChecklistItem{}, apperr.Invalid("kind", "acceptance or check")
	}
	text, err := validCheckText(in.Text)
	if err != nil {
		return ChecklistItem{}, err
	}
	var c ChecklistItem
	err = db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		w, err := itemFor(ctx, tx, a, ref, AccessWrite)
		if err != nil {
			return err
		}
		if c, err = scanChecklist(tx.QueryRow(ctx, `INSERT INTO checklist_item (tenant_id, work_item_id, kind, text, position)
			VALUES (app.current_tenant(), $1, $2, $3,
				(SELECT coalesce(max(position), 0) + 1 FROM checklist_item WHERE work_item_id = $1 AND kind = $2))
			RETURNING `+checklistCols, w.ID, in.Kind, text)); err != nil {
			return mapDBError(err)
		}
		return audit(ctx, tx, a, "checklist_item", c.ID, "create", nil, c)
	})
	return c, err
}

// checklistFor loads a checklist entry of a live item and checks access.
func checklistFor(ctx context.Context, tx pgx.Tx, a Actor, id string) (ChecklistItem, error) {
	if !uuidRe.MatchString(id) {
		return ChecklistItem{}, apperr.NotFound("checklist item")
	}
	var projectID string
	var c ChecklistItem
	err := tx.QueryRow(ctx, `SELECT c.id, c.work_item_id, c.kind, c.text, c.done, c.position, w.project_id
		FROM checklist_item c JOIN work_item w ON w.id = c.work_item_id
		WHERE c.id = $1 AND w.deleted_at IS NULL FOR UPDATE OF c`, id).Scan(&c.ID, &c.WorkItemID, &c.Kind, &c.Text, &c.Done, &c.Position, &projectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, apperr.NotFound("checklist item")
	}
	if err != nil {
		return c, err
	}
	if err := requireFor(ctx, tx, a, projectID, AccessWrite, "checklist item"); err != nil {
		return c, err
	}
	return c, writableProject(ctx, tx, projectID)
}

// UpdateChecklistItem ticks, renames or moves an entry.
func (s *Service) UpdateChecklistItem(ctx context.Context, a Actor, id string, in ChecklistPatch) (ChecklistItem, error) {
	var c ChecklistItem
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		before, err := checklistFor(ctx, tx, a, id)
		if err != nil {
			return err
		}
		u := &update{}
		if in.Text.Set {
			t, err := validCheckText(in.Text.V)
			if err != nil || !in.Text.Valid {
				return apperr.Invalid("text", "required, at most 1000 characters")
			}
			u.set("text", "", t)
		}
		if in.Done.Set {
			if !in.Done.Valid {
				return apperr.Invalid("done", "true or false")
			}
			u.set("done", "", in.Done.V)
		}
		if in.Position.Set {
			if !in.Position.Valid {
				return apperr.Invalid("position", "a number")
			}
			u.set("position", "", in.Position.V)
		}
		c = before
		if len(u.sets) == 0 {
			return nil
		}
		if c, err = scanChecklist(tx.QueryRow(ctx, `UPDATE checklist_item SET `+u.clause()+` WHERE id = `+u.bind(before.ID)+
			` RETURNING `+checklistCols, u.args...)); err != nil {
			return mapDBError(err)
		}
		return audit(ctx, tx, a, "checklist_item", c.ID, "update", before, c)
	})
	return c, err
}

// DeleteChecklistItem removes an entry.
func (s *Service) DeleteChecklistItem(ctx context.Context, a Actor, id string) error {
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		c, err := checklistFor(ctx, tx, a, id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM checklist_item WHERE id = $1`, c.ID); err != nil {
			return err
		}
		return audit(ctx, tx, a, "checklist_item", c.ID, "delete", c, nil)
	})
}

// ignoredChanges are derived or bookkeeping fields left out of the history.
var ignoredChanges = map[string]bool{"updated_at": true, "created_at": true, "wbs": true, "assignee_id": true,
	"project_key": true, "key": true, "id": true}

// diffFields lists the top-level fields that differ between two JSON objects.
func diffFields(before, after []byte) []Change {
	var b, a map[string]json.RawMessage
	if json.Unmarshal(before, &b) != nil || json.Unmarshal(after, &a) != nil {
		return nil
	}
	var out []Change
	for k, av := range a {
		if ignoredChanges[k] {
			continue
		}
		bv, ok := b[k]
		if !ok || string(bv) != string(av) {
			if !ok {
				bv = json.RawMessage("null")
			}
			out = append(out, Change{Field: k, From: bv, To: av})
		}
	}
	slices.SortFunc(out, func(x, y Change) int { return strings.Compare(x.Field, y.Field) })
	return out
}

// WorkItemActivity returns the newest 200 history entries of a work item:
// its own changes and those of its comments, files, checklist, assignments
// and time entries.
func (s *Service) WorkItemActivity(ctx context.Context, a Actor, ref string) ([]Activity, error) {
	out := []Activity{}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		w, err := itemFor(ctx, tx, a, ref, AccessRead)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT l.at, u.display_name, l.entity, l.action, l.before, l.after
			FROM audit_log l LEFT JOIN app_user u ON u.id = l.actor_id
			WHERE (l.entity = 'work_item' AND l.entity_id = $1)
				OR (l.entity <> 'work_item' AND (coalesce(l.after, l.before) ->> 'work_item_id') = $1::text)
			ORDER BY l.at DESC, l.id DESC LIMIT 200`, w.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var e Activity
			var before, after []byte
			if err := rows.Scan(&e.At, &e.Actor, &e.Entity, &e.Action, &before, &after); err != nil {
				return err
			}
			switch {
			case e.Entity == "work_item" && before != nil && after != nil:
				e.Changes = diffFields(before, after)
				if len(e.Changes) == 0 {
					continue
				}
			case e.Entity != "work_item":
				if after != nil {
					e.Summary = after
				} else {
					e.Summary = before
				}
			}
			out = append(out, e)
		}
		return rows.Err()
	})
	return out, err
}
