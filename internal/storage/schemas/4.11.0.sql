-- Media URLs are stored with their message so capture and deletion stay atomic.
ALTER TABLE {{ tenant "sms_mailbox" }} ADD COLUMN MediaURLs TEXT NOT NULL DEFAULT '[]';
