-- Assertions for migrations/0015_calendars_leave.sql: one default calendar
-- per tenant, valid working days, leave checks and tenant isolation.

\set ON_ERROR_STOP 1

INSERT INTO calendar (tenant_id, name, is_default, country)
VALUES ('11111111-1111-1111-1111-111111111111', 'Şirket', true, 'TR');
INSERT INTO resource (id, tenant_id, display_name, is_generic)
VALUES ('aaaaaaaa-0000-0000-0000-000000000015', '11111111-1111-1111-1111-111111111111', 'Leave test', true);
INSERT INTO resource_leave (tenant_id, resource_id, start_date, end_date)
VALUES ('11111111-1111-1111-1111-111111111111', 'aaaaaaaa-0000-0000-0000-000000000015', '2027-01-04', '2027-01-08');

DO $$ BEGIN
  BEGIN
    INSERT INTO calendar (tenant_id, name, is_default) VALUES ('11111111-1111-1111-1111-111111111111', 'Second', true);
    RAISE EXCEPTION 'calendar: two defaults allowed';
  EXCEPTION WHEN unique_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO calendar (tenant_id, name, working_days) VALUES ('11111111-1111-1111-1111-111111111111', 'Bad', '{0,1}');
    RAISE EXCEPTION 'calendar: weekday 0 allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO calendar (tenant_id, name) VALUES ('11111111-1111-1111-1111-111111111111', 'şirket');
    RAISE EXCEPTION 'calendar: duplicate name allowed';
  EXCEPTION WHEN unique_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO resource_leave (tenant_id, resource_id, start_date, end_date)
    VALUES ('11111111-1111-1111-1111-111111111111', 'aaaaaaaa-0000-0000-0000-000000000015', '2027-01-08', '2027-01-04');
    RAISE EXCEPTION 'resource_leave: end before start allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO resource_leave (tenant_id, resource_id, start_date, end_date, hours)
    VALUES ('11111111-1111-1111-1111-111111111111', 'aaaaaaaa-0000-0000-0000-000000000015', '2027-01-04', '2027-01-04', 25);
    RAISE EXCEPTION 'resource_leave: 25 hours allowed';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
END $$;

-- RLS: another tenant sees no leave.
SET ROLE hpm_test_app;
BEGIN;
SET LOCAL app.tenant_id = '22222222-2222-2222-2222-222222222222';
DO $$ BEGIN
  IF (SELECT count(*) FROM resource_leave) <> 0 THEN
    RAISE EXCEPTION 'RLS: beta sees acme leave';
  END IF;
END $$;
COMMIT;
RESET ROLE;

DELETE FROM resource_leave;
DELETE FROM resource WHERE id = 'aaaaaaaa-0000-0000-0000-000000000015';
DELETE FROM calendar WHERE name = 'Şirket';

\echo 'sql tests 0015: all passed'
