-- 0020_help_requests: "raise your hand" (ADR 0039). A person working on an
-- item asks for help; open requests form a pool everyone in the project
-- sees until someone takes and resolves it.

CREATE TABLE help_request (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenant(id),
  project_id   uuid NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  work_item_id uuid NOT NULL REFERENCES work_item(id) ON DELETE CASCADE,
  requested_by uuid NOT NULL REFERENCES app_user(id),
  message      text NOT NULL CHECK (length(message) BETWEEN 1 AND 2000),
  urgency      text NOT NULL DEFAULT 'normal' CHECK (urgency IN ('normal','high','blocker')),
  status       text NOT NULL DEFAULT 'open' CHECK (status IN ('open','in_progress','resolved','cancelled')),
  helper_id    uuid REFERENCES app_user(id),
  taken_at     timestamptz,
  closed_by    uuid REFERENCES app_user(id),
  closed_at    timestamptz,
  resolution   text CHECK (resolution IS NULL OR length(resolution) <= 2000),
  created_at   timestamptz NOT NULL DEFAULT now(),
  CHECK (status <> 'open' OR helper_id IS NULL),
  CHECK (status <> 'in_progress' OR helper_id IS NOT NULL),
  CHECK ((status IN ('resolved','cancelled')) = (closed_at IS NOT NULL))
);
-- One active request per person and item.
CREATE UNIQUE INDEX help_request_active_uq ON help_request (work_item_id, requested_by)
  WHERE status IN ('open','in_progress');
CREATE INDEX help_request_project_idx ON help_request (project_id, created_at DESC);
CREATE INDEX help_request_active_idx ON help_request (tenant_id) WHERE status IN ('open','in_progress');

ALTER TABLE help_request ENABLE ROW LEVEL SECURITY;
ALTER TABLE help_request FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON help_request
  USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant());

ALTER TABLE notification DROP CONSTRAINT notification_kind_check;
ALTER TABLE notification ADD CONSTRAINT notification_kind_check CHECK (kind IN ('mention','assigned','comment','status',
  'time_rejected','time_submitted','time_approved','deadline_soon','milestone_soon','budget_threshold',
  'help_raised','help_taken','help_resolved'));
