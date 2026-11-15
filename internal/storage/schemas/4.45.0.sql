-- The validity queue is independent of scheduled and callback work.
ALTER TABLE {{ tenant "sms_mailbox" }} ADD COLUMN QueueState TEXT NOT NULL DEFAULT '' CHECK (length(CAST(QueueState AS BLOB)) <= 1024);
