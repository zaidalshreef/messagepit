CREATE TABLE {{ tenant "scheduled_email_batches" }} (
	ID TEXT PRIMARY KEY NOT NULL,
	EnvironmentID TEXT NOT NULL,
	Created INTEGER NOT NULL CHECK (Created > 0),
	Expires INTEGER NOT NULL CHECK (Expires > Created),
	Status TEXT NOT NULL DEFAULT '' CHECK (Status IN ('', 'pause', 'cancel'))
);
ALTER TABLE {{ tenant "scheduled_emails" }} ADD COLUMN BatchID TEXT NOT NULL DEFAULT '';
CREATE INDEX {{ tenant "idx_scheduled_email_batch" }}
	ON {{ tenant "scheduled_emails" }} (EnvironmentID, BatchID, Due);
