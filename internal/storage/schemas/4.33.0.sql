-- Preserve completed SMS callback attempts when a developer queues a new scenario.
CREATE TABLE IF NOT EXISTS {{ tenant "sms_callback_history" }} (
	ID INTEGER PRIMARY KEY,
	RecordID TEXT NOT NULL,
	EnvironmentID TEXT NOT NULL,
	State TEXT NOT NULL CHECK (State IN ('completed', 'failed', 'stopped')),
	Attempts TEXT NOT NULL CHECK (length(Attempts) <= 4096),
	Updated INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS {{ tenant "idx_sms_callback_history" }}
	ON {{ tenant "sms_callback_history" }} (RecordID, ID DESC);

CREATE TRIGGER IF NOT EXISTS {{ tenant "delete_sms_callback_history" }}
AFTER DELETE ON {{ tenant "sms_mailbox" }} BEGIN
	DELETE FROM {{ tenant "sms_callback_history" }} WHERE RecordID = OLD.ID;
END;

CREATE TRIGGER IF NOT EXISTS {{ tenant "delete_environment_sms_callback_history" }}
AFTER DELETE ON {{ tenant "project_environments" }} BEGIN
	DELETE FROM {{ tenant "sms_callback_history" }} WHERE EnvironmentID = OLD.ID;
END;
