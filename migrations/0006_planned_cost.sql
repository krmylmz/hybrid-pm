-- 0006_planned_cost: planned cost in baselines (FR-603, FR-405).
--
-- Planned cost is computed, not stored: assignments (planned hours per
-- resource) x the cost rate valid on the item's planned start, converted to
-- the project currency with the manual FX table (ADR 0005, ADR 0013).
-- A baseline freezes it per item next to the dates. Baselines taken before
-- this migration have no cost (NULL).

ALTER TABLE baseline ADD COLUMN currency char(3);

-- planned_hours / planned_cost: the item with its subtree (summaries roll up);
-- direct_cost: the item's own assignments only, which earned value spreads
-- over the item's own dates.
ALTER TABLE baseline_item
  ADD COLUMN planned_hours numeric(10,2) CHECK (planned_hours >= 0),
  ADD COLUMN planned_cost  numeric(14,2) CHECK (planned_cost >= 0),
  ADD COLUMN direct_cost   numeric(14,2) CHECK (direct_cost >= 0);
