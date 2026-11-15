-- Manual recipient suppressions belong to one project environment.
CREATE TABLE {{ tenant "email_suppressions" }} (
	EnvironmentID TEXT NOT NULL,
	AddressKey TEXT NOT NULL,
	Email TEXT NOT NULL,
	Created INTEGER NOT NULL,
	PRIMARY KEY (EnvironmentID, AddressKey)
);

CREATE TRIGGER {{ tenant "delete_environment_email_suppressions" }}
AFTER DELETE ON {{ tenant "project_environments" }} BEGIN
	DELETE FROM {{ tenant "email_suppressions" }} WHERE EnvironmentID = OLD.ID;
END;
