-- 0018_time_notifications: tell approvers when time is submitted and owners
-- when it is approved (pilot feedback: who approves my timesheet?).
ALTER TABLE notification DROP CONSTRAINT notification_kind_check;
ALTER TABLE notification ADD CONSTRAINT notification_kind_check CHECK (kind IN ('mention','assigned','comment','status',
  'time_rejected','time_submitted','time_approved','deadline_soon','milestone_soon','budget_threshold'));
