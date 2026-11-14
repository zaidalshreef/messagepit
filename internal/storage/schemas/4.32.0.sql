-- -1 means feedback was not requested, 0 means unconfirmed, and a positive
-- value is the UTC millisecond at which the application confirmed the action.
ALTER TABLE {{ tenant "sms_mailbox" }} ADD COLUMN FeedbackConfirmedAt INTEGER NOT NULL DEFAULT -1
	CHECK (FeedbackConfirmedAt >= -1);
