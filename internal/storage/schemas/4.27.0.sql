-- Remove incoming simulation receiver settings with their project environment.
CREATE TRIGGER IF NOT EXISTS {{ tenant "delete_environment_incoming_receiver_policies" }}
AFTER DELETE ON {{ tenant "project_environments" }} BEGIN
	DELETE FROM {{ tenant "settings" }} WHERE Key IN (
		'ManagedIncomingEmailPolicyV1:' || OLD.ID,
		'ManagedIncomingSMSPolicyV1:' || OLD.ID
	);
END;
