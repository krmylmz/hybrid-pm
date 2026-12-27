-- 0032_travel_documents: what a person needs to travel (ADR 0053).
--
-- Citizenships, passport, visas / residence permits and driving licence of a
-- user. Personal data: only the person and roles with travel.documents read
-- it; project managers get a verdict. No document numbers and no scans.

CREATE TABLE user_citizenship (
  tenant_id uuid NOT NULL REFERENCES tenant(id),
  user_id   uuid NOT NULL REFERENCES app_user(id) ON DELETE CASCADE,
  country   char(2) NOT NULL CHECK (country ~ '^[A-Z]{2}$'),
  PRIMARY KEY (user_id, country)
);

CREATE TABLE travel_document (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL REFERENCES tenant(id),
  user_id       uuid NOT NULL REFERENCES app_user(id) ON DELETE CASCADE,
  kind          text NOT NULL CHECK (kind IN ('passport','visa','residence','licence')),
  -- Issuing country of a passport or licence; where a visa or residence
  -- permit is valid (a country or the Schengen area).
  area          text NOT NULL CHECK (area ~ '^[A-Z]{2}$' OR (area = 'SCHENGEN' AND kind IN ('visa','residence'))),
  valid_from    date,
  valid_until   date,
  visa_type     text CHECK (visa_type IS NULL OR (kind IN ('visa','residence') AND length(visa_type) <= 60)),
  entries       text CHECK (entries IS NULL OR (kind = 'visa' AND entries IN ('single','multiple'))),
  classes       text[] NOT NULL DEFAULT '{}',
  international boolean NOT NULL DEFAULT false,
  CHECK (valid_from IS NULL OR valid_until IS NULL OR valid_until >= valid_from),
  CHECK (kind = 'licence' OR valid_until IS NOT NULL),
  CHECK (kind <> 'visa' OR valid_from IS NOT NULL),
  CHECK ((kind = 'licence') = (cardinality(classes) > 0)),
  CHECK (kind = 'licence' OR NOT international)
);
CREATE INDEX travel_document_user_idx ON travel_document (user_id);

DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['user_citizenship', 'travel_document'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant())', t);
  END LOOP;
END $$;

-- The planner says whether this person needs a visa; the system knows no
-- country's visa rules.
ALTER TABLE trip_traveller ADD COLUMN visa_required boolean NOT NULL DEFAULT false;

-- New permission travel.documents: only the admin role starts with it. The
-- table owner is subject to RLS too (FORCE), so lift that for the update.
ALTER TABLE app_role NO FORCE ROW LEVEL SECURITY;
UPDATE app_role SET permissions = array_append(permissions, 'travel.documents')
WHERE key = 'admin' AND NOT 'travel.documents' = ANY (permissions);
ALTER TABLE app_role FORCE ROW LEVEL SECURITY;
