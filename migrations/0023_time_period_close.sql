-- 0023_time_period_close: month-end close of time entry (FR-506, ADR 0043).
--
-- Admin / PMO close a calendar month; from then on no time entry of that
-- month is created, changed, submitted, decided or deleted until an admin
-- reopens it with a reason. A tenant may close the previous month
-- automatically on a given day of the month (time_policy).

CREATE TABLE time_period (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL REFERENCES tenant(id),
  month         date NOT NULL CHECK (month = date_trunc('month', month)::date),
  closed        boolean NOT NULL DEFAULT true,
  closed_at     timestamptz,
  closed_by     uuid REFERENCES app_user(id),           -- NULL with auto = the system
  auto          boolean NOT NULL DEFAULT false,
  reopened_at   timestamptz,
  reopened_by   uuid REFERENCES app_user(id),
  reopen_reason text CHECK (reopen_reason IS NULL OR length(reopen_reason) <= 2000),
  UNIQUE (tenant_id, month),
  CHECK (NOT closed OR closed_at IS NOT NULL),
  CHECK (closed OR reopened_at IS NOT NULL)
);

ALTER TABLE time_period ENABLE ROW LEVEL SECURITY;
ALTER TABLE time_period FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON time_period
  USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant());

-- Tenant-wide time rules. auto_close_day: on this day of a month (1-28) the
-- previous month closes by itself unless someone already closed or reopened it.
CREATE TABLE time_policy (
  tenant_id      uuid PRIMARY KEY REFERENCES tenant(id),
  auto_close_day smallint CHECK (auto_close_day BETWEEN 1 AND 28),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  updated_by     uuid REFERENCES app_user(id)
);

ALTER TABLE time_policy ENABLE ROW LEVEL SECURITY;
ALTER TABLE time_policy FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON time_policy
  USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant());

-- Safety net under the service checks: no write touches a closed month,
-- whether the entry is moving into it or out of it.
CREATE FUNCTION app.lock_closed_period() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP <> 'INSERT' AND EXISTS (SELECT 1 FROM time_period p WHERE p.tenant_id = OLD.tenant_id
      AND p.month = date_trunc('month', OLD.entry_date)::date AND p.closed) THEN
    RAISE EXCEPTION 'time of % is closed', to_char(OLD.entry_date, 'YYYY-MM') USING ERRCODE = 'HP001';
  END IF;
  IF TG_OP <> 'DELETE' AND EXISTS (SELECT 1 FROM time_period p WHERE p.tenant_id = NEW.tenant_id
      AND p.month = date_trunc('month', NEW.entry_date)::date AND p.closed) THEN
    RAISE EXCEPTION 'time of % is closed', to_char(NEW.entry_date, 'YYYY-MM') USING ERRCODE = 'HP001';
  END IF;
  IF TG_OP = 'DELETE' THEN
    RETURN OLD;
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER time_entry_period_lock BEFORE INSERT OR UPDATE OR DELETE ON time_entry
  FOR EACH ROW EXECUTE FUNCTION app.lock_closed_period();
