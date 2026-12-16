-- 0022_notification_params: structured data for notifications the system
-- words (status change, due dates, budget, time) so the web app and the
-- e-mail sender can write them in the reader's language (ADR 0042). title
-- and body stay as a Turkish fallback for API clients and old rows.
ALTER TABLE notification ADD COLUMN params jsonb;
