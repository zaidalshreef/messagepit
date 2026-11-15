-- Streams organize locally captured outgoing email within one environment.
CREATE TABLE {{ tenant "email_streams" }} (
	EnvironmentID TEXT NOT NULL,
	ID TEXT NOT NULL,
	Name TEXT NOT NULL,
	Description TEXT NOT NULL,
	Revision INTEGER NOT NULL,
	Created INTEGER NOT NULL,
	Updated INTEGER NOT NULL,
	Archived INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (EnvironmentID, ID)
);

INSERT INTO {{ tenant "email_streams" }} (EnvironmentID, ID, Name, Description, Revision, Created, Updated)
	SELECT ID, 'outbound', 'Default', '', 1, Created, Created FROM {{ tenant "project_environments" }};

-- The existing environment list is the default stream's list. Named streams
-- retain independent recipients without rewriting or weakening existing data.
CREATE TABLE {{ tenant "email_stream_suppressions" }} (
	EnvironmentID TEXT NOT NULL,
	StreamID TEXT NOT NULL,
	AddressKey TEXT NOT NULL,
	Email TEXT NOT NULL,
	Created INTEGER NOT NULL,
	PRIMARY KEY (EnvironmentID, StreamID, AddressKey)
);

CREATE TRIGGER {{ tenant "insert_default_email_stream" }}
AFTER INSERT ON {{ tenant "project_environments" }} BEGIN
	INSERT INTO {{ tenant "email_streams" }} (EnvironmentID, ID, Name, Description, Revision, Created, Updated)
	VALUES (NEW.ID, 'outbound', 'Default', '', 1, NEW.Created, NEW.Created);
END;

CREATE TRIGGER {{ tenant "delete_environment_email_streams" }}
AFTER DELETE ON {{ tenant "project_environments" }} BEGIN
	DELETE FROM {{ tenant "email_stream_suppressions" }} WHERE EnvironmentID = OLD.ID;
	DELETE FROM {{ tenant "email_streams" }} WHERE EnvironmentID = OLD.ID;
END;
