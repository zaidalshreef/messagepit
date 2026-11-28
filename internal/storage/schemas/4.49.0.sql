-- Reusable API request collections are owned by a project.
CREATE TABLE {{ tenant "api_collections" }} (
	ID TEXT NOT NULL,
	ProjectID TEXT NOT NULL,
	Name TEXT NOT NULL,
	Requests TEXT NOT NULL CHECK (length(CAST(Requests AS BLOB)) <= 1048576),
	Created INTEGER NOT NULL,
	Updated INTEGER NOT NULL,
	PRIMARY KEY (ProjectID, ID),
	UNIQUE (ProjectID, Name)
);
CREATE TRIGGER {{ tenant "delete_project_api_collections" }}
AFTER DELETE ON {{ tenant "team_projects" }} BEGIN
	DELETE FROM {{ tenant "api_collections" }} WHERE ProjectID = OLD.ID;
END;
