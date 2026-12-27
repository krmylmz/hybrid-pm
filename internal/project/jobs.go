package project

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/krmylmz/hybrid-pm/internal/db"
	"github.com/krmylmz/hybrid-pm/internal/mail"
	"github.com/krmylmz/hybrid-pm/internal/perm"
)

// Background jobs (FR-902, FR-904, ADR 0028): e-mail delivery of queued
// notifications, deadline and milestone reminders, budget threshold
// alerts. The notification table is the queue; no broker.

const (
	deadlineDays   = 2  // deadline_soon: due today .. today+2
	milestoneDays  = 7  // milestone_soon: finishes today .. today+7
	billingDueDays = 30 // billing_due: came due in the last 30 days
	emailBatch     = 100
	emailMaxTries  = 5
	emailMaxAge    = 72 * time.Hour // older pending e-mails are dropped, not sent late
)

// systemActor runs jobs inside a tenant: tenant-wide read access, no user
// (so nobody is skipped as "the actor").
func systemActor(tenantID string) Actor {
	return Actor{TenantID: tenantID, Role: "system", Perms: perm.Of(perm.All())}
}

func (s *Service) tenants(ctx context.Context) ([]string, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id::text FROM tenant ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// RunReminders writes deadline, milestone and budget notifications for
// every tenant; dedupe keys and the stored budget level make it idempotent.
func (s *Service) RunReminders(ctx context.Context, now time.Time) (int, error) {
	ids, err := s.tenants(ctx)
	if err != nil {
		return 0, err
	}
	total := 0
	var errs []error
	for _, t := range ids {
		n, err := s.remindTenant(ctx, systemActor(t), now)
		total += n
		if err != nil {
			errs = append(errs, fmt.Errorf("tenant %s: %w", t, err))
		}
		if _, err := s.autoClosePeriod(ctx, systemActor(t), now); err != nil {
			errs = append(errs, fmt.Errorf("tenant %s period close: %w", t, err))
		}
		n, err = s.remindBillings(ctx, systemActor(t), now)
		total += n
		if err != nil {
			errs = append(errs, fmt.Errorf("tenant %s billings: %w", t, err))
		}
		n, err = s.budgetAlerts(ctx, systemActor(t))
		total += n
		if err != nil {
			errs = append(errs, fmt.Errorf("tenant %s budget: %w", t, err))
		}
	}
	return total, errors.Join(errs...)
}

func countNew(ctx context.Context, tx pgx.Tx) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM notification`).Scan(&n)
	return n, err
}

// remindTenant: open items with a deadline in the next days (assignee and
// watchers) and open milestones finishing soon (also the project's pms).
func (s *Service) remindTenant(ctx context.Context, a Actor, now time.Time) (int, error) {
	today := now.UTC().Format(time.DateOnly)
	added := 0
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		before, err := countNew(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT w.id::text, w.item_type = 'milestone',
				to_char(CASE WHEN w.item_type = 'milestone' THEN coalesce(w.finish_date, w.deadline) ELSE w.deadline END, 'YYYY-MM-DD')
			FROM work_item w JOIN project p ON p.id = w.project_id
			WHERE w.deleted_at IS NULL AND p.archived_at IS NULL AND p.status <> 'closed' AND (
				(w.item_type <> 'milestone' AND w.deadline BETWEEN $1::date AND $1::date + $2::int) OR
				(w.item_type = 'milestone' AND coalesce(w.finish_date, w.deadline) BETWEEN $1::date AND $1::date + $3::int))`,
			today, deadlineDays, milestoneDays)
		if err != nil {
			return err
		}
		type due struct {
			id, day   string
			milestone bool
		}
		var list []due
		for rows.Next() {
			var d due
			if err := rows.Scan(&d.id, &d.milestone, &d.day); err != nil {
				return err
			}
			list = append(list, d)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		done := map[string]map[string]bool{}
		for _, d := range list {
			w, err := getItem(ctx, tx, d.id, false)
			if err != nil {
				return err
			}
			if done[w.projectID] == nil {
				if done[w.projectID], err = doneStatuses(ctx, tx, w.projectID); err != nil {
					return err
				}
			}
			if done[w.projectID][w.Status] {
				continue
			}
			to, err := followers(ctx, tx, w)
			if err != nil {
				return err
			}
			kind, key := "deadline_soon", "deadline:"
			if d.milestone {
				kind, key = "milestone_soon", "milestone:"
				pms, err := projectManagers(ctx, tx, w.projectID)
				if err != nil {
					return err
				}
				to = append(to, pms...)
			}
			n := itemNote(kind, w)
			day := d.day
			n.body, n.dedupe = &day, key+w.ID+":"+d.day
			n.params = map[string]any{"date": d.day}
			if err := notify(ctx, tx, a, to, n); err != nil {
				return err
			}
		}
		after, err := countNew(ctx, tx)
		added = after - before
		return err
	})
	return added, err
}

