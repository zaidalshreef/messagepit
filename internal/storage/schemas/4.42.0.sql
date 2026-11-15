ALTER TABLE {{ tenant "sms_mailbox" }} ADD COLUMN ForcedMMS INTEGER NOT NULL DEFAULT 0
	CHECK (ForcedMMS IN (0, 1));
