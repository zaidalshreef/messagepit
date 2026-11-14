ALTER TABLE {{ tenant "sms_mailbox" }} ADD COLUMN Direction TEXT NOT NULL DEFAULT 'outbound'
	CHECK (Direction IN ('outbound', 'inbound'));
