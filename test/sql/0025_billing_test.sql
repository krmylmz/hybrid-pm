-- Assertions for migrations/0025_billing.sql: approved billings are locked,
-- time and costs up to the last approved billing are closed, RLS.

\set ON_ERROR_STOP 1

INSERT INTO work_item (id, tenant_id, project_id, item_type, seq, path, title)
SELECT '99999999-0025-0000-0000-000000000001', tenant_id, id, 'task', 9025, 'w9025', 'Billed' FROM project
WHERE tenant_id = '11111111-1111-1111-1111-111111111111' AND key = 'HPM';
INSERT INTO time_entry (id, tenant_id, resource_id, work_item_id, entry_date, hours)
VALUES ('99999999-0025-0000-0000-000000000002', '11111111-1111-1111-1111-111111111111', '33333333-3333-3333-3333-333333333333',
        '99999999-0025-0000-0000-000000000001', '2025-06-10', 2);
INSERT INTO project_contract (project_id, tenant_id, contract_value, currency)
SELECT id, tenant_id, 1000, 'USD' FROM project WHERE tenant_id = '11111111-1111-1111-1111-111111111111' AND key = 'HPM';
INSERT INTO cost_entry (tenant_id, project_id, entry_date, category, description, amount, currency)
SELECT tenant_id, id, '2025-06-05', 'license', 'IDE', 10, 'USD' FROM project WHERE tenant_id = '11111111-1111-1111-1111-111111111111' AND key = 'HPM';
INSERT INTO billing (id, tenant_id, project_id, seq, name, kind, percent, due_date, status, approved_at, snapshot)
SELECT '99999999-0025-0000-0000-000000000003', tenant_id, id, 1, 'Avans', 'advance', 10, '2025-06-30', 'approved', now(), '{}'
FROM project WHERE tenant_id = '11111111-1111-1111-1111-111111111111' AND key = 'HPM';

DO $$ BEGIN
  BEGIN
    UPDATE billing SET percent = 20 WHERE id = '99999999-0025-0000-0000-000000000003';
    RAISE EXCEPTION 'approved billing changed';
  EXCEPTION WHEN SQLSTATE 'HP002' THEN NULL;
  END;
  BEGIN
    DELETE FROM billing WHERE id = '99999999-0025-0000-0000-000000000003';
    RAISE EXCEPTION 'approved billing deleted';
  EXCEPTION WHEN SQLSTATE 'HP002' THEN NULL;
  END;
  BEGIN
    UPDATE time_entry SET hours = 3 WHERE id = '99999999-0025-0000-0000-000000000002';
    RAISE EXCEPTION 'billed time changed';
  EXCEPTION WHEN SQLSTATE 'HP002' THEN NULL;
  END;
  BEGIN
    INSERT INTO time_entry (tenant_id, resource_id, work_item_id, entry_date, hours)
    VALUES ('11111111-1111-1111-1111-111111111111', '33333333-3333-3333-3333-333333333333', '99999999-0025-0000-0000-000000000001', '2025-06-30', 1);
    RAISE EXCEPTION 'time logged in a billed period';
  EXCEPTION WHEN SQLSTATE 'HP002' THEN NULL;
  END;
  BEGIN
    UPDATE cost_entry SET amount = 11 WHERE description = 'IDE';
    RAISE EXCEPTION 'billed cost changed';
  EXCEPTION WHEN SQLSTATE 'HP002' THEN NULL;
  END;
  BEGIN
    INSERT INTO billing (tenant_id, project_id, seq, name, kind, percent, due_date, status)
    SELECT tenant_id, id, 2, 'Bad', 'advance', 10, '2025-07-30', 'approved' FROM project
    WHERE tenant_id = '11111111-1111-1111-1111-111111111111' AND key = 'HPM';
    RAISE EXCEPTION 'approved billing without snapshot allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO billing (tenant_id, project_id, seq, name, kind, percent, due_date)
    SELECT tenant_id, id, 3, 'Bad', 'deposit', 10, '2025-07-30' FROM project
    WHERE tenant_id = '11111111-1111-1111-1111-111111111111' AND key = 'HPM';
    RAISE EXCEPTION 'unknown billing kind allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  -- After the billed date time is open.
  INSERT INTO time_entry (tenant_id, resource_id, work_item_id, entry_date, hours)
  VALUES ('11111111-1111-1111-1111-111111111111', '33333333-3333-3333-3333-333333333333', '99999999-0025-0000-0000-000000000001', '2025-07-01', 1);
END $$;

SET ROLE hpm_test_app;
BEGIN;
SET LOCAL app.tenant_id = '22222222-2222-2222-2222-222222222222';
DO $$ BEGIN
  IF (SELECT count(*) FROM billing) + (SELECT count(*) FROM cost_entry) + (SELECT count(*) FROM project_contract) <> 0 THEN
    RAISE EXCEPTION 'RLS: beta sees acme billing data';
  END IF;
END $$;
COMMIT;
RESET ROLE;

-- Clean up as the superuser with the triggers off (approved rows are locked).
ALTER TABLE billing DISABLE TRIGGER billing_lock;
ALTER TABLE time_entry DISABLE TRIGGER time_entry_billing_lock;
ALTER TABLE cost_entry DISABLE TRIGGER cost_entry_billing_lock;
DELETE FROM billing WHERE tenant_id = '11111111-1111-1111-1111-111111111111';
DELETE FROM cost_entry WHERE tenant_id = '11111111-1111-1111-1111-111111111111';
DELETE FROM project_contract WHERE tenant_id = '11111111-1111-1111-1111-111111111111';
DELETE FROM time_entry WHERE work_item_id = '99999999-0025-0000-0000-000000000001';
ALTER TABLE billing ENABLE TRIGGER billing_lock;
ALTER TABLE time_entry ENABLE TRIGGER time_entry_billing_lock;
ALTER TABLE cost_entry ENABLE TRIGGER cost_entry_billing_lock;
DELETE FROM work_item WHERE id = '99999999-0025-0000-0000-000000000001';

\echo 'sql tests 0025: all passed'