// remindBillings tells the approvers of a planned billing when its date has
// come, once per billing and date (ADR 0055). Billings that were due long
// ago, before this existed, stay silent.
func (s *Service) remindBillings(ctx context.Context, a Actor, now time.Time) (int, error) {
	added := 0
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		before, err := countNew(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT b.id::text, b.name, to_char(b.due_date, 'YYYY-MM-DD') AS due, p.id::text AS project_id, p.key
			FROM billing b JOIN project p ON p.id = b.project_id
			WHERE b.status = 'planned' AND p.archived_at IS NULL AND b.due_date BETWEEN $1::date - $2::int AND $1::date
			ORDER BY b.due_date, b.id`, now.UTC().Format(time.DateOnly), billingDueDays)
		if err != nil {
			return err
		}
		type due struct{ ID, Name, Due, ProjectID, Key string }
		list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[due])
		if err != nil {
			return err
		}
		for _, d := range list {
			ap, err := approversOf(ctx, tx, a, d.ProjectID, StepBilling)
			if err != nil {
				return err
			}
			n := note{kind: "billing_due", title: clip(d.Key+" · "+d.Name, 300), projectID: d.ProjectID, approver: true,
				dedupe: "billing:" + d.ID + ":" + d.Due, params: map[string]any{"date": d.Due}}
			_, n.body = renderNote("tr", n.kind, n.title, nil, n.params)
			if err := notify(ctx, tx, a, ap.userIDs, n); err != nil {
				return err
			}
		}
		after, err := countNew(ctx, tx)
		added = after - before
		return err
	})
	return added, err
}

func projectManagers(ctx context.Context, tx pgx.Tx, projectID string) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT user_id::text FROM project_member WHERE project_id = $1 AND role = 'pm'`, projectID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

var budgetRank = map[string]int{"none": 0, "green": 1, "amber": 2, "red": 3}

// budgetAlerts tells a project's pms (else the tenant's admins) when its
// budget level rises to amber or red. The level is stored, so a level is
// announced once; when it falls, the stored level follows it down.
func (s *Service) budgetAlerts(ctx context.Context, a Actor) (int, error) {
	type proj struct{ id, key, name, notified string }
	var list []proj
	err := db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT p.id::text, p.key, p.name, p.budget_notified_level FROM project p
			WHERE p.archived_at IS NULL AND EXISTS (SELECT 1 FROM budget_line b WHERE b.project_id = p.id)`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p proj
			if err := rows.Scan(&p.id, &p.key, &p.name, &p.notified); err != nil {
				return err
			}
			list = append(list, p)
		}
		return rows.Err()
	})
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, p := range list {
		b, err := s.ProjectBudget(ctx, a, p.key)
		if err != nil {
			return sent, err
		}
		level := b.Total.Level
		if level == p.notified {
			continue
		}
		err = db.InTenant(ctx, s.Pool, a.TenantID, func(tx pgx.Tx) error {
			// Compare-and-set so two instances do not both announce.
			tag, err := tx.Exec(ctx, `UPDATE project SET budget_notified_level = $2 WHERE id = $1 AND budget_notified_level = $3`,
				p.id, level, p.notified)
			if err != nil || tag.RowsAffected() == 0 || budgetRank[level] <= budgetRank[p.notified] || budgetRank[level] < budgetRank["amber"] {
				return err
			}
			to, err := projectManagers(ctx, tx, p.id)
			if err != nil {
				return err
			}
			if len(to) == 0 {
				rows, err := tx.Query(ctx, `SELECT id::text FROM app_user WHERE role = 'admin' AND status = 'active'`)
				if err != nil {
					return err
				}
				if to, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
					return err
				}
			}
			threshold := b.WarnPct
			if level == "red" {
				threshold = b.AlertPct
			}
			body := level + ": " + fmtPct(worstPct(b.Total)) + " / " + fmtPct(float64(threshold))
			sent++
			params := map[string]any{"level": level, "pct": worstPct(b.Total), "threshold": threshold}
			return notify(ctx, tx, a, to, note{kind: "budget_threshold", title: clip(p.key+" "+p.name, 300), body: &body, projectID: p.id, params: params})
		})
		if err != nil {
			return sent, err
		}
	}
	return sent, nil
}

func worstPct(f BudgetFigures) float64 {
	w := 0.0
	for _, p := range []*float64{f.PlannedPct, f.ActualPct, f.PlannedHoursPct, f.ActualHoursPct} {
		if p != nil && *p > w {
			w = *p
		}
	}
	return w
}

// Mail wording per locale; the in-app labels live in the web client.
var mailLabels = map[string]map[string]string{
	"tr": {"mention": "Sizden bahsedildi", "assigned": "Size atandı", "comment": "Yeni yorum", "status": "Durum değişti",
		"time_submitted": "Onayınızı bekleyen zaman", "time_approved": "Zaman girişi onaylandı",
		"time_rejected": "Zaman girişi reddedildi", "deadline_soon": "Son tarih yaklaşıyor", "milestone_soon": "Kilometre taşı yaklaşıyor",
		"budget_threshold": "Bütçe eşiği aşıldı", "help_raised": "Yardım istendi", "help_taken": "Yardım talebiniz üstlenildi",
		"help_resolved": "Yardım talebi çözüldü", "help_comment": "Yardım talebine yorum", "trip_proposed": "Seyahat planı yanıtınızı bekliyor", "trip_accepted": "Seyahat kabul edildi",
		"trip_declined": "Seyahat reddedildi", "trip_activated": "Seyahatiniz aktifleşti", "trip_cancelled": "Seyahatiniz iptal edildi",
		"budget_requested": "Onayınızı bekleyen bütçe değişikliği", "budget_approved": "Bütçe değişikliği onaylandı", "budget_rejected": "Bütçe değişikliği reddedildi",
		"billing_due": "Onayınızı bekleyen hakediş",
		"by":          "Yapan", "open": "Aç", "prefs": "Bildirim tercihlerinizi Ayarlar ekranından değiştirebilirsiniz."},
	"en": {"mention": "You were mentioned", "assigned": "Assigned to you", "comment": "New comment", "status": "Status changed",
		"time_submitted": "Time waiting for your approval", "time_approved": "Time entry approved",
		"time_rejected": "Time entry rejected", "deadline_soon": "Deadline approaching", "milestone_soon": "Milestone approaching",
		"budget_threshold": "Budget threshold reached", "help_raised": "Help requested", "help_taken": "Someone took your help request",
		"help_resolved": "Help request resolved", "help_comment": "Comment on a help request", "trip_proposed": "A trip plan is waiting for your answer", "trip_accepted": "Trip accepted",
		"trip_declined": "Trip declined", "trip_activated": "Your trip is active", "trip_cancelled": "Your trip was cancelled",
		"budget_requested": "Budget change waiting for your approval", "budget_approved": "Budget change approved", "budget_rejected": "Budget change rejected",
		"billing_due": "Billing waiting for your approval",
		"by":          "By", "open": "Open", "prefs": "You can change your notification preferences in Settings."},
}

// mailFor words a notification in the reader's locale.
func mailFor(locale, kind, title string, body, actor *string, params map[string]any, publicURL string) (subject, text string) {
	l, ok := mailLabels[locale]
	if !ok {
		l = mailLabels["tr"]
	}
	title, body = renderNote(locale, kind, title, body, params)
	subject = "[Hybrid PM] " + l[kind] + ": " + title
	var b strings.Builder
	b.WriteString(l[kind] + "\n\n" + title + "\n")
	if body != nil && *body != "" {
		b.WriteString("\n" + *body + "\n")
	}
	if actor != nil {
		b.WriteString("\n" + l["by"] + ": " + *actor + "\n")
	}
	if publicURL != "" {
		b.WriteString("\n" + l["open"] + ": " + strings.TrimRight(publicURL, "/") + "/\n")
	}
	b.WriteString("\n-- \n" + l["prefs"] + "\n")
	return subject, b.String()
}

// SendEmails delivers pending notification e-mails, a batch per tenant.
// Rows are claimed with SKIP LOCKED so several instances can run it.
func (s *Service) SendEmails(ctx context.Context, sender mail.Sender, publicURL string, now time.Time) (int, error) {
	ids, err := s.tenants(ctx)
	if err != nil {
		return 0, err
	}
	sent := 0
	var errs []error
	for _, t := range ids {
		err := db.InTenant(ctx, s.Pool, t, func(tx pgx.Tx) error {
			// Too old, or the user can no longer receive mail: drop.
			if _, err := tx.Exec(ctx, `UPDATE notification n SET email_state = 'none'
				WHERE n.email_state = 'pending' AND (n.created_at < $1
					OR NOT EXISTS (SELECT 1 FROM app_user u WHERE u.id = n.user_id AND u.status = 'active'))`,
				now.Add(-emailMaxAge)); err != nil {
				return err
			}
			rows, err := tx.Query(ctx, `
				SELECT n.id, n.kind, n.title, n.body, u.email, u.locale, a.display_name, n.params
				FROM notification n JOIN app_user u ON u.id = n.user_id LEFT JOIN app_user a ON a.id = n.actor_id
				WHERE n.email_state = 'pending' ORDER BY n.created_at LIMIT $1
				FOR UPDATE OF n SKIP LOCKED`, emailBatch)
			if err != nil {
				return err
			}
			type job struct {
				id, kind, title, to, locale string
				body, actor                 *string
				params                      map[string]any
			}
			var jobs []job
			for rows.Next() {
				var j job
				if err := rows.Scan(&j.id, &j.kind, &j.title, &j.body, &j.to, &j.locale, &j.actor, &j.params); err != nil {
					rows.Close()
					return err
				}
				jobs = append(jobs, j)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
			for _, j := range jobs {
				subject, text := mailFor(j.locale, j.kind, j.title, j.body, j.actor, j.params, publicURL)
				if err := sender.Send(ctx, mail.Message{To: j.to, Subject: subject, Text: text}); err != nil {
					errs = append(errs, err)
					if _, err := tx.Exec(ctx, `UPDATE notification SET email_tries = email_tries + 1,
						email_state = CASE WHEN email_tries + 1 >= $2 THEN 'failed' ELSE 'pending' END WHERE id = $1`,
						j.id, emailMaxTries); err != nil {
						return err
					}
					continue
				}
				if _, err := tx.Exec(ctx, `UPDATE notification SET email_state = 'sent', emailed_at = now(),
					email_tries = email_tries + 1 WHERE id = $1`, j.id); err != nil {
					return err
				}
				sent++
			}
			return nil
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("tenant %s: %w", t, err))
		}
	}
	return sent, errors.Join(errs...)
}

// RunJobs runs e-mail delivery every tick and reminders once an hour
// until ctx ends. A nil sender skips e-mail (prod without SMTP).
func (s *Service) RunJobs(ctx context.Context, log *slog.Logger, sender mail.Sender, publicURL string, tick time.Duration) {
	var lastRemind time.Time
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		now := time.Now()
		if now.Sub(lastRemind) >= time.Hour {
			if n, err := s.RunReminders(ctx, now); err != nil {
				log.Error("reminders", "err", err)
			} else if n > 0 {
				log.Info("reminders", "notifications", n)
			}
			lastRemind = now
		}
		if sender != nil {
			if n, err := s.SendEmails(ctx, sender, publicURL, now); err != nil {
				log.Error("notification e-mail", "err", err)
			} else if n > 0 {
				log.Info("notification e-mail", "sent", n)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
