-- Remove managed SMS status receiver settings with their project environment.
CREATE TRIGGER IF NOT EXISTS {{ tenant "delete_environment_sms_status_policy" }}
AFTER DELETE ON {{ tenant "project_environments" }} BEGIN
	DELETE FROM {{ tenant "settings" }} WHERE Key = 'ManagedSMSStatusPolicyV1:' || OLD.ID;
END;
