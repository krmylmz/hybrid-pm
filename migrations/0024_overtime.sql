-- 0024_overtime: overtime rules (FR-508, ADR 0044).
--
-- Hours of a person-day above the normal hours (the policy's daily hours,
-- else the resource's daily capacity) are overtime, and so are all hours on
-- a non-working day of the resource's calendar when the policy says so.
-- The overtime part of an entry is stored on it and priced with the
-- policy's multiplier; overtime may need admin / PMO approval.

ALTER TABLE time_policy
  ADD COLUMN overtime_daily_hours numeric(4,2) CHECK (overtime_daily_hours > 0 AND overtime_daily_hours <= 24),
  ADD COLUMN overtime_non_working boolean NOT NULL DEFAULT true,
  ADD COLUMN overtime_rate        numeric(4,2) NOT NULL DEFAULT 1 CHECK (overtime_rate BETWEEN 1 AND 5),
  ADD COLUMN overtime_approval    text NOT NULL DEFAULT 'pm' CHECK (overtime_approval IN ('pm', 'admin_pmo'));

ALTER TABLE time_entry
  ADD COLUMN overtime_hours numeric(5,2) NOT NULL DEFAULT 0;
ALTER TABLE time_entry
  ADD CONSTRAINT time_entry_overtime_hours_check CHECK (overtime_hours >= 0 AND overtime_hours <= hours);
