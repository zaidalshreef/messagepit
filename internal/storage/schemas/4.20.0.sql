CREATE TABLE IF NOT EXISTS {{ tenant "scheduled_emails" }} (
	ID TEXT PRIMARY KEY NOT NULL,
	EnvironmentID TEXT NOT NULL,
	Created INTEGER NOT NULL,
	Due INTEGER NOT NULL,
	RetryAfter INTEGER NOT NULL DEFAULT 0,
	Attempts INTEGER NOT NULL DEFAULT 0,
	Subject TEXT NOT NULL,
	MessageID TEXT NOT NULL,
	Count INTEGER NOT NULL,
	Payload TEXT NOT NULL,
	Size INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS {{ tenant "idx_scheduled_emails_due" }}
	ON {{ tenant "scheduled_emails" }} (Due, RetryAfter, ID);
