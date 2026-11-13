-- Existing tags stay in the legacy/default environment until scoped below.
ALTER TABLE {{ tenant "tags" }} ADD COLUMN EnvironmentID TEXT NOT NULL DEFAULT '';
