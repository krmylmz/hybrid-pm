-- 0007_earned_value: physical percent complete for earned value (FR-607).
--
-- Earned value = baselined cost x percent complete. NULL = not reported:
-- an item whose status is 'done' counts as 100 %, any other as 0 %.

ALTER TABLE work_item ADD COLUMN percent_complete smallint
  CHECK (percent_complete BETWEEN 0 AND 100);
