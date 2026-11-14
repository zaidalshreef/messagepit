-- Remove managed replay receiver settings with their project environment.
CREATE TRIGGER IF NOT EXISTS {{ tenant "delete_environment_webhook_replay_policy" }}
AFTER DELETE ON {{ tenant "project_environments" }} BEGIN
	DELETE FROM {{ tenant "settings" }} WHERE Key = 'ManagedWebhookReplayPolicyV1:' || OLD.ID;
END;
