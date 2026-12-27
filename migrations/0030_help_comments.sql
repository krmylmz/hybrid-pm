-- 0030_help_comments: comments on help requests (ADR 0049). The pool is a
-- place to talk a problem through, before and after someone takes it.

CREATE TABLE help_comment (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       uuid NOT NULL REFERENCES tenant(id),
  help_request_id uuid NOT NULL REFERENCES help_request(id) ON DELETE CASCADE,
  author_id       uuid NOT NULL REFERENCES app_user(id),
  body            text NOT NULL CHECK (length(btrim(body)) BETWEEN 1 AND 5000),
  mentions        uuid[] NOT NULL DEFAULT '{}',
  created_at      timestamptz NOT NULL DEFAULT now(),
  edited_at       timestamptz,
  deleted_at      timestamptz
);
CREATE INDEX help_comment_request_idx ON help_comment (help_request_id, created_at) WHERE deleted_at IS NULL;

ALTER TABLE help_comment ENABLE ROW LEVEL SECURITY;
ALTER TABLE help_comment FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON help_comment
  USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant());

ALTER TABLE notification DROP CONSTRAINT notification_kind_check;
ALTER TABLE notification ADD CONSTRAINT notification_kind_check CHECK (kind IN ('mention','assigned','comment','status',
  'time_rejected','time_submitted','time_approved','deadline_soon','milestone_soon','budget_threshold',
  'help_raised','help_taken','help_resolved','help_comment'));
