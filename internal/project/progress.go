package project

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/schedule"
)

// Progress history (ADR 0041): a project's percent complete over time from
// the daily progress snapshots. Percent = the leaves' percent complete
// (percent_complete, else 100 % when done) weighted by estimated hours, or
// by count when no leaf has an estimate. Today's point uses current values.

type ProgressPoint struct {
	Date    string  `json:"date"`
	Percent float64 `json:"percent"` // 0..100
	Done    int     `json:"done"`    // leaves at 100 %
}

type ProgressHistory struct {
	ProjectKey string          `json:"project_key"`
	Weighting  string          `json:"weighting"` // hours or count
	Leaves     int             `json:"leaves"`
	Points     []ProgressPoint `json:"points"`
}

type progLeaf struct {
	id      string
	weight  float64
	current float64
}

// computeProgress is the pure part: weekly points from first to today.
func computeProgress(leaves []progLeaf, hist map[string][]progSnap, first, today schedule.Day) []ProgressPoint {
	out := []ProgressPoint{}
	if len(leaves) == 0 || first > today {
		return out
	}
	total := 0.0
	for _, l := range leaves {
		total += l.weight
	}
	step := schedule.Day(7)
	for (today-first)/step > 104 {
		step *= 2
	}
	at := func(t schedule.Day) ProgressPoint {
		sum, done := 0.0, 0
		for _, l := range leaves {
			p := l.current
			if t < today {
				p = percentAt(hist[l.id], t)
			}
			sum += l.weight * p
			if p >= 1 {
				done++
			}
		}
		return ProgressPoint{Date: t.String(), Percent: round2(sum / total * 100), Done: done}
	}
	for t := first; t < today; t += step {
		out = append(out, at(t))
	}
	return append(out, at(today))
}

// ProjectProgressHistory returns the project's weekly percent complete.
func (s *Service) ProjectProgressHistory(ctx context.Context, a Actor, key string) (ProgressHistory, error) {
	var out ProgressHistory
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		p, err := projectFor(ctx, tx, a, key, AccessRead)
		if err != nil {
			return err
		}
		out.ProjectKey = p.Key
		leaves, weighting, hist, err := progressInputs(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		out.Weighting, out.Leaves = weighting, len(leaves)
		today := schedule.Day(time.Now().UTC().Unix() / 86400)
		first := today
		for _, h := range hist {
			if len(h) > 0 && h[0].day < first {
				first = h[0].day
			}
		}
		if p.StartDate != nil {
			if d, err := schedule.ParseDay(*p.StartDate); err == nil && d < first {
				first = d
			}
		}
		out.Points = computeProgress(leaves, hist, first, today)
		return nil
	})
	return out, err
}

// progressInputs reads a project's leaves (weights, current percent) and
// their daily percent snapshots.
func progressInputs(ctx context.Context, tx pgx.Tx, projectID string) ([]progLeaf, string, map[string][]progSnap, error) {
	items, err := loadTree(ctx, tx, projectID)
	if err != nil {
		return nil, "", nil, err
	}
	parent := map[string]bool{}
	for _, w := range items {
		if w.ParentID != nil {
			parent[*w.ParentID] = true
		}
	}
	var leaves []progLeaf
	hours := 0.0
	for _, w := range items {
		if parent[w.ID] {
			continue
		}
		l := progLeaf{id: w.ID, current: percentOf(w.PercentComplete, w.Status)}
		if w.EstimateHours != nil {
			l.weight = *w.EstimateHours
			hours += l.weight
		}
		leaves = append(leaves, l)
	}
	weighting := "hours"
	if hours == 0 {
		weighting = "count"
		for i := range leaves {
			leaves[i].weight = 1
		}
	}
	hist, err := loadProgressHistory(ctx, tx, projectID)
	return leaves, weighting, hist, err
}

// progressOn is a project's percent complete (0..1) on day t: snapshots
// before today, current values from today on. Nil without leaves.
func progressOn(leaves []progLeaf, hist map[string][]progSnap, t, today schedule.Day) *float64 {
	total, sum := 0.0, 0.0
	for _, l := range leaves {
		p := l.current
		if t < today {
			p = percentAt(hist[l.id], t)
		}
		total += l.weight
		sum += l.weight * p
	}
	if total == 0 {
		return nil
	}
	v := sum / total
	return &v
}
