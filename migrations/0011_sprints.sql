-- 0011_sprints: backlog and sprint management (FR-407, FR-408).
--
-- * work_item.assignee_id: the person responsible (FR-304), shown on the
--   backlog and the board.
-- * work_item.backlog_rank: product backlog order across the whole project
--   (sort_order stays the position among siblings in the tree).
-- * sprint: capacity, start / close times and the committed and completed
--   totals frozen at start and close (velocity, FR-803).

ALTER TABLE work_item
  ADD COLUMN assignee_id  uuid REFERENCES app_user(id),
  ADD COLUMN backlog_rank double precision;
CREATE INDEX work_item_assignee_idx ON work_item (assignee_id) WHERE assignee_id IS NOT NULL AND deleted_at IS NULL;

ALTER TABLE sprint
  ADD COLUMN capacity_points  numeric(8,2)  CHECK (capacity_points >= 0),
  ADD COLUMN capacity_hours   numeric(10,2) CHECK (capacity_hours >= 0),
  ADD COLUMN committed_points numeric(10,2),
  ADD COLUMN committed_hours  numeric(10,2),
  ADD COLUMN completed_points numeric(10,2),
  ADD COLUMN completed_hours  numeric(10,2),
  ADD COLUMN started_at       timestamptz,
  ADD COLUMN closed_at        timestamptz,
  ADD COLUMN created_at       timestamptz NOT NULL DEFAULT now(),
  ADD CONSTRAINT sprint_name_ck CHECK (length(btrim(name)) BETWEEN 1 AND 200),
  ADD CONSTRAINT sprint_started_ck CHECK ((state = 'planned') = (started_at IS NULL)),
  ADD CONSTRAINT sprint_closed_ck CHECK ((state = 'closed') = (closed_at IS NOT NULL));

CREATE INDEX sprint_project_idx ON sprint (project_id);
-- At most one active sprint per project.
CREATE UNIQUE INDEX sprint_one_active_uq ON sprint (project_id) WHERE state = 'active';
