-- Durable scheduled SMS state stays with its capture, including private work data.
ALTER TABLE {{ tenant "sms_mailbox" }} ADD COLUMN ScheduledAt INTEGER NOT NULL DEFAULT 0 CHECK (ScheduledAt >= 0);
ALTER TABLE {{ tenant "sms_mailbox" }} ADD COLUMN CanceledAt INTEGER NOT NULL DEFAULT 0 CHECK (CanceledAt >= 0);
ALTER TABLE {{ tenant "sms_mailbox" }} ADD COLUMN ScheduledWork TEXT NOT NULL DEFAULT '' CHECK (length(CAST(ScheduledWork AS BLOB)) <= 32768);
ALTER TABLE {{ tenant "sms_mailbox" }} ADD COLUMN ScheduledWorkNext INTEGER NOT NULL DEFAULT 0 CHECK (ScheduledWorkNext >= 0);
CREATE INDEX {{ tenant "idx_sms_scheduled_work_due" }} ON {{ tenant "sms_mailbox" }} (ScheduledWorkNext) WHERE ScheduledWorkNext > 0;
