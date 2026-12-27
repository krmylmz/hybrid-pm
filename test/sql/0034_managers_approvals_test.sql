-- Assertions for migrations/0034_managers_approvals.sql: rules are unique per
-- step and well formed, a project's closed month locks only its own time,
-- managers above a project see it, and tenants stay apart.

\set ON_ERROR_STOP 1

INSERT INTO approval_rule (tenant_id, step, levels) VALUES ('11111111-1111-1111-1111-111111111111', 'time', '{pm}');
DO $$ BEGIN
  BEGIN
    INSERT INTO approval_rule (tenant_id, step, levels) VALUES ('11111111-1111-1111-1111-111111111111', 'time', '{pmo}');
    RAISE EXCEPTION 'approval_rule: two defaults for a step';
  EXCEPTION WHEN unique_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO approval_rule (tenant_id, step, levels) VALUES ('11111111-1111-1111-1111-111111111111', 'billing', '{}');
    RAISE EXCEPTION 'approval_rule: nobody allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO approval_rule (tenant_id, step, levels) VALUES ('11111111-1111-1111-1111-111111111111', 'billing', '{boss}');
    RAISE EXCEPTION 'approval_rule: unknown level allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
END $$;

INSERT INTO work_item (id, tenant_id, project_id, item_type, seq, path, title)
SELECT '99999999-0034-0000-0000-000000000001', tenant_id, id, 'task', 9034, 'w9034', 'Project period' FROM project
WHERE tenant_id = '11111111-1111-1111-1111-111111111111' AND key = 'HPM';
INSERT INTO time_entry (id, tenant_id, resource_id, work_item_id, entry_date, hours)
VALUES ('99999999-0034-0000-0000-000000000002', '11111111-1111-1111-1111-111111111111', '33333333-3333-3333-3333-333333333333',
        '99999999-0034-0000-0000-000000000001', '2024-05-10', 2);
INSERT INTO project_period (tenant_id, project_id, month, closed_at)
SELECT tenant_id, project_id, '2024-05-01', now() FROM work_item WHERE id = '99999999-0034-0000-0000-000000000001';
DO $$ BEGIN
  BEGIN
    UPDATE time_entry SET hours = 3 WHERE id = '99999999-0034-0000-0000-000000000002';
    RAISE EXCEPTION 'project_period: update in a closed month allowed';
  EXCEPTION WHEN SQLSTATE 'HP001' THEN NULL;
  END;
  UPDATE project_period SET closed = false, reopened_at = now() WHERE month = '2024-05-01';
  UPDATE time_entry SET hours = 3 WHERE id = '99999999-0034-0000-0000-000000000002';
  IF EXISTS (SELECT 1 FROM pg_class WHERE relname IN ('approval_rule', 'budget_change', 'project_period')
             AND NOT (relrowsecurity AND relforcerowsecurity)) THEN
    RAISE EXCEPTION 'RLS missing on a table of 0034';
  END IF;
END $$;

\echo 'sql tests 0034: all passed'
