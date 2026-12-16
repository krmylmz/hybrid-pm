-- 0025_billing: progress billing ("hakediş", ADR 0045).
--
-- A project's contract (value, man-days, target cost per man-day, other
-- planned costs) and its billing plan: advance / progress / final billings,
-- each a share of the contract on a date. At each billing the planned and
-- actual financials are compared; approving a billing freezes its figures
-- and closes the project's time and other costs up to its date, like a
-- milestone that is never reopened.

CREATE TABLE project_contract (
  project_id      uuid PRIMARY KEY REFERENCES project(id) ON DELETE CASCADE,
  tenant_id       uuid NOT NULL REFERENCES tenant(id),
  contract_value  numeric(16,2) NOT NULL CHECK (contract_value >= 0),
  currency        char(3) NOT NULL,
  man_days        numeric(12,2) CHECK (man_days > 0),
  target_day_rate numeric(14,2) CHECK (target_day_rate >= 0),
  other_costs     numeric(16,2) NOT NULL DEFAULT 0 CHECK (other_costs >= 0),
  hours_per_day   numeric(4,2) NOT NULL DEFAULT 8 CHECK (hours_per_day > 0 AND hours_per_day <= 24),
  start_date      date,
  end_date        date,
  note            text CHECK (note IS NULL OR length(note) <= 2000),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  updated_by      uuid REFERENCES app_user(id),
  CHECK (end_date IS NULL OR start_date IS NULL OR end_date >= start_date)
);

CREATE TABLE billing (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenant(id),
  project_id   uuid NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  seq          integer NOT NULL CHECK (seq > 0),
  name         text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
  kind         text NOT NULL CHECK (kind IN ('advance', 'progress', 'final')),
  percent      numeric(5,2) NOT NULL CHECK (percent > 0 AND percent <= 100),
  due_date     date NOT NULL,
  milestone_id uuid REFERENCES work_item(id) ON DELETE SET NULL,
  note         text CHECK (note IS NULL OR length(note) <= 2000),
  status       text NOT NULL DEFAULT 'planned' CHECK (status IN ('planned', 'approved')),
  approved_at  timestamptz,
  approved_by  uuid REFERENCES app_user(id),
  snapshot     jsonb,
  created_at   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (project_id, seq),
  CHECK ((status = 'approved') = (approved_at IS NOT NULL AND snapshot IS NOT NULL))
);
CREATE INDEX billing_project_idx ON billing (project_id, due_date);

-- Other actual costs of a project (licences, hardware, travel, ...).
CREATE TABLE cost_entry (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL REFERENCES tenant(id),
  project_id  uuid NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  entry_date  date NOT NULL,
  category    text NOT NULL CHECK (category IN ('license', 'hardware', 'travel', 'subcontract', 'other')),
  description text NOT NULL CHECK (length(description) BETWEEN 1 AND 500),
  amount      numeric(16,2) NOT NULL CHECK (amount > 0),
  currency    char(3) NOT NULL,
  created_by  uuid REFERENCES app_user(id),
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX cost_entry_project_idx ON cost_entry (project_id, entry_date);

DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['project_contract', 'billing', 'cost_entry'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant())', t);
  END LOOP;
END $$;

-- An approved billing never changes or goes away.
CREATE FUNCTION app.lock_approved_billing() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status = 'approved' THEN
    RAISE EXCEPTION 'approved billings are locked' USING ERRCODE = 'HP002';
  END IF;
  IF TG_OP = 'DELETE' THEN
    RETURN OLD;
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER billing_lock BEFORE UPDATE OR DELETE ON billing
  FOR EACH ROW EXECUTE FUNCTION app.lock_approved_billing();

-- The last approved billing date of a project: time and other costs on or
-- before it are closed.
CREATE FUNCTION app.billed_until(p uuid) RETURNS date LANGUAGE sql STABLE AS $$
  SELECT max(due_date) FROM billing WHERE project_id = p AND status = 'approved'
$$;

CREATE FUNCTION app.lock_billed_time() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE until date;
BEGIN
  IF TG_OP <> 'INSERT' THEN
    SELECT app.billed_until(w.project_id) INTO until FROM work_item w WHERE w.id = OLD.work_item_id;
    IF until IS NOT NULL AND OLD.entry_date <= until THEN
      RAISE EXCEPTION 'time up to % is billed', until USING ERRCODE = 'HP002';
    END IF;
  END IF;
  IF TG_OP <> 'DELETE' THEN
    SELECT app.billed_until(w.project_id) INTO until FROM work_item w WHERE w.id = NEW.work_item_id;
    IF until IS NOT NULL AND NEW.entry_date <= until THEN
      RAISE EXCEPTION 'time up to % is billed', until USING ERRCODE = 'HP002';
    END IF;
    RETURN NEW;
  END IF;
  RETURN OLD;
END $$;
CREATE TRIGGER time_entry_billing_lock BEFORE INSERT OR UPDATE OR DELETE ON time_entry
  FOR EACH ROW EXECUTE FUNCTION app.lock_billed_time();

CREATE FUNCTION app.lock_billed_cost() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE until date;
BEGIN
  IF TG_OP <> 'INSERT' THEN
    until := app.billed_until(OLD.project_id);
    IF until IS NOT NULL AND OLD.entry_date <= until THEN
      RAISE EXCEPTION 'costs up to % are billed', until USING ERRCODE = 'HP002';
    END IF;
  END IF;
  IF TG_OP <> 'DELETE' THEN
    until := app.billed_until(NEW.project_id);
    IF until IS NOT NULL AND NEW.entry_date <= until THEN
      RAISE EXCEPTION 'costs up to % are billed', until USING ERRCODE = 'HP002';
    END IF;
    RETURN NEW;
  END IF;
  RETURN OLD;
END $$;
CREATE TRIGGER cost_entry_billing_lock BEFORE INSERT OR UPDATE OR DELETE ON cost_entry
  FOR EACH ROW EXECUTE FUNCTION app.lock_billed_cost();
