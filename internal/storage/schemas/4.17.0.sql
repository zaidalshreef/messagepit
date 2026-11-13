DROP INDEX IF EXISTS {{ tenant "idx_tag_name" }};
DROP INDEX IF EXISTS {{ tenant "idx_tag_legacy_name" }};
CREATE UNIQUE INDEX {{ tenant "idx_tag_legacy_exact" }} ON {{ tenant "tags" }} (Name COLLATE BINARY) WHERE EnvironmentID = '';
