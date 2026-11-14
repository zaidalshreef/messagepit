-- Pending scoped callback events contain destinations, form data and signatures,
-- without adding the service credential. Reports remain separate and content-free.
CREATE TABLE IF NOT EXISTS {{ tenant "sms_callback_jobs" }} (
	RecordID TEXT PRIMARY KEY NOT NULL,
	EnvironmentID TEXT NOT NULL,
	TokenID TEXT NOT NULL,
	CallbackURL TEXT NOT NULL CHECK (length(CallbackURL) <= 2048),
	Events TEXT NOT NULL CHECK (length(Events) <= 32768),
	Step INTEGER NOT NULL CHECK (Step >= 0 AND Step < 3),
	Attempt INTEGER NOT NULL CHECK (Attempt >= 0 AND Attempt < 2),
	DelayMS INTEGER NOT NULL CHECK (DelayMS >= 0 AND DelayMS <= 10000),
	NextAt INTEGER NOT NULL,
	LeaseToken TEXT NOT NULL DEFAULT '',
	LeaseUntil INTEGER NOT NULL DEFAULT 0
);

CREATE TRIGGER IF NOT EXISTS {{ tenant "delete_sms_callback_job" }}
AFTER DELETE ON {{ tenant "sms_mailbox" }} BEGIN
	DELETE FROM {{ tenant "sms_callback_jobs" }} WHERE RecordID = OLD.ID;
END;

CREATE TRIGGER IF NOT EXISTS {{ tenant "delete_environment_sms_callback_jobs" }}
AFTER DELETE ON {{ tenant "project_environments" }} BEGIN
	DELETE FROM {{ tenant "sms_callback_jobs" }} WHERE EnvironmentID = OLD.ID;
END;
