-- Existing templates have one recoverable snapshot; earlier contents are unavailable.
CREATE TABLE {{ tenant "email_template_revisions" }} (
	TemplateID TEXT NOT NULL,
	EnvironmentID TEXT NOT NULL,
	Name TEXT NOT NULL,
	Reference TEXT NOT NULL,
	Subject TEXT NOT NULL,
	TextBody TEXT NOT NULL,
	HTMLBody TEXT NOT NULL,
	Revision INTEGER NOT NULL,
	Created INTEGER NOT NULL,
	Updated INTEGER NOT NULL,
	PRIMARY KEY (TemplateID, Revision)
);
INSERT INTO {{ tenant "email_template_revisions" }}
	(TemplateID, EnvironmentID, Name, Reference, Subject, TextBody, HTMLBody, Revision, Created, Updated)
	SELECT ID, EnvironmentID, Name, Reference, Subject, TextBody, HTMLBody, Revision, Created, Updated
	FROM {{ tenant "email_templates" }};
CREATE TRIGGER {{ tenant "delete_email_template_revisions" }}
AFTER DELETE ON {{ tenant "email_templates" }} BEGIN
	DELETE FROM {{ tenant "email_template_revisions" }} WHERE TemplateID = OLD.ID AND EnvironmentID = OLD.EnvironmentID;
END;
