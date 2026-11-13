-- A Messaging Service can select the sender after the request is accepted.
ALTER TABLE {{ tenant "sms_mailbox" }} ADD COLUMN MessagingServiceSID TEXT NOT NULL DEFAULT '';
