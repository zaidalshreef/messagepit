-- Exact HTTP mock rules belong to a single project environment.
CREATE TABLE IF NOT EXISTS {{ tenant "http_mock_rules" }} (
	ID TEXT PRIMARY KEY NOT NULL,
	EnvironmentID TEXT NOT NULL,
	Method TEXT NOT NULL,
	Path TEXT NOT NULL,
	Status INTEGER NOT NULL CHECK (Status BETWEEN 200 AND 599),
	ContentType TEXT NOT NULL,
	Body TEXT NOT NULL CHECK (length(CAST(Body AS BLOB)) <= 4096),
	Created INTEGER NOT NULL,
	UNIQUE (EnvironmentID, Method, Path)
);

CREATE TRIGGER IF NOT EXISTS {{ tenant "delete_environment_http_mock_rules" }}
AFTER DELETE ON {{ tenant "project_environments" }} BEGIN
	DELETE FROM {{ tenant "http_mock_rules" }} WHERE EnvironmentID = OLD.ID;
END;
