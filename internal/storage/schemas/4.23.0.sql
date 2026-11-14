-- Scoped email event deliveries contain recipient and destination data.
CREATE TABLE IF NOT EXISTS {{ tenant "email_callback_jobs" }} (
	ID TEXT PRIMARY KEY NOT NULL,
	RecordID TEXT NOT NULL,
	EnvironmentID TEXT NOT NULL,
	CallbackURL TEXT NOT NULL,
	Recipient TEXT NOT NULL,
	KeyFingerprint TEXT NOT NULL,
	Events TEXT NOT NULL CHECK (length(Events) <= 65536),
	Step INTEGER NOT NULL DEFAULT 0,
	Attempt INTEGER NOT NULL DEFAULT 0,
	DelayMS INTEGER NOT NULL,
	NextAt INTEGER NOT NULL,
	LeaseToken TEXT NOT NULL DEFAULT '',
	LeaseUntil INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS {{ tenant "idx_email_callback_jobs_ready" }}
	ON {{ tenant "email_callback_jobs" }} (NextAt, LeaseUntil, ID);

CREATE TABLE IF NOT EXISTS {{ tenant "email_callback_reports" }} (
	ID TEXT PRIMARY KEY NOT NULL,
	RecordID TEXT NOT NULL,
	EnvironmentID TEXT NOT NULL,
	State TEXT NOT NULL,
	Attempts TEXT NOT NULL,
	Updated INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS {{ tenant "idx_email_callback_reports_record" }}
	ON {{ tenant "email_callback_reports" }} (EnvironmentID, RecordID);

CREATE TRIGGER IF NOT EXISTS {{ tenant "delete_email_callback_records" }}
AFTER DELETE ON {{ tenant "mailbox" }} BEGIN
	DELETE FROM {{ tenant "email_callback_jobs" }} WHERE RecordID = OLD.ID;
	DELETE FROM {{ tenant "email_callback_reports" }} WHERE RecordID = OLD.ID;
END;
CREATE TRIGGER IF NOT EXISTS {{ tenant "delete_environment_email_callback_records" }}
AFTER DELETE ON {{ tenant "project_environments" }} BEGIN
	DELETE FROM {{ tenant "email_callback_jobs" }} WHERE EnvironmentID = OLD.ID;
	DELETE FROM {{ tenant "email_callback_reports" }} WHERE EnvironmentID = OLD.ID;
END;
