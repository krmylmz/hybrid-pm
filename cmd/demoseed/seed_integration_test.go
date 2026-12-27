package main

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/auth"
	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/dbtest"
)

// TestSeed runs the whole demo seed against a fresh database as the
// non-owner app role (so RLS applies, as in production) and checks that
// every part of the demo got data.
func TestSeed(t *testing.T) {
	if testing.Short() {
		t.Skip("slow: seeds the whole demo organization")
	}
	ownerURL := dbtest.FreshDB(t)
	ctx := context.Background()
	if _, err := db.Migrate(ctx, ownerURL); err != nil {
		t.Fatal(err)
	}
	pool, err := db.Open(ctx, dbtest.AppRole(t, ownerURL))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	today := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	cheap := &auth.Params{Memory: 1024, Time: 1, Threads: 1, KeyLen: 32, SaltLen: 16}
	s := newSeeder(ctx, pool, options{slug: "demo", password: "Demo.2026!", today: today, out: io.Discard, passwordParams: cheap})
	if err := s.seed(); err != nil {
		t.Fatal(err)
	}

	atLeast := map[string]int{
		`select count(*) from project`:                               13,
		`select count(*) from project where status = 'closed'`:       2,
		`select count(*) from work_item`:                             350,
		`select count(*) from dependency`:                            100,
		`select count(*) from sprint where state = 'closed'`:         10,
		`select count(*) from sprint where state = 'active'`:         5,
		`select count(*) from baseline`:                              8,
		`select count(*) from time_entry where status = 'approved'`:  1000,
		`select count(*) from time_entry where status = 'rejected'`:  1,
		`select count(*) from time_entry where overtime_hours > 0`:   1,
		`select count(*) from time_period where closed`:              12,
		`select count(*) from billing where approved_at is not null`: 6,
		`select count(*) from budget_line`:                           10,
		`select count(*) from progress_snapshot`:                     500,
		`select count(*) from sprint_day`:                            50,
		`select count(*) from comment`:                               10,
		`select count(*) from help_request`:                          5,
		`select count(*) from help_comment`:                          6,
		`select count(*) from app_user where status = 'disabled'`:    1,
		`select count(*) from notification where read_at is null`:    20,
		`select count(*) from dependency d join work_item a on a.id = d.predecessor_id join work_item b on b.id = d.successor_id where a.project_id <> b.project_id`: 2,
		`select count(*) from travel_document`:                                10,
		`select count(*) from trip`:                                           6,
		`select count(*) from budget_line where travel_kind is not null`:      13,
		`select count(*) from cost_entry where trip_traveller_id is not null`: 15,
		`select count(distinct status) from trip_traveller`:                   5,
		`select count(*) from approval_rule`:                                  5,
		`select count(*) from budget_change where status = 'pending'`:         3,
		`select count(distinct status) from budget_change`:                    3,
		`select count(*) from project_period where closed`:                    2,
		`select count(*) from project_block`:                                  1,
		`select count(*) from resource_leave`:                                 5,
		`select count(*) from api_token`:                                      3,
	}
	err = db.InTenant(ctx, pool, s.tenantID, func(tx pgx.Tx) error {
		for q, min := range atLeast {
			var n int
			if err := tx.QueryRow(ctx, q).Scan(&n); err != nil {
				t.Errorf("%s: %v", q, err)
				continue
			}
			if n < min {
				t.Errorf("%s = %d, want >= %d", q, n, min)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
