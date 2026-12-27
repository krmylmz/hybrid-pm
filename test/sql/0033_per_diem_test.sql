-- Assertions for migrations/0033_per_diem.sql: one positive rate per
-- country, only per diem lines follow the table, RLS.

\set ON_ERROR_STOP 1

DO $$
DECLARE t uuid := '11111111-1111-1111-1111-111111111111';
BEGIN
  INSERT INTO per_diem_rate (tenant_id, country, amount, currency) VALUES (t, 'DE', 45, 'EUR');
  BEGIN
    INSERT INTO per_diem_rate (tenant_id, country, amount, currency) VALUES (t, 'DE', 50, 'EUR');
    RAISE EXCEPTION 'two rates for one country';
  EXCEPTION WHEN unique_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO per_diem_rate (tenant_id, country, amount, currency) VALUES (t, 'FR', 0, 'EUR');
    RAISE EXCEPTION 'zero rate';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  IF NOT (SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE relname = 'per_diem_rate') THEN
    RAISE EXCEPTION 'RLS missing';
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'trip_cost_from_table_ck') THEN
    RAISE EXCEPTION 'from_table check missing';
  END IF;
  DELETE FROM per_diem_rate WHERE tenant_id = t;
END $$;

\echo 'sql tests 0033: all passed'
