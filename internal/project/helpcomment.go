package project

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
)

// Comments on help requests (ADR 0049). The rules are those of work item
// comments (ADR 0022): anyone who can read the project comments, also after
// the request is closed; authors edit and delete their own, project managers
// delete any. The requester, the helper and earlier commenters are notified.

// HelpComment is one comment on a help request.
type HelpComment struct {
	ID            string     `json:"id"`
	HelpRequestID string     `json:"help_request_id"`
	WorkItemID    string     `json:"work_item_id"`
	AuthorID      string     `json:"author_id"`
	Author        string     `json:"author"`
	Body          string     `json:"body"`
	Mentions      []string   `json:"mentions"`
	CreatedAt     time.Time  `json:"created_at"`
	EditedAt      *time.Time `json:"edited_at"`
}

const helpCommentQuery = `SELECT c.id, c.help_request_id, h.work_item_id, c.author_id, u.display_name, c.body, c.mentions::text[],
	c.created_at, c.edited_at
	FROM help_comment c JOIN help_request h ON h.id = c.help_request_id JOIN app_user u ON u.id = c.author_id
	WHERE c.deleted_at IS NULL AND `

func scanHelpComment(row pgx.CollectableRow) (HelpComment, error) {
	var c HelpComment
	err := row.Scan(&c.ID, &c.HelpRequestID, &c.WorkItemID, &c.AuthorID, &c.Author, &c.Body, &c.Mentions, &c.CreatedAt, &c.EditedAt)
	if c.Mentions == nil {
		c.Mentions = []string{}
	}
	return c, err
}

func getHelpComment(ctx context.Context, tx pgx.Tx, id string) (HelpComment, error) {
	if !uuidRe.MatchString(id) {
		return HelpComment{}, apperr.NotFound("comment")
	}
	rows, err := tx.Query(ctx, helpCommentQuery+`c.id = $1 FOR UPDATE OF c`, id)
	if err != nil {
		return HelpComment{}, err
	}
	c, err := pgx.CollectExactlyOneRow(rows, scanHelpComment)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, apperr.NotFound("comment")
	}
	return c, err
}

func validHelpComment(in CommentInput) (string, error) {
	body := strings.TrimSpace(in.Body)
	if body == "" || utf8.RuneCountInString(body) > 5000 {
		return "", apperr.Invalid("body", "required, at most 5000 characters")
	}
	if len(in.Mentions) > 50 {
		return "", apperr.Invalid("mentions", "at most 50")
	}
	return body, nil
}

// helpProject is the project of a help request, for writing to it.
func helpProject(ctx context.Context, tx pgx.Tx, helpID string) (string, error) {
	var id string
	if err := tx.QueryRow(ctx, `SELECT project_id FROM help_request WHERE id = $1`, helpID).Scan(&id); err != nil {
		return "", err
	}
	return id, writableProject(ctx, tx, id)
}

// ListHelpComments returns a help request's comments, oldest first.
func (s *Service) ListHelpComments(ctx context.Context, a Actor, helpID string) ([]HelpComment, error) {
	out := []HelpComment{}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		if _, err := loadHelp(ctx, tx, a, helpID, false); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, helpCommentQuery+`c.help_request_id = $1 ORDER BY c.created_at, c.id`, helpID)
		if err != nil {
			return err
		}
		out, err = pgx.AppendRows(out, rows, scanHelpComment)
		return err
	})
	return out, err
}

// AddHelpComment comments on a help request; anyone who can read it may.
func (s *Service) AddHelpComment(ctx context.Context, a Actor, helpID string, in CommentInput) (HelpComment, error) {
	body, err := validHelpComment(in)
	if err != nil {
		return HelpComment{}, err
	}
	var c HelpComment
	err = db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		h, err := loadHelp(ctx, tx, a, helpID, false)
		if err != nil {
			return err
		}
		projectID, err := helpProject(ctx, tx, h.ID)
		if err != nil {
			return err
		}
		mentions, err := checkMentions(ctx, tx, projectID, in.Mentions)
		if err != nil {
			return err
		}
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO help_comment (tenant_id, help_request_id, author_id, body, mentions)
			VALUES (app.current_tenant(), $1, $2, $3, $4::uuid[]) RETURNING id`, h.ID, a.UserID, body, mentions).Scan(&id); err != nil {
			return mapDBError(err)
		}
		if c, err = getHelpComment(ctx, tx, id); err != nil {
			return err
		}
		if err := onHelpComment(ctx, tx, a, h, c); err != nil {
			return err
		}
		return audit(ctx, tx, a, "help_comment", c.ID, "create", nil, c)
	})
	return c, err
}

// onHelpComment notifies mentioned users, then the requester, the helper
// and everyone who commented before.
func onHelpComment(ctx context.Context, tx pgx.Tx, a Actor, h HelpRequest, c HelpComment) error {
	excerpt := clip(c.Body, 280)
	if err := helpNotifyTo(ctx, tx, a, h, "mention", &excerpt, slices.Clone(c.Mentions)); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT author_id::text FROM help_comment WHERE help_request_id = $1 AND deleted_at IS NULL`, h.ID)
	if err != nil {
		return err
	}
	to, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	to = append(to, h.RequestedBy)
	if h.HelperID != nil {
		to = append(to, *h.HelperID)
	}
	to = slices.DeleteFunc(to, func(u string) bool { return slices.Contains(c.Mentions, u) })
	return helpNotifyTo(ctx, tx, a, h, "help_comment", &excerpt, to)
}

// UpdateHelpComment edits one's own comment.
func (s *Service) UpdateHelpComment(ctx context.Context, a Actor, id string, in CommentInput) (HelpComment, error) {
	body, err := validHelpComment(in)
	if err != nil {
		return HelpComment{}, err
	}
	var c HelpComment
	err = db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		before, err := getHelpComment(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := loadHelp(ctx, tx, a, before.HelpRequestID, false); err != nil {
			return err
		}
		if before.AuthorID != a.UserID {
			return apperr.Forbidden("only the author edits a comment")
		}
		projectID, err := helpProject(ctx, tx, before.HelpRequestID)
		if err != nil {
			return err
		}
		mentions, err := checkMentions(ctx, tx, projectID, in.Mentions)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE help_comment SET body = $2, mentions = $3::uuid[], edited_at = now() WHERE id = $1`,
			before.ID, body, mentions); err != nil {
			return mapDBError(err)
		}
		if c, err = getHelpComment(ctx, tx, before.ID); err != nil {
			return err
		}
		return audit(ctx, tx, a, "help_comment", c.ID, "update", before, c)
	})
	return c, err
}

// DeleteHelpComment removes a comment: its author, or a project manager.
func (s *Service) DeleteHelpComment(ctx context.Context, a Actor, id string) error {
	return db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		c, err := getHelpComment(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := loadHelp(ctx, tx, a, c.HelpRequestID, false); err != nil {
			return err
		}
		projectID, err := helpProject(ctx, tx, c.HelpRequestID)
		if err != nil {
			return err
		}
		if c.AuthorID != a.UserID {
			if _, err := require(ctx, tx, a, projectID, AccessManage); err != nil {
				return apperr.Forbidden("only the author or a project manager deletes a comment")
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE help_comment SET deleted_at = now() WHERE id = $1`, c.ID); err != nil {
			return err
		}
		return audit(ctx, tx, a, "help_comment", c.ID, "delete", c, nil)
	})
}
