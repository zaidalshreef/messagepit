-- Optional application references share the same environment-scoped templates.
ALTER TABLE {{ tenant "email_templates" }} ADD COLUMN Reference TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX {{ tenant "idx_email_templates_reference" }}
	ON {{ tenant "email_templates" }} (EnvironmentID, Reference) WHERE Reference <> '';
