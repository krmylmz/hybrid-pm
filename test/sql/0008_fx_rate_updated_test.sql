-- Assertions for migrations/0008_fx_rate_updated.sql.

\set ON_ERROR_STOP 1

INSERT INTO fx_rate (tenant_id, base, quote, rate_date, rate)
VALUES ('11111111-1111-1111-1111-111111111111', 'EUR', 'TRY', '2027-01-01', 35);
DO $$ BEGIN
  IF (SELECT updated_at FROM fx_rate WHERE tenant_id = '11111111-1111-1111-1111-111111111111' AND base = 'EUR' AND quote = 'TRY' AND rate_date = '2027-01-01') IS NULL THEN
    RAISE EXCEPTION 'fx_rate: updated_at not set';
  END IF;
END $$;
DELETE FROM fx_rate WHERE tenant_id = '11111111-1111-1111-1111-111111111111' AND base = 'EUR' AND quote = 'TRY' AND rate_date = '2027-01-01';

\echo 'sql tests 0008: all passed'
