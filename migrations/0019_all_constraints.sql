-- 0019_all_constraints: the remaining MS Project scheduling constraints
-- (as late as possible, must finish on, start no later than, finish no
-- earlier than) so imports keep them instead of falling back to ASAP.
ALTER TABLE work_item DROP CONSTRAINT work_item_constraint_type_check;
ALTER TABLE work_item ADD CONSTRAINT work_item_constraint_type_check CHECK (constraint_type IN ('asap','alap',
  'must_start_on','must_finish_on','start_no_earlier_than','start_no_later_than','finish_no_earlier_than','finish_no_later_than'));
ALTER TABLE work_item DROP CONSTRAINT work_item_check2;
ALTER TABLE work_item ADD CONSTRAINT work_item_constraint_date_check
  CHECK ((constraint_type IN ('asap','alap')) = (constraint_date IS NULL));
