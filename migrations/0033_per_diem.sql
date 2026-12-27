-- 0033_per_diem: daily allowance per country (ADR 0054).

CREATE TABLE per_diem_rate (
  tenant_id  uuid NOT NULL REFERENCES tenant(id),
  country    char(2) NOT NULL CHECK (country ~ '^[A-Z]{2}$'),
  amount     numeric(14,2) NOT NULL CHECK (amount > 0),
  currency   char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  updated_by uuid REFERENCES app_user(id),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, country)
);
ALTER TABLE per_diem_rate ENABLE ROW LEVEL SECURITY;
ALTER TABLE per_diem_rate FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON per_diem_rate USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant());

-- A per diem estimate taken from the table: it follows the table until the
-- trip is activated, which fixes unit_amount and currency.
ALTER TABLE trip_cost
  ADD COLUMN from_table boolean NOT NULL DEFAULT false,
  ADD CONSTRAINT trip_cost_from_table_ck CHECK (NOT from_table OR kind = 'per_diem');
