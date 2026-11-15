-- Remove per-environment queue settings with the environment.
CREATE TRIGGER IF NOT EXISTS {{ tenant "delete_environment_sms_queue_setting" }}
AFTER DELETE ON {{ tenant "project_environments" }} BEGIN
	DELETE FROM {{ tenant "settings" }} WHERE Key = 'ManagedSMSQueueSettingsV1:' || OLD.ID;
END;
