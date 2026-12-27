-- Assertions for migrations/0032_travel_documents.sql: what each kind of
-- document needs, the permission starts with the admin role only, RLS.

\set ON_ERROR_STOP 1

DO $$
DECLARE t uuid := '11111111-1111-1111-1111-111111111111';
        u uuid;
        bad text;
BEGIN
  INSERT INTO app_user (tenant_id, email, display_name) VALUES (t, 'docs@example.test', 'Docs') RETURNING id INTO u;
  INSERT INTO user_citizenship (tenant_id, user_id, country) VALUES (t, u, 'TR');
  INSERT INTO travel_document (tenant_id, user_id, kind, area, valid_until) VALUES (t, u, 'passport', 'TR', '2030-01-01');
  INSERT INTO travel_document (tenant_id, user_id, kind, area, valid_from, valid_until, entries) VALUES (t, u, 'visa', 'SCHENGEN', '2027-01-01', '2027-06-01', 'multiple');
  INSERT INTO travel_document (tenant_id, user_id, kind, area, classes) VALUES (t, u, 'licence', 'TR', '{B}');
  FOREACH bad IN ARRAY ARRAY[
    $q$(kind, area) VALUES ('passport', 'TR')$q$,
    $q$(kind, area, valid_until) VALUES ('passport', 'SCHENGEN', '2030-01-01')$q$,
    $q$(kind, area, valid_until) VALUES ('visa', 'DE', '2030-01-01')$q$,
    $q$(kind, area, valid_from, valid_until) VALUES ('visa', 'DE', '2030-01-02', '2030-01-01')$q$,
    $q$(kind, area) VALUES ('licence', 'TR')$q$,
    $q$(kind, area, valid_until, classes) VALUES ('passport', 'TR', '2030-01-01', '{B}')$q$] LOOP
    BEGIN
      EXECUTE replace(replace('INSERT INTO travel_document ' || bad, '(kind', '(tenant_id, user_id, kind'), 'VALUES (', format('VALUES (%L, %L, ', t, u));
      RAISE EXCEPTION 'travel_document accepted: %', bad;
    EXCEPTION WHEN check_violation THEN NULL;
    END;
  END LOOP;
  IF EXISTS (SELECT 1 FROM app_role WHERE 'travel.documents' = ANY (permissions) AND key <> 'admin') THEN
    RAISE EXCEPTION 'travel.documents granted beyond the admin role';
  END IF;
  IF (SELECT count(*) FROM pg_class WHERE relname IN ('user_citizenship', 'travel_document') AND relrowsecurity AND relforcerowsecurity) <> 2 THEN
    RAISE EXCEPTION 'RLS missing';
  END IF;
  DELETE FROM app_user WHERE id = u;
  IF EXISTS (SELECT 1 FROM travel_document WHERE user_id = u) THEN
    RAISE EXCEPTION 'documents outlive the user';
  END IF;
END $$;

\echo 'sql tests 0032: all passed'
