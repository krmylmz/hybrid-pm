-- 0010_budget: project and phase budgets (FR-602) and variance thresholds
-- for the budget vs planned vs actual comparison (FR-604).
--
-- budget_line existed since 0001 without an API. A line belongs to the
-- project or to one of its work items (usually a phase); lines add up, so a
-- work item's budget is its own lines plus those of its subtree.

ALTER TABLE budget_line
  ADD COLUMN note       text,
  ADD COLUMN created_at timestamptz NOT NULL DEFAULT now(),
  ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now(),
  ADD CONSTRAINT budget_line_label_ck CHECK (length(btrim(label)) BETWEEN 1 AND 200),
  ADD CONSTRAINT budget_line_currency_ck CHECK (currency ~ '^[A-Z]{3}$'),
  -- Hours are budgeted for labor only.
  ADD CONSTRAINT budget_line_labor_hours_ck CHECK (category = 'labor' OR hours IS NULL);

CREATE INDEX budget_line_project_idx ON budget_line (project_id);
CREATE INDEX budget_line_item_idx ON budget_line (work_item_id) WHERE work_item_id IS NOT NULL;

-- Thresholds in percent of budget: planned or actual at or above warn is
-- amber, at or above alert is red.
ALTER TABLE project
  ADD COLUMN budget_warn_pct  smallint NOT NULL DEFAULT 90,
  ADD COLUMN budget_alert_pct smallint NOT NULL DEFAULT 100,
  ADD CONSTRAINT project_budget_thresholds_ck
    CHECK (budget_warn_pct > 0 AND budget_warn_pct <= budget_alert_pct AND budget_alert_pct <= 1000);
