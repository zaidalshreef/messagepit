-- Callback reports contain only fixed outcome labels and HTTP status codes.
CREATE TABLE IF NOT EXISTS {{ tenant "sms_callback_reports" }} (
	RecordID TEXT PRIMARY KEY NOT NULL,
	EnvironmentID TEXT NOT NULL,
	State TEXT NOT NULL CHECK (State IN ('pending', 'running', 'completed', 'failed', 'stopped')),
	Attempts TEXT NOT NULL CHECK (length(Attempts) <= 4096),
	Updated INTEGER NOT NULL
);

CREATE TRIGGER IF NOT EXISTS {{ tenant "delete_sms_callback_report" }}
AFTER DELETE ON {{ tenant "sms_mailbox" }} BEGIN
	DELETE FROM {{ tenant "sms_callback_reports" }} WHERE RecordID = OLD.ID;
END;
