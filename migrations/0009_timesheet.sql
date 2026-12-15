-- 0009_timesheet: weekly timesheet, submission and approval (FR-503, FR-506).
--
-- An entry is draft until its owner submits the week; a project manager
-- (or admin / PMO) approves or rejects it. Approved time is locked: it
-- feeds actual cost (AC) at the cost snapshotted on the entry.

ALTER TABLE time_entry
  ADD COLUMN submitted_at   timestamptz,
  ADD COLUMN rejected_note  text,
  ADD COLUMN updated_at     timestamptz NOT NULL DEFAULT now();

CREATE INDEX IF NOT EXISTS time_entry_status_idx ON time_entry (status) WHERE status = 'submitted';

-- Approved time never changes or disappears (period lock).
CREATE FUNCTION app.lock_approved_time() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status = 'approved' THEN
    RAISE EXCEPTION 'approved time entries are locked';
  END IF;
  IF TG_OP = 'DELETE' THEN
    RETURN OLD;
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER time_entry_lock BEFORE UPDATE OR DELETE ON time_entry
  FOR EACH ROW EXECUTE FUNCTION app.lock_approved_time();
