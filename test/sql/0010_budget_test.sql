-- Assertions for migrations/0010_budget.sql: budget line and threshold checks.

\set ON_ERROR_STOP 1

INSERT INTO budget_line (tenant_id, project_id, category, label, amount, hours, currency)
SELECT tenant_id, id, 'labor', 'Development', 100000, 1000, 'TRY' FROM project
WHERE tenant_id = '11111111-1111-1111-1111-111111111111' AND key = 'HPM';

DO $$ BEGIN
  BEGIN
    INSERT INTO budget_line (tenant_id, project_id, category, label, amount, hours, currency)
    SELECT tenant_id, id, 'expense', 'Licences', 10, 5, 'TRY' FROM project WHERE key = 'HPM';
    RAISE EXCEPTION 'budget_line: hours on an expense line allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO budget_line (tenant_id, project_id, category, label, amount, currency)
    SELECT tenant_id, id, 'expense', '  ', 10, 'TRY' FROM project WHERE key = 'HPM';
    RAISE EXCEPTION 'budget_line: blank label allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO budget_line (tenant_id, project_id, category, label, amount, currency)
    SELECT tenant_id, id, 'expense', 'x', 10, 'try' FROM project WHERE key = 'HPM';
    RAISE EXCEPTION 'budget_line: lower-case currency allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    UPDATE project SET budget_warn_pct = 120, budget_alert_pct = 100 WHERE key = 'HPM';
    RAISE EXCEPTION 'project: warn threshold above alert allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  IF (SELECT budget_warn_pct FROM project WHERE key = 'HPM' AND tenant_id = '11111111-1111-1111-1111-111111111111') <> 90 THEN
    RAISE EXCEPTION 'project: default warn threshold is not 90';
  END IF;
END $$;

DELETE FROM budget_line WHERE label = 'Development';

\echo 'sql tests 0010: all passed'
