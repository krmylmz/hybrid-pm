-- 0027_billing_template: hakediş plan templates (FR-608, ADR 0048).
--
-- A template is an organization's usual payment terms: a list of
-- billings, each with a kind, a share of the contract and where in the
-- contract period it falls (0 % = start, 100 % = end, plus days). Applying
-- one to a project's Hakediş tab creates the planned billings. The former
-- built-in "Avans / Ara %70 / Final" button becomes an editable template.

CREATE TABLE billing_template (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL REFERENCES tenant(id),
  name        text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 200),
  description text CHECK (description IS NULL OR length(description) <= 1000),
  -- [{name, kind, percent, position, offset_days}], checked in code.
  lines       jsonb NOT NULL CHECK (jsonb_typeof(lines) = 'array' AND jsonb_array_length(lines) BETWEEN 1 AND 24),
  created_by  uuid REFERENCES app_user(id) ON DELETE SET NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX billing_template_name_idx ON billing_template (tenant_id, lower(name));

ALTER TABLE billing_template ENABLE ROW LEVEL SECURITY;
ALTER TABLE billing_template FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON billing_template
  USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant());

INSERT INTO billing_template (tenant_id, name, description, lines)
SELECT id, 'Avans / Ara %70 / Final', 'Avans sözleşme başında, ara hakediş dönem ortasında, final kullanım kontrolü ve kapanışla.',
  '[{"name": "Avans", "kind": "advance", "percent": 10, "position": 0, "offset_days": 0},
    {"name": "Ara hakediş", "kind": "progress", "percent": 70, "position": 50, "offset_days": 0},
    {"name": "Final (kullanım kontrolü ve kapanış)", "kind": "final", "percent": 20, "position": 100, "offset_days": 0}]'::jsonb
FROM tenant;
