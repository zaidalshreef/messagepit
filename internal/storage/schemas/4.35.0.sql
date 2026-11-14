-- Persist local client-facing identities without duplicating template contents.
CREATE TABLE {{ tenant "template_client_environments" }} (
	ServerID INTEGER PRIMARY KEY AUTOINCREMENT CHECK (ServerID BETWEEN 1 AND 9007199254740991),
	EnvironmentID TEXT NOT NULL UNIQUE,
	NextTemplateID INTEGER NOT NULL DEFAULT 1 CHECK (NextTemplateID BETWEEN 1 AND 9007199254740992)
);

INSERT INTO {{ tenant "template_client_environments" }} (EnvironmentID)
	SELECT ID FROM {{ tenant "project_environments" }} ORDER BY ID;

CREATE TABLE {{ tenant "template_client_identities" }} (
	TemplateID TEXT PRIMARY KEY NOT NULL,
	EnvironmentID TEXT NOT NULL,
	ClientID INTEGER NOT NULL CHECK (ClientID BETWEEN 1 AND 9007199254740991),
	UNIQUE (EnvironmentID, ClientID)
);

-- Existing numeric references remain available to the send adapter. Allocate
-- different client IDs so no existing reference can resolve to another record.
WITH RECURSIVE candidates(n) AS (
	VALUES (1)
	UNION ALL
	SELECT n + 1 FROM candidates WHERE n < 2 * (
		SELECT COALESCE(MAX(amount), 0) FROM (
			SELECT COUNT(*) AS amount FROM {{ tenant "email_templates" }} GROUP BY EnvironmentID
		)
	) + 1
), ranked AS (
	SELECT t.ID, t.EnvironmentID, ROW_NUMBER() OVER (PARTITION BY t.EnvironmentID ORDER BY t.ID) AS position
	FROM {{ tenant "email_templates" }} t JOIN {{ tenant "template_client_environments" }} e ON e.EnvironmentID = t.EnvironmentID
), available AS (
	SELECT e.EnvironmentID, n, ROW_NUMBER() OVER (PARTITION BY e.EnvironmentID ORDER BY n) AS position
	FROM (SELECT DISTINCT EnvironmentID FROM ranked) e CROSS JOIN candidates
	WHERE NOT EXISTS (
		SELECT 1 FROM {{ tenant "email_templates" }} t WHERE t.EnvironmentID = e.EnvironmentID AND t.Reference = CAST(n AS TEXT)
	)
)
INSERT INTO {{ tenant "template_client_identities" }} (TemplateID, EnvironmentID, ClientID)
	SELECT ranked.ID, ranked.EnvironmentID, available.n FROM ranked JOIN available
	ON available.EnvironmentID = ranked.EnvironmentID AND available.position = ranked.position;

UPDATE {{ tenant "template_client_environments" }} SET NextTemplateID = COALESCE((
	SELECT MAX(ClientID) + 1 FROM {{ tenant "template_client_identities" }} WHERE EnvironmentID = {{ tenant "template_client_environments" }}.EnvironmentID
), 1);

CREATE TRIGGER {{ tenant "insert_template_client_environment" }} AFTER INSERT ON {{ tenant "project_environments" }} BEGIN
	INSERT INTO {{ tenant "template_client_environments" }} (EnvironmentID) VALUES (NEW.ID);
END;

CREATE TRIGGER {{ tenant "delete_template_client_environment" }} AFTER DELETE ON {{ tenant "project_environments" }} BEGIN
	DELETE FROM {{ tenant "template_client_identities" }} WHERE EnvironmentID = OLD.ID;
	DELETE FROM {{ tenant "template_client_environments" }} WHERE EnvironmentID = OLD.ID;
END;

CREATE TRIGGER {{ tenant "insert_template_client_identity" }} AFTER INSERT ON {{ tenant "email_templates" }} BEGIN
	INSERT INTO {{ tenant "template_client_identities" }} (TemplateID, EnvironmentID, ClientID) VALUES (NEW.ID, NEW.EnvironmentID, (
		WITH RECURSIVE candidates(n) AS (
			SELECT NextTemplateID FROM {{ tenant "template_client_environments" }} WHERE EnvironmentID = NEW.EnvironmentID
			UNION ALL SELECT n + 1 FROM candidates
			WHERE n < 9007199254740991 AND n < (SELECT NextTemplateID + 100 FROM {{ tenant "template_client_environments" }} WHERE EnvironmentID = NEW.EnvironmentID)
		)
		SELECT n FROM candidates WHERE n <= 9007199254740991
			AND NOT EXISTS (SELECT 1 FROM {{ tenant "email_templates" }} t WHERE t.EnvironmentID = NEW.EnvironmentID AND t.Reference = CAST(n AS TEXT))
			AND NOT EXISTS (SELECT 1 FROM {{ tenant "template_client_identities" }} i WHERE i.EnvironmentID = NEW.EnvironmentID AND i.ClientID = n)
		ORDER BY n LIMIT 1
	));
	UPDATE {{ tenant "template_client_environments" }} SET NextTemplateID = (
		SELECT ClientID + 1 FROM {{ tenant "template_client_identities" }} WHERE TemplateID = NEW.ID
	) WHERE EnvironmentID = NEW.EnvironmentID;
END;

CREATE TRIGGER {{ tenant "delete_template_client_identity" }} AFTER DELETE ON {{ tenant "email_templates" }} BEGIN
	DELETE FROM {{ tenant "template_client_identities" }} WHERE TemplateID = OLD.ID AND EnvironmentID = OLD.EnvironmentID;
END;

CREATE TRIGGER {{ tenant "reject_template_client_reference_insert" }} BEFORE INSERT ON {{ tenant "email_templates" }}
WHEN NEW.Reference <> '' AND (
	EXISTS (SELECT 1 FROM {{ tenant "template_client_identities" }} i WHERE i.EnvironmentID = NEW.EnvironmentID AND CAST(i.ClientID AS TEXT) = NEW.Reference AND i.TemplateID <> NEW.ID)
	OR EXISTS (SELECT 1 FROM {{ tenant "template_client_environments" }} e WHERE e.EnvironmentID = NEW.EnvironmentID AND CAST(NEW.Reference AS INTEGER) BETWEEN 1 AND e.NextTemplateID - 1)
) BEGIN SELECT RAISE(ABORT, 'template reference conflicts with client identity'); END;

CREATE TRIGGER {{ tenant "reject_template_client_reference_update" }} BEFORE UPDATE OF Reference ON {{ tenant "email_templates" }}
WHEN NEW.Reference <> '' AND (
	EXISTS (SELECT 1 FROM {{ tenant "template_client_identities" }} i WHERE i.EnvironmentID = NEW.EnvironmentID AND CAST(i.ClientID AS TEXT) = NEW.Reference AND i.TemplateID <> NEW.ID)
	OR (NEW.Reference <> OLD.Reference
		AND NOT EXISTS (SELECT 1 FROM {{ tenant "template_client_identities" }} i WHERE i.EnvironmentID = NEW.EnvironmentID AND i.TemplateID = NEW.ID AND CAST(i.ClientID AS TEXT) = NEW.Reference)
		AND EXISTS (SELECT 1 FROM {{ tenant "template_client_environments" }} e WHERE e.EnvironmentID = NEW.EnvironmentID AND CAST(NEW.Reference AS INTEGER) BETWEEN 1 AND e.NextTemplateID - 1))
) BEGIN SELECT RAISE(ABORT, 'template reference conflicts with client identity'); END;
