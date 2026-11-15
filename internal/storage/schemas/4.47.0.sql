-- Empty means legacy implicit positions. Explicit arrays preserve positions after deletion.
ALTER TABLE {{ tenant "sms_mailbox" }} ADD COLUMN MediaOrdinals TEXT NOT NULL DEFAULT '' CHECK (length(CAST(MediaOrdinals AS BLOB)) <= 64);
