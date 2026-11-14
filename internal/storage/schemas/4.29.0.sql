-- Remove managed email event receiver settings with their project environment.
CREATE TRIGGER IF NOT EXISTS {{ tenant "delete_environment_email_event_policy" }}
AFTER DELETE ON {{ tenant "project_environments" }} BEGIN
	DELETE FROM {{ tenant "settings" }} WHERE Key = 'ManagedEmailEventPolicyV1:' || OLD.ID;
END;
