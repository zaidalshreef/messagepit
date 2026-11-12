-- Bounded, short-lived observations contain channel flags, never message data.
CREATE TABLE IF NOT EXISTS {{ tenant "correlation_observations" }} (
	ID TEXT PRIMARY KEY NOT NULL,
	EnvironmentID TEXT NOT NULL,
	CorrelationID TEXT NOT NULL,
	Owner TEXT NOT NULL,
	Epoch TEXT NOT NULL,
	Expires INTEGER NOT NULL,
	EmailSeen INTEGER NOT NULL DEFAULT 0 CHECK (EmailSeen IN (0, 1)),
	SMSSeen INTEGER NOT NULL DEFAULT 0 CHECK (SMSSeen IN (0, 1)),
	WebhookSeen INTEGER NOT NULL DEFAULT 0 CHECK (WebhookSeen IN (0, 1))
);
CREATE INDEX IF NOT EXISTS {{ tenant "idx_observations_scope" }} ON {{ tenant "correlation_observations" }} (EnvironmentID, CorrelationID);
CREATE INDEX IF NOT EXISTS {{ tenant "idx_observations_expiry" }} ON {{ tenant "correlation_observations" }} (Expires);
