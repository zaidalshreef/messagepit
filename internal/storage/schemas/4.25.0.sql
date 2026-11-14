-- Preserve the existing segment estimate when a captured SMS body is cleared.
ALTER TABLE {{ tenant "sms_mailbox" }} ADD COLUMN OriginalSegments INTEGER NOT NULL DEFAULT 0
	CHECK (OriginalSegments >= 0);
