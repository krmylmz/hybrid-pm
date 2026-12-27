-- Assertions for migrations/0031_trips.sql: status and date checks, one
-- active row per person and trip, travel headings only on expense lines and
-- travel costs, the new permission and tenant isolation.

\set ON_ERROR_STOP 1

INSERT INTO trip (id, tenant_id, project_id, purpose, city, country)
SELECT '99999999-0031-0000-0000-000000000001', tenant_id, id, 'Kickoff', 'Seul', 'KR' FROM project
WHERE tenant_id = '11111111-1111-1111-1111-111111111111' AND key = 'HPM';
INSERT INTO trip_traveller (id, tenant_id, trip_id, resource_id, start_date, end_date) VALUES
  ('99999999-0031-0000-0000-000000000002', '11111111-1111-1111-1111-111111111111', '99999999-0031-0000-0000-000000000001',
   '33333333-3333-3333-3333-333333333333', '2027-01-04', '2027-01-08');

DO $$
DECLARE t uuid := '11111111-1111-1111-1111-111111111111';
        trip uuid := '99999999-0031-0000-0000-000000000001';
        r uuid := '33333333-3333-3333-3333-333333333333';
        p uuid := (SELECT project_id FROM trip WHERE id = '99999999-0031-0000-0000-000000000001');
BEGIN
  BEGIN
    INSERT INTO trip_traveller (tenant_id, trip_id, resource_id, start_date, end_date) VALUES (t, trip, r, '2027-02-01', '2027-02-02');
    RAISE EXCEPTION 'trip_traveller: same person twice allowed';
  EXCEPTION WHEN unique_violation THEN NULL;
  END;
  UPDATE trip_traveller SET status = 'cancelled' WHERE trip_id = trip;
  INSERT INTO trip_traveller (tenant_id, trip_id, resource_id, start_date, end_date) VALUES (t, trip, r, '2027-02-01', '2027-02-02');
  BEGIN
    UPDATE trip_traveller SET end_date = '2026-01-01' WHERE trip_id = trip;
    RAISE EXCEPTION 'trip_traveller: reversed dates allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO trip_cost (tenant_id, traveller_id, kind, unit_amount, currency) VALUES (t, '99999999-0031-0000-0000-000000000002', 'spa', 1, 'EUR');
    RAISE EXCEPTION 'trip_cost: unknown kind allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO budget_line (tenant_id, project_id, category, travel_kind, label, amount, currency) VALUES (t, p, 'labor', 'ticket', 'x', 1, 'EUR');
    RAISE EXCEPTION 'budget_line: travel heading on labor allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO cost_entry (tenant_id, project_id, entry_date, category, travel_kind, description, amount, currency) VALUES (t, p, '2027-01-04', 'license', 'ticket', 'x', 1, 'EUR');
    RAISE EXCEPTION 'cost_entry: travel heading on a licence allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  -- A traveller with actual costs cannot go away.
  INSERT INTO cost_entry (tenant_id, project_id, entry_date, category, travel_kind, trip_traveller_id, description, amount, currency)
  VALUES (t, p, '2027-01-04', 'travel', 'ticket', '99999999-0031-0000-0000-000000000002', 'x', 1, 'EUR');
  BEGIN
    DELETE FROM trip_traveller WHERE id = '99999999-0031-0000-0000-000000000002';
    RAISE EXCEPTION 'trip_traveller: deleted with costs';
  EXCEPTION WHEN foreign_key_violation THEN NULL;
  END;
  IF EXISTS (SELECT 1 FROM app_role WHERE 'tab.budget' = ANY (permissions) AND NOT 'tab.travel' = ANY (permissions)) THEN
    RAISE EXCEPTION 'tab.travel not granted';
  END IF;
END $$;

SET ROLE hpm_test_app;
BEGIN;
SET LOCAL app.tenant_id = '22222222-2222-2222-2222-222222222222';
DO $$ BEGIN
  IF (SELECT count(*) FROM trip) + (SELECT count(*) FROM trip_traveller) + (SELECT count(*) FROM trip_cost) <> 0 THEN
    RAISE EXCEPTION 'RLS: beta sees acme trips';
  END IF;
END $$;
COMMIT;
RESET ROLE;

DELETE FROM cost_entry WHERE trip_traveller_id = '99999999-0031-0000-0000-000000000002';
DELETE FROM trip WHERE id = '99999999-0031-0000-0000-000000000001';

\echo 'sql tests 0031: all passed'
