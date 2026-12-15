-- 0014_collaboration: work item detail panel (FR-309, FR-311).
--
-- * comment: plain text with @mentions (user ids, for notifications later).
-- * attachment + attachment_blob: files on a work item. Bytes live in the
--   database for now (no object store yet, ADR 0001: PostgreSQL only); the
--   metadata row is separate so listing never reads the bytes.
-- * checklist_item: acceptance criteria and checklist entries.

CREATE TABLE comment (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenant(id),
  work_item_id uuid NOT NULL REFERENCES work_item(id) ON DELETE CASCADE,
  author_id    uuid NOT NULL REFERENCES app_user(id),
  body         text NOT NULL CHECK (length(btrim(body)) BETWEEN 1 AND 20000),
  mentions     uuid[] NOT NULL DEFAULT '{}',
  created_at   timestamptz NOT NULL DEFAULT now(),
  edited_at    timestamptz,
  deleted_at   timestamptz
);
CREATE INDEX comment_item_idx ON comment (work_item_id, created_at);

CREATE TABLE attachment (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenant(id),
  work_item_id uuid NOT NULL REFERENCES work_item(id) ON DELETE CASCADE,
  file_name    text NOT NULL CHECK (length(file_name) BETWEEN 1 AND 255),
  content_type text NOT NULL,
  size_bytes   bigint NOT NULL CHECK (size_bytes >= 0),
  sha256       text NOT NULL,
  uploaded_by  uuid REFERENCES app_user(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  deleted_at   timestamptz
);
CREATE INDEX attachment_item_idx ON attachment (work_item_id, created_at);

CREATE TABLE attachment_blob (
  attachment_id uuid PRIMARY KEY REFERENCES attachment(id) ON DELETE CASCADE,
  tenant_id     uuid NOT NULL REFERENCES tenant(id),
  data          bytea NOT NULL
);

CREATE TABLE checklist_item (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenant(id),
  work_item_id uuid NOT NULL REFERENCES work_item(id) ON DELETE CASCADE,
  kind         text NOT NULL CHECK (kind IN ('acceptance','check')),
  text         text NOT NULL CHECK (length(btrim(text)) BETWEEN 1 AND 1000),
  done         boolean NOT NULL DEFAULT false,
  position     double precision NOT NULL DEFAULT 0,
  created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX checklist_item_item_idx ON checklist_item (work_item_id, kind, position);

-- Activity history reads the audit log by work item.
CREATE INDEX audit_log_work_item_idx ON audit_log (tenant_id, ((coalesce(after, before) ->> 'work_item_id')))
  WHERE entity <> 'work_item';

DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['comment','attachment','attachment_blob','checklist_item'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format(
      'CREATE POLICY tenant_isolation ON %I USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant())',
      t);
  END LOOP;
END $$;
