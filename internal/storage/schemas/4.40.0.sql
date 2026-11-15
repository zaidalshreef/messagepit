CREATE TRIGGER {{ tenant "delete_environment_scheduled_email_batches" }}
AFTER DELETE ON {{ tenant "project_environments" }} BEGIN
	DELETE FROM {{ tenant "scheduled_email_batches" }} WHERE EnvironmentID = OLD.ID;
END;
