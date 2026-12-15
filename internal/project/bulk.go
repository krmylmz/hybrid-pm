package project

import (
	"context"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/apperr"
	"github.com/krmylmz/hybrid-pm/internal/db"
)

// Bulk edit (FR-310, ADR 0029): one merge patch, or delete, applied to many
// items of one project in one transaction. Each item goes through the same
// checks, hooks (notifications, sprint snapshot) and audit as a single edit;
// any failure rolls the whole batch back.

const maxBulk = 500

// BulkEdit is the request; exactly one of Patch or Delete.
type BulkEdit struct {
	IDs    []string       `json:"ids"`
	Patch  *WorkItemPatch `json:"patch"`
	Delete bool           `json:"delete"`
}

// BulkResult reports what changed.
type BulkResult struct {
	Updated int `json:"updated"`
	Deleted int `json:"deleted"` // items asked for; their subtrees go too
}

// BulkEditWorkItems applies a bulk edit to items of projectKey.
func (s *Service) BulkEditWorkItems(ctx context.Context, a Actor, projectKey string, in BulkEdit) (BulkResult, error) {
	var res BulkResult
	if len(in.IDs) == 0 || len(in.IDs) > maxBulk {
		return res, apperr.Invalid("ids", "give 1 to %d work items", maxBulk)
	}
	if (in.Patch == nil) == !in.Delete {
		return res, apperr.Invalid("patch", "give either a patch or delete: true")
	}
	var u update
	if in.Patch != nil {
		if in.Patch.Title.Set || in.Patch.Description.Set {
			return res, apperr.Invalid("patch", "title and description cannot be bulk edited")
		}
		var err error
		if u, err = patchSets(*in.Patch); err != nil {
			return res, err
		}
		if len(u.sets) == 0 && !in.Patch.SprintID.Set && !in.Patch.AssigneeID.Set && !in.Patch.ParentID.Set {
			return res, apperr.Invalid("patch", "nothing to change")
		}
	}
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, projectKey, AccessWrite)
		if err != nil {
			return err
		}
		seen := map[string]bool{}
		var items []WorkItem
		for _, ref := range in.IDs {
			w, err := getItem(ctx, tx, ref, true)
			if err != nil || w.projectID != p.ID {
				return apperr.Invalid("ids", "%s is not a work item of %s", ref, p.Key)
			}
			if !seen[w.ID] {
				seen[w.ID] = true
				items = append(items, w)
			}
		}
		if in.Delete {
			// Parents first; children of an already deleted item are gone.
			sort.Slice(items, func(i, j int) bool { return len(items[i].path) < len(items[j].path) })
			var gone []string
			for _, w := range items {
				if under(w.path, gone) {
					continue
				}
				if err := deleteItemTx(ctx, tx, a, w); err != nil {
					return err
				}
				gone = append(gone, w.path)
				res.Deleted++
			}
			return nil
		}
		for _, w := range items {
			if _, err := updateItemTx(ctx, tx, a, w.ID, *in.Patch, u); err != nil {
				return err
			}
			res.Updated++
		}
		return nil
	})
	return res, err
}

func under(path string, roots []string) bool {
	for _, r := range roots {
		if path == r || strings.HasPrefix(path, r+".") {
			return true
		}
	}
	return false
}
