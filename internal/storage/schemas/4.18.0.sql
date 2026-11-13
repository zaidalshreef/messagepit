-- Reusable templates belong to one project environment.
CREATE TABLE IF NOT EXISTS {{ tenant "email_templates" }} (
	ID TEXT PRIMARY KEY NOT NULL,
	EnvironmentID TEXT NOT NULL,
	Name TEXT NOT NULL,
	Subject TEXT NOT NULL,
	TextBody TEXT NOT NULL,
	HTMLBody TEXT NOT NULL,
	Revision INTEGER NOT NULL CHECK (Revision > 0),
	Created INTEGER NOT NULL,
	Updated INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS {{ tenant "idx_email_templates_environment" }}
	ON {{ tenant "email_templates" }} (EnvironmentID, Name, ID);
CREATE TRIGGER IF NOT EXISTS {{ tenant "delete_environment_email_templates" }}
AFTER DELETE ON {{ tenant "project_environments" }} BEGIN
	DELETE FROM {{ tenant "email_templates" }} WHERE EnvironmentID = OLD.ID;
END;
