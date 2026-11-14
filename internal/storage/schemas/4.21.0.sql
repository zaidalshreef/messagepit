CREATE TRIGGER IF NOT EXISTS {{ tenant "delete_environment_scheduled_emails" }}
AFTER DELETE ON {{ tenant "project_environments" }} BEGIN
	DELETE FROM {{ tenant "scheduled_emails" }} WHERE EnvironmentID = OLD.ID;
END;
